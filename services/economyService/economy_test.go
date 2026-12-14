package economyService

import (
	"perfectOddsBot/models"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func openEconomyMockDB(t *testing.T) (*gorm.DB, sqlmock.Sqlmock, func()) {
	t.Helper()
	sqlDB, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock.New: %v", err)
	}
	gdb, err := gorm.Open(mysql.New(mysql.Config{
		Conn:                      sqlDB,
		SkipInitializeWithVersion: true,
	}), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		_ = sqlDB.Close()
		t.Fatalf("gorm.Open: %v", err)
	}
	return gdb, mock, func() { _ = sqlDB.Close() }
}

func TestCalculateDailyReward_CurveAndMilestones(t *testing.T) {
	expected := map[int]struct {
		total, basePart, milestone float64
	}{
		1:  {25, 25, 0},
		2:  {30, 30, 0},
		3:  {35, 35, 0},
		4:  {40, 40, 0},
		5:  {45, 45, 0},
		6:  {50, 50, 0},
		7:  {75, 75, 0},
		10: {75, 75, 0},
		14: {175, 75, 100},
		30: {325, 75, 250},
	}

	for day, want := range expected {
		gotTotal, gotBase, gotMile := CalculateDailyReward(25, day)
		if gotTotal != want.total || gotBase != want.basePart || gotMile != want.milestone {
			t.Errorf("day %d: got (%v, %v, %v), want (%v, %v, %v)",
				day, gotTotal, gotBase, gotMile, want.total, want.basePart, want.milestone)
		}
	}
}

func TestResolveRPS(t *testing.T) {
	cases := []struct {
		c, o string
		want int
	}{
		{"rock", "rock", 0},
		{"paper", "paper", 0},
		{"scissors", "scissors", 0},
		{"rock", "scissors", 1},
		{"paper", "rock", 1},
		{"scissors", "paper", 1},
		{"rock", "paper", 2},
		{"paper", "scissors", 2},
		{"scissors", "rock", 2},
	}
	for _, tc := range cases {
		if got := ResolveRPS(tc.c, tc.o); got != tc.want {
			t.Errorf("ResolveRPS(%s, %s) = %d, want %d", tc.c, tc.o, got, tc.want)
		}
	}
}

func TestTransferPoints_Guards(t *testing.T) {
	gdb, _, cleanup := openEconomyMockDB(t)
	defer cleanup()

	guild := &models.Guild{GuildID: "g1", StartingPoints: 100}

	if _, err := TransferPoints(gdb, guild, "u1", "Alice", "u1", "Alice", false, 10); err != ErrTipSelf {
		t.Errorf("expected ErrTipSelf, got %v", err)
	}
	if _, err := TransferPoints(gdb, guild, "u1", "Alice", "b1", "Bot", true, 10); err != ErrTipBot {
		t.Errorf("expected ErrTipBot, got %v", err)
	}
	if _, err := TransferPoints(gdb, guild, "u1", "Alice", "u2", "Bob", false, 0); err != ErrTipMinAmount {
		t.Errorf("expected ErrTipMinAmount, got %v", err)
	}
}

func TestCreateDuelChallenge_Guards(t *testing.T) {
	gdb, _, cleanup := openEconomyMockDB(t)
	defer cleanup()

	guild := &models.Guild{GuildID: "g1", StartingPoints: 100}

	if _, err := CreateDuelChallenge(gdb, guild, "c1", "u1", "A", "u1", "A", false, models.DuelGameCoinFlip, 20); err != ErrDuelSelf {
		t.Errorf("expected ErrDuelSelf, got %v", err)
	}
	if _, err := CreateDuelChallenge(gdb, guild, "c1", "u1", "A", "b1", "Bot", true, models.DuelGameCoinFlip, 20); err != ErrDuelBot {
		t.Errorf("expected ErrDuelBot, got %v", err)
	}
	if _, err := CreateDuelChallenge(gdb, guild, "c1", "u1", "A", "u2", "B", false, "invalid", 20); err != ErrDuelInvalidGame {
		t.Errorf("expected ErrDuelInvalidGame, got %v", err)
	}
	if _, err := CreateDuelChallenge(gdb, guild, "c1", "u1", "A", "u2", "B", false, models.DuelGameCoinFlip, 5); err != ErrDuelMinWager {
		t.Errorf("expected ErrDuelMinWager, got %v", err)
	}
}

