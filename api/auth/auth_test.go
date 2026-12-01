package auth

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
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
