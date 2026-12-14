package guildService

import (
	"errors"
	"perfectOddsBot/services/common"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/bwmarrin/discordgo"
	"gorm.io/gorm"
)

func resetWelcomeTestHooks(t *testing.T) {
	t.Helper()
	resetGuildSyncTestHooks(t)

	origPerm := channelPermChecker
	origSend := sendWelcomeMessage
	clearSyncMap(&initialReadyGuilds)
	clearSyncMap(&welcomeInFlight)

	t.Cleanup(func() {
		channelPermChecker = origPerm
		sendWelcomeMessage = origSend
		clearSyncMap(&initialReadyGuilds)
		clearSyncMap(&welcomeInFlight)
	})
}

func clearSyncMap(m interface {
	Range(func(key, value any) bool)
	Delete(key any)
}) {
	m.Range(func(k, _ any) bool {
		m.Delete(k)
		return true
	})
}

func TestHandleGuildCreate_SkipsReadyGuilds(t *testing.T) {
	resetWelcomeTestHooks(t)
	db, mock, cleanup := openGuildMockDB(t)
	defer cleanup()

	now := time.Date(2026, 12, 9, 15, 0, 0, 0, time.UTC)
	nowFunc = func() time.Time { return now }

	var sends atomic.Int32
	sendWelcomeMessage = func(_ *discordgo.Session, _ string, _ *discordgo.MessageSend) (*discordgo.Message, error) {
		sends.Add(1)
		return &discordgo.Message{ID: "m1"}, nil
	}

	RecordReadyGuilds(&discordgo.Ready{
		Guilds: []*discordgo.Guild{{ID: "g-existing"}},
	})

	HandleGuildCreate(&discordgo.Session{}, db, &discordgo.GuildCreate{
		Guild: &discordgo.Guild{
			ID:              "g-existing",
			Name:            "Existing Server",
			JoinedAt:        now.Add(-10 * time.Second),
			SystemChannelID: "ch-1",
			Channels: []*discordgo.Channel{
				{ID: "ch-1", GuildID: "g-existing", Name: "general", Type: discordgo.ChannelTypeGuildText},
			},
		},
	})

	if sends.Load() != 0 {
		t.Fatalf("expected 0 welcome messages for guild in Ready payload, got %d", sends.Load())
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("expected no DB queries for Ready guild: %v", err)
	}
}

func TestHandleGuildCreate_SkipsStaleOrZeroJoinedAt(t *testing.T) {
	resetWelcomeTestHooks(t)
	db, mock, cleanup := openGuildMockDB(t)
	defer cleanup()

	now := time.Date(2026, 12, 9, 15, 0, 0, 0, time.UTC)
	nowFunc = func() time.Time { return now }

	var sends atomic.Int32
	sendWelcomeMessage = func(_ *discordgo.Session, _ string, _ *discordgo.MessageSend) (*discordgo.Message, error) {
		sends.Add(1)
		return &discordgo.Message{ID: "m1"}, nil
	}

	// Zero JoinedAt
	HandleGuildCreate(&discordgo.Session{}, db, &discordgo.GuildCreate{
		Guild: &discordgo.Guild{ID: "g-zero", Name: "Zero"},
	})

	// Stale JoinedAt (older than 5 minutes)
	HandleGuildCreate(&discordgo.Session{}, db, &discordgo.GuildCreate{
		Guild: &discordgo.Guild{
			ID:       "g-stale",
			Name:     "Stale",
			JoinedAt: now.Add(-6 * time.Minute),
		},
	})

	if sends.Load() != 0 {
		t.Fatalf("expected 0 welcome messages for zero/stale JoinedAt, got %d", sends.Load())
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("expected no DB queries: %v", err)
	}
}