func TestEvaluateStreakTransition_DailyResetAndFreeze(t *testing.T) {
	gdb, mock, cleanup := openEconomyMockDB(t)
	defer cleanup()

	now := time.Date(2026, 6, 15, 14, 0, 0, 0, time.UTC)

	// Same UTC calendar day -> alreadyClaimed
	evalSame := evaluateStreakTransition(gdb, "g1", "u1", "2026-06-15", 4, now, false)
	if !evalSame.alreadyClaimed {
		t.Errorf("expected alreadyClaimed on same UTC date")
	}

	// Yesterday -> increments streak
	evalYest := evaluateStreakTransition(gdb, "g1", "u1", "2026-06-14", 4, now, false)
	if evalYest.alreadyClaimed || evalYest.nextStreak != 5 || evalYest.streakReset {
		t.Errorf("unexpected yesterday eval: %+v", evalYest)
	}

	// 2 days ago without freeze -> resets to 1
	mock.ExpectQuery(regexp.QuoteMeta("SELECT * FROM `user_store_items`")).
		WithArgs("g1", "u1", models.UtilityStreakFreeze, 1).
		WillReturnRows(sqlmock.NewRows([]string{"id", "quantity"}))
	evalMissNoFreeze := evaluateStreakTransition(gdb, "g1", "u1", "2026-06-13", 6, now, false)
	if evalMissNoFreeze.nextStreak != 1 || !evalMissNoFreeze.streakReset {
		t.Errorf("expected reset without freeze, got %+v", evalMissNoFreeze)
	}

	// 2 days ago with freeze preview -> preserves streak
	mock.ExpectQuery(regexp.QuoteMeta("SELECT * FROM `user_store_items`")).
		WithArgs("g1", "u1", models.UtilityStreakFreeze, 1).
		WillReturnRows(sqlmock.NewRows([]string{"id", "guild_id", "discord_id", "ref_key", "quantity"}).
			AddRow(1, "g1", "u1", models.UtilityStreakFreeze, 2))
	evalMissFreeze := evaluateStreakTransition(gdb, "g1", "u1", "2026-06-13", 6, now, false)
	if !evalMissFreeze.willPreserveWithFreeze || evalMissFreeze.nextStreak != 7 {
		t.Errorf("expected streak preservation preview with freeze, got %+v", evalMissFreeze)
	}

	// 3+ days ago -> resets even if user owns a freeze (only protects 1 missed day)
	evalOlder := evaluateStreakTransition(gdb, "g1", "u1", "2026-06-10", 6, now, false)
	if evalOlder.nextStreak != 1 || !evalOlder.streakReset {
		t.Errorf("expected reset when missing 2+ days, got %+v", evalOlder)
	}

	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("sqlmock expectations: %v", err)
	}
}

func TestCurrentQuestWeekStart(t *testing.T) {
	// Monday -> same day
	mon := time.Date(2026, 12, 14, 18, 30, 0, 0, time.UTC)
	wk, reset := CurrentQuestWeekStart(mon)
	if wk != "2026-12-14" || !reset.Equal(time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("monday got (%s, %v)", wk, reset)
	}

	// Sunday -> resolves back to Monday of that week
	sun := time.Date(2026, 12, 20, 23, 59, 0, 0, time.UTC)
	wk2, reset2 := CurrentQuestWeekStart(sun)
	if wk2 != "2026-12-14" || !reset2.Equal(time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("sunday got (%s, %v)", wk2, reset2)
	}
}

