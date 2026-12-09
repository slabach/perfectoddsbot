package interactionService

import (
	"fmt"
	"perfectOddsBot/models"
	"perfectOddsBot/services/common"
	"perfectOddsBot/services/extService"
	"strings"
	"testing"

	"github.com/bwmarrin/discordgo"
)

func sampleCollegeTeamsForTest() []extService.SportTeamOption {
	return []extService.SportTeamOption{
		{ID: "Alabama", Name: "Alabama", ShortName: "Alabama", Mascot: "Crimson Tide", Conference: "SEC", Abbreviation: "ALA", Sport: "college"},
		{ID: "2086", Name: "Butler", ShortName: "Butler", Mascot: "Bulldogs", Conference: extService.CollegeCBBOnlyConference, Abbreviation: "BUT", Sport: "college"},
		{ID: "Connecticut", Name: "Connecticut", ShortName: "Connecticut", Mascot: "Huskies", Conference: "Big East", Abbreviation: "CONN", Sport: "college"},
		{ID: "Georgia Tech", Name: "Georgia Tech", ShortName: "Georgia Tech", Mascot: "Yellow Jackets", Conference: "ACC", Abbreviation: "GT", Sport: "college"},
		{ID: "Miami", Name: "Miami", ShortName: "Miami", Mascot: "Hurricanes", Conference: "ACC", Abbreviation: "MIA", Sport: "college"},
		{ID: "Miami (OH)", Name: "Miami (OH)", ShortName: "Miami (OH)", Mascot: "RedHawks", Conference: "MAC", Abbreviation: "M-OH", Sport: "college"},
		{ID: "North Carolina", Name: "North Carolina", ShortName: "North Carolina", Mascot: "Tar Heels", Conference: "ACC", Abbreviation: "UNC", Sport: "college"},
		{ID: "2507", Name: "Providence", ShortName: "Providence", Mascot: "Friars", Conference: extService.CollegeCBBOnlyConference, Abbreviation: "PROV", Sport: "college"},
		{ID: "Purdue", Name: "Purdue", ShortName: "Purdue", Mascot: "Boilermakers", Conference: "Big Ten", Abbreviation: "PUR", Sport: "college"},
		{ID: "South Carolina", Name: "South Carolina", ShortName: "South Carolina", Mascot: "Gamecocks", Conference: "SEC", Abbreviation: "SC", Sport: "college"},
	}
}

func TestFilterTeamAutocompleteChoices(t *testing.T) {
	t.Run("omitted sport returns sport-first hint", func(t *testing.T) {
		choices := filterTeamAutocompleteChoices(nil, "", "butler")
		if len(choices) != 1 || choices[0].Value != subPickSportHintValue {
			t.Fatalf("expected sport-first hint choice, got %+v", choices)
		}
	})

	t.Run("mma returns UFC Main Event toggle", func(t *testing.T) {
		choices := filterTeamAutocompleteChoices(nil, "mma", "")
		if len(choices) != 1 || choices[0].Value != models.UFCModeMainEvent {
			t.Fatalf("expected UFC toggle choice, got %+v", choices)
		}
	})

	t.Run("prefix matches rank ahead of substring matches and match mascot/conference", func(t *testing.T) {
		teams := sampleCollegeTeamsForTest()
		butChoices := filterTeamAutocompleteChoices(teams, "college", "but")
		if len(butChoices) != 1 || butChoices[0].Value != "2086" || butChoices[0].Name != "Butler Bulldogs (CBB Only)" {
			t.Fatalf("unexpected Butler choices: %+v", butChoices)
		}

		cbbOnly := filterTeamAutocompleteChoices(teams, "college", "cbb only")
		if len(cbbOnly) != 2 {
			t.Fatalf("expected 2 CBB Only choices, got %d (%+v)", len(cbbOnly), cbbOnly)
		}

		carChoices := filterTeamAutocompleteChoices(teams, "college", "carolina")
		if len(carChoices) != 2 {
			t.Fatalf("expected 2 Carolina matches, got %d", len(carChoices))
		}

		teamsWithConfMatch := append([]extService.SportTeamOption{
			{ID: "999", Name: "Alpha", ShortName: "Alpha", Mascot: "Northern", Conference: "CBB Only", Sport: "college"},
		}, teams...)
		northChoices := filterTeamAutocompleteChoices(teamsWithConfMatch, "college", "north")
		if len(northChoices) != 2 || northChoices[0].Value != "North Carolina" {
			t.Fatalf("expected prefix match North Carolina first, got %+v", northChoices)
		}
	})

	t.Run("enforces 25-choice cap and 100-char label truncation", func(t *testing.T) {
		many := make([]extService.SportTeamOption, 40)
		for i := range many {
			longName := fmt.Sprintf("Very Long University Name Number %02d %s", i, strings.Repeat("X", 80))
			many[i] = extService.SportTeamOption{
				ID:         fmt.Sprintf("id-%d", i),
				Name:       longName,
				ShortName:  longName,
				Mascot:     "Mascots",
				Conference: extService.CollegeCBBOnlyConference,
				Sport:      "college",
			}
		}
		choices := filterTeamAutocompleteChoices(many, "college", "Very Long")
		if len(choices) != 25 {
			t.Fatalf("expected 25-choice cap, got %d", len(choices))
		}
		for _, c := range choices {
			if len([]rune(c.Name)) > 100 {
				t.Errorf("choice label exceeded 100 runes: len=%d", len([]rune(c.Name)))
			}
		}
	})
}

