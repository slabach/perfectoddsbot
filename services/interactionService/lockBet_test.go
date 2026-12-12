package interactionService

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"perfectOddsBot/models"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/bwmarrin/discordgo"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type recordedDiscordRequest struct {
	Method string
	Path   string
	Body   []byte
}

type mockDiscordTransport struct {
	mu       sync.Mutex
	requests []recordedDiscordRequest
}

func (m *mockDiscordTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	var bodyBytes []byte
	if req.Body != nil {
		bodyBytes, _ = io.ReadAll(req.Body)
	}
	m.mu.Lock()
	m.requests = append(m.requests, recordedDiscordRequest{
		Method: req.Method,
		Path:   req.URL.Path,
		Body:   bodyBytes,
	})
	m.mu.Unlock()

	respBody := `{}`
	switch {
	case req.Method == http.MethodGet && strings.Contains(req.URL.Path, "/guilds/"):
		parts := strings.Split(strings.TrimSuffix(req.URL.Path, "/"), "/")
		guildID := parts[len(parts)-1]
		respBody = `{"id":"` + guildID + `","name":"Test Guild"}`
	case req.Method == http.MethodPost && strings.Contains(req.URL.Path, "/callback"):
		respBody = ``
	case req.Method == http.MethodPatch && strings.Contains(req.URL.Path, "/messages/"):
		respBody = `{"id":"msg-1","channel_id":"ch-1"}`
	case req.Method == http.MethodPost && strings.Contains(req.URL.Path, "/webhooks/"):
		respBody = `{"id":"followup-1"}`
	}

	status := http.StatusOK
	if respBody == `` {
		status = http.StatusNoContent
	}
	return &http.Response{
		StatusCode: status,
		Header:     http.Header{"Content-Type": []string{"application/json"}},
		Body:       io.NopCloser(bytes.NewBufferString(respBody)),
	}, nil
}

func openLockTestMockDB(t *testing.T) (*gorm.DB, sqlmock.Sqlmock, func()) {
	t.Helper()
	sqlDB, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock.New: %v", err)
	}
	gdb, err := gorm.Open(mysql.New(mysql.Config{
		Conn:                      sqlDB,
		SkipInitializeWithVersion: true,
	}), &gorm.Config{
		SkipDefaultTransaction: true,
		Logger:                 logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		_ = sqlDB.Close()
		t.Fatalf("gorm.Open: %v", err)
	}
	return gdb, mock, func() { _ = sqlDB.Close() }
}

func newMockDiscordSession(t *testing.T, guildID string) (*discordgo.Session, *mockDiscordTransport) {
	t.Helper()
	s, err := discordgo.New("Bot test-token")
	if err != nil {
		t.Fatalf("discordgo.New: %v", err)
	}
	transport := &mockDiscordTransport{}
	s.Client = &http.Client{Transport: transport}
	s.StateEnabled = true
	if err := s.State.GuildAdd(&discordgo.Guild{
		ID:   guildID,
		Name: "Test Guild",
		Roles: []*discordgo.Role{
			{ID: "role-admin", Name: "Admin", Permissions: discordgo.PermissionAdministrator},
			{ID: "role-member", Name: "Member", Permissions: 0},
		},
	}); err != nil {
		t.Fatalf("State.GuildAdd: %v", err)
	}
	return s, transport
}

func makeLockInteraction(guildID, channelID, msgID, userID string, roles []string, footerText string, customID string) *discordgo.InteractionCreate {
	var embeds []*discordgo.MessageEmbed
	if footerText != "" {
		embeds = []*discordgo.MessageEmbed{
			{
				Title:  "📢 New Bet Created",
				Footer: &discordgo.MessageEmbedFooter{Text: footerText},
			},
		}
	}
	return &discordgo.InteractionCreate{
		Interaction: &discordgo.Interaction{
			ID:        "int-1",
			AppID:     "app-1",
			Token:     "tok-1",
			Type:      discordgo.InteractionMessageComponent,
			GuildID:   guildID,
			ChannelID: channelID,
			Member: &discordgo.Member{
				Roles: roles,
				User: &discordgo.User{
					ID:         userID,
					Username:   "tester",
					GlobalName: "Tester",
				},
			},
			Message: &discordgo.Message{
				ID:        msgID,
				ChannelID: channelID,
				Embeds:    embeds,
			},
			Data: discordgo.MessageComponentInteractionData{
				CustomID:      customID,
				ComponentType: discordgo.ButtonComponent,
			},
		},
	}
}

