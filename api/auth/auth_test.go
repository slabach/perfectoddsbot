package auth

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/bwmarrin/discordgo"
	mysqldriver "github.com/go-sql-driver/mysql"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func makeMockSessionWithGuild(guildID string) *discordgo.Session {
	state := discordgo.NewState()
	state.Guilds = []*discordgo.Guild{{ID: guildID}}
	return &discordgo.Session{State: state}
}

func TestFetchUserMutualGuilds_DeduplicatesConcurrentRequests(t *testing.T) {
	var hits atomic.Int32
	gate := make(chan struct{})

	mgr := &Manager{
		Session: makeMockSessionWithGuild("g1"),
		HTTPClient: &http.Client{
			Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				hits.Add(1)
				<-gate
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     make(http.Header),
					Body:       io.NopCloser(strings.NewReader(`[{"id":"g1","name":"Purdue Club","owner":true,"permissions":"8"}]`)),
				}, nil
			}),
		},
	}

	sess := &SessionData{UserID: "u-1", AccessToken: "tok"}
	const workers = 10
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	results := make(chan int, workers)

	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			gs, err := mgr.FetchUserMutualGuilds(sess)
			if err != nil {
				errs <- err
				return
			}
			results <- len(gs)
		}()
	}

	// Let all goroutines pile onto the single in-flight call, then release it
	time.Sleep(25 * time.Millisecond)
	close(gate)
	wg.Wait()
	close(errs)
	close(results)

	for err := range errs {
		t.Fatalf("unexpected error from FetchUserMutualGuilds: %v", err)
	}
	for count := range results {
		if count != 1 {
			t.Fatalf("expected 1 mutual guild, got %d", count)
		}
	}
	if got := hits.Load(); got != 1 {
		t.Fatalf("expected exactly 1 upstream Discord call for %d concurrent requests, got %d", workers, got)
	}
}

func TestFetchUserMutualGuilds_StaleFallbackOn429WithBackoff(t *testing.T) {
	var hits atomic.Int32
	mgr := &Manager{
		Session: makeMockSessionWithGuild("g1"),
		HTTPClient: &http.Client{
			Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				hits.Add(1)
				return &http.Response{
					StatusCode: http.StatusTooManyRequests,
					Header:     make(http.Header),
					Body:       io.NopCloser(strings.NewReader(`{"message":"You are being rate limited."}`)),
				}, nil
			}),
		},
	}

	// Seed an expired cache entry that is still within the stale window
	mgr.guildCache.Store("u-2", cachedGuildEntry{
		guilds:     []MutualGuild{{ID: "g1", Name: "Purdue Club", IsAdmin: true}},
		expiresAt:  time.Now().Add(-time.Minute),
		staleUntil: time.Now().Add(15 * time.Minute),
	})

	sess := &SessionData{UserID: "u-2", AccessToken: "tok"}
	gs, err := mgr.FetchUserMutualGuilds(sess)
	if err != nil {
		t.Fatalf("expected stale fallback on 429, got err: %v", err)
	}
	if len(gs) != 1 || gs[0].ID != "g1" {
		t.Fatalf("unexpected stale guilds: %+v", gs)
	}
	if hits.Load() != 1 {
		t.Fatalf("expected 1 Discord attempt before backoff, got %d", hits.Load())
	}

	// Follow-up request inside the backoff window must NOT hammer Discord again
	gs2, err := mgr.FetchUserMutualGuilds(sess)
	if err != nil || len(gs2) != 1 {
		t.Fatalf("expected cached backoff hit, got gs=%+v err=%v", gs2, err)
	}
	if hits.Load() != 1 {
		t.Fatalf("expected backoff to suppress immediate retry, got %d total hits", hits.Load())
	}
}

