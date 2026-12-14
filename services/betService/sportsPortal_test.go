package betService

import (
	"perfectOddsBot/models/external"
	"regexp"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
)

func TestAdjustHalfPointSpread(t *testing.T) {
	cases := []struct {
		in   float64
		want float64
	}{
		{-3.0, -2.5},
		{3.0, 3.5},
		{0.0, 0.5},
		{-7.5, -7.5},
		{4.5, 4.5},
	}
	for _, tc := range cases {
		if got := adjustHalfPointSpread(tc.in); got != tc.want {
			t.Errorf("adjustHalfPointSpread(%.1f) = %.1f, want %.1f", tc.in, got, tc.want)
		}
	}
}

func TestBuildCFBGameOption(t *testing.T) {
	now := time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)
	future := now.Add(24 * time.Hour)
	past := now.Add(-1 * time.Hour)

	spread := -7.0
	hml := -280
	aml := 230

	game := external.CFBD_BettingLines{
		ID:             401628001,
		StartDate:      future,
		HomeTeam:       "Indiana",
		HomeConference: "Big Ten",
		AwayTeam:       "Purdue",
		AwayConference: "Big Ten",
		Lines: []external.CFBD_Line{
			{
				Provider:      "DraftKings",
				Spread:        &spread,
				HomeMoneyline: &hml,
				AwayMoneyline: &aml,
			},
		},
	}

	opt, ok := buildCFBGameOption(game, now)
	if !ok || opt == nil {
		t.Fatalf("expected valid CFB option, got ok=%v opt=%+v", ok, opt)
	}
	if !opt.IsPowerConf {
		t.Errorf("expected Big Ten game to have IsPowerConf=true")
	}
	if opt.Spread == nil || *opt.Spread != -6.5 {
		t.Errorf("expected whole spread -7.0 to adjust to -6.5, got %v", opt.Spread)
	}
	if opt.HomeSpreadOption != "Indiana -6.5" || opt.AwaySpreadOption != "Purdue +6.5" {
		t.Errorf("unexpected spread options: home=%q away=%q", opt.HomeSpreadOption, opt.AwaySpreadOption)
	}
	if opt.HomeMoneyline == nil || *opt.HomeMoneyline != -280 || opt.AwayMoneyline == nil || *opt.AwayMoneyline != 230 {
		t.Errorf("unexpected moneylines: home=%v away=%v", opt.HomeMoneyline, opt.AwayMoneyline)
	}

	// Past game should be skipped
	pastGame := game
	pastGame.StartDate = past
	if _, ok := buildCFBGameOption(pastGame, now); ok {
		t.Errorf("expected past CFB game to be skipped")
	}

	// Non-power conference should still be returned with IsPowerConf=false
	g5Game := game
	g5Game.HomeConference = "MAC"
	g5Game.AwayConference = "Sun Belt"
	optG5, ok := buildCFBGameOption(g5Game, now)
	if !ok || optG5.IsPowerConf {
		t.Errorf("expected G5 game with IsPowerConf=false, got ok=%v power=%v", ok, optG5 != nil && optG5.IsPowerConf)
	}
}

