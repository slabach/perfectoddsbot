package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"perfectOddsBot/api/auth"
	"perfectOddsBot/api/handlers"
	"perfectOddsBot/models"
	"perfectOddsBot/services/cardService/cards"
	"perfectOddsBot/services/interactionService/cardSelection"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
)

func TestCardEndpointsRequireAuth(t *testing.T) {
	mgr := &auth.Manager{
		SessionSecret: []byte("test-secret-key"),
		ClientID:      "cid",
		ClientSecret:  "csec",
		BaseURL:       "https://bot.perfectfall.com",
	}
	srv := &Server{
		Auth:     mgr,
		Handlers: handlers.New(nil, nil, mgr, mgr.BaseURL),
	}
	handler := srv.Handler()

	endpoints := []struct {
		method string
		path   string
	}{
		{http.MethodPost, "/api/guilds/g1/cards/draw"},
		{http.MethodPost, "/api/guilds/g1/cards/draw/resolve"},
		{http.MethodPost, "/api/guilds/g1/cards/store/buy"},
		{http.MethodGet, "/api/guilds/g1/cards/play-options/70"},
		{http.MethodPost, "/api/guilds/g1/cards/play"},
	}

	for _, ep := range endpoints {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(ep.method, ep.path, nil)
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Errorf("%s %s without auth = %d, want 401", ep.method, ep.path, rec.Code)
		}
	}
}

func TestHandleDrawAndStore_BlockedWhenPendingCardOpen(t *testing.T) {
	db, _, closeFn := openAPITestMockDB(t)
	defer closeFn()

	h := handlers.New(nil, db, nil, "https://bot.perfectfall.com")
	pending := cardSelection.CreatePendingDraw(&cardSelection.PendingDraw{
		GuildID:     "g-conflict",
		UserID:      "u-conflict",
		CardID:      4,
		CardName:    "Petty Theft",
		Source:      "draw",
		PendingKind: "user",
	})
	defer cardSelection.ForfeitPendingDraw(pending.Token, "g-conflict", "u-conflict")

	gCtx := &auth.GuildRequestContext{
		Session: &auth.SessionData{UserID: "u-conflict", Username: "tester", DisplayName: "Tester"},
		Guild:   &models.Guild{GuildID: "g-conflict", CardDrawingEnabled: true},
	}

	// Draw should return 409 Conflict
	reqDraw := auth.WithGuildCtx(auth.WithSession(httptest.NewRequest(http.MethodPost, "/api/guilds/g-conflict/cards/draw", nil), gCtx.Session), gCtx)
	recDraw := httptest.NewRecorder()
	h.HandleDrawCard(recDraw, reqDraw)
	if recDraw.Code != http.StatusConflict {
		t.Fatalf("HandleDrawCard with open pending = %d, want 409 (%s)", recDraw.Code, recDraw.Body.String())
	}

	// Store buy should also return 409 Conflict
	reqBuy := auth.WithGuildCtx(auth.WithSession(httptest.NewRequest(http.MethodPost, "/api/guilds/g-conflict/cards/store/buy", bytes.NewBufferString(`{"cardId":25}`)), gCtx.Session), gCtx)
	recBuy := httptest.NewRecorder()
	h.HandleBuyStoreCard(recBuy, reqBuy)
	if recBuy.Code != http.StatusConflict {
		t.Fatalf("HandleBuyStoreCard with open pending = %d, want 409 (%s)", recBuy.Code, recBuy.Body.String())
	}
}