func TestResolveTeamOption(t *testing.T) {
	teams := sampleCollegeTeamsForTest()

	exact, matches := resolveTeamOption(teams, "2086")
	if exact == nil || exact.Name != "Butler" || len(matches) != 0 {
		t.Fatalf("expected exact Butler match by ID, got exact=%+v matches=%+v", exact, matches)
	}

	exact, _ = resolveTeamOption(teams, "providence")
	if exact == nil || exact.ID != "2507" {
		t.Fatalf("expected exact Providence match by Name, got %+v", exact)
	}

	exact, _ = resolveTeamOption(teams, "Butler Bulldogs")
	if exact == nil || exact.ID != "2086" {
		t.Fatalf("expected exact Butler match by Name+Mascot, got %+v", exact)
	}

	exact, _ = resolveTeamOption(teams, "UConn")
	if exact == nil || exact.Name != "Connecticut" {
		t.Fatalf("expected canonical alias match UConn -> Connecticut, got %+v", exact)
	}

	exact, _ = resolveTeamOption(teams, "yellow jack")
	if exact == nil || exact.Name != "Georgia Tech" {
		t.Fatalf("expected single unambiguous match Georgia Tech, got %+v", exact)
	}

	exact, matches = resolveTeamOption(teams, "miam")
	if exact != nil || len(matches) != 2 {
		t.Fatalf("expected 2 matches for ambiguous 'miam', got exact=%+v matches=%+v", exact, matches)
	}

	exact, matches = resolveTeamOption(teams, "nonexistent")
	if exact != nil || len(matches) != 0 {
		t.Fatalf("expected no matches, got exact=%+v matches=%+v", exact, matches)
	}
}

func TestSubscriptionSettingsPortalComponents(t *testing.T) {
	rows := subscriptionSettingsPortalComponents("123456")
	if len(rows) != 1 {
		t.Fatalf("expected 1 action row, got %d", len(rows))
	}
	row, ok := rows[0].(discordgo.ActionsRow)
	if !ok || len(row.Components) != 2 {
		t.Fatalf("expected ActionsRow with 2 buttons, got %#v", rows[0])
	}
	launchBtn, ok := row.Components[0].(discordgo.Button)
	if !ok {
		t.Fatalf("expected discordgo.Button, got %T", row.Components[0])
	}
	if launchBtn.Style != discordgo.PrimaryButton || launchBtn.Label != "Launch Discord App" || launchBtn.CustomID != common.LaunchActivityCustomID {
		t.Errorf("unexpected launch button: style=%v label=%q customID=%q", launchBtn.Style, launchBtn.Label, launchBtn.CustomID)
	}
	webBtn, ok := row.Components[1].(discordgo.Button)
	if !ok {
		t.Fatalf("expected discordgo.Button, got %T", row.Components[1])
	}
	if webBtn.Style != discordgo.LinkButton || webBtn.Label != "Open Web Portal" {
		t.Errorf("unexpected web button style/label: style=%v label=%q", webBtn.Style, webBtn.Label)
	}
	if !strings.HasSuffix(webBtn.URL, "/?guild=123456&tab=settings") {
		t.Errorf("expected settings deep-link URL, got %q", webBtn.URL)
	}
}
