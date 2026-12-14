package handlers

import (
	"net/http"
	"perfectOddsBot/models"
	"perfectOddsBot/services/bracketService"
)

func (h *Handler) HandleBotAdminListSportsBrackets(w http.ResponseWriter, r *http.Request) {
	bracketService.DiscoverUpcomingSportsBrackets(h.Session, h.DB, false)
	templates, err := bracketService.ListSportsBracketTemplates(h.DB, true)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to list sports bracket templates")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"specs":     bracketService.SupportedSportsBracketSpecs(),
		"templates": templates,
	})
}

func (h *Handler) HandleBotAdminSyncSportsBracket(w http.ResponseWriter, r *http.Request) {
	var body struct {
		SportKey   string `json:"sportKey"`
		SeasonYear int    `json:"seasonYear"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}
	tmpl, err := bracketService.SyncSportsBracketFromESPN(h.Session, h.DB, body.SportKey, body.SeasonYear)
	if err != nil {
		writeBracketServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, bracketService.BuildTemplateDTO(h.DB, tmpl, true))
}

func (h *Handler) HandleBotAdminSeedDemoSportsBracket(w http.ResponseWriter, r *http.Request) {
	var body struct {
		SportKey   string `json:"sportKey"`
		SeasonYear int    `json:"seasonYear"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}
	tmpl, err := bracketService.SeedDemoSportsTemplate(h.Session, h.DB, body.SportKey, body.SeasonYear)
	if err != nil {
		writeBracketServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, bracketService.BuildTemplateDTO(h.DB, tmpl, true))
}

func (h *Handler) HandleBotAdminUpdateSportsBracketMatch(w http.ResponseWriter, r *http.Request) {
	templateID, ok := parseUintPathParam(r, "templateId")
	if !ok {
		writeError(w, http.StatusBadRequest, "Invalid template ID")
		return
	}
	var body struct {
		Round        int    `json:"round"`
		MatchNumber  int    `json:"matchNumber"`
		WinnerSide   int    `json:"winnerSide"`
		SeriesWins1  int    `json:"seriesWins1"`
		SeriesWins2  int    `json:"seriesWins2"`
		ResolvedSlot int    `json:"resolvedSlot"`
		ResolvedName string `json:"resolvedName"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}
	tmpl, err := bracketService.BotAdminUpdateTemplateMatch(
		h.Session,
		h.DB,
		templateID,
		body.Round,
		body.MatchNumber,
		body.WinnerSide,
		body.SeriesWins1,
		body.SeriesWins2,
		body.ResolvedSlot,
		body.ResolvedName,
	)
	if err != nil {
		writeBracketServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, bracketService.BuildTemplateDTO(h.DB, tmpl, true))
}

func (h *Handler) HandleBotAdminDeleteSportsBracket(w http.ResponseWriter, r *http.Request) {
	templateID, ok := parseUintPathParam(r, "templateId")
	if !ok {
		writeError(w, http.StatusBadRequest, "Invalid template ID")
		return
	}
	if err := h.DB.Delete(&models.SportsBracketTemplate{}, templateID).Error; err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to delete template")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}