func TestEligibleWeeklyQuestDefs_ModuleFiltering(t *testing.T) {
	coreOnly := eligibleWeeklyQuestDefs(&models.Guild{GuildID: "g1"})
	for _, q := range coreOnly {
		if q.Module != "core" {
			t.Fatalf("expected only core quests when expansions disabled, got %s (%s)", q.Key, q.Module)
		}
	}
	if len(coreOnly) < 3 {
		t.Fatalf("expected at least 3 core quests, got %d", len(coreOnly))
	}

	allEnabled := eligibleWeeklyQuestDefs(&models.Guild{
		GuildID:            "g1",
		CardDrawingEnabled: true,
		WatchlistExpansion: true,
		ChatDropsEnabled:   true,
	})
	mods := map[string]bool{}
	for _, q := range allEnabled {
		mods[q.Module] = true
	}
	for _, want := range []string{"core", "cards", "watchlist", "chat_drops"} {
		if !mods[want] {
			t.Errorf("expected module %q quests when enabled", want)
		}
	}
}

func TestRecordChatActivityAndShouldSpawn_Gating(t *testing.T) {
	chatDropMu.Lock()
	chatWindows = make(map[string][]chatWindowMsg)
	chatLastDropAt = make(map[string]time.Time)
	activeChatDrops = make(map[string]*activeChatDrop)
	activeDropByChan = make(map[string]string)
	chatDropMu.Unlock()

	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)

	// Disabled guild -> never spawns
	disabledGuild := &models.Guild{
		GuildID:                  "g1",
		ChatDropsEnabled:         false,
		ChatDropChannelIDs:       `["ch1"]`,
		ChatDropMessageThreshold: 5,
	}
	for i := 0; i < 6; i++ {
		if recordChatActivityAndShouldSpawn(disabledGuild, "ch1", "u1", now.Add(time.Duration(i)*time.Second)) {
			t.Fatalf("expected false when chat drops disabled")
		}
	}

	enabledGuild := &models.Guild{
		GuildID:                  "g1",
		ChatDropsEnabled:         true,
		ChatDropChannelIDs:       `["ch1"]`,
		ChatDropMessageThreshold: 5,
		ChatDropCooldownMinutes:  30,
	}

	// Un-opted channel -> false
	if recordChatActivityAndShouldSpawn(enabledGuild, "ch_other", "u2", now) {
		t.Fatalf("expected false for channel not opted in")
	}

	// Single speaker hitting >= 5 messages -> false (needs >= 2 unique speakers)
	for i := 0; i < 6; i++ {
		if recordChatActivityAndShouldSpawn(enabledGuild, "ch1", "u1", now.Add(time.Duration(i)*time.Second)) {
			t.Fatalf("expected false with only 1 unique speaker")
		}
	}

	// Second unique speaker pushes past threshold -> true
	if !recordChatActivityAndShouldSpawn(enabledGuild, "ch1", "u2", now.Add(10*time.Second)) {
		t.Fatalf("expected true once 2+ unique speakers and threshold met")
	}

	// Immediate follow-up inside cooldown window -> false
	if recordChatActivityAndShouldSpawn(enabledGuild, "ch1", "u3", now.Add(20*time.Second)) {
		t.Fatalf("expected false immediately after spawn due to cooldown")
	}
}

func TestGenerateFlashChallenge(t *testing.T) {
	for i := 0; i < 20; i++ {
		prompt, opts, correctIdx := generateFlashChallenge()
		if prompt == "" {
			t.Fatalf("expected non-empty prompt")
		}
		if len(opts) != 4 {
			t.Fatalf("expected 4 options, got %d", len(opts))
		}
		if correctIdx < 0 || correctIdx >= 4 {
			t.Fatalf("invalid correctIdx %d", correctIdx)
		}
		seen := map[int]bool{}
		for _, v := range opts {
			if v <= 0 {
				t.Fatalf("expected positive option value, got %d", v)
			}
			if seen[v] {
				t.Fatalf("duplicate option value %d in %v", v, opts)
			}
			seen[v] = true
		}
	}
}

