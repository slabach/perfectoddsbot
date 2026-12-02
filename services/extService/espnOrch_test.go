package extService

import (
	"perfectOddsBot/models/external"
	"perfectOddsBot/services/common"
	"testing"
)

func TestESPNLinesFromScoreboardOdds(t *testing.T) {
	t.Run("converts embedded spread, spread odds, and moneyline", func(t *testing.T) {
		var o external.ESPN_Odds
		o.Provider.ID = "100"
		o.Provider.Name = "DraftKings"
		o.Details = "HARV -5.5"
		o.Spread = 5.5
		o.HomeTeamOdds.Underdog = true
		o.HomeTeamOdds.Team.ID = "160"
		o.AwayTeamOdds.Favorite = true
		o.AwayTeamOdds.Team.ID = "108"
		o.Moneyline.Home.Close.Odds = "+185"
		o.Moneyline.Away.Close.Odds = "-225"
		o.PointSpread.Home.Close.Odds = "-105"
		o.PointSpread.Away.Close.Odds = "-115"

		lines := ESPNLinesFromScoreboardOdds([]external.ESPN_Odds{o})
		picked, err := common.PickESPNLine(lines)
		if err != nil {
			t.Fatalf("PickESPNLine returned err: %v", err)
		}
		if picked.Provider.Name != "DraftKings" || picked.Spread != 5.5 {
			t.Errorf("unexpected provider/spread: %q / %.1f", picked.Provider.Name, picked.Spread)
		}
		if picked.HomeTeamOdds.MoneyLine != 185 || picked.AwayTeamOdds.MoneyLine != -225 {
			t.Errorf("unexpected moneylines: home=%d away=%d", picked.HomeTeamOdds.MoneyLine, picked.AwayTeamOdds.MoneyLine)
		}
		if picked.HomeTeamOdds.SpreadOdds != -105 || picked.AwayTeamOdds.SpreadOdds != -115 {
			t.Errorf("unexpected spread odds: home=%.0f away=%.0f", picked.HomeTeamOdds.SpreadOdds, picked.AwayTeamOdds.SpreadOdds)
		}
		if picked.HomeTeamOdds.Team.Ref != "/teams/160" {
			t.Errorf("unexpected home team ref: %q", picked.HomeTeamOdds.Team.Ref)
		}
	})

	t.Run("handles OFF moneyline and EVEN / open fallback odds", func(t *testing.T) {
		var o external.ESPN_Odds
		o.Provider.Name = "DraftKings"
		o.Details = "HOU -32.5"
		o.Spread = -32.5
		o.Moneyline.Home.Close.Odds = "OFF"
		o.Moneyline.Away.Close.Odds = "OFF"
		o.PointSpread.Home.Open.Odds = "EVEN"
		o.PointSpread.Away.Open.Odds = "-120"

		lines := ESPNLinesFromScoreboardOdds([]external.ESPN_Odds{o})
		picked, err := common.PickESPNLine(lines)
		if err != nil {
			t.Fatalf("PickESPNLine returned err: %v", err)
		}
		if picked.HomeTeamOdds.MoneyLine != 0 || picked.AwayTeamOdds.MoneyLine != 0 {
			t.Errorf("expected OFF moneylines to parse as 0, got %d / %d", picked.HomeTeamOdds.MoneyLine, picked.AwayTeamOdds.MoneyLine)
		}
		if picked.HomeTeamOdds.SpreadOdds != 100 || picked.AwayTeamOdds.SpreadOdds != -120 {
			t.Errorf("expected open fallback spread odds 100/-120, got %.0f/%.0f", picked.HomeTeamOdds.SpreadOdds, picked.AwayTeamOdds.SpreadOdds)
		}
	})
}
