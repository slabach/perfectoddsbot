package models

import (
	"testing"
	"time"
)

func TestGuildCustomBetPermissions(t *testing.T) {
	u1 := "user-1"
	u2 := "user-2"

	// Default / legacy empty mode -> admins only
	legacy := &Guild{CustomBetsMode: ""}
	if legacy.NormalizedCustomBetsMode() != CustomBetsModeAdmins {
		t.Fatalf("expected empty mode to normalize to admins, got %q", legacy.NormalizedCustomBetsMode())
	}
	if !legacy.CanCreateCustomBet(true, nil) {
		t.Errorf("admin must always be able to create custom bets")
	}
	if legacy.CanCreateCustomBet(false, []string{"role-1"}) {
		t.Errorf("non-admin should not create custom bets in admins mode")
	}
	if legacy.CanManageCustomBet(false, u1, []string{"role-1"}, &u1) {
		t.Errorf("non-admin should not manage bets in admins mode")
	}

	// Designated Roles mode
	rolesGuild := &Guild{CustomBetsMode: CustomBetsModeRoles}
	rolesGuild.SetCustomBetRoleIDs([]string{"bookie-role", "mod-role", "bookie-role"})
	if len(rolesGuild.CustomBetRoleIDsSlice()) != 2 {
		t.Fatalf("expected deduplicated 2 roles, got %v", rolesGuild.CustomBetRoleIDsSlice())
	}
	if !rolesGuild.CanCreateCustomBet(false, []string{"member", "bookie-role"}) {
		t.Errorf("user with designated role should create custom bets")
	}
	if rolesGuild.CanCreateCustomBet(false, []string{"member"}) {
		t.Errorf("user without designated role should not create custom bets")
	}
	// Designated roles can manage ANY custom bet (even created by someone else)
	if !rolesGuild.CanManageCustomBet(false, u2, []string{"mod-role"}, &u1) {
		t.Errorf("designated role should manage custom bet created by another user")
	}

	// Everyone mode
	everyoneGuild := &Guild{CustomBetsMode: CustomBetsModeEveryone}
	if !everyoneGuild.CanCreateCustomBet(false, nil) {
		t.Errorf("everyone should create custom bets in everyone mode")
	}
	// Creator can manage their own bet, non-creator non-admin cannot, admin can always manage
	if !everyoneGuild.CanManageCustomBet(false, u1, nil, &u1) {
		t.Errorf("creator should manage own custom bet in everyone mode")
	}
	if everyoneGuild.CanManageCustomBet(false, u2, nil, &u1) {
		t.Errorf("other non-admin should NOT manage someone else's bet in everyone mode")
	}
	if !everyoneGuild.CanManageCustomBet(true, u2, nil, &u1) {
		t.Errorf("admin should manage any bet in everyone mode")
	}
}

func TestGuildPremiumTrialAndOverrides(t *testing.T) {
	// Fresh free guild: no access, eligible for 14-day trial
	free := &Guild{}
	if free.HasPremiumAccess() || free.PremiumStatus() != PremiumStatusNone || !free.CanStartPremiumTrial() {
		t.Fatalf("unexpected fresh free guild state: access=%v status=%s canTrial=%v",
			free.HasPremiumAccess(), free.PremiumStatus(), free.CanStartPremiumTrial())
	}

	// Active 14-day trial
	used := time.Now().UTC().Add(-24 * time.Hour)
	future := time.Now().UTC().Add(13 * 24 * time.Hour)
	trial := &Guild{PremiumTrialUsedAt: &used, PremiumTrialEndsAt: &future}
	if !trial.HasPremiumAccess() || trial.PremiumStatus() != PremiumStatusTrial || trial.CanStartPremiumTrial() {
		t.Fatalf("unexpected active trial state: access=%v status=%s canTrial=%v",
			trial.HasPremiumAccess(), trial.PremiumStatus(), trial.CanStartPremiumTrial())
	}

	// Expired trial: no access, NOT eligible to re-start
	past := time.Now().UTC().Add(-1 * time.Hour)
	expired := &Guild{PremiumTrialUsedAt: &used, PremiumTrialEndsAt: &past}
	if expired.HasPremiumAccess() || expired.PremiumStatus() != PremiumStatusNone || expired.CanStartPremiumTrial() {
		t.Fatalf("unexpected expired trial state: access=%v status=%s canTrial=%v",
			expired.HasPremiumAccess(), expired.PremiumStatus(), expired.CanStartPremiumTrial())
	}

	// Comped friend server (ManualPremiumOverride=true, even if PremiumEnabled=false)
	comped := &Guild{ManualPremiumOverride: true}
	if !comped.HasPremiumAccess() || comped.PremiumStatus() != PremiumStatusActive || comped.CanStartPremiumTrial() {
		t.Fatalf("expected ManualPremiumOverride to grant active access")
	}

	// Bet.EffectiveSport fallback for legacy & multi-sport rows
	cfbd := "123"
	espn := "456"
	if (Bet{CfbdID: &cfbd}).EffectiveSport() != "cfb" {
		t.Errorf("expected legacy cfbd row to resolve to cfb")
	}
	if (Bet{EspnID: &espn}).EffectiveSport() != "cbb" {
		t.Errorf("expected legacy espn row without sport to resolve to cbb")
	}
	if (Bet{Sport: "mma", EspnID: &espn}).EffectiveSport() != "mma" {
		t.Errorf("expected explicit mma sport to be returned")
	}
}

func TestNormalizeGuildLanguage(t *testing.T) {
	cases := map[string]string{
		"":        "en-US",
		"en":      "en-US",
		"en-GB":   "en-US",
		"ja":      "ja",
		"ja-JP":   "ja",
		"ko-KR":   "ko",
		"es-419":  "es",
		"pt":      "pt-BR",
		"pt_PT":   "pt-BR",
		"de-AT":   "de",
		"fr-CA":   "fr",
		"zh_Hant": "zh-TW",
		"xx-XX":   "en-US",
	}
	for input, want := range cases {
		if got := NormalizeGuildLanguage(input); got != want {
			t.Errorf("NormalizeGuildLanguage(%q) = %q, want %q", input, got, want)
		}
	}
}