func TestPickSlotQuestDef_TiersUniquenessAndAntiRepeat(t *testing.T) {
	if len(weeklyQuestCatalog) < 25 {
		t.Fatalf("expected at least 25 distinct quests in catalog, got %d", len(weeklyQuestCatalog))
	}

	seenKeys := map[string]bool{}
	for _, q := range weeklyQuestCatalog {
		if seenKeys[q.Key] {
			t.Fatalf("duplicate quest key %q", q.Key)
		}
		seenKeys[q.Key] = true
		if q.Key == "bet_volume" {
			for _, o := range q.Options {
				if o.Target > 4 {
					t.Errorf("bet_volume option target %d exceeds max 4", o.Target)
				}
			}
		}
		if q.Key == "bet_wins" {
			for _, o := range q.Options {
				if o.Target > 3 {
					t.Errorf("bet_wins option target %d exceeds max 3", o.Target)
				}
			}
		}
	}

	eligible := eligibleWeeklyQuestDefs(&models.Guild{
		GuildID:            "g1",
		CardDrawingEnabled: true,
		WatchlistExpansion: true,
		ChatDropsEnabled:   true,
	})
	used := map[string]bool{}
	avoid := map[string]bool{"daily_checkin": true, "bet_wins": true, "chat_messages": true}
	wantTiers := map[int]string{1: "habit", 2: "betting", 3: "activity"}
	for slot := 1; slot <= 3; slot++ {
		def, ok := pickSlotQuestDef(eligible, slot, used, avoid)
		if !ok {
			t.Fatalf("slot %d: expected quest def", slot)
		}
		if def.Tier != wantTiers[slot] {
			t.Errorf("slot %d: got tier %q, want %q", slot, def.Tier, wantTiers[slot])
		}
		if avoid[def.Key] {
			t.Errorf("slot %d: picked avoided last-week quest %q when alternatives exist", slot, def.Key)
		}
		if used[def.Key] {
			t.Errorf("slot %d: duplicate key %q", slot, def.Key)
		}
		used[def.Key] = true
	}

	// Fallback check: if all habit quests are in avoidKeys, still picks a habit quest
	allHabitAvoided := map[string]bool{
		"daily_checkin": true, "chat_active_days": true, "bet_active_days": true,
		"duel_active_days": true, "tip_active_days": true, "card_draw_days": true,
	}
	if def, ok := pickSlotQuestDef(eligible, 1, map[string]bool{}, allHabitAvoided); !ok || def.Tier != "habit" {
		t.Errorf("expected graceful fallback to habit quest when all avoided, got ok=%v tier=%q", ok, def.Tier)
	}
}

func TestScalePointTarget(t *testing.T) {
	if got := scalePointTarget(100, 0.50); got != 50 {
		t.Errorf("scalePointTarget(100, 0.5) = %d, want 50", got)
	}
	if got := scalePointTarget(1000, 0.75); got != 750 {
		t.Errorf("scalePointTarget(1000, 0.75) = %d, want 750", got)
	}
	if got := scalePointTarget(10000, 0.40); got != 4000 {
		t.Errorf("scalePointTarget(10000, 0.4) = %d, want 4000", got)
	}
	if got := scalePointTarget(0, 0.50); got != 500 {
		t.Errorf("scalePointTarget(0 default 1000, 0.5) = %d, want 500", got)
	}
}

func TestApplyQuestEventProgress_OncePerDayAndAliases(t *testing.T) {
	day1Morning := time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)
	day1Evening := time.Date(2026, 12, 14, 23, 30, 0, 0, time.UTC)
	day2 := time.Date(2026, 12, 15, 0, 5, 0, 0, time.UTC)

	qChatDays := &models.UserWeeklyQuest{
		EventType:  models.QuestEventChatActiveDay,
		Target:     4,
		OncePerDay: true,
	}

	if !applyQuestEventProgress(qChatDays, models.QuestEventChatMessage, 1, day1Morning) {
		t.Fatalf("first chat message on day 1 should progress chat_active_day")
	}
	if qChatDays.Progress != 1 || qChatDays.LastProgressedDate != "2026-12-14" {
		t.Fatalf("unexpected day 1 state: %+v", qChatDays)
	}

	if applyQuestEventProgress(qChatDays, models.QuestEventChatMessage, 1, day1Evening) {
		t.Fatalf("second chat message on same UTC day must NOT increment OncePerDay quest")
	}

	if !applyQuestEventProgress(qChatDays, models.QuestEventChatMessage, 1, day2) {
		t.Fatalf("first chat message on day 2 should increment OncePerDay quest")
	}

	aliases := [][2]string{
		{models.QuestEventBetActiveDay, models.QuestEventBetPlaced},
		{models.QuestEventDuelActiveDay, models.QuestEventDuelPlayed},
		{models.QuestEventCardDrawDay, models.QuestEventCardDrawn},
		{models.QuestEventChatActiveDay, models.QuestEventChatMessage},
	}
	for _, pair := range aliases {
		if !questMatchesEvent(pair[0], pair[1]) {
			t.Errorf("questMatchesEvent(%q, %q) = false, want true", pair[0], pair[1])
		}
	}
}

