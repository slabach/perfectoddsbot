package scheduler_jobs

import (
	"perfectOddsBot/models"
	"perfectOddsBot/models/external"
	"testing"
)

func TestMatchesSportSubscriptionCollege(t *testing.T) {
	butlerComp := external.ESPN_Competitor{
		ID: "2086",
		Team: external.ESPN_Team{
			ID:               "2086",
			DisplayName:      "Butler Bulldogs",
			ShortDisplayName: "Butler",
			Location:         "Butler",
			Name:             "Bulldogs",
			Abbreviation:     "BUT",
		},
	}

	if !matchesSportSubscription(butlerComp, models.GuildSportSubscription{
		Sport:    "college",
		TeamID:   "2086",
		TeamName: "Butler",
	}) {
		t.Errorf("expected CBB-only Butler subscription to match by ESPN TeamID")
	}

	if !matchesSportSubscription(butlerComp, models.GuildSportSubscription{
		Sport:    "college",
		TeamID:   "Butler",
		TeamName: "Butler",
	}) {
		t.Errorf("expected Butler subscription to match by TeamName")
	}

	uconnComp := external.ESPN_Competitor{
		ID: "41",
		Team: external.ESPN_Team{
			ID:               "41",
			DisplayName:      "UConn Huskies",
			ShortDisplayName: "UConn",
			Location:         "UConn",
			Name:             "Huskies",
			Abbreviation:     "CONN",
		},
	}

	if !matchesSportSubscription(uconnComp, models.GuildSportSubscription{
		Sport:    "college",
		TeamID:   "Connecticut",
		TeamName: "Connecticut",
	}) {
		t.Errorf("expected FBS Connecticut subscription to match ESPN UConn CBB competitor via canonical alias")
	}

	appStateComp := external.ESPN_Competitor{
		ID: "2026",
		Team: external.ESPN_Team{
			ID:               "2026",
			DisplayName:      "App State Mountaineers",
			ShortDisplayName: "App State",
			Location:         "App State",
			Name:             "Mountaineers",
			Abbreviation:     "APP",
		},
	}
	if !matchesSportSubscription(appStateComp, models.GuildSportSubscription{
		Sport:    "college",
		TeamID:   "Appalachian State",
		TeamName: "Appalachian State",
	}) {
		t.Errorf("expected Appalachian State subscription to match App State via canonical alias")
	}

	// Negative checks: overlapping prefixes must never false-match.
	miamiOHComp := external.ESPN_Competitor{
		ID: "193",
		Team: external.ESPN_Team{
			ID:               "193",
			DisplayName:      "Miami (OH) RedHawks",
			ShortDisplayName: "Miami (OH)",
			Location:         "Miami (OH)",
			Name:             "RedHawks",
			Abbreviation:     "M-OH",
		},
	}
	if matchesSportSubscription(miamiOHComp, models.GuildSportSubscription{
		Sport:    "college",
		TeamID:   "Miami",
		TeamName: "Miami",
	}) {
		t.Errorf("Miami subscription must not match Miami (OH)")
	}

	texasSouthernComp := external.ESPN_Competitor{
		ID: "2640",
		Team: external.ESPN_Team{
			ID:               "2640",
			DisplayName:      "Texas Southern Tigers",
			ShortDisplayName: "Texas Southern",
			Location:         "Texas Southern",
			Name:             "Tigers",
			Abbreviation:     "TXSO",
		},
	}
	if matchesSportSubscription(texasSouthernComp, models.GuildSportSubscription{
		Sport:    "college",
		TeamID:   "Texas",
		TeamName: "Texas",
	}) {
		t.Errorf("Texas subscription must not match Texas Southern")
	}
}
