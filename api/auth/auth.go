package auth

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"perfectOddsBot/models"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/bwmarrin/discordgo"
	mysqldriver "github.com/go-sql-driver/mysql"
	"gorm.io/gorm"
)

const (
	SessionCookieName    = "pob_session"
	oauthStateCookie     = "pob_oauth_state"
	discordAPIBase       = "https://discord.com/api/v10"
	discordAdminBit      = int64(0x8)
	guildCacheTTL        = 10 * time.Minute
	guildStaleTTL        = 30 * time.Minute
	guildRateLimitBackoff = 30 * time.Second
)

type ctxKey string

const (
	ctxKeySession ctxKey = "session"
	ctxKeyGuild   ctxKey = "guildCtx"
)

type SessionData struct {
	UserID      string `json:"userId"`
	Username    string `json:"username"`
	DisplayName string `json:"displayName"`
	Avatar      string `json:"avatar"`
	AccessToken string `json:"accessToken"`
	ExpiresAt   int64  `json:"expiresAt"`
}

type DiscordUserGuild struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Icon        string `json:"icon"`
	Owner       bool   `json:"owner"`
	Permissions string `json:"permissions"`
}

type MutualGuild struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	IconURL string `json:"iconUrl"`
	IsOwner bool   `json:"isOwner"`
	IsAdmin bool   `json:"isAdmin"`
}

type GuildRequestContext struct {
	Session *SessionData
	Guild   *models.Guild
	Mutual  MutualGuild
}

type cachedGuildEntry struct {
	guilds     []MutualGuild
	expiresAt  time.Time
	staleUntil time.Time
}

type guildFetchCall struct {
	done   chan struct{}
	guilds []MutualGuild
	err    error
}

type Manager struct {
	Session       *discordgo.Session
	DB            *gorm.DB
	HTTPClient    *http.Client
	BaseURL       string
	ClientID      string
	ClientSecret  string
	SessionSecret []byte
	BotAdminIDs   []string
	OnLogin       func(userID, username string)

	guildCache    sync.Map
	guildFetchMu  sync.Mutex
	guildInFlight map[string]*guildFetchCall
}

// ParseBotAdminIDs splits a comma-separated BOT_ADMIN_DISCORD_ID env value into clean, non-empty Discord user IDs.
func ParseBotAdminIDs(raw string) []string {
	var ids []string
	for _, part := range strings.Split(raw, ",") {
		trimmed := strings.TrimSpace(part)
		if trimmed != "" {
			ids = append(ids, trimmed)
		}
	}
	return ids
}

// IsBotAdmin returns true only when BotAdminIDs is explicitly configured and matches userID (fails closed).
func (m *Manager) IsBotAdmin(userID string) bool {
	uid := strings.TrimSpace(userID)
	if m == nil || uid == "" || len(m.BotAdminIDs) == 0 {
		return false
	}
	for _, allowed := range m.BotAdminIDs {
		trimmed := strings.TrimSpace(allowed)
		if trimmed == "" {
			continue
		}
		if subtle.ConstantTimeCompare([]byte(uid), []byte(trimmed)) == 1 {
			return true
		}
	}
	return false
}