func TestFilterEligibleQuestsForAvailability(t *testing.T) {
	guild := &models.Guild{
		GuildID:            "g1",
		CardDrawingEnabled: true,
		WatchlistExpansion: true,
		ChatDropsEnabled:   true,
		ChatDropMode:       models.ChatDropModeQuickClaim,
	}
	baseDefs := eligibleWeeklyQuestDefs(guild)

	emptyAvail := userQuestAvailability{}
	filtered := filterEligibleQuestsForAvailability(guild, baseDefs, emptyAvail)
	excludedWhenEmpty := map[string]bool{
		"store_shopper":  true,
		"wl_rate":        true,
		"wl_milestone":   true,
		"wl_poll_vote":   true,
		"bracket_vote":   true,
		"drop_flash_win": true, // mode is quick_claim
	}
	for _, q := range filtered {
		if excludedWhenEmpty[q.Key] {
			t.Errorf("quest %q should be excluded with empty availability / quick_claim mode", q.Key)
		}
	}

	guildMixed := &models.Guild{
		GuildID:            "g1",
		CardDrawingEnabled: true,
		WatchlistExpansion: true,
		ChatDropsEnabled:   true,
		ChatDropMode:       models.ChatDropModeMixed,
	}
	fullAvail := userQuestAvailability{
		EnabledStoreItems:     2,
		UnratedWatchlist:      1,
		UncompletedMilestones: 2,
		OpenWatchlistPolls:    1,
		OpenShowdownMatches:   3,
	}
	filteredFull := filterEligibleQuestsForAvailability(guildMixed, baseDefs, fullAvail)
	foundKeys := map[string]bool{}
	for _, q := range filteredFull {
		foundKeys[q.Key] = true
	}
	for k := range excludedWhenEmpty {
		if !foundKeys[k] {
			t.Errorf("expected quest %q to be eligible when live availability > 0 and mixed mode", k)
		}
	}
}

func TestMaterializeQuestDef_BracketVoteTargetCapping(t *testing.T) {
	def, ok := catalogQuestDefByKey("bracket_vote")
	if !ok {
		t.Fatalf("expected bracket_vote in catalog")
	}
	guild := &models.Guild{GuildID: "g1", StartingPoints: 1000}

	for i := 0; i < 15; i++ {
		target, _, _ := materializeQuestDef(guild, def, userQuestAvailability{OpenShowdownMatches: 2}, 1.0)
		if target > 2 {
			t.Fatalf("OpenShowdownMatches=2: expected bracket_vote target <= 2, got %d", target)
		}
	}
	for i := 0; i < 10; i++ {
		target, _, desc := materializeQuestDef(guild, def, userQuestAvailability{OpenShowdownMatches: 1}, 1.0)
		if target != 1 {
			t.Fatalf("OpenShowdownMatches=1: expected bracket_vote target = 1, got %d", target)
		}
		if desc == "" {
			t.Fatalf("expected non-empty description")
		}
	}

	if !isUnstartedGatedQuestImpossible(models.UserWeeklyQuest{QuestKey: "bracket_vote", Target: 4, Progress: 0}, userQuestAvailability{OpenShowdownMatches: 2}) {
		t.Errorf("expected unstarted bracket_vote 0/4 with 2 matches left to be marked impossible")
	}
	if isUnstartedGatedQuestImpossible(models.UserWeeklyQuest{QuestKey: "bracket_vote", Target: 4, Progress: 1}, userQuestAvailability{OpenShowdownMatches: 2}) {
		t.Errorf("expected in-progress bracket_vote 1/4 not to be wiped even if remaining matches < 4")
	}
}

