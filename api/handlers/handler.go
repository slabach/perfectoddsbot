package handlers

import (
	"encoding/json"
	"fmt"
	"net/http"
	"perfectOddsBot/api/analytics"
	"perfectOddsBot/api/auth"
	"strings"

	"github.com/bwmarrin/discordgo"
	"gorm.io/gorm"
)

type Handler struct {
	Session         *discordgo.Session
	DB              *gorm.DB
	Auth            *auth.Manager
	Tracker         *analytics.Tracker
	BaseURL         string
	MediaHTTPClient *http.Client
	botAdmin        *botAdminState
}

func New(s *discordgo.Session, db *gorm.DB, authMgr *auth.Manager, baseURL string) *Handler {
	return &Handler{
		Session:  s,
		DB:       db,
		Auth:     authMgr,
		Tracker:  analytics.NewTracker(db),
		BaseURL:  baseURL,
		botAdmin: newBotAdminState(),
	}
}

func writeJSON(w http.ResponseWriter, status int, payload interface{}) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}

func decodeJSON(r *http.Request, dst interface{}) error {
	defer r.Body.Close()
	dec := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 1<<20))
	return dec.Decode(dst)
}

// validateGuildChannel ensures a non-empty Discord channel ID belongs to guildID and is a text/news channel.
// Prevents cross-guild channel injection (IDOR).
func (h *Handler) validateGuildChannel(guildID, channelID string) error {
	id := strings.TrimSpace(channelID)
	if id == "" || h.Session == nil {
		return nil
	}
	ch, err := h.Session.Channel(id)
	if err != nil || ch == nil {
		return fmt.Errorf("channel %q was not found or is inaccessible to the bot", id)
	}
	if ch.GuildID != guildID {
		return fmt.Errorf("channel %q does not belong to this server", id)
	}
	if ch.Type != discordgo.ChannelTypeGuildText && ch.Type != discordgo.ChannelTypeGuildNews {
		return fmt.Errorf("channel %q must be a text or announcement channel", id)
	}
	return nil
}
