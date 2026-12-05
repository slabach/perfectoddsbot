package cardSelection

import (
	crand "crypto/rand"
	"encoding/hex"
	"sync"
	"time"
)

const (
	pendingDrawTTL             = 30 * time.Minute
	pendingDrawCleanupInterval = 5 * time.Minute
)

type PortalChoice struct {
	Value       string `json:"value"`
	Label       string `json:"label"`
	Sublabel    string `json:"sublabel,omitempty"`
	Badge       string `json:"badge,omitempty"`
	Rarity      string `json:"rarity,omitempty"`
	RarityColor string `json:"rarityColor,omitempty"`
	RarityIcon  string `json:"rarityIcon,omitempty"`
}

type PendingDraw struct {
	Token           string    `json:"token"`
	GuildID         string    `json:"guildId"`
	UserID          string    `json:"userId"`
	CardID          uint      `json:"cardId"`
	CardCode        string    `json:"cardCode"`
	CardName        string    `json:"cardName"`
	CardDescription string    `json:"cardDescription"`
	Rarity          string    `json:"rarity"`
	RarityColor     string    `json:"rarityColor"`
	RarityIcon      string    `json:"rarityIcon"`
	Expansion       string    `json:"expansion"`
	FlavorText      string    `json:"flavorText"`
	Source          string    `json:"source"` // "draw" or "store"
	PendingKind     string    `json:"kind"`   // "user", "user_range", "user_transfer_portal", "bet", "option", "magician_card"
	Prompt          string    `json:"prompt"`
	TargetUserID    string    `json:"targetUserId,omitempty"`
	MagicianNote    string    `json:"magicianNote,omitempty"`
	DrawCost        float64   `json:"drawCost"`
	PoolShare       float64   `json:"poolShare"`
	BagmanCut       float64   `json:"bagmanCut"`
	DonorName       string    `json:"donorName,omitempty"`
	CreatedAt       time.Time `json:"createdAt"`
	ExpiresAt       time.Time `json:"expiresAt"`
}

var (
	pendingDrawsMu         sync.RWMutex
	pendingDrawsByToken    = make(map[string]*PendingDraw)
	pendingTokenByUserKey  = make(map[string]string)
)

func init() {
	go startPendingDrawCleanup()
}

func startPendingDrawCleanup() {
	ticker := time.NewTicker(pendingDrawCleanupInterval)
	defer ticker.Stop()
	for range ticker.C {
		cleanupExpiredPendingDraws()
	}
}

func cleanupExpiredPendingDraws() {
	now := time.Now()
	pendingDrawsMu.Lock()
	defer pendingDrawsMu.Unlock()
	for tok, p := range pendingDrawsByToken {
		if now.After(p.ExpiresAt) {
			delete(pendingDrawsByToken, tok)
			userKey := pendingUserKey(p.GuildID, p.UserID)
			if pendingTokenByUserKey[userKey] == tok {
				delete(pendingTokenByUserKey, userKey)
			}
		}
	}
}

func pendingUserKey(guildID, userID string) string {
	return guildID + ":" + userID
}

func generatePendingToken() string {
	b := make([]byte, 16)
	_, _ = crand.Read(b)
	return hex.EncodeToString(b)
}

func clonePendingDraw(p *PendingDraw) *PendingDraw {
	if p == nil {
		return nil
	}
	cp := *p
	return &cp
}

func GetPendingDrawForUser(guildID, userID string) *PendingDraw {
	now := time.Now()
	userKey := pendingUserKey(guildID, userID)

	pendingDrawsMu.RLock()
	tok, ok := pendingTokenByUserKey[userKey]
	if !ok {
		pendingDrawsMu.RUnlock()
		return nil
	}
	p, exists := pendingDrawsByToken[tok]
	if !exists {
		pendingDrawsMu.RUnlock()
		return nil
	}
	if now.After(p.ExpiresAt) {
		pendingDrawsMu.RUnlock()
		pendingDrawsMu.Lock()
		delete(pendingDrawsByToken, tok)
		if pendingTokenByUserKey[userKey] == tok {
			delete(pendingTokenByUserKey, userKey)
		}
		pendingDrawsMu.Unlock()
		return nil
	}
	cp := clonePendingDraw(p)
	pendingDrawsMu.RUnlock()
	return cp
}