func TestBuildChatDropMessage_ClearsButtonsWhenClaimed(t *testing.T) {
	guild := &models.Guild{GuildID: "g1"}

	quickClaimed := &activeChatDrop{
		ID:        "d1",
		Mode:      models.ChatDropModeQuickClaim,
		Reward:    25,
		MaxClaims: 1,
		Claimers:  []string{"u1"},
		ExpiresAt: time.Now().UTC().Add(time.Minute),
	}
	_, comps := buildChatDropMessage(guild, quickClaimed, false)
	if comps == nil || len(comps) != 0 {
		t.Fatalf("expected non-nil empty components slice for claimed quick-claim drop, got %#v", comps)
	}

	flashClaimed := &activeChatDrop{
		ID:         "d2",
		Mode:       models.ChatDropModeFlashChallenge,
		Reward:     30,
		MaxClaims:  1,
		Prompt:     "5 × 5 = ?",
		Options:    []int{20, 25, 30, 35},
		CorrectIdx: 1,
		Claimers:   []string{"u1"},
		ExpiresAt:  time.Now().UTC().Add(time.Minute),
	}
	_, flashComps := buildChatDropMessage(guild, flashClaimed, false)
	if flashComps == nil || len(flashComps) != 0 {
		t.Fatalf("expected non-nil empty components slice for claimed flash drop, got %#v", flashComps)
	}
}

func TestResolveSpawnMode_MixedDistribution(t *testing.T) {
	if got := resolveSpawnMode(&models.Guild{ChatDropMode: models.ChatDropModeQuickClaim}); got != models.ChatDropModeQuickClaim {
		t.Errorf("expected quick_claim, got %q", got)
	}
	if got := resolveSpawnMode(&models.Guild{ChatDropMode: models.ChatDropModeFlashChallenge}); got != models.ChatDropModeFlashChallenge {
		t.Errorf("expected flash_challenge, got %q", got)
	}

	mixedGuild := &models.Guild{ChatDropMode: models.ChatDropModeMixed}
	counts := map[string]int{}
	const trials = 1000
	for i := 0; i < trials; i++ {
		counts[resolveSpawnMode(mixedGuild)]++
	}
	qc := counts[models.ChatDropModeQuickClaim]
	fc := counts[models.ChatDropModeFlashChallenge]
	if qc+fc != trials {
		t.Fatalf("unexpected total modes in mixed trials: %v", counts)
	}
	if qc < 400 || qc > 600 || fc < 400 || fc > 600 {
		t.Fatalf("mixed mode skewed outside fair 50/50 band: quick_claim=%d, flash_challenge=%d", qc, fc)
	}
}