func RandomHex(nBytes int) string {
	b := make([]byte, nBytes)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func (m *Manager) SignSession(data *SessionData) (string, error) {
	raw, err := json.Marshal(data)
	if err != nil {
		return "", err
	}
	payload := base64.RawURLEncoding.EncodeToString(raw)
	mac := hmac.New(sha256.New, m.SessionSecret)
	mac.Write([]byte(payload))
	sig := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	return payload + "." + sig, nil
}

func (m *Manager) VerifySession(token string) (*SessionData, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 2 {
		return nil, errors.New("malformed session token")
	}
	mac := hmac.New(sha256.New, m.SessionSecret)
	mac.Write([]byte(parts[0]))
	expectedSig := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	if !hmac.Equal([]byte(parts[1]), []byte(expectedSig)) {
		return nil, errors.New("invalid session signature")
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return nil, err
	}
	var data SessionData
	if err := json.Unmarshal(raw, &data); err != nil {
		return nil, err
	}
	if time.Now().Unix() > data.ExpiresAt {
		return nil, errors.New("session expired")
	}
	return &data, nil
}

// HasBearerToken reports whether the request carries a non-empty Authorization: Bearer token.
func HasBearerToken(r *http.Request) bool {
	if r == nil {
		return false
	}
	authz := strings.TrimSpace(r.Header.Get("Authorization"))
	if len(authz) <= len("Bearer ") {
		return false
	}
	return strings.EqualFold(authz[:7], "Bearer ") && strings.TrimSpace(authz[7:]) != ""
}

// SessionTokenFromRequest extracts the raw signed session token from Authorization: Bearer
// (preferred for Discord Activity iframes) or falls back to the pob_session cookie.
func SessionTokenFromRequest(r *http.Request) (string, bool) {
	if r == nil {
		return "", false
	}
	authz := strings.TrimSpace(r.Header.Get("Authorization"))
	if len(authz) > len("Bearer ") && strings.EqualFold(authz[:7], "Bearer ") {
		if tok := strings.TrimSpace(authz[7:]); tok != "" {
			return tok, true
		}
	}
	if cookie, err := r.Cookie(SessionCookieName); err == nil && cookie.Value != "" {
		return cookie.Value, true
	}
	return "", false
}

// SessionFromRequest extracts and verifies the session from either Bearer token or session cookie.
func (m *Manager) SessionFromRequest(r *http.Request) (*SessionData, error) {
	token, ok := SessionTokenFromRequest(r)
	if !ok {
		return nil, http.ErrNoCookie
	}
	return m.VerifySession(token)
}

// RequestBaseURL returns the configured BaseURL override if set, or infers scheme + host from the incoming HTTP request.
func RequestBaseURL(r *http.Request, configuredBaseURL string) string {
	if trimmed := strings.TrimRight(strings.TrimSpace(configuredBaseURL), "/"); trimmed != "" {
		return trimmed
	}
	if r == nil {
		return "http://localhost:8080"
	}
	scheme := "http"
	if proto := strings.TrimSpace(r.Header.Get("X-Forwarded-Proto")); proto != "" {
		scheme = strings.Split(proto, ",")[0]
	} else if r.TLS != nil {
		scheme = "https"
	}
	host := strings.TrimSpace(r.Header.Get("X-Forwarded-Host"))
	if host == "" {
		host = r.Host
	}
	if host == "" {
		host = "localhost:8080"
	}
	return strings.TrimRight(fmt.Sprintf("%s://%s", strings.TrimSpace(scheme), host), "/")
}

func (m *Manager) isSecureCookie(r *http.Request) bool {
	return strings.HasPrefix(strings.ToLower(RequestBaseURL(r, m.BaseURL)), "https://")
}

func (m *Manager) oauthRedirectURI(r *http.Request) string {
	return RequestBaseURL(r, m.BaseURL) + "/auth/discord/callback"
}

func (m *Manager) HandleDiscordLogin(w http.ResponseWriter, r *http.Request) {
	if m.ClientID == "" || m.ClientSecret == "" {
		writeJSONError(w, http.StatusServiceUnavailable, "Discord OAuth2 is not configured (set DISCORD_CLIENT_ID and DISCORD_CLIENT_SECRET)")
		return
	}

	state := RandomHex(16)
	http.SetCookie(w, &http.Cookie{
		Name:     oauthStateCookie,
		Value:    state,
		Path:     "/",
		HttpOnly: true,
		Secure:   m.isSecureCookie(r),
		SameSite: http.SameSiteLaxMode,
		MaxAge:   600,
	})

	params := url.Values{}
	params.Set("client_id", m.ClientID)
	params.Set("redirect_uri", m.oauthRedirectURI(r))
	params.Set("response_type", "code")
	params.Set("scope", "identify guilds")
	params.Set("state", state)

	http.Redirect(w, r, "https://discord.com/oauth2/authorize?"+params.Encode(), http.StatusFound)
}

func (m *Manager) HandleDiscordCallback(w http.ResponseWriter, r *http.Request) {
	if m.ClientID == "" || m.ClientSecret == "" {
		http.Error(w, "Discord OAuth2 not configured", http.StatusServiceUnavailable)
		return
	}

	stateCookie, err := r.Cookie(oauthStateCookie)
	if err != nil || stateCookie.Value == "" || stateCookie.Value != r.URL.Query().Get("state") {
		http.Error(w, "Invalid OAuth2 state. Please try logging in again.", http.StatusBadRequest)
		return
	}
	http.SetCookie(w, &http.Cookie{Name: oauthStateCookie, Value: "", Path: "/", MaxAge: -1, HttpOnly: true})

	code := r.URL.Query().Get("code")
	if code == "" {
		http.Redirect(w, r, "/?auth_error=cancelled", http.StatusFound)
		return
	}

	form := url.Values{}
	form.Set("client_id", m.ClientID)
	form.Set("client_secret", m.ClientSecret)
	form.Set("grant_type", "authorization_code")
	form.Set("code", code)
	form.Set("redirect_uri", m.oauthRedirectURI(r))

	tokenReq, _ := http.NewRequest(http.MethodPost, discordAPIBase+"/oauth2/token", strings.NewReader(form.Encode()))
	tokenReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	tokenResp, err := m.HTTPClient.Do(tokenReq)
	if err != nil {
		http.Error(w, "Failed contacting Discord token endpoint", http.StatusBadGateway)
		return
	}
	defer tokenResp.Body.Close()

	if tokenResp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(tokenResp.Body, 512))
		http.Error(w, fmt.Sprintf("Discord OAuth token error (%d): %s", tokenResp.StatusCode, string(body)), http.StatusBadGateway)
		return
	}

	var tokenPayload struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int64  `json:"expires_in"`
	}
	if err := json.NewDecoder(tokenResp.Body).Decode(&tokenPayload); err != nil || tokenPayload.AccessToken == "" {
		http.Error(w, "Invalid Discord token payload", http.StatusBadGateway)
		return
	}

	meReq, _ := http.NewRequest(http.MethodGet, discordAPIBase+"/users/@me", nil)
	meReq.Header.Set("Authorization", "Bearer "+tokenPayload.AccessToken)
	meResp, err := m.HTTPClient.Do(meReq)
	if err != nil {
		http.Error(w, "Failed fetching Discord profile", http.StatusBadGateway)
		return
	}
	defer meResp.Body.Close()

	var me struct {
		ID         string `json:"id"`
		Username   string `json:"username"`
		GlobalName string `json:"global_name"`
		Avatar     string `json:"avatar"`
	}
	if err := json.NewDecoder(meResp.Body).Decode(&me); err != nil || me.ID == "" {
		http.Error(w, "Invalid Discord user payload", http.StatusBadGateway)
		return
	}

	displayName := me.GlobalName
	if displayName == "" {
		displayName = me.Username
	}

	ttl := tokenPayload.ExpiresIn
	if ttl <= 0 || ttl > 7*24*3600 {
		ttl = 7 * 24 * 3600
	}

	session := &SessionData{
		UserID:      me.ID,
		Username:    me.Username,
		DisplayName: displayName,
		Avatar:      me.Avatar,
		AccessToken: tokenPayload.AccessToken,
		ExpiresAt:   time.Now().Unix() + ttl,
	}

	signed, err := m.SignSession(session)
	if err != nil {
		http.Error(w, "Failed creating session", http.StatusInternalServerError)
		return
	}

	http.SetCookie(w, &http.Cookie{
		Name:     SessionCookieName,
		Value:    signed,
		Path:     "/",
		HttpOnly: true,
		Secure:   m.isSecureCookie(r),
		SameSite: http.SameSiteLaxMode,
		MaxAge:   int(ttl),
	})

	m.guildCache.Delete(me.ID)
	if m.OnLogin != nil && !m.IsBotAdmin(me.ID) {
		m.OnLogin(me.ID, displayName)
	}
	http.Redirect(w, r, "/", http.StatusFound)
}