func HasActivePendingDraw(guildID, userID string) bool {
	return GetPendingDrawForUser(guildID, userID) != nil
}

func CreatePendingDraw(p *PendingDraw) *PendingDraw {
	if p == nil {
		return nil
	}
	now := time.Now()
	cp := clonePendingDraw(p)
	if cp.Token == "" {
		cp.Token = generatePendingToken()
	}
	if cp.CreatedAt.IsZero() {
		cp.CreatedAt = now
	}
	if cp.ExpiresAt.IsZero() {
		cp.ExpiresAt = now.Add(pendingDrawTTL)
	}

	userKey := pendingUserKey(cp.GuildID, cp.UserID)

	pendingDrawsMu.Lock()
	if oldTok, exists := pendingTokenByUserKey[userKey]; exists && oldTok != "" {
		delete(pendingDrawsByToken, oldTok)
	}
	pendingDrawsByToken[cp.Token] = cp
	pendingTokenByUserKey[userKey] = cp.Token
	out := clonePendingDraw(cp)
	pendingDrawsMu.Unlock()
	return out
}

func GetPendingDraw(token, guildID, userID string) (*PendingDraw, bool) {
	now := time.Now()
	pendingDrawsMu.RLock()
	p, ok := pendingDrawsByToken[token]
	if !ok || p.GuildID != guildID || p.UserID != userID {
		pendingDrawsMu.RUnlock()
		return nil, false
	}
	if now.After(p.ExpiresAt) {
		pendingDrawsMu.RUnlock()
		pendingDrawsMu.Lock()
		delete(pendingDrawsByToken, token)
		userKey := pendingUserKey(guildID, userID)
		if pendingTokenByUserKey[userKey] == token {
			delete(pendingTokenByUserKey, userKey)
		}
		pendingDrawsMu.Unlock()
		return nil, false
	}
	cp := clonePendingDraw(p)
	pendingDrawsMu.RUnlock()
	return cp, true
}

func ConsumePendingDraw(token, guildID, userID string) (*PendingDraw, bool) {
	now := time.Now()
	pendingDrawsMu.Lock()
	defer pendingDrawsMu.Unlock()

	p, ok := pendingDrawsByToken[token]
	if !ok || p.GuildID != guildID || p.UserID != userID {
		return nil, false
	}
	delete(pendingDrawsByToken, token)
	userKey := pendingUserKey(guildID, userID)
	if pendingTokenByUserKey[userKey] == token {
		delete(pendingTokenByUserKey, userKey)
	}
	if now.After(p.ExpiresAt) {
		return nil, false
	}
	return clonePendingDraw(p), true
}

func RestorePendingDraw(p *PendingDraw) {
	if p == nil || p.Token == "" || time.Now().After(p.ExpiresAt) {
		return
	}
	cp := clonePendingDraw(p)
	userKey := pendingUserKey(cp.GuildID, cp.UserID)
	pendingDrawsMu.Lock()
	pendingDrawsByToken[cp.Token] = cp
	pendingTokenByUserKey[userKey] = cp.Token
	pendingDrawsMu.Unlock()
}

func UpdatePendingDrawForFollowup(p *PendingDraw) *PendingDraw {
	if p == nil {
		return nil
	}
	cp := clonePendingDraw(p)
	cp.ExpiresAt = time.Now().Add(pendingDrawTTL)
	if cp.Token == "" {
		cp.Token = generatePendingToken()
	}
	userKey := pendingUserKey(cp.GuildID, cp.UserID)
	pendingDrawsMu.Lock()
	pendingDrawsByToken[cp.Token] = cp
	pendingTokenByUserKey[userKey] = cp.Token
	out := clonePendingDraw(cp)
	pendingDrawsMu.Unlock()
	return out
}

func ForfeitPendingDraw(token, guildID, userID string) (*PendingDraw, bool) {
	return ConsumePendingDraw(token, guildID, userID)
}