func TestLockBet_HappyPath_SilentInPlaceUpdateNoLockedMessage(t *testing.T) {
	guildID := "guild-lock-happy"
	db, mock, cleanup := openLockTestMockDB(t)
	defer cleanup()
	s, transport := newMockDiscordSession(t, guildID)

	mock.ExpectQuery("SELECT \\* FROM `bets`").
		WithArgs(42, guildID, 1).
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "description", "option1", "option2", "odds1", "odds2", "active", "paid", "guild_id", "message_id", "channel_id",
		}).AddRow(42, "Will it rain?", "Yes", "No", -110, 120, true, false, guildID, "msg-42", "ch-42"))

	mock.ExpectExec("UPDATE `bets` SET").
		WithArgs(false, sqlmock.AnyArg(), uint(42), false, true).
		WillReturnResult(sqlmock.NewResult(0, 1))

	mock.ExpectQuery("SELECT \\* FROM `bet_messages`").
		WithArgs(uint(42)).
		WillReturnRows(sqlmock.NewRows([]string{"id", "bet_id", "guild_id", "channel_id", "message_id", "active"}))

	mock.ExpectExec("INSERT INTO `watchlist_activities`").
		WillReturnResult(sqlmock.NewResult(1, 1))

	ic := makeLockInteraction(guildID, "ch-42", "msg-42", "u-admin", []string{"role-admin"}, "Created by Alice via web portal", "lock_bet_42")
	if err := LockBet(s, ic, db, "lock_bet_42"); err != nil {
		t.Fatalf("LockBet returned unexpected error: %v", err)
	}

	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet sqlmock expectations: %v", err)
	}

	if len(transport.requests) != 2 {
		t.Fatalf("expected exactly 2 Discord requests (callback + message patch), got %d: %+v", len(transport.requests), transport.requests)
	}

	// 1. Immediate InteractionResponseDeferredMessageUpdate (type 6)
	cbReq := transport.requests[0]
	if cbReq.Method != http.MethodPost || !strings.Contains(cbReq.Path, "/interactions/int-1/tok-1/callback") {
		t.Fatalf("expected first request to be interaction callback, got %s %s", cbReq.Method, cbReq.Path)
	}
	var cbPayload struct {
		Type discordgo.InteractionResponseType `json:"type"`
	}
	if err := json.Unmarshal(cbReq.Body, &cbPayload); err != nil {
		t.Fatalf("unmarshal callback payload: %v", err)
	}
	if cbPayload.Type != discordgo.InteractionResponseDeferredMessageUpdate {
		t.Fatalf("expected DeferredMessageUpdate (6), got %d", cbPayload.Type)
	}

	// 2. In-place card edit with locked title, preserved footer, and only Resolve Bet button
	patchReq := transport.requests[1]
	if patchReq.Method != http.MethodPatch || !strings.Contains(patchReq.Path, "/channels/ch-42/messages/msg-42") {
		t.Fatalf("expected second request to PATCH message, got %s %s", patchReq.Method, patchReq.Path)
	}
	var msgEdit struct {
		Embeds     []discordgo.MessageEmbed `json:"embeds"`
		Components []struct {
			Components []struct {
				CustomID string `json:"custom_id"`
			} `json:"components"`
		} `json:"components"`
	}
	if err := json.Unmarshal(patchReq.Body, &msgEdit); err != nil {
		t.Fatalf("unmarshal PATCH payload: %v", err)
	}
	if len(msgEdit.Embeds) != 1 || !strings.Contains(msgEdit.Embeds[0].Title, "Betting Closed") {
		t.Fatalf("expected locked embed title containing 'Betting Closed', got %+v", msgEdit.Embeds)
	}
	if msgEdit.Embeds[0].Footer == nil || msgEdit.Embeds[0].Footer.Text != "Created by Alice via web portal" {
		t.Fatalf("expected preserved footer, got %+v", msgEdit.Embeds[0].Footer)
	}
	if len(msgEdit.Components) != 1 || len(msgEdit.Components[0].Components) != 1 || msgEdit.Components[0].Components[0].CustomID != "resolve_bet_42" {
		t.Fatalf("expected only resolve_bet_42 button, got %+v", msgEdit.Components)
	}
	for _, r := range transport.requests {
		if strings.Contains(string(r.Body), "has been locked") {
			t.Fatalf("unexpected 'has been locked' message sent: %s", string(r.Body))
		}
	}
}