func TestFetchUserMutualGuilds_FailsClosedOn401(t *testing.T) {
	mgr := &Manager{
		Session: makeMockSessionWithGuild("g1"),
		HTTPClient: &http.Client{
			Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				return &http.Response{
					StatusCode: http.StatusUnauthorized,
					Header:     make(http.Header),
					Body:       io.NopCloser(strings.NewReader(`{"message":"401: Unauthorized"}`)),
				}, nil
			}),
		},
	}

	mgr.guildCache.Store("u-3", cachedGuildEntry{
		guilds:     []MutualGuild{{ID: "g1", Name: "Purdue Club", IsAdmin: true}},
		expiresAt:  time.Now().Add(-time.Minute),
		staleUntil: time.Now().Add(15 * time.Minute),
	})

	_, err := mgr.FetchUserMutualGuilds(&SessionData{UserID: "u-3", AccessToken: "revoked"})
	if err == nil || !strings.Contains(err.Error(), "401") {
		t.Fatalf("expected 401 error (must not serve stale cache for revoked token), got %v", err)
	}
}

func openAuthMockDB(t *testing.T) (*gorm.DB, sqlmock.Sqlmock, func()) {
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
		sqlDB.Close()
		t.Fatalf("gorm.Open: %v", err)
	}
	return gdb, mock, func() { _ = sqlDB.Close() }
}

func newAuthedGuildRequest(t *testing.T, mgr *Manager, userID, guildID string) *http.Request {
	t.Helper()
	token, err := mgr.SignSession(&SessionData{
		UserID:      userID,
		Username:    "tester",
		AccessToken: "tok",
		ExpiresAt:   time.Now().Add(time.Hour).Unix(),
	})
	if err != nil {
		t.Fatalf("SignSession: %v", err)
	}
	req := httptest.NewRequest(http.MethodGet, "/api/guilds/"+guildID+"/overview", nil)
	req.SetPathValue("id", guildID)
	req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: token})
	return req
}

func TestRequireGuildMember_DoesNotCreateOnDBError(t *testing.T) {
	db, mock, cleanup := openAuthMockDB(t)
	defer cleanup()

	mgr := &Manager{
		DB:            db,
		Session:       makeMockSessionWithGuild("g1"),
		SessionSecret: []byte("test-secret"),
	}
	mgr.guildCache.Store("u-db-err", cachedGuildEntry{
		guilds:     []MutualGuild{{ID: "g1", Name: "Purdue Club", IsAdmin: true}},
		expiresAt:  time.Now().Add(time.Hour),
		staleUntil: time.Now().Add(2 * time.Hour),
	})

	mock.ExpectQuery("SELECT \\* FROM `guilds` WHERE guild_id = \\? AND `guilds`\\.`deleted_at` IS NULL ORDER BY `guilds`\\.`id` LIMIT \\?").
		WithArgs("g1", 1).
		WillReturnError(errors.New("dial tcp: connect: connection timed out"))

	nextCalled := false
	handler := mgr.RequireGuildMember(func(w http.ResponseWriter, r *http.Request) {
		nextCalled = true
		w.WriteHeader(http.StatusOK)
	})

	rec := httptest.NewRecorder()
	handler(rec, newAuthedGuildRequest(t, mgr, "u-db-err", "g1"))

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500 on DB error, got %d (%s)", rec.Code, rec.Body.String())
	}
	if nextCalled {
		t.Fatalf("expected next handler not to be called on DB error")
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet SQL expectations (must not INSERT on DB error): %v", err)
	}
}