func TestBuildCBBGameOption(t *testing.T) {
	now := time.Date(2026, 11, 30, 18, 0, 0, 0, time.UTC)
	futureStr := now.Add(3 * time.Hour).Format(time.RFC3339)

	ev := external.ESPN_Event{
		ID:   "401715001",
		Date: futureStr,
		Competitions: []external.ESPN_Comp{
			{
				Broadcast: "ESPN",
				Competitors: []external.ESPN_Competitor{
					{
						ID:       "2509",
						HomeAway: "home",
						Team:     external.ESPN_Team{ShortDisplayName: "Purdue"},
						CuratedRank: struct {
							Current int `json:"current"`
						}{Current: 4},
					},
					{
						ID:       "84",
						HomeAway: "away",
						Team:     external.ESPN_Team{ShortDisplayName: "Indiana"},
						CuratedRank: struct {
							Current int `json:"current"`
						}{Current: 99},
					},
				},
			},
		},
	}

	line := &external.ESPN_Line{
		Spread: -5.5,
		HomeTeamOdds: external.TeamOdds{
			MoneyLine:  -220,
			SpreadOdds: -108,
		},
		AwayTeamOdds: external.TeamOdds{
			MoneyLine:  180,
			SpreadOdds: -112,
		},
	}
	line.Provider.Name = "DraftKings"

	opt, ok := buildCBBGameOption(ev, line, now)
	if !ok || opt == nil {
		t.Fatalf("expected valid CBB option, got ok=%v", ok)
	}
	if opt.HomeRank != 4 || opt.AwayRank != 0 {
		t.Errorf("expected HomeRank=4 AwayRank=0 (99 unranked), got %d/%d", opt.HomeRank, opt.AwayRank)
	}
	if opt.Broadcast != "ESPN" || opt.HomeSpreadOdds != -108 || opt.AwaySpreadOdds != -112 {
		t.Errorf("unexpected CBB details: broadcast=%q odds=%d/%d", opt.Broadcast, opt.HomeSpreadOdds, opt.AwaySpreadOdds)
	}
	if opt.HomeMoneyline == nil || *opt.HomeMoneyline != -220 || opt.AwayMoneyline == nil || *opt.AwayMoneyline != 180 {
		t.Errorf("unexpected CBB moneylines: %v/%v", opt.HomeMoneyline, opt.AwayMoneyline)
	}

	// Final game should be skipped
	ev.Competitions[0].Status.Type.Name = "STATUS_FINAL"
	if _, ok := buildCBBGameOption(ev, line, now); ok {
		t.Errorf("expected STATUS_FINAL CBB game to be skipped")
	}

	// In-progress / postponed game should be skipped
	ev.Competitions[0].Status.Type.Name = "STATUS_IN_PROGRESS"
	ev.Competitions[0].Status.Type.State = "in"
	if _, ok := buildCBBGameOption(ev, line, now); ok {
		t.Errorf("expected in-progress CBB game to be skipped")
	}

	// Moneyline-only game (zero spread & empty details) should expose Spread=nil, not +0.5
	ev.Competitions[0].Status.Type.Name = "STATUS_SCHEDULED"
	ev.Competitions[0].Status.Type.State = "pre"
	mlOnlyLine := &external.ESPN_Line{
		Spread: 0,
		HomeTeamOdds: external.TeamOdds{MoneyLine: -150},
		AwayTeamOdds: external.TeamOdds{MoneyLine: 130},
	}
	mlOpt, ok := buildCBBGameOption(ev, mlOnlyLine, now)
	if !ok || mlOpt == nil {
		t.Fatalf("expected ML-only CBB option to succeed")
	}
	if mlOpt.Spread != nil {
		t.Errorf("expected Spread=nil for ML-only CBB game, got %v", *mlOpt.Spread)
	}
	if mlOpt.FormattedSpread != "Moneyline only" {
		t.Errorf("expected 'Moneyline only' label, got %q", mlOpt.FormattedSpread)
	}

	// Empty ESPN stub (zero spread, no ML) must be rejected
	emptyStub := &external.ESPN_Line{}
	if _, ok := buildCBBGameOption(ev, emptyStub, now); ok {
		t.Errorf("expected empty ESPN odds stub to be rejected")
	}
}

func TestAttachExistingSportsBets(t *testing.T) {
	sqlDB, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock init: %v", err)
	}
	defer sqlDB.Close()

	gdb, err := gorm.Open(mysql.New(mysql.Config{
		Conn:                      sqlDB,
		SkipInitializeWithVersion: true,
	}), &gorm.Config{})
	if err != nil {
		t.Fatalf("gorm open: %v", err)
	}

	rows := sqlmock.NewRows([]string{"id", "espn_id", "spread"}).
		AddRow(101, "401715001", -5.5).
		AddRow(102, "401715001", nil)

	mock.ExpectQuery(regexp.QuoteMeta("SELECT * FROM `bets` WHERE (espn_id IS NOT NULL AND guild_id = ? AND paid = 0 AND (sport = '' OR sport = 'cbb' OR sport IS NULL)) AND `bets`.`deleted_at` IS NULL")).
		WithArgs("guild-1").
		WillReturnRows(rows)

	base := []SportsGameOption{
		{Sport: "cbb", GameID: "401715001", HomeTeam: "Purdue", AwayTeam: "Indiana"},
		{Sport: "cbb", GameID: "401715002", HomeTeam: "Duke", AwayTeam: "UNC"},
	}
	res := attachExistingSportsBets(gdb, "guild-1", "cbb", base)
	if res[0].ExistingATSBetID == nil || *res[0].ExistingATSBetID != 101 {
		t.Errorf("expected game 0 ExistingATSBetID=101, got %v", res[0].ExistingATSBetID)
	}
	if res[0].ExistingMLBetID == nil || *res[0].ExistingMLBetID != 102 {
		t.Errorf("expected game 0 ExistingMLBetID=102, got %v", res[0].ExistingMLBetID)
	}
	if res[1].ExistingATSBetID != nil || res[1].ExistingMLBetID != nil {
		t.Errorf("expected game 1 to have no existing bet IDs")
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("unmet sqlmock expectations: %v", err)
	}
}