func TestHandleGuildCreate_SkipsWhenWelcomeAlreadySent(t *testing.T) {
	resetWelcomeTestHooks(t)
	db, mock, cleanup := openGuildMockDB(t)
	defer cleanup()

	now := time.Date(2026, 12, 9, 15, 0, 0, 0, time.UTC)
	nowFunc = func() time.Time { return now }

	channelPermChecker = func(_ *discordgo.Session, _ string, _ *discordgo.Channel) bool { return true }
	fetchDiscordGuild = func(_ *discordgo.Session, guildID string) (*discordgo.Guild, error) {
		return &discordgo.Guild{ID: guildID, Name: "Re-added Server"}, nil
	}

	var sends atomic.Int32
	sendWelcomeMessage = func(_ *discordgo.Session, _ string, _ *discordgo.MessageSend) (*discordgo.Message, error) {
		sends.Add(1)
		return &discordgo.Message{ID: "m1"}, nil
	}

	prevSent := now.Add(-30 * 24 * time.Hour)
	mock.ExpectQuery("SELECT \\* FROM `guilds` WHERE guild_id = \\? AND `guilds`\\.`deleted_at` IS NULL ORDER BY `guilds`\\.`id` LIMIT \\?").
		WithArgs("g-readd", 1).
		WillReturnRows(sqlmock.NewRows([]string{"id", "guild_id", "guild_name", "welcome_sent_at"}).
			AddRow(uint(12), "g-readd", "Re-added Server", prevSent))

	HandleGuildCreate(&discordgo.Session{}, db, &discordgo.GuildCreate{
		Guild: &discordgo.Guild{
			ID:              "g-readd",
			Name:            "Re-added Server",
			JoinedAt:        now.Add(-15 * time.Second),
			SystemChannelID: "ch-sys",
			Channels: []*discordgo.Channel{
				{ID: "ch-sys", GuildID: "g-readd", Name: "welcome", Type: discordgo.ChannelTypeGuildText},
			},
		},
	})

	if sends.Load() != 0 {
		t.Fatalf("expected 0 sends when welcome_sent_at already set, got %d", sends.Load())
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet SQL expectations: %v", err)
	}
}