func TestRequireGuildMember_RecoversFromDuplicateKeyRace(t *testing.T) {
	db, mock, cleanup := openAuthMockDB(t)
	defer cleanup()

	mgr := &Manager{
		DB:            db,
		Session:       makeMockSessionWithGuild("g-race"),
		SessionSecret: []byte("test-secret"),
	}
	mgr.guildCache.Store("u-race", cachedGuildEntry{
		guilds:     []MutualGuild{{ID: "g-race", Name: "Race Club", IsAdmin: true}},
		expiresAt:  time.Now().Add(time.Hour),
		staleUntil: time.Now().Add(2 * time.Hour),
	})

	// Initial lookup misses
	mock.ExpectQuery("SELECT \\* FROM `guilds` WHERE guild_id = \\? AND `guilds`\\.`deleted_at` IS NULL ORDER BY `guilds`\\.`id` LIMIT \\?").
		WithArgs("g-race", 1).
		WillReturnError(gorm.ErrRecordNotFound)

	// Concurrent request inserts first -> MySQL 1062
	mock.ExpectExec("INSERT INTO `guilds`").
		WillReturnError(&mysqldriver.MySQLError{Number: 1062, Message: "Duplicate entry 'g-race' for key 'guilds.idx_guilds_guild_id'"})

	// Reload returns the winning guild row
	mock.ExpectQuery("SELECT \\* FROM `guilds` WHERE guild_id = \\? AND `guilds`\\.`deleted_at` IS NULL ORDER BY `guilds`\\.`id` LIMIT \\?").
		WithArgs("g-race", 1).
		WillReturnRows(sqlmock.NewRows([]string{"id", "guild_id", "guild_name", "starting_points"}).
			AddRow(uint(99), "g-race", "Race Club", 1000.0))

	var gotGuildID uint
	handler := mgr.RequireGuildMember(func(w http.ResponseWriter, r *http.Request) {
		gCtx := GetGuildCtx(r)
		gotGuildID = gCtx.Guild.ID
		w.WriteHeader(http.StatusOK)
	})

	rec := httptest.NewRecorder()
	handler(rec, newAuthedGuildRequest(t, mgr, "u-race", "g-race"))

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 after duplicate-key race recovery, got %d (%s)", rec.Code, rec.Body.String())
	}
	if gotGuildID != 99 {
		t.Fatalf("expected reloaded guild ID 99, got %d", gotGuildID)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet SQL expectations: %v", err)
	}
}

func TestSessionFromRequest_BearerAndCookie(t *testing.T) {
	mgr := &Manager{
		SessionSecret: []byte("test-secret"),
	}
	tok, err := mgr.SignSession(&SessionData{
		UserID:      "u-bearer",
		Username:    "alice",
		DisplayName: "Alice",
		ExpiresAt:   time.Now().Add(time.Hour).Unix(),
	})
	if err != nil {
		t.Fatalf("SignSession: %v", err)
	}

	// Bearer token succeeds without any cookie
	reqBearer := httptest.NewRequest(http.MethodGet, "/api/me", nil)
	reqBearer.Header.Set("Authorization", "Bearer "+tok)
	sess, err := mgr.SessionFromRequest(reqBearer)
	if err != nil || sess.UserID != "u-bearer" {
		t.Fatalf("expected valid Bearer session, got sess=%+v err=%v", sess, err)
	}

	// Cookie fallback still works
	reqCookie := httptest.NewRequest(http.MethodGet, "/api/me", nil)
	reqCookie.AddCookie(&http.Cookie{Name: SessionCookieName, Value: tok})
	sess, err = mgr.SessionFromRequest(reqCookie)
	if err != nil || sess.UserID != "u-bearer" {
		t.Fatalf("expected valid cookie session, got sess=%+v err=%v", sess, err)
	}

	// Invalid Bearer fails closed even if a valid cookie is also present
	reqBadBearer := httptest.NewRequest(http.MethodGet, "/api/me", nil)
	reqBadBearer.Header.Set("Authorization", "Bearer tampered.token")
	reqBadBearer.AddCookie(&http.Cookie{Name: SessionCookieName, Value: tok})
	if _, err := mgr.SessionFromRequest(reqBadBearer); err == nil {
		t.Fatalf("expected error on tampered Bearer token")
	}
}