func TestBuildMLBAndUFCGameOptions(t *testing.T) {
	now := time.Date(2026, 7, 15, 18, 0, 0, 0, time.UTC)
	futureStr := now.Add(4 * time.Hour).Format(time.RFC3339)

	// MLB game with asymmetric Run Line (-1.5 at +135 / +1.5 at -160)
	mlbEv := external.ESPN_Event{
		ID:   "401800001",
		Date: futureStr,
		Competitions: []external.ESPN_Comp{
			{
				ID:        "401800001",
				Broadcast: "ESPN",
				Competitors: []external.ESPN_Competitor{
					{ID: "10", HomeAway: "home", Team: external.ESPN_Team{ShortDisplayName: "Yankees"}},
					{ID: "2", HomeAway: "away", Team: external.ESPN_Team{ShortDisplayName: "Red Sox"}},
				},
			},
		},
	}
	mlbLine := &external.ESPN_Line{
		Spread: -1.5,
		HomeTeamOdds: external.TeamOdds{
			MoneyLine:  -145,
			SpreadOdds: 135,
		},
		AwayTeamOdds: external.TeamOdds{
			MoneyLine:  125,
			SpreadOdds: -160,
		},
	}
	mlbLine.Provider.Name = "DraftKings"

	mlbOpt, ok := buildESPNTeamGameOption("mlb", mlbEv, mlbLine, now)
	if !ok || mlbOpt == nil {
		t.Fatalf("expected valid MLB option")
	}
	if mlbOpt.Sport != "mlb" || mlbOpt.Spread == nil || *mlbOpt.Spread != -1.5 {
		t.Errorf("unexpected MLB sport/spread: %+v", mlbOpt)
	}
	if mlbOpt.HomeSpreadOdds != 135 || mlbOpt.AwaySpreadOdds != -160 {
		t.Errorf("expected asymmetric MLB spread odds 135/-160, got %d/%d", mlbOpt.HomeSpreadOdds, mlbOpt.AwaySpreadOdds)
	}

	// UFC Main Event bout (ML-only, Athlete names)
	ufcEv := external.ESPN_Event{
		ID:   "600050001",
		Name: "UFC 325",
		Date: futureStr,
	}
	ufcComp := external.ESPN_Comp{
		ID:   "401999111",
		Date: futureStr,
		Competitors: []external.ESPN_Competitor{
			{
				ID:      "3001",
				Athlete: &external.ESPN_Athlete{ID: "3001", DisplayName: "Islam Makhachev"},
			},
			{
				ID:      "3002",
				Athlete: &external.ESPN_Athlete{ID: "3002", DisplayName: "Arman Tsarukyan"},
			},
		},
	}
	ufcLine := &external.ESPN_Line{
		HomeTeamOdds: external.TeamOdds{MoneyLine: -240},
		AwayTeamOdds: external.TeamOdds{MoneyLine: 195},
	}
	ufcLine.Provider.Name = "DraftKings"

	ufcOpt, ok := buildUFCGameOption(ufcEv, ufcComp, true, ufcLine, now)
	if !ok || ufcOpt == nil {
		t.Fatalf("expected valid UFC option")
	}
	if !ufcOpt.IsCombat || ufcOpt.SupportsSpread || !ufcOpt.IsMainEvent {
		t.Errorf("unexpected UFC flags: combat=%v spread=%v main=%v", ufcOpt.IsCombat, ufcOpt.SupportsSpread, ufcOpt.IsMainEvent)
	}
	if ufcOpt.HomeTeam != "Islam Makhachev" || ufcOpt.AwayTeam != "Arman Tsarukyan" {
		t.Errorf("unexpected fighter names: %q vs %q", ufcOpt.HomeTeam, ufcOpt.AwayTeam)
	}
	if ufcOpt.HomeMoneyline == nil || *ufcOpt.HomeMoneyline != -240 || ufcOpt.AwayMoneyline == nil || *ufcOpt.AwayMoneyline != 195 {
		t.Errorf("unexpected UFC moneylines: %v / %v", ufcOpt.HomeMoneyline, ufcOpt.AwayMoneyline)
	}
}