func TestDuelBetLockoutBlocksCreateAndAccept(t *testing.T) {
	guild := &models.Guild{GuildID: "g1", StartingPoints: 1000}
	lockedUntil := time.Now().UTC().Add(20 * time.Minute)
	futureExp := time.Now().UTC().Add(5 * time.Minute)

	t.Run("Locked-out challenger cannot create duel", func(t *testing.T) {
		gdb, mock, cleanup := openEconomyMockDB(t)
		defer cleanup()

		mock.ExpectBegin()
		// lockTwoUsers locks "u1" then "u2" because "u1" < "u2"
		mock.ExpectQuery("SELECT \\* FROM `users`").
			WithArgs("u1", "g1", 1).
			WillReturnRows(sqlmock.NewRows([]string{"id", "discord_id", "guild_id", "points", "bet_lockout_until"}).
				AddRow(1, "u1", "g1", 500.0, lockedUntil))
		mock.ExpectQuery("SELECT \\* FROM `users`").
			WithArgs(1, 1, 1).
			WillReturnRows(sqlmock.NewRows([]string{"id", "discord_id", "guild_id", "points", "bet_lockout_until"}).
				AddRow(1, "u1", "g1", 500.0, lockedUntil))
		mock.ExpectQuery("SELECT \\* FROM `users`").
			WithArgs("u2", "g1", 1).
			WillReturnRows(sqlmock.NewRows([]string{"id", "discord_id", "guild_id", "points", "bet_lockout_until"}).
				AddRow(2, "u2", "g1", 500.0, nil))
		mock.ExpectQuery("SELECT \\* FROM `users`").
			WithArgs(2, 2, 1).
			WillReturnRows(sqlmock.NewRows([]string{"id", "discord_id", "guild_id", "points", "bet_lockout_until"}).
				AddRow(2, "u2", "g1", 500.0, nil))
		mock.ExpectRollback()

		_, err := CreateDuelChallenge(gdb, guild, "c1", "u1", "Alice", "u2", "Bob", false, models.DuelGameCoinFlip, 50)
		if err == nil || !strings.Contains(err.Error(), "locked out") {
			t.Fatalf("expected lockout error creating duel, got %v", err)
		}
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Fatalf("unmet expectations: %v", err)
		}
	})

	t.Run("Locked-out opponent cannot accept duel", func(t *testing.T) {
		gdb, mock, cleanup := openEconomyMockDB(t)
		defer cleanup()

		oppID := "u2"
		mock.ExpectBegin()
		mock.ExpectQuery("SELECT \\* FROM `duel_challenges` WHERE").
			WillReturnRows(sqlmock.NewRows([]string{
				"id", "guild_id", "challenger_discord_id", "opponent_discord_id", "game_type", "wager", "status", "expires_at",
			}).AddRow(10, "g1", "u1", oppID, models.DuelGameCoinFlip, 50.0, models.DuelStatusPending, futureExp))
		mock.ExpectQuery("SELECT \\* FROM `users`").
			WithArgs("u1", "g1", 1).
			WillReturnRows(sqlmock.NewRows([]string{"id", "discord_id", "guild_id", "points", "bet_lockout_until"}).
				AddRow(1, "u1", "g1", 500.0, nil))
		mock.ExpectQuery("SELECT \\* FROM `users`").
			WithArgs(1, 1, 1).
			WillReturnRows(sqlmock.NewRows([]string{"id", "discord_id", "guild_id", "points", "bet_lockout_until"}).
				AddRow(1, "u1", "g1", 500.0, nil))
		mock.ExpectQuery("SELECT \\* FROM `users`").
			WithArgs("u2", "g1", 1).
			WillReturnRows(sqlmock.NewRows([]string{"id", "discord_id", "guild_id", "points", "bet_lockout_until"}).
				AddRow(2, "u2", "g1", 500.0, lockedUntil))
		mock.ExpectQuery("SELECT \\* FROM `users`").
			WithArgs(2, 2, 1).
			WillReturnRows(sqlmock.NewRows([]string{"id", "discord_id", "guild_id", "points", "bet_lockout_until"}).
				AddRow(2, "u2", "g1", 500.0, lockedUntil))
		mock.ExpectRollback()

		_, err := AcceptOrDeclineDuel(gdb, guild, 10, "u2", "Bob", true)
		if err == nil || !strings.Contains(err.Error(), "locked out") {
			t.Fatalf("expected lockout error accepting duel, got %v", err)
		}
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Fatalf("unmet expectations: %v", err)
		}
	})

	t.Run("Locked-out opponent can still decline duel", func(t *testing.T) {
		gdb, mock, cleanup := openEconomyMockDB(t)
		defer cleanup()

		oppID := "u2"
		mock.ExpectBegin()
		mock.ExpectQuery("SELECT \\* FROM `duel_challenges` WHERE").
			WillReturnRows(sqlmock.NewRows([]string{
				"id", "guild_id", "challenger_discord_id", "opponent_discord_id", "game_type", "wager", "status", "expires_at",
			}).AddRow(11, "g1", "u1", oppID, models.DuelGameCoinFlip, 50.0, models.DuelStatusPending, futureExp))
		mock.ExpectExec("UPDATE `duel_challenges` SET").
			WillReturnResult(sqlmock.NewResult(0, 1))
		mock.ExpectCommit()

		res, err := AcceptOrDeclineDuel(gdb, guild, 11, "u2", "Bob", false)
		if err != nil || res == nil || res.Outcome != "declined" {
			t.Fatalf("expected declined outcome, got (%+v, %v)", res, err)
		}
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Fatalf("unmet expectations: %v", err)
		}
	})
}