func TestHandleActivityConfig(t *testing.T) {
	mgr := &Manager{ClientID: "1234567890", ClientSecret: "super-secret"}
	rec := httptest.NewRecorder()
	mgr.HandleActivityConfig(rec, httptest.NewRequest(http.MethodGet, "/api/activity/config", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	var out struct {
		ClientID string `json:"clientId"`
		Enabled  bool   `json:"enabled"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&out); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if out.ClientID != "1234567890" || !out.Enabled {
		t.Fatalf("unexpected config payload: %+v", out)
	}

	// Unconfigured returns enabled=false
	unconf := &Manager{}
	rec2 := httptest.NewRecorder()
	unconf.HandleActivityConfig(rec2, httptest.NewRequest(http.MethodGet, "/api/activity/config", nil))
	var out2 struct {
		ClientID string `json:"clientId"`
		Enabled  bool   `json:"enabled"`
	}
	_ = json.NewDecoder(rec2.Body).Decode(&out2)
	if out2.Enabled || out2.ClientID != "" {
		t.Fatalf("expected disabled empty config, got %+v", out2)
	}
}

func TestHandleActivityToken_ExchangesCodeWithoutRedirectURI(t *testing.T) {
	var sawTokenForm url.Values
	var loginUserID string

	mgr := &Manager{
		ClientID:      "999888777",
		ClientSecret:  "secret-xyz",
		SessionSecret: []byte("session-secret"),
		OnLogin: func(userID, _ string) {
			loginUserID = userID
		},
		HTTPClient: &http.Client{
			Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				switch r.URL.Path {
				case "/api/v10/oauth2/token":
					raw, _ := io.ReadAll(r.Body)
					sawTokenForm, _ = url.ParseQuery(string(raw))
					return &http.Response{
						StatusCode: http.StatusOK,
						Header:     http.Header{"Content-Type": []string{"application/json"}},
						Body:       io.NopCloser(strings.NewReader(`{"access_token":"discord-acc-tok","expires_in":3600}`)),
					}, nil
				case "/api/v10/users/@me":
					if r.Header.Get("Authorization") != "Bearer discord-acc-tok" {
						t.Errorf("expected Bearer discord-acc-tok on /users/@me, got %q", r.Header.Get("Authorization"))
					}
					return &http.Response{
						StatusCode: http.StatusOK,
						Header:     http.Header{"Content-Type": []string{"application/json"}},
						Body:       io.NopCloser(strings.NewReader(`{"id":"u-42","username":"bob","global_name":"Bob B","avatar":"av123"}`)),
					}, nil
				default:
					t.Fatalf("unexpected upstream path: %s", r.URL.Path)
					return nil, nil
				}
			}),
		},
	}

	req := httptest.NewRequest(http.MethodPost, "/api/auth/activity/token", strings.NewReader(`{"code":"auth-code-123"}`))
	rec := httptest.NewRecorder()
	mgr.HandleActivityToken(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d body=%s", rec.Code, rec.Body.String())
	}
	if sawTokenForm.Get("redirect_uri") != "" {
		t.Fatalf("expected Activity token exchange to omit redirect_uri, got %q", sawTokenForm.Get("redirect_uri"))
	}
	if sawTokenForm.Get("code") != "auth-code-123" || sawTokenForm.Get("client_id") != "999888777" {
		t.Fatalf("unexpected token exchange form: %v", sawTokenForm)
	}
	if loginUserID != "u-42" {
		t.Fatalf("expected OnLogin to fire for u-42, got %q", loginUserID)
	}

	var payload struct {
		Authenticated bool   `json:"authenticated"`
		SessionToken  string `json:"sessionToken"`
		AccessToken   string `json:"accessToken"`
		User          struct {
			ID          string `json:"id"`
			DisplayName string `json:"displayName"`
		} `json:"user"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&payload); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if !payload.Authenticated || payload.AccessToken != "discord-acc-tok" || payload.User.ID != "u-42" || payload.User.DisplayName != "Bob B" {
		t.Fatalf("unexpected response payload: %+v", payload)
	}
	sess, err := mgr.VerifySession(payload.SessionToken)
	if err != nil || sess.UserID != "u-42" || sess.AccessToken != "discord-acc-tok" {
		t.Fatalf("expected valid signed session token, got sess=%+v err=%v", sess, err)
	}

	// Missing code returns 400
	reqEmpty := httptest.NewRequest(http.MethodPost, "/api/auth/activity/token", strings.NewReader(`{"code":"  "}`))
	recEmpty := httptest.NewRecorder()
	mgr.HandleActivityToken(recEmpty, reqEmpty)
	if recEmpty.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for empty code, got %d", recEmpty.Code)
	}
}
