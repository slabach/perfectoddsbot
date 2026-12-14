package cardService

import (
	"perfectOddsBot/models"
	"perfectOddsBot/services/cardService/cards"
	"testing"
	"time"
)

func TestIsInventoryCardTradable(t *testing.T) {
	pos := &models.Card{ID: 1, Name: "Shield", IsPositive: true}
	spree := &models.Card{ID: cards.ShoppingSpreeCardID, Name: "Shopping Spree", IsPositive: true}
	curse := &models.Card{ID: 2, Name: "Concrete Shoes", IsPositive: false}
	betID := uint(42)
	exp := time.Now().Add(time.Hour)

	if ok, _ := IsInventoryCardTradable(models.UserInventory{CardID: 1}, pos); !ok {
		t.Errorf("clean positive card should be tradable")
	}
	if ok, _ := IsInventoryCardTradable(models.UserInventory{CardID: cards.ShoppingSpreeCardID}, spree); ok {
		t.Errorf("Shopping Spree timed effect card must NOT be tradable")
	}
	if ok, _ := IsInventoryCardTradable(models.UserInventory{CardID: 1, BetAmount: 1.5}, pos); ok {
		t.Errorf("active card with BetAmount must NOT be tradable")
	}
	if ok, _ := IsInventoryCardTradable(models.UserInventory{CardID: 2}, curse); ok {
		t.Errorf("negative/curse card must NOT be tradable")
	}
	if ok, _ := IsInventoryCardTradable(models.UserInventory{CardID: 1, TargetBetID: &betID}, pos); ok {
		t.Errorf("bet-attached card must NOT be tradable")
	}
	if ok, _ := IsInventoryCardTradable(models.UserInventory{CardID: 1, TimesApplied: 1}, pos); ok {
		t.Errorf("partially applied card must NOT be tradable")
	}
	if ok, _ := IsInventoryCardTradable(models.UserInventory{CardID: 1, ExpiresAt: &exp}, pos); ok {
		t.Errorf("timed card must NOT be tradable")
	}
}

func TestValidateCustomCardInput_Bounds(t *testing.T) {
	valid := CustomCardInput{
		Name:        "Commish Tax",
		Description: "Pay the commissioner",
		Rarity:      "rare",
		EffectType:  models.CustomCardEffectGainPoints,
		EffectValue: 150,
		Weight:      20,
	}
	if err := ValidateCustomCardInput(&valid); err != nil {
		t.Fatalf("expected valid input, got %v", err)
	}
	if valid.Rarity != "Rare" {
		t.Errorf("expected normalized Rarity Rare, got %q", valid.Rarity)
	}

	tooBigSlice := CustomCardInput{
		Name:        "Mega Jackpot",
		Description: "Too huge",
		Rarity:      "Mythic",
		EffectType:  models.CustomCardEffectPoolSlice,
		EffectValue: 50,
		Weight:      10,
	}
	if err := ValidateCustomCardInput(&tooBigSlice); err == nil {
		t.Errorf("expected error for pool_slice > 25%%")
	}

	tooBigPts := CustomCardInput{
		Name:        "Too Rich",
		Description: "Too many pts",
		Rarity:      "Epic",
		EffectType:  models.CustomCardEffectGainPoints,
		EffectValue: 10000,
		Weight:      10,
	}
	if err := ValidateCustomCardInput(&tooBigPts); err == nil {
		t.Errorf("expected error for gain_points > 5000")
	}

	flavor := CustomCardInput{
		Name:        "Inside Joke",
		Description: "Nothing happens!",
		Rarity:      "Common",
		EffectType:  models.CustomCardEffectFlavorOnly,
		EffectValue: 999,
		Weight:      10,
	}
	if err := ValidateCustomCardInput(&flavor); err != nil {
		t.Fatalf("flavor_only should pass and zero out EffectValue: %v", err)
	}
	if flavor.EffectValue != 0 {
		t.Errorf("expected flavor_only EffectValue=0, got %v", flavor.EffectValue)
	}
}

func TestCustomCardVirtualModelAndPickWithExtras(t *testing.T) {
	custom := models.GuildCustomCard{
		ID:          7,
		GuildID:     "g1",
		Name:        "Vibe Check",
		Description: "Free 100 pts",
		Rarity:      "Common",
		EffectType:  models.CustomCardEffectGainPoints,
		EffectValue: 100,
		Weight:      15,
		Enabled:     true,
	}
	vm := customCardToVirtualModel(custom)
	if vm.Expansion != "Custom" || vm.Code != "CUSTOM_7" || vm.CardRarity.Name != "Common" {
		t.Fatalf("unexpected virtual model: %+v", vm)
	}

	res, err := vm.Handler(nil, nil, "u1", "g1")
	if err != nil {
		t.Fatalf("handler error: %v", err)
	}
	if res.PointsDelta != 100 || res.PoolDelta != 0 {
		t.Errorf("expected PointsDelta=100 PoolDelta=0, got (%v, %v)", res.PointsDelta, res.PoolDelta)
	}

	guild := &models.Guild{GuildID: "g1"}
	picked := PickCardByRarityWithExtras(false, "Common", nil, guild, []*models.Card{vm})
	if picked == nil {
		t.Fatalf("expected PickCardByRarityWithExtras to return a card when extras are present")
	}
}