func TestLockBet_UnauthorizedUser_BlockedWithoutMutatingDBOrCard(t *testing.T) {
	guildID := "guild-lock-unauth"
	db, mock, cleanup := openLockTestMockDB(t)
	defer cleanup()
	s, transport := newMockDiscordSession(t, guildID)

	creator := "u-creator"
	mock.ExpectQuery("SELECT \\* FROM `bets`").
		WithArgs(43, guildID, 1).
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "description", "option1", "option2", "odds1", "odds2", "active", "paid", "guild_id", "created_by_discord_id", "message_id", "channel_id",
		}).AddRow(43, "Secret Bet", "Yes", "No", -110, -110, true, false, guildID, creator, "msg-43", "ch-43"))

	// guildService.GetGuildInfo lookup
	mock.ExpectQuery("SELECT \\* FROM `guilds`").
		WithArgs(guildID, 1).
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "guild_id", "guild_name", "custom_bets_mode", "custom_bet_role_ids",
		}).AddRow(1, guildID, "Test Guild", models.CustomBetsModeAdmins, "[]"))

	ic := makeLockInteraction(guildID, "ch-43", "msg-43", "u-random", []string{"role-member"}, "", "lock_bet_43")
	if err := LockBet(s, ic, db, "lock_bet_43"); err != nil {
		t.Fatalf("LockBet returned unexpected error: %v", err)
	}

	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet sqlmock expectations (must not UPDATE bets): %v", err)
	}

	// Verify deferred callback + ephemeral followup, and zero PATCH message edits
	var sawCallback, sawFollowup bool
	for _, r := range transport.requests {
		if r.Method == http.MethodPatch {
			t.Fatalf("unauthorized lock attempt must not edit Discord message: %s %s", r.Method, r.Path)
		}
		if r.Method == http.MethodPost && strings.Contains(r.Path, "/callback") {
			sawCallback = true
		}
		if r.Method == http.MethodPost && strings.Contains(r.Path, "/webhooks/") {
			sawFollowup = true
			var wh struct {
				Content string `json:"content"`
				Flags   int    `json:"flags"`
			}
			if err := json.Unmarshal(r.Body, &wh); err != nil {
				t.Fatalf("unmarshal webhook followup: %v", err)
			}
			if wh.Flags != int(discordgo.MessageFlagsEphemeral) {
				t.Errorf("expected ephemeral flag (64), got %d", wh.Flags)
			}
			if wh.Content != "You are not authorized to lock this bet." {
				t.Errorf("unexpected unauthorized content: %q", wh.Content)
			}
		}
	}
	if !sawCallback || !sawFollowup {
		t.Fatalf("expected callback and ephemeral followup, got requests: %+v", transport.requests)
	}
}

func TestLockBet_AutoLockTimer_RejectedEphemerally(t *testing.T) {
	guildID := "guild-lock-autolock"
	db, mock, cleanup := openLockTestMockDB(t)
	defer cleanup()
	s, transport := newMockDiscordSession(t, guildID)

	lockAt := time.Now().UTC().Add(time.Hour)
	mock.ExpectQuery("SELECT \\* FROM `bets`").
		WithArgs(44, guildID, 1).
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "description", "option1", "option2", "odds1", "odds2", "active", "paid", "guild_id", "game_start_date", "message_id", "channel_id",
		}).AddRow(44, "Timed Bet", "Yes", "No", -110, -110, true, false, guildID, lockAt, "msg-44", "ch-44"))

	ic := makeLockInteraction(guildID, "ch-44", "msg-44", "u-admin", []string{"role-admin"}, "", "lock_bet_44")
	if err := LockBet(s, ic, db, "lock_bet_44"); err != nil {
		t.Fatalf("LockBet returned unexpected error: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet sqlmock expectations: %v", err)
	}

	var sawFollowup bool
	for _, r := range transport.requests {
		if r.Method == http.MethodPatch {
			t.Fatalf("auto-lock bet must not be edited early")
		}
		if r.Method == http.MethodPost && strings.Contains(r.Path, "/webhooks/") {
			sawFollowup = true
			if !strings.Contains(string(r.Body), "automatic lock timer") {
				t.Errorf("expected auto-lock timer message, got %s", string(r.Body))
			}
		}
	}
	if !sawFollowup {
		t.Fatalf("expected ephemeral followup for auto-lock guard")
	}
}