func TestHandleGuildCreate_SendsOnceWithEmptyBetChannelAndNoPings(t *testing.T) {
	resetWelcomeTestHooks(t)
	db, mock, cleanup := openGuildMockDB(t)
	defer cleanup()

	now := time.Date(2026, 12, 9, 15, 0, 0, 0, time.UTC)
	nowFunc = func() time.Time { return now }

	channelPermChecker = func(_ *discordgo.Session, _ string, _ *discordgo.Channel) bool { return true }
	fetchDiscordGuild = func(_ *discordgo.Session, guildID string) (*discordgo.Guild, error) {
		return &discordgo.Guild{ID: guildID, Name: "Brand New Server"}, nil
	}

	var gotChannelID string
	var gotMsg *discordgo.MessageSend
	sendWelcomeMessage = func(_ *discordgo.Session, channelID string, msg *discordgo.MessageSend) (*discordgo.Message, error) {
		gotChannelID = channelID
		gotMsg = msg
		return &discordgo.Message{ID: "msg-welcome"}, nil
	}

	// 1. GetGuildInfo misses -> creates guild row with empty BetChannelID
	mock.ExpectQuery("SELECT \\* FROM `guilds` WHERE guild_id = \\? AND `guilds`\\.`deleted_at` IS NULL ORDER BY `guilds`\\.`id` LIMIT \\?").
		WithArgs("g-new", 1).
		WillReturnError(gorm.ErrRecordNotFound)

	mock.ExpectExec("INSERT INTO `guilds`").
		WithArgs(
			sqlmock.AnyArg(), // created_at
			sqlmock.AnyArg(), // updated_at
			nil,              // deleted_at
			"g-new",          // guild_id
			"Brand New Server",
			"",    // bet_channel_id MUST stay empty
			"",    // card_channel_id
			"",    // card_thread_id
			0.5,   // points_per_message
			1000.0,
			false, // premium_enabled
			false, // manual_premium_override
			nil,   // premium_trial_ends_at
			nil,   // premium_trial_used_at
			nil,   // premium_trial_notified_at
			nil,   // subscribed_team
			0.0,   // pool
			10.0,  // card_draw_cost
			60,    // card_draw_cooldown_minutes
			true,  // card_drawing_enabled
			false, // restricted_draw_enabled
			"[]",  // restricted_draw_user_ids
			"[]",  // restricted_draw_card_ids
			nil,   // pool_drain_until
			nil,   // emperor_active_until
			nil,   // emperor_holder_discord_id
			nil,   // bagman_active_until
			nil,   // bagman_holder_discord_id
			0,     // total_card_draws
			0,     // last_epic_draw_at
			0,     // last_mythic_draw_at
			true,  // tarot_expansion
			true,  // collegiate_expansion
			true,  // syndicate_expansion
			true,  // watchlist_expansion
			"",    // watchlist_channel_id
			"US",  // watchlist_region
			5.0,   // watchlist_reward_add
			2.0,   // watchlist_reward_vote
			10.0,  // watchlist_reward_rate
			5.0,   // watchlist_reward_episode
			nil,   // watchlist_share_token
			"",    // watchlist_club_name
			true,  // broadcast_announcements_enabled
			"admins",
			"[]",
			nil,     // welcome_sent_at initially nil
			"en-US", // language
			"",      // currency_name
			"",      // currency_emoji
			25.0,    // daily_base_reward
			"",      // store_fulfillment_channel_id
			1.0,     // card_store_price_multiplier
			false,   // chat_drops_enabled
			"[]",    // chat_drop_channel_ids
			"quick_claim", // chat_drop_mode
			60,      // chat_drop_cooldown_minutes
			15,      // chat_drop_message_threshold
			15.0,    // chat_drop_reward_min
			50.0,    // chat_drop_reward_max
			1,       // chat_drop_max_claims
			true,    // weekly_quests_enabled
			1.0,     // weekly_quest_reward_multiplier
		).
		WillReturnResult(sqlmock.NewResult(55, 1))

	// 2. Atomic claim of welcome_sent_at
	mock.ExpectExec("UPDATE `guilds` SET `welcome_sent_at`=\\?,`updated_at`=\\? WHERE \\(id = \\? AND welcome_sent_at IS NULL\\) AND `guilds`\\.`deleted_at` IS NULL").
		WithArgs(now.UTC(), sqlmock.AnyArg(), uint(55)).
		WillReturnResult(sqlmock.NewResult(0, 1))

	HandleGuildCreate(&discordgo.Session{}, db, &discordgo.GuildCreate{
		Guild: &discordgo.Guild{
			ID:              "g-new",
			Name:            "Brand New Server",
			JoinedAt:        now.Add(-5 * time.Second),
			SystemChannelID: "ch-system",
			Channels: []*discordgo.Channel{
				{ID: "ch-system", GuildID: "g-new", Name: "welcome", Type: discordgo.ChannelTypeGuildText, Position: 0},
			},
		},
	})

	if gotChannelID != "ch-system" {
		t.Fatalf("expected channel ch-system, got %q", gotChannelID)
	}
	if gotMsg == nil {
		t.Fatalf("expected welcome message to be sent")
	}
	if gotMsg.AllowedMentions == nil || len(gotMsg.AllowedMentions.Parse) != 0 || len(gotMsg.AllowedMentions.Roles) != 0 || len(gotMsg.AllowedMentions.Users) != 0 {
		t.Fatalf("expected empty AllowedMentions to prevent pings, got %+v", gotMsg.AllowedMentions)
	}
	if len(gotMsg.Embeds) != 1 {
		t.Fatalf("expected 1 embed, got %d", len(gotMsg.Embeds))
	}
	embed := gotMsg.Embeds[0]
	if !strings.Contains(embed.Title, "Welcome to PerfectOddsBot") {
		t.Errorf("unexpected embed title: %q", embed.Title)
	}
	var allFieldText strings.Builder
	for _, f := range embed.Fields {
		allFieldText.WriteString(f.Name + " " + f.Value + "\n")
	}
	if !strings.Contains(allFieldText.String(), "/config") || !strings.Contains(allFieldText.String(), "14-day") {
		t.Errorf("expected /config and 14-day trial mention in embed fields, got %q", allFieldText.String())
	}

	if len(gotMsg.Components) != 1 {
		t.Fatalf("expected 1 component row, got %d", len(gotMsg.Components))
	}
	row, ok := gotMsg.Components[0].(discordgo.ActionsRow)
	if !ok {
		t.Fatalf("expected ActionsRow, got %T", gotMsg.Components[0])
	}
	if len(row.Components) != 2 {
		t.Fatalf("expected 2 buttons (Launch Discord App + Open Web Portal, no Dismiss), got %d", len(row.Components))
	}
	b1, ok1 := row.Components[0].(discordgo.Button)
	b2, ok2 := row.Components[1].(discordgo.Button)
	if !ok1 || !ok2 {
		t.Fatalf("expected Button components, got %T and %T", row.Components[0], row.Components[1])
	}
	if b1.CustomID != common.LaunchActivityCustomID {
		t.Errorf("expected first button CustomID=%q, got %q", common.LaunchActivityCustomID, b1.CustomID)
	}
	if b2.Style != discordgo.LinkButton || b2.URL == "" {
		t.Errorf("expected second button to be non-empty LinkButton, got %+v", b2)
	}

	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet SQL expectations: %v", err)
	}
}