func TestExpiredChatDropPreservesCustomCurrencyLabel(t *testing.T) {
	drop := &activeChatDrop{
		ID:          "drop123",
		Mode:        models.ChatDropModeQuickClaim,
		Reward:      42,
		RewardLabel: "🪙 42 Bux",
		MaxClaims:   3,
		Claimers:    []string{"user1"},
		ExpiresAt:   time.Now().UTC().Add(-time.Minute),
	}

	embed, comps := buildChatDropMessage(nil, drop, true)
	if embed == nil {
		t.Fatalf("expected non-nil embed")
	}
	if !strings.Contains(embed.Description, "🪙 42 Bux") {
		t.Fatalf("expected expired partial-claim embed to preserve custom currency label, got %q", embed.Description)
	}
	if len(comps) != 0 {
		t.Fatalf("expected expired drop to have no components, got %d", len(comps))
	}
}

func TestOncePerDayQuestsFilteredAndCappedByDaysRemaining(t *testing.T) {
	guild := &models.Guild{
		GuildID:            "g1",
		StartingPoints:     1000,
		CardDrawingEnabled: true,
		WatchlistExpansion: true,
		ChatDropsEnabled:   true,
	}
	// Construct test definitions: one unreachable with 2 days left (min option 4), one cappable (options 2, 4, 6).
	defs := []weeklyQuestDef{
		{
			Key:          "unreachable_daily",
			OncePerDay:   true,
			DescTemplate: "Do it %d days",
			Options:      []questTargetOption{{Target: 4, BaseReward: 100}},
		},
		{
			Key:          "cappable_daily",
			OncePerDay:   true,
			DescTemplate: "Do it %d days",
			Options: []questTargetOption{
				{Target: 2, BaseReward: 100},
				{Target: 4, BaseReward: 200},
				{Target: 6, BaseReward: 300},
			},
		},
	}

	filtered := filterEligibleQuestsForAvailabilityWithDays(guild, defs, userQuestAvailability{}, 2)
	if len(filtered) != 1 || filtered[0].Key != "cappable_daily" {
		t.Fatalf("expected only cappable_daily with 2 days remaining, got %+v", filtered)
	}

	for i := 0; i < 15; i++ {
		target, _, _ := materializeQuestDefWithDays(guild, filtered[0], userQuestAvailability{}, 1.0, 2)
		if target > 2 {
			t.Fatalf("expected capped OncePerDay target <= 2 with 2 days left, got %d", target)
		}
	}
}

func TestDuelExpiredPersistsStatusAndReturnsError(t *testing.T) {
	gdb, mock, cleanup := openEconomyMockDB(t)
	defer cleanup()

	guild := &models.Guild{GuildID: "g1", StartingPoints: 1000}
	pastExp := time.Now().UTC().Add(-time.Minute)
	oppID := "u2"

	mock.ExpectBegin()
	mock.ExpectQuery("SELECT \\* FROM `duel_challenges` WHERE").
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "guild_id", "challenger_discord_id", "opponent_discord_id", "game_type", "wager", "status", "expires_at",
		}).AddRow(12, "g1", "u1", oppID, models.DuelGameCoinFlip, 50.0, models.DuelStatusPending, pastExp))
	mock.ExpectExec("UPDATE `duel_challenges` SET").
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()

	_, err := AcceptOrDeclineDuel(gdb, guild, 12, "u2", "Bob", true)
	if err != ErrDuelExpired {
		t.Fatalf("expected ErrDuelExpired, got %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet expectations: %v", err)
	}
}