func TestHandleResolveCardDraw_ForfeitAndOwnership(t *testing.T) {
	db, mock, closeFn := openAPITestMockDB(t)
	defer closeFn()

	h := handlers.New(nil, db, nil, "https://bot.perfectfall.com")
	pending := cardSelection.CreatePendingDraw(&cardSelection.PendingDraw{
		GuildID:     "g-res",
		UserID:      "owner-user",
		CardID:      4,
		CardName:    "Petty Theft",
		Source:      "draw",
		PendingKind: "user",
	})

	// Another user trying to forfeit/resolve must get 404
	otherCtx := &auth.GuildRequestContext{
		Session: &auth.SessionData{UserID: "other-user", Username: "other"},
		Guild:   &models.Guild{GuildID: "g-res", CardDrawingEnabled: true},
	}
	bodyOther, _ := json.Marshal(map[string]interface{}{"token": pending.Token, "forfeit": true})
	reqOther := auth.WithGuildCtx(auth.WithSession(httptest.NewRequest(http.MethodPost, "/api/guilds/g-res/cards/draw/resolve", bytes.NewReader(bodyOther)), otherCtx.Session), otherCtx)
	recOther := httptest.NewRecorder()
	h.HandleResolveCardDraw(recOther, reqOther)
	if recOther.Code != http.StatusNotFound {
		t.Fatalf("other user forfeit = %d, want 404", recOther.Code)
	}

	// Owner forfeiting succeeds and clears pending draw
	mock.ExpectExec("INSERT INTO `watchlist_activities`").WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectQuery("SELECT \\* FROM `users`").WillReturnRows(sqlmock.NewRows([]string{"id", "discord_id", "guild_id", "points"}).AddRow(1, "owner-user", "g-res", 200.0))
	mock.ExpectQuery("SELECT \\* FROM `user_inventories`").WillReturnRows(sqlmock.NewRows([]string{"id"}))
	mock.ExpectQuery("SELECT \\* FROM `user_inventories`").WillReturnRows(sqlmock.NewRows([]string{"id"}))
	mock.ExpectQuery("SELECT count\\(\\*\\) FROM `user_inventories`").WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
	mock.ExpectQuery("SELECT count\\(\\*\\) FROM `user_inventories`").WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
	mock.ExpectQuery("SELECT count\\(\\*\\) FROM `user_inventories`").WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))

	ownerCtx := &auth.GuildRequestContext{
		Session: &auth.SessionData{UserID: "owner-user", Username: "owner", DisplayName: "Owner"},
		Guild:   &models.Guild{GuildID: "g-res", CardDrawingEnabled: true, CardDrawCost: 10, CardDrawCooldownMinutes: 60},
	}
	bodyOwner, _ := json.Marshal(map[string]interface{}{"token": pending.Token, "forfeit": true})
	reqOwner := auth.WithGuildCtx(auth.WithSession(httptest.NewRequest(http.MethodPost, "/api/guilds/g-res/cards/draw/resolve", bytes.NewReader(bodyOwner)), ownerCtx.Session), ownerCtx)
	recOwner := httptest.NewRecorder()
	h.HandleResolveCardDraw(recOwner, reqOwner)
	if recOwner.Code != http.StatusOK {
		t.Fatalf("owner forfeit = %d, want 200 (%s)", recOwner.Code, recOwner.Body.String())
	}
	if cardSelection.HasActivePendingDraw("g-res", "owner-user") {
		t.Fatalf("expected pending draw to be cleared after forfeit")
	}

	// Second attempt on same token must return 404 (single-use enforcement)
	reqAgain := auth.WithGuildCtx(auth.WithSession(httptest.NewRequest(http.MethodPost, "/api/guilds/g-res/cards/draw/resolve", bytes.NewReader(bodyOwner)), ownerCtx.Session), ownerCtx)
	recAgain := httptest.NewRecorder()
	h.HandleResolveCardDraw(recAgain, reqAgain)
	if recAgain.Code != http.StatusNotFound {
		t.Fatalf("reusing forfeited token = %d, want 404", recAgain.Code)
	}
}

