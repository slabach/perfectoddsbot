package models

import "testing"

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