func (m *Manager) HandleActivityConfig(w http.ResponseWriter, r *http.Request) {
	enabled := m.ClientID != "" && m.ClientSecret != ""
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"clientId": m.ClientID,
		"enabled":  enabled,
	})
}

// HandleActivityToken exchanges an OAuth2 authorization code obtained via Discord's
// Embedded App SDK (commands.authorize) for a Discord access token and a signed session token.
func (m *Manager) HandleActivityToken(w http.ResponseWriter, r *http.Request) {
	if m.ClientID == "" || m.ClientSecret == "" {
		writeJSONError(w, http.StatusServiceUnavailable, "Discord OAuth2 is not configured (set DISCORD_CLIENT_ID and DISCORD_CLIENT_SECRET)")
		return
	}

	defer r.Body.Close()
	var body struct {
		Code string `json:"code"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&body); err != nil {
		writeJSONError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}
	code := strings.TrimSpace(body.Code)
	if code == "" {
		writeJSONError(w, http.StatusBadRequest, "Missing authorization code")
		return
	}

	client := m.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}

	form := url.Values{}
	form.Set("client_id", m.ClientID)
	form.Set("client_secret", m.ClientSecret)
	form.Set("grant_type", "authorization_code")
	form.Set("code", code)

	tokenReq, _ := http.NewRequest(http.MethodPost, discordAPIBase+"/oauth2/token", strings.NewReader(form.Encode()))
	tokenReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	tokenResp, err := client.Do(tokenReq)
	if err != nil {
		writeJSONError(w, http.StatusBadGateway, "Failed contacting Discord token endpoint")
		return
	}
	defer tokenResp.Body.Close()

	if tokenResp.StatusCode != http.StatusOK {
		respBody, _ := io.ReadAll(io.LimitReader(tokenResp.Body, 512))
		writeJSONError(w, http.StatusBadGateway, fmt.Sprintf("Discord OAuth token error (%d): %s", tokenResp.StatusCode, strings.TrimSpace(string(respBody))))
		return
	}

	var tokenPayload struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int64  `json:"expires_in"`
	}
	if err := json.NewDecoder(tokenResp.Body).Decode(&tokenPayload); err != nil || tokenPayload.AccessToken == "" {
		writeJSONError(w, http.StatusBadGateway, "Invalid Discord token payload")
		return
	}

	meReq, _ := http.NewRequest(http.MethodGet, discordAPIBase+"/users/@me", nil)
	meReq.Header.Set("Authorization", "Bearer "+tokenPayload.AccessToken)
	meResp, err := client.Do(meReq)
	if err != nil {
		writeJSONError(w, http.StatusBadGateway, "Failed fetching Discord profile")
		return
	}
	defer meResp.Body.Close()

	if meResp.StatusCode != http.StatusOK {
		writeJSONError(w, http.StatusBadGateway, fmt.Sprintf("Discord profile endpoint returned %d", meResp.StatusCode))
		return
	}

	var me struct {
		ID         string `json:"id"`
		Username   string `json:"username"`
		GlobalName string `json:"global_name"`
		Avatar     string `json:"avatar"`
	}
	if err := json.NewDecoder(meResp.Body).Decode(&me); err != nil || me.ID == "" {
		writeJSONError(w, http.StatusBadGateway, "Invalid Discord user payload")
		return
	}

	displayName := me.GlobalName
	if displayName == "" {
		displayName = me.Username
	}

	ttl := tokenPayload.ExpiresIn
	if ttl <= 0 || ttl > 7*24*3600 {
		ttl = 7 * 24 * 3600
	}

	session := &SessionData{
		UserID:      me.ID,
		Username:    me.Username,
		DisplayName: displayName,
		Avatar:      me.Avatar,
		AccessToken: tokenPayload.AccessToken,
		ExpiresAt:   time.Now().Unix() + ttl,
	}

	signed, err := m.SignSession(session)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "Failed creating session")
		return
	}

	// Set a best-effort SameSite=None cookie when over HTTPS; primary Activity auth uses Bearer sessionToken.
	secure := m.isSecureCookie(r)
	sameSite := http.SameSiteLaxMode
	if secure {
		sameSite = http.SameSiteNoneMode
	}
	http.SetCookie(w, &http.Cookie{
		Name:     SessionCookieName,
		Value:    signed,
		Path:     "/",
		HttpOnly: true,
		Secure:   secure,
		SameSite: sameSite,
		MaxAge:   int(ttl),
	})

	m.guildCache.Delete(me.ID)
	if m.OnLogin != nil && !m.IsBotAdmin(me.ID) {
		m.OnLogin(me.ID, displayName)
	}

	payload := m.buildAuthMePayload(session)
	payload["sessionToken"] = signed
	payload["accessToken"] = tokenPayload.AccessToken
	writeJSON(w, http.StatusOK, payload)
}

func (m *Manager) HandleLogout(w http.ResponseWriter, r *http.Request) {
	if sess, err := m.SessionFromRequest(r); err == nil && sess != nil {
		m.guildCache.Delete(sess.UserID)
	}
	http.SetCookie(w, &http.Cookie{
		Name:     SessionCookieName,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		Secure:   m.isSecureCookie(r),
		SameSite: http.SameSiteLaxMode,
		MaxAge:   -1,
	})
	if r.Method == http.MethodPost {
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
		return
	}
	http.Redirect(w, r, "/", http.StatusFound)
}

func discordAvatarURL(userID string, avatar string) string {
	if avatar == "" {
		return ""
	}
	return fmt.Sprintf("https://cdn.discordapp.com/avatars/%s/%s.png?size=128", userID, avatar)
}

func discordGuildIconURL(guildID string, icon string) string {
	if icon == "" {
		return ""
	}
	return fmt.Sprintf("https://cdn.discordapp.com/icons/%s/%s.png?size=128", guildID, icon)
}

func (m *Manager) buildAuthMePayload(sess *SessionData) map[string]interface{} {
	oauthConfigured := m.ClientID != "" && m.ClientSecret != ""
	payload := map[string]interface{}{
		"authenticated":   true,
		"oauthConfigured": oauthConfigured,
		"user": map[string]string{
			"id":          sess.UserID,
			"username":    sess.Username,
			"displayName": sess.DisplayName,
			"avatarUrl":   discordAvatarURL(sess.UserID, sess.Avatar),
		},
	}
	var userUnread int64
	if m.DB != nil {
		m.DB.Model(&models.ContactMessage{}).Where("discord_user_id = ? AND user_unread = ?", sess.UserID, true).Count(&userUnread)
	}
	payload["unreadTicketsCount"] = userUnread

	if m.IsBotAdmin(sess.UserID) {
		payload["isBotAdmin"] = true
		var unread int64
		if m.DB != nil {
			m.DB.Model(&models.ContactMessage{}).Where("admin_unread = ?", true).Count(&unread)
		}
		payload["unreadContactCount"] = unread
	}
	return payload
}

func (m *Manager) HandleMe(w http.ResponseWriter, r *http.Request) {
	oauthConfigured := m.ClientID != "" && m.ClientSecret != ""
	sess, err := m.SessionFromRequest(r)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]interface{}{
			"authenticated":   false,
			"oauthConfigured": oauthConfigured,
		})
		return
	}
	writeJSON(w, http.StatusOK, m.buildAuthMePayload(sess))
}

func (m *Manager) FetchUserMutualGuilds(sess *SessionData) ([]MutualGuild, error) {
	now := time.Now()
	if raw, ok := m.guildCache.Load(sess.UserID); ok {
		entry := raw.(cachedGuildEntry)
		if now.Before(entry.expiresAt) {
			return entry.guilds, nil
		}
	}

	// Deduplicate concurrent refreshes for the same user (e.g. tabs firing 2-3 API calls via Promise.all)
	// so parallel requests never stampede Discord's /users/@me/guilds rate limit.
	m.guildFetchMu.Lock()
	if raw, ok := m.guildCache.Load(sess.UserID); ok {
		entry := raw.(cachedGuildEntry)
		if time.Now().Before(entry.expiresAt) {
			m.guildFetchMu.Unlock()
			return entry.guilds, nil
		}
	}
	if m.guildInFlight == nil {
		m.guildInFlight = make(map[string]*guildFetchCall)
	}
	if existing, ok := m.guildInFlight[sess.UserID]; ok {
		m.guildFetchMu.Unlock()
		<-existing.done
		return existing.guilds, existing.err
	}
	call := &guildFetchCall{done: make(chan struct{})}
	m.guildInFlight[sess.UserID] = call
	m.guildFetchMu.Unlock()

	defer func() {
		m.guildFetchMu.Lock()
		delete(m.guildInFlight, sess.UserID)
		m.guildFetchMu.Unlock()
		close(call.done)
	}()

	call.guilds, call.err = m.fetchUserMutualGuildsUncached(sess)
	return call.guilds, call.err
}

func (m *Manager) staleGuildsFallback(userID string) ([]MutualGuild, bool) {
	raw, ok := m.guildCache.Load(userID)
	if !ok {
		return nil, false
	}
	entry := raw.(cachedGuildEntry)
	now := time.Now()
	if now.After(entry.staleUntil) {
		return nil, false
	}
	// Briefly back off before hammering Discord again on 429 / transient upstream errors.
	entry.expiresAt = now.Add(guildRateLimitBackoff)
	m.guildCache.Store(userID, entry)
	return entry.guilds, true
}

func (m *Manager) fetchUserMutualGuildsUncached(sess *SessionData) ([]MutualGuild, error) {
	client := m.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}

	req, _ := http.NewRequest(http.MethodGet, discordAPIBase+"/users/@me/guilds", nil)
	req.Header.Set("Authorization", "Bearer "+sess.AccessToken)
	resp, err := client.Do(req)
	if err != nil {
		if stale, ok := m.staleGuildsFallback(sess.UserID); ok {
			return stale, nil
		}
		return nil, fmt.Errorf("failed contacting Discord guilds endpoint: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		// Fail closed on 401/403 (revoked/invalid Discord token), but serve stale cache on 429 or 5xx.
		if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500 {
			if stale, ok := m.staleGuildsFallback(sess.UserID); ok {
				return stale, nil
			}
		}
		return nil, fmt.Errorf("Discord guilds endpoint returned %d", resp.StatusCode)
	}

	var userGuilds []DiscordUserGuild
	if err := json.NewDecoder(resp.Body).Decode(&userGuilds); err != nil {
		return nil, err
	}

	botGuildIDs := make(map[string]bool)
	if m.Session != nil && m.Session.State != nil {
		m.Session.State.RLock()
		for _, g := range m.Session.State.Guilds {
			botGuildIDs[g.ID] = true
		}
		m.Session.State.RUnlock()
	}
	if m.DB != nil {
		var dbGuilds []models.Guild
		m.DB.Select("guild_id").Find(&dbGuilds)
		for _, g := range dbGuilds {
			if g.GuildID != "" {
				botGuildIDs[g.GuildID] = true
			}
		}
	}

	var mutual []MutualGuild
	for _, ug := range userGuilds {
		if !botGuildIDs[ug.ID] {
			continue
		}
		perms, _ := strconv.ParseInt(ug.Permissions, 10, 64)
		isAdmin := ug.Owner || (perms&discordAdminBit) != 0
		mutual = append(mutual, MutualGuild{
			ID:      ug.ID,
			Name:    ug.Name,
			IconURL: discordGuildIconURL(ug.ID, ug.Icon),
			IsOwner: ug.Owner,
			IsAdmin: isAdmin,
		})
	}

	now := time.Now()
	m.guildCache.Store(sess.UserID, cachedGuildEntry{
		guilds:     mutual,
		expiresAt:  now.Add(guildCacheTTL),
		staleUntil: now.Add(guildStaleTTL),
	})
	return mutual, nil
}

func (m *Manager) RequireAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		token, ok := SessionTokenFromRequest(r)
		if !ok {
			writeJSONError(w, http.StatusUnauthorized, "Authentication required")
			return
		}
		sess, err := m.VerifySession(token)
		if err != nil {
			writeJSONError(w, http.StatusUnauthorized, "Session expired or invalid")
			return
		}
		ctx := context.WithValue(r.Context(), ctxKeySession, sess)
		next(w, r.WithContext(ctx))
	}
}

func (m *Manager) RequireGuildMember(next http.HandlerFunc) http.HandlerFunc {
	return m.RequireAuth(func(w http.ResponseWriter, r *http.Request) {
		sess := GetSession(r)
		guildID := r.PathValue("id")
		if guildID == "" {
			writeJSONError(w, http.StatusBadRequest, "Missing guild ID")
			return
		}

		mutuals, err := m.FetchUserMutualGuilds(sess)
		if err != nil {
			writeJSONError(w, http.StatusBadGateway, "Unable to verify Discord server membership")
			return
		}

		var matched *MutualGuild
		for idx := range mutuals {
			if mutuals[idx].ID == guildID {
				mg := mutuals[idx]
				matched = &mg
				break
			}
		}
		if matched == nil {
			writeJSONError(w, http.StatusForbidden, "You do not have access to this server")
			return
		}

		var guild models.Guild
		if err := m.DB.Where("guild_id = ?", guildID).First(&guild).Error; err != nil {
			if !errors.Is(err, gorm.ErrRecordNotFound) {
				writeJSONError(w, http.StatusInternalServerError, "Failed loading server configuration")
				return
			}
			guild = models.Guild{
				GuildID:                 guildID,
				GuildName:               matched.Name,
				PointsPerMessage:        0.5,
				StartingPoints:          1000,
				CardDrawCost:            10,
				CardDrawCooldownMinutes: 60,
				CardDrawingEnabled:      true,
				WatchlistExpansion:      true,
				WatchlistRegion:         "US",
				WatchlistRewardAdd:            5,
				WatchlistRewardVote:           2,
				WatchlistRewardRate:           10,
				BroadcastAnnouncementsEnabled: true,
				CustomBetsMode:                models.CustomBetsModeAdmins,
				CustomBetRoleIDs:              "[]",
			}
			if createErr := m.DB.Create(&guild).Error; createErr != nil {
				if isDuplicateKeyError(createErr) {
					guild = models.Guild{}
					if reloadErr := m.DB.Where("guild_id = ?", guildID).First(&guild).Error; reloadErr != nil {
						writeJSONError(w, http.StatusInternalServerError, "Failed loading server configuration")
						return
					}
				} else {
					writeJSONError(w, http.StatusInternalServerError, "Failed loading server configuration")
					return
				}
			}
		}

		gCtx := &GuildRequestContext{
			Session: sess,
			Guild:   &guild,
			Mutual:  *matched,
		}
		ctx := context.WithValue(r.Context(), ctxKeyGuild, gCtx)
		next(w, r.WithContext(ctx))
	})
}

func (m *Manager) RequireGuildAdmin(next http.HandlerFunc) http.HandlerFunc {
	return m.RequireGuildMember(func(w http.ResponseWriter, r *http.Request) {
		gCtx := GetGuildCtx(r)
		if !gCtx.Mutual.IsAdmin {
			writeJSONError(w, http.StatusForbidden, "Server administrator permission required")
			return
		}
		next(w, r)
	})
}

func (m *Manager) RequireBotAdmin(next http.HandlerFunc) http.HandlerFunc {
	return m.RequireAuth(func(w http.ResponseWriter, r *http.Request) {
		sess := GetSession(r)
		if sess == nil || !m.IsBotAdmin(sess.UserID) {
			writeJSONError(w, http.StatusForbidden, "Bot administrator access required")
			return
		}
		next(w, r)
	})
}

func GetGuildCtx(r *http.Request) *GuildRequestContext {
	return r.Context().Value(ctxKeyGuild).(*GuildRequestContext)
}

func WithGuildCtx(r *http.Request, gCtx *GuildRequestContext) *http.Request {
	return r.WithContext(context.WithValue(r.Context(), ctxKeyGuild, gCtx))
}

func WithSession(r *http.Request, sess *SessionData) *http.Request {
	return r.WithContext(context.WithValue(r.Context(), ctxKeySession, sess))
}

func GetSession(r *http.Request) *SessionData {
	v, _ := r.Context().Value(ctxKeySession).(*SessionData)
	return v
}

func writeJSON(w http.ResponseWriter, status int, payload interface{}) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeJSONError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}

func isDuplicateKeyError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, gorm.ErrDuplicatedKey) {
		return true
	}
	var mysqlErr *mysqldriver.MySQLError
	return errors.As(err, &mysqlErr) && mysqlErr.Number == 1062
}
