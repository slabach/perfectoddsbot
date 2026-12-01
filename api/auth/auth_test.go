package auth

import (
	"io"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/bwmarrin/discordgo"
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