func TestHandleGuildCreate_ResetsWelcomeSentAtOnSendError(t *testing.T) {
	resetWelcomeTestHooks(t)
	db, mock, cleanup := openGuildMockDB(t)
	defer cleanup()

	now := time.Date(2026, 12, 9, 15, 0, 0, 0, time.UTC)
	nowFunc = func() time.Time { return now }

	channelPermChecker = func(_ *discordgo.Session, _ string, _ *discordgo.Channel) bool { return true }
	fetchDiscordGuild = func(_ *discordgo.Session, guildID string) (*discordgo.Guild, error) {
		return &discordgo.Guild{ID: guildID, Name: "Err Guild"}, nil
	}
	sendWelcomeMessage = func(_ *discordgo.Session, _ string, _ *discordgo.MessageSend) (*discordgo.Message, error) {
		return nil, errors.New("discord 50013 missing access")
	}

	mock.ExpectQuery("SELECT \\* FROM `guilds` WHERE guild_id = \\? AND `guilds`\\.`deleted_at` IS NULL ORDER BY `guilds`\\.`id` LIMIT \\?").
		WithArgs("g-err", 1).
		WillReturnRows(sqlmock.NewRows([]string{"id", "guild_id", "guild_name", "welcome_sent_at"}).
			AddRow(uint(99), "g-err", "Err Guild", nil))

	mock.ExpectExec("UPDATE `guilds` SET `welcome_sent_at`=\\?,`updated_at`=\\? WHERE \\(id = \\? AND welcome_sent_at IS NULL\\) AND `guilds`\\.`deleted_at` IS NULL").
		WithArgs(now.UTC(), sqlmock.AnyArg(), uint(99)).
		WillReturnResult(sqlmock.NewResult(0, 1))

	mock.ExpectExec("UPDATE `guilds` SET `welcome_sent_at`=\\?,`updated_at`=\\? WHERE id = \\? AND `guilds`\\.`deleted_at` IS NULL").
		WithArgs(nil, sqlmock.AnyArg(), uint(99)).
		WillReturnResult(sqlmock.NewResult(0, 1))

	HandleGuildCreate(&discordgo.Session{}, db, &discordgo.GuildCreate{
		Guild: &discordgo.Guild{
			ID:              "g-err",
			Name:            "Err Guild",
			JoinedAt:        now.Add(-10 * time.Second),
			SystemChannelID: "ch-sys",
			Channels: []*discordgo.Channel{
				{ID: "ch-sys", GuildID: "g-err", Name: "general", Type: discordgo.ChannelTypeGuildText},
			},
		},
	})

	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet SQL expectations: %v", err)
	}
}