func TestHandleSettings_CardChannelIdPersistenceAndThreadInvalidation(t *testing.T) {
	db, mock, closeFn := openAPITestMockDB(t)
	defer closeFn()

	h := handlers.New(nil, db, nil, "https://bot.perfectfall.com")
	guild := &models.Guild{
		ID:                      9,
		GuildID:                 "g-set",
		GuildName:               "Test Guild",
		BetChannelID:            "bet-1",
		CardChannelID:           "",
		CardThreadID:            "thread-old",
		CardDrawCost:            10,
		CardDrawCooldownMinutes: 60,
	}

	gCtx := &auth.GuildRequestContext{
		Session: &auth.SessionData{UserID: "admin-1", Username: "admin", DisplayName: "Admin"},
		Guild:   guild,
	}

	mock.ExpectExec("UPDATE `guilds`").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec("INSERT INTO `watchlist_activities`").WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectQuery("SELECT \\* FROM `guild_sport_subscriptions`").WillReturnRows(sqlmock.NewRows([]string{"id"}))
	mock.ExpectQuery("SELECT \\* FROM `bet_integrity_alerts`").WillReturnRows(sqlmock.NewRows([]string{"id"}))
	mock.ExpectQuery("SELECT \\* FROM `bet_integrity_alerts`").WillReturnRows(sqlmock.NewRows([]string{"id"}))

	payload := `{"betChannelId":"bet-2","cardChannelId":"card-99"}`
	req := auth.WithGuildCtx(auth.WithSession(httptest.NewRequest(http.MethodPatch, "/api/guilds/g-set/settings", bytes.NewBufferString(payload)), gCtx.Session), gCtx)
	rec := httptest.NewRecorder()
	h.HandleUpdateSettings(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("HandleUpdateSettings = %d, want 200 (%s)", rec.Code, rec.Body.String())
	}
	if guild.CardChannelID != "card-99" {
		t.Fatalf("expected CardChannelID='card-99', got %q", guild.CardChannelID)
	}
	if guild.BetChannelID != "bet-2" {
		t.Fatalf("expected BetChannelID='bet-2', got %q", guild.BetChannelID)
	}
	if guild.CardThreadID != "" {
		t.Fatalf("expected CardThreadID cleared when BetChannelID changed, got %q", guild.CardThreadID)
	}

	var resp struct {
		Settings map[string]interface{} `json:"settings"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
		t.Fatalf("decode settings response: %v", err)
	}
	if resp.Settings["cardChannelId"] != "card-99" {
		t.Fatalf("expected response settings.cardChannelId='card-99', got %v", resp.Settings["cardChannelId"])
	}
}

func TestHandleGuildCards_DescriptiveAttachmentLabels(t *testing.T) {
	db, mock, closeFn := openAPITestMockDB(t)
	defer closeFn()

	h := handlers.New(nil, db, nil, "https://bot.perfectfall.com")
	gCtx := &auth.GuildRequestContext{
		Session: &auth.SessionData{UserID: "u-attach", Username: "tester", DisplayName: "Tester"},
		Guild: &models.Guild{
			GuildID:                 "g-attach",
			CardDrawingEnabled:      true,
			CardDrawCost:            10,
			CardDrawCooldownMinutes: 60,
		},
	}

	mock.ExpectQuery("SELECT \\* FROM `users`").
		WillReturnRows(sqlmock.NewRows([]string{"id", "discord_id", "guild_id", "points"}).
			AddRow(1, "u-attach", "g-attach", 500.0))

	mock.ExpectQuery("SELECT \\* FROM `user_inventories`").
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "user_id", "guild_id", "card_id", "card_code",
			"target_bet_id", "target_entry_id", "target_parlay_id", "bet_amount",
		}).
			AddRow(10, 1, "g-attach", cards.TheFixIsInCardID, "FIX", 89, 13, nil, 0.0).
			AddRow(11, 1, "g-attach", cards.SpeakeasyParlayCardID, "SPK", nil, nil, 7, 0.0))

	mock.ExpectQuery("SELECT \\* FROM `cards`").
		WillReturnRows(sqlmock.NewRows([]string{"id", "name", "rarity", "rarity_id", "expansion"}).
			AddRow(cards.TheFixIsInCardID, "The Fix Is In", "Rare", 3, "Syndicate").
			AddRow(cards.SpeakeasyParlayCardID, "Speakeasy Parlay", "Epic", 4, "Syndicate"))

	mock.ExpectQuery("SELECT \\* FROM `card_rarities`").
		WillReturnRows(sqlmock.NewRows([]string{"id", "name", "color", "icon"}).
			AddRow(3, "Rare", "#3498db", "💙").
			AddRow(4, "Epic", "#9b59b6", "💜"))

	mock.ExpectQuery("SELECT \\* FROM `bets`").
		WillReturnRows(sqlmock.NewRows([]string{"id", "description", "option1", "option2"}).
			AddRow(89, "Lakers @ Celtics — Spread", "Lakers +3.5", "Celtics -3.5"))

	mock.ExpectQuery("SELECT \\* FROM `bet_entries`").
		WillReturnRows(sqlmock.NewRows([]string{"id", "bet_id", "option"}).
			AddRow(13, 89, 2))

	mock.ExpectQuery("SELECT \\* FROM `parlays`").
		WillReturnRows(sqlmock.NewRows([]string{"id", "amount"}).
			AddRow(7, 150))

	mock.ExpectQuery("SELECT \\* FROM `parlay_entries`").
		WillReturnRows(sqlmock.NewRows([]string{"id", "parlay_id"}).
			AddRow(1, 7).AddRow(2, 7).AddRow(3, 7).AddRow(4, 7))

	mock.ExpectQuery("SELECT \\* FROM `card_draw_histories`").
		WillReturnRows(sqlmock.NewRows([]string{"id"}))

	mock.ExpectQuery("SELECT \\* FROM `card_play_histories`").
		WillReturnRows(sqlmock.NewRows([]string{"id"}))

	// ListStoreCards queries
	mock.ExpectQuery("SELECT \\* FROM `users`").
		WillReturnRows(sqlmock.NewRows([]string{"id", "discord_id", "guild_id", "points"}).
			AddRow(1, "u-attach", "g-attach", 500.0))
	mock.ExpectQuery("SELECT \\* FROM `cards`").
		WillReturnRows(sqlmock.NewRows([]string{"id"}))

	// buildDrawStatusPayload -> GetDrawCostPreview queries
	mock.ExpectQuery("SELECT \\* FROM `users`").
		WillReturnRows(sqlmock.NewRows([]string{"id", "discord_id", "guild_id", "points"}).
			AddRow(1, "u-attach", "g-attach", 500.0))
	mock.ExpectQuery("SELECT \\* FROM `user_inventories`").
		WillReturnRows(sqlmock.NewRows([]string{"id"}))
	mock.ExpectQuery("SELECT \\* FROM `user_inventories`").
		WillReturnRows(sqlmock.NewRows([]string{"id"}))
	mock.ExpectQuery("SELECT count\\(\\*\\) FROM `user_inventories`").
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
	mock.ExpectQuery("SELECT count\\(\\*\\) FROM `user_inventories`").
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
	mock.ExpectQuery("SELECT count\\(\\*\\) FROM `user_inventories`").
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))

	req := auth.WithGuildCtx(auth.WithSession(httptest.NewRequest(http.MethodGet, "/api/guilds/g-attach/cards", nil), gCtx.Session), gCtx)
	rec := httptest.NewRecorder()
	h.HandleGuildCards(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("HandleGuildCards = %d, want 200 (%s)", rec.Code, rec.Body.String())
	}

	var resp struct {
		Inventory []struct {
			ID              uint   `json:"id"`
			AttachmentLabel string `json:"attachmentLabel"`
		} `json:"inventory"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
		t.Fatalf("decode cards response: %v", err)
	}
	if len(resp.Inventory) != 2 {
		t.Fatalf("inventory len = %d, want 2", len(resp.Inventory))
	}

	labels := map[uint]string{}
	for _, item := range resp.Inventory {
		labels[item.ID] = item.AttachmentLabel
	}

	wantFix := "On Lakers @ Celtics — Spread (Celtics -3.5)"
	if labels[10] != wantFix {
		t.Fatalf("Fix attachmentLabel = %q, want %q", labels[10], wantFix)
	}
	if strings.Contains(labels[10], "#89") {
		t.Fatalf("Fix attachmentLabel should not contain raw bet ID #89: %q", labels[10])
	}

	wantParlay := "Insuring 4-leg parlay (150 pts)"
	if labels[11] != wantParlay {
		t.Fatalf("Parlay attachmentLabel = %q, want %q", labels[11], wantParlay)
	}
}
