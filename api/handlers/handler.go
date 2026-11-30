package handlers

import (
	"encoding/json"
	"net/http"
	"perfectOddsBot/api/auth"

	"github.com/bwmarrin/discordgo"
	"gorm.io/gorm"
)

type Handler struct {
	Session *discordgo.Session
	DB      *gorm.DB
	Auth    *auth.Manager
	BaseURL string
}

func New(s *discordgo.Session, db *gorm.DB, authMgr *auth.Manager, baseURL string) *Handler {
	return &Handler{
		Session: s,
		DB:      db,
		Auth:    authMgr,
		BaseURL: baseURL,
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