func TestHandleGuildCreate_DetectsPreferredLocale(t *testing.T) {
	resetWelcomeTestHooks(t)
	db, mock, cleanup := openGuildMockDB(t)
	defer cleanup()

	now := time.Date(2026, 12, 9, 15, 0, 0, 0, time.UTC)
	nowFunc = func() time.Time { return now }

	channelPermChecker = func(_ *discordgo.Session, _ string, _ *discordgo.Channel) bool { return true }
	fetchDiscordGuild = func(_ *discordgo.Session, guildID string) (*discordgo.Guild, error) {
		return &discordgo.Guild{ID: guildID, Name: "Tokyo Server", PreferredLocale: "ja"}, nil
	}

	var gotMsg *discordgo.MessageSend
	sendWelcomeMessage = func(_ *discordgo.Session, _ string, msg *discordgo.MessageSend) (*discordgo.Message, error) {
		gotMsg = msg
		return &discordgo.Message{ID: "msg-welcome-ja"}, nil
	}

	mock.ExpectQuery("SELECT \\* FROM `guilds` WHERE guild_id = \\? AND `guilds`\\.`deleted_at` IS NULL ORDER BY `guilds`\\.`id` LIMIT \\?").
		WithArgs("g-ja", 1).
		WillReturnError(gorm.ErrRecordNotFound)

	mock.ExpectExec("INSERT INTO `guilds`").
		WithArgs(
			sqlmock.AnyArg(), // created_at
			sqlmock.AnyArg(), // updated_at
			nil,              // deleted_at
			"g-ja",           // guild_id
			"Tokyo Server",
			"",    // bet_channel_id
			"",    // card_channel_id
			"",    // card_thread_id
			0.5,   // points_per_message
			1000.0,
			false, // premium_enabled
			false, // manual_premium_override
			nil,   // premium_trial_ends_at
			nil,   // premium_trial_used_at
			nil,   // premium_trial_notified_at
			nil,   // subscribed_team
			0.0,   // pool
			10.0,  // card_draw_cost
			60,    // card_draw_cooldown_minutes
			true,  // card_drawing_enabled
			false, // restricted_draw_enabled
			"[]",  // restricted_draw_user_ids
			"[]",  // restricted_draw_card_ids
			nil,   // pool_drain_until
			nil,   // emperor_active_until
			nil,   // emperor_holder_discord_id
			nil,   // bagman_active_until
			nil,   // bagman_holder_discord_id
			0,     // total_card_draws
			0,     // last_epic_draw_at
			0,     // last_mythic_draw_at
			true,  // tarot_expansion
			true,  // collegiate_expansion
			true,  // syndicate_expansion
			true,  // watchlist_expansion
			"",    // watchlist_channel_id
			"US",  // watchlist_region
			5.0,   // watchlist_reward_add
			2.0,   // watchlist_reward_vote
			10.0,  // watchlist_reward_rate
			5.0,   // watchlist_reward_episode
			nil,   // watchlist_share_token
			"",    // watchlist_club_name
			true,  // broadcast_announcements_enabled
			"admins",
			"[]",
			nil,  // welcome_sent_at
			"ja", // detected from PreferredLocale
			"",   // currency_name
			"",   // currency_emoji
			25.0, // daily_base_reward
			"",   // store_fulfillment_channel_id
			1.0,  // card_store_price_multiplier
			false,         // chat_drops_enabled
			"[]",          // chat_drop_channel_ids
			"quick_claim", // chat_drop_mode
			60,            // chat_drop_cooldown_minutes
			15,            // chat_drop_message_threshold
			15.0,          // chat_drop_reward_min
			50.0,          // chat_drop_reward_max
			1,             // chat_drop_max_claims
			true,          // weekly_quests_enabled
			1.0,           // weekly_quest_reward_multiplier
		).
		WillReturnResult(sqlmock.NewResult(56, 1))

	mock.ExpectExec("UPDATE `guilds` SET `welcome_sent_at`=\\?,`updated_at`=\\? WHERE \\(id = \\? AND welcome_sent_at IS NULL\\) AND `guilds`\\.`deleted_at` IS NULL").
		WithArgs(now.UTC(), sqlmock.AnyArg(), uint(56)).
		WillReturnResult(sqlmock.NewResult(0, 1))

	HandleGuildCreate(&discordgo.Session{}, db, &discordgo.GuildCreate{
		Guild: &discordgo.Guild{
			ID:              "g-ja",
			Name:            "Tokyo Server",
			PreferredLocale: "ja",
			JoinedAt:        now.Add(-5 * time.Second),
			SystemChannelID: "ch-system",
			Channels: []*discordgo.Channel{
				{ID: "ch-system", GuildID: "g-ja", Name: "welcome", Type: discordgo.ChannelTypeGuildText, Position: 0},
			},
		},
	})

	if gotMsg == nil || len(gotMsg.Embeds) != 1 {
		t.Fatalf("expected localized welcome message")
	}
	if !strings.Contains(gotMsg.Embeds[0].Title, "ようこそ") {
		t.Errorf("expected Japanese welcome title, got %q", gotMsg.Embeds[0].Title)
	}
	if len(gotMsg.Embeds[0].Fields) != 5 {
		t.Errorf("expected 5 expanded welcome fields, got %d", len(gotMsg.Embeds[0].Fields))
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet SQL expectations: %v", err)
	}
}