func TestDeriveTwoWayMoneylineOdds(t *testing.T) {
	cases := []struct {
		name      string
		homeML    int
		awayML    int
		wantHome  int
		wantAway  int
		wantValid bool
	}{
		{"50/50 match yields -110 / -110", 150, 150, -110, -110, true},
		{"Fulham vs Brentford (+180 / +140)", 180, 140, 105, -130, true},
		{"Liverpool vs Leeds (-125 / +310)", -125, 310, -245, 205, true},
		{"Man City vs Chelsea (-195 / +450)", -195, 450, -390, 320, true},
		{"Heavy favorite (-900 / +1800)", -900, 1800, -1830, 1400, true},
		{"Zero odds rejected", 0, 150, 0, 0, false},
		{"Invalid American range rejected", 50, -150, 0, 0, false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h, a, ok := DeriveTwoWayMoneylineOdds(tc.homeML, tc.awayML)
			if ok != tc.wantValid {
				t.Fatalf("ok=%v, want %v", ok, tc.wantValid)
			}
			if !ok {
				return
			}
			if h != tc.wantHome || a != tc.wantAway {
				t.Errorf("got %d / %d, want %d / %d", h, a, tc.wantHome, tc.wantAway)
			}
			// Verify valid American odds bounds and zero arbitrage (implied prob sum > 1.0).
			if (h > -100 && h < 100) || (a > -100 && a < 100) {
				t.Errorf("invalid American odds range: %d / %d", h, a)
			}
			pH, _ := americanToImpliedProb(h)
			pA, _ := americanToImpliedProb(a)
			if pH+pA <= 1.0 {
				t.Errorf("expected overround > 1.0 (no arbitrage), got %.4f", pH+pA)
			}
		})
	}
}

func TestBuildEPLGameOption(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	futureStr := now.Add(48 * time.Hour).Format(time.RFC3339)

	ev := external.ESPN_Event{
		ID:   "401878742",
		Date: futureStr,
		Competitions: []external.ESPN_Comp{
			{
				ID: "401878742",
				Competitors: []external.ESPN_Competitor{
					{
						ID:       "382",
						HomeAway: "home",
						Team: external.ESPN_Team{
							DisplayName:      "Manchester City",
							ShortDisplayName: "Man City",
						},
					},
					{
						ID:       "363",
						HomeAway: "away",
						Team: external.ESPN_Team{
							DisplayName:      "Chelsea",
							ShortDisplayName: "Chelsea",
						},
					},
				},
			},
		},
	}

	line := &external.ESPN_Line{
		Spread: -1.5,
		HomeTeamOdds: external.TeamOdds{
			MoneyLine:  -195,
			SpreadOdds: 120,
		},
		AwayTeamOdds: external.TeamOdds{
			MoneyLine:  450,
			SpreadOdds: -175,
		},
	}
	line.Provider.Name = "DraftKings"

	opt, ok := buildESPNTeamGameOption("epl", ev, line, now)
	if !ok || opt == nil {
		t.Fatalf("expected valid EPL option")
	}
	if !opt.IsSoccer || opt.Sport != "epl" {
		t.Errorf("expected IsSoccer=true and sport=epl, got %+v", opt)
	}
	if opt.HomeTeam != "Manchester City" || opt.AwayTeam != "Chelsea" {
		t.Errorf("expected full club DisplayName, got %q vs %q", opt.HomeTeam, opt.AwayTeam)
	}
	if opt.Spread == nil || *opt.Spread != -1.5 {
		t.Errorf("expected spread -1.5, got %v", opt.Spread)
	}
	if opt.HomeSpreadOdds != 120 || opt.AwaySpreadOdds != -175 {
		t.Errorf("expected spread odds 120/-175, got %d/%d", opt.HomeSpreadOdds, opt.AwaySpreadOdds)
	}
	if opt.HomeMoneyline == nil || *opt.HomeMoneyline != -390 || opt.AwayMoneyline == nil || *opt.AwayMoneyline != 320 {
		t.Errorf("expected derived 2-way moneylines -390/320, got %v/%v", opt.HomeMoneyline, opt.AwayMoneyline)
	}

	// Whole-number goal spread adjusts +0.5 identically to US sports.
	wholeLine := *line
	wholeLine.Spread = -1.0
	wholeOpt, ok := buildESPNTeamGameOption("epl", ev, &wholeLine, now)
	if !ok || wholeOpt.Spread == nil || *wholeOpt.Spread != -0.5 {
		t.Errorf("expected whole spread -1.0 to adjust to -0.5, got %v", wholeOpt)
	}
}

func TestMatchSportsTeamNames(t *testing.T) {
	cases := []struct {
		a, b string
		want bool
	}{
		{"Boise St", "Boise State", true},
		{"Notre Dame", "Notre Dame", true},
		{"Miami", "Miami (FL)", true},
		{"Mississippi", "Ole Miss", true},
		{"Texas", "Texas Tech", false},
		{"Utah", "Iowa", false},
	}
	for _, tc := range cases {
		if got := matchSportsTeamNames(tc.a, tc.b); got != tc.want {
			t.Errorf("matchSportsTeamNames(%q, %q) = %v, want %v", tc.a, tc.b, got, tc.want)
		}
	}
}