func TestLockBet_AlreadyLockedOrRaceCondition(t *testing.T) {
	t.Run("already inactive in DB", func(t *testing.T) {
		guildID := "guild-lock-inactive"
		db, mock, cleanup := openLockTestMockDB(t)
		defer cleanup()
		s, transport := newMockDiscordSession(t, guildID)

		mock.ExpectQuery("SELECT \\* FROM `bets`").
			WithArgs(45, guildID, 1).
			WillReturnRows(sqlmock.NewRows([]string{
				"id", "description", "option1", "option2", "odds1", "odds2", "active", "paid", "guild_id", "message_id", "channel_id",
			}).AddRow(45, "Locked Bet", "Yes", "No", -110, -110, false, false, guildID, "msg-45", "ch-45"))

		ic := makeLockInteraction(guildID, "ch-45", "msg-45", "u-admin", []string{"role-admin"}, "", "lock_bet_45")
		if err := LockBet(s, ic, db, "lock_bet_45"); err != nil {
			t.Fatalf("LockBet returned unexpected error: %v", err)
		}
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Fatalf("unmet sqlmock expectations: %v", err)
		}
		var sawFollowup bool
		for _, r := range transport.requests {
			if r.Method == http.MethodPatch {
				t.Fatalf("already-locked bet must not PATCH Discord message")
			}
			if r.Method == http.MethodPost && strings.Contains(r.Path, "/webhooks/") {
				sawFollowup = true
				if !strings.Contains(string(r.Body), "already locked or resolved") {
					t.Errorf("unexpected followup body: %s", string(r.Body))
				}
			}
		}
		if !sawFollowup {
			t.Fatalf("expected ephemeral followup")
		}
	})

	t.Run("concurrent lock wins atomic update", func(t *testing.T) {
		guildID := "guild-lock-race"
		db, mock, cleanup := openLockTestMockDB(t)
		defer cleanup()
		s, transport := newMockDiscordSession(t, guildID)

		mock.ExpectQuery("SELECT \\* FROM `bets`").
			WithArgs(46, guildID, 1).
			WillReturnRows(sqlmock.NewRows([]string{
				"id", "description", "option1", "option2", "odds1", "odds2", "active", "paid", "guild_id", "message_id", "channel_id",
			}).AddRow(46, "Race Bet", "Yes", "No", -110, -110, true, false, guildID, "msg-46", "ch-46"))

		mock.ExpectExec("UPDATE `bets` SET").
			WithArgs(false, sqlmock.AnyArg(), uint(46), false, true).
			WillReturnResult(sqlmock.NewResult(0, 0))

		ic := makeLockInteraction(guildID, "ch-46", "msg-46", "u-admin", []string{"role-admin"}, "", "lock_bet_46")
		if err := LockBet(s, ic, db, "lock_bet_46"); err != nil {
			t.Fatalf("LockBet returned unexpected error: %v", err)
		}
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Fatalf("unmet sqlmock expectations: %v", err)
		}
		var sawFollowup bool
		for _, r := range transport.requests {
			if r.Method == http.MethodPatch {
				t.Fatalf("race loser must not PATCH Discord message")
			}
			if r.Method == http.MethodPost && strings.Contains(r.Path, "/webhooks/") {
				sawFollowup = true
				if !strings.Contains(string(r.Body), "already locked or resolved") {
					t.Errorf("unexpected followup body: %s", string(r.Body))
				}
			}
		}
		if !sawFollowup {
			t.Fatalf("expected ephemeral followup")
		}
	})
}

func TestLockBet_LegacyNilMessageID_BackfillsFromInteraction(t *testing.T) {
	guildID := "guild-lock-legacy"
	db, mock, cleanup := openLockTestMockDB(t)
	defer cleanup()
	s, transport := newMockDiscordSession(t, guildID)

	mock.ExpectQuery("SELECT \\* FROM `bets`").
		WithArgs(47, guildID, 1).
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "description", "option1", "option2", "odds1", "odds2", "active", "paid", "guild_id", "message_id", "channel_id",
		}).AddRow(47, "Legacy Bet", "Yes", "No", -110, -110, true, false, guildID, nil, ""))

	mock.ExpectExec("UPDATE `bets` SET").
		WithArgs(false, sqlmock.AnyArg(), uint(47), false, true).
		WillReturnResult(sqlmock.NewResult(0, 1))

	mock.ExpectQuery("SELECT \\* FROM `bet_messages`").
		WithArgs(uint(47)).
		WillReturnRows(sqlmock.NewRows([]string{"id", "bet_id", "guild_id", "channel_id", "message_id", "active"}))

	mock.ExpectExec("INSERT INTO `watchlist_activities`").
		WillReturnResult(sqlmock.NewResult(1, 1))

	ic := makeLockInteraction(guildID, "ch-legacy", "msg-legacy", "u-admin", []string{"role-admin"}, "", "lock_bet_47")
	if err := LockBet(s, ic, db, "lock_bet_47"); err != nil {
		t.Fatalf("LockBet returned unexpected error: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet sqlmock expectations: %v", err)
	}

	var sawLegacyPatch bool
	for _, r := range transport.requests {
		if r.Method == http.MethodPatch && strings.Contains(r.Path, "/channels/ch-legacy/messages/msg-legacy") {
			sawLegacyPatch = true
		}
	}
	if !sawLegacyPatch {
		t.Fatalf("expected PATCH on /channels/ch-legacy/messages/msg-legacy, got %+v", transport.requests)
	}
}