func TestSelectWelcomeChannel_PriorityAndSafety(t *testing.T) {
	resetWelcomeTestHooks(t)

	allow := func(allowed map[string]bool) {
		channelPermChecker = func(_ *discordgo.Session, _ string, ch *discordgo.Channel) bool {
			return ch != nil && ch.Type == discordgo.ChannelTypeGuildText && allowed[ch.ID]
		}
	}

	t.Run("prefers SystemChannelID when writable text channel", func(t *testing.T) {
		allow(map[string]bool{"ch-sys": true, "ch-bot": true, "ch-gen": true})
		g := &discordgo.Guild{
			ID:              "g1",
			SystemChannelID: "ch-sys",
			Channels: []*discordgo.Channel{
				{ID: "ch-bot", Name: "bot-commands", Type: discordgo.ChannelTypeGuildText, Position: 0},
				{ID: "ch-gen", Name: "general", Type: discordgo.ChannelTypeGuildText, Position: 1},
				{ID: "ch-sys", Name: "arrivals", Type: discordgo.ChannelTypeGuildText, Position: 2},
			},
		}
		if got := SelectWelcomeChannel(&discordgo.Session{}, g); got != "ch-sys" {
			t.Fatalf("got %q, want ch-sys", got)
		}
	})

	t.Run("falls back to Tier 1 bot-commands over general when SystemChannel unwritable", func(t *testing.T) {
		allow(map[string]bool{"ch-bot": true, "ch-gen": true})
		g := &discordgo.Guild{
			ID:              "g1",
			SystemChannelID: "ch-sys",
			Channels: []*discordgo.Channel{
				{ID: "ch-sys", Name: "welcome", Type: discordgo.ChannelTypeGuildText, Position: 0},
				{ID: "ch-gen", Name: "general", Type: discordgo.ChannelTypeGuildText, Position: 1},
				{ID: "ch-bot", Name: "bot_commands", Type: discordgo.ChannelTypeGuildText, Position: 5},
			},
		}
		if got := SelectWelcomeChannel(&discordgo.Session{}, g); got != "ch-bot" {
			t.Fatalf("got %q, want ch-bot", got)
		}
	})

	t.Run("falls back to Tier 2 general over arbitrary text channel", func(t *testing.T) {
		allow(map[string]bool{"ch-off": true, "ch-gen": true})
		g := &discordgo.Guild{
			ID: "g1",
			Channels: []*discordgo.Channel{
				{ID: "ch-off", Name: "off-topic", Type: discordgo.ChannelTypeGuildText, Position: 0},
				{ID: "ch-gen", Name: "general", Type: discordgo.ChannelTypeGuildText, Position: 3},
			},
		}
		if got := SelectWelcomeChannel(&discordgo.Session{}, g); got != "ch-gen" {
			t.Fatalf("got %q, want ch-gen", got)
		}
	})

	t.Run("skips news channels and sensitive names, picks lowest-position safe fallback", func(t *testing.T) {
		allow(map[string]bool{
			"ch-rules": true,
			"ch-ann":   true,
			"ch-logs":  true,
			"ch-admin": true,
			"ch-ver":   true,
			"ch-safe":  true,
		})
		g := &discordgo.Guild{
			ID: "g1",
			Channels: []*discordgo.Channel{
				{ID: "ch-news", Name: "general", Type: discordgo.ChannelTypeGuildNews, Position: 0},
				{ID: "ch-rules", Name: "server-rules", Type: discordgo.ChannelTypeGuildText, Position: 1},
				{ID: "ch-ann", Name: "announcements", Type: discordgo.ChannelTypeGuildText, Position: 2},
				{ID: "ch-logs", Name: "mod-logs", Type: discordgo.ChannelTypeGuildText, Position: 3},
				{ID: "ch-admin", Name: "admin-chat", Type: discordgo.ChannelTypeGuildText, Position: 4},
				{ID: "ch-ver", Name: "verify-here", Type: discordgo.ChannelTypeGuildText, Position: 5},
				{ID: "ch-safe", Name: "hangout", Type: discordgo.ChannelTypeGuildText, Position: 6},
			},
		}
		if got := SelectWelcomeChannel(&discordgo.Session{}, g); got != "ch-safe" {
			t.Fatalf("got %q, want ch-safe", got)
		}
	})

	t.Run("returns empty string when no writable non-sensitive channel exists", func(t *testing.T) {
		allow(map[string]bool{"ch-rules": true})
		g := &discordgo.Guild{
			ID: "g1",
			Channels: []*discordgo.Channel{
				{ID: "ch-rules", Name: "rules", Type: discordgo.ChannelTypeGuildText, Position: 0},
				{ID: "ch-gen", Name: "general", Type: discordgo.ChannelTypeGuildText, Position: 1},
			},
		}
		if got := SelectWelcomeChannel(&discordgo.Session{}, g); got != "" {
			t.Fatalf("expected empty string when no safe writable channel exists, got %q", got)
		}
	})
}
