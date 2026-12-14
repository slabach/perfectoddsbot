package handlers

import (
	"net/http"
	"perfectOddsBot/api/auth"
	"perfectOddsBot/services/bracketService"
	"strconv"
	"strings"

	"gorm.io/gorm"
)

func parseUintPathParam(r *http.Request, name string) (uint, bool) {
	v, err := strconv.ParseUint(r.PathValue(name), 10, 64)
	if err != nil || v == 0 {
		return 0, false
	}
	return uint(v), true
}

func writeBracketServiceError(w http.ResponseWriter, err error) {
	msg := err.Error()
	lower := strings.ToLower(msg)
	switch {
	case strings.Contains(lower, "require perfectodds pro") || strings.Contains(lower, "requires perfectodds pro") || strings.Contains(lower, "only server admins"):
		writeError(w, http.StatusForbidden, msg)
	case strings.Contains(lower, "not found"):
		writeError(w, http.StatusNotFound, msg)
	default:
		writeError(w, http.StatusBadRequest, msg)
	}
}

func (h *Handler) HandleListBrackets(w http.ResponseWriter, r *http.Request) {
	gCtx := auth.GetGuildCtx(r)
	brackets, err := bracketService.ListGuildBrackets(h.DB, gCtx.Guild.GuildID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to list brackets")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"brackets": brackets,
	})
}

func (h *Handler) HandleCreateBracket(w http.ResponseWriter, r *http.Request) {
	gCtx := auth.GetGuildCtx(r)
	var req bracketService.CreateBracketRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}
	if strings.TrimSpace(req.ChannelID) != "" {
		if err := h.validateGuildChannel(gCtx.Guild.GuildID, req.ChannelID); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
	}

	detail, err := bracketService.CreateBracket(h.Session, h.DB, gCtx.Guild, gCtx.Session.UserID, gCtx.Session.Username, req)
	if err != nil {
		writeBracketServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, detail)
}

func (h *Handler) HandleGetBracket(w http.ResponseWriter, r *http.Request) {
	gCtx := auth.GetGuildCtx(r)
	bracketID, ok := parseUintPathParam(r, "bracketId")
	if !ok {
		writeError(w, http.StatusBadRequest, "Invalid bracket ID")
		return
	}
	detail, err := bracketService.GetBracketDetail(h.DB, gCtx.Guild.GuildID, bracketID, gCtx.Session.UserID)
	if err != nil {
		if err == gorm.ErrRecordNotFound || strings.Contains(strings.ToLower(err.Error()), "not found") {
			writeError(w, http.StatusNotFound, "Bracket not found")
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, detail)
}

func (h *Handler) HandleStartBracket(w http.ResponseWriter, r *http.Request) {
	gCtx := auth.GetGuildCtx(r)
	bracketID, ok := parseUintPathParam(r, "bracketId")
	if !ok {
		writeError(w, http.StatusBadRequest, "Invalid bracket ID")
		return
	}
	detail, err := bracketService.StartBracketRound1(h.Session, h.DB, gCtx.Guild, bracketID)
	if err != nil {
		writeBracketServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, detail)
}

func (h *Handler) HandleVoteBracketMatch(w http.ResponseWriter, r *http.Request) {
	gCtx := auth.GetGuildCtx(r)
	bracketID, ok1 := parseUintPathParam(r, "bracketId")
	matchID, ok2 := parseUintPathParam(r, "matchId")
	if !ok1 || !ok2 {
		writeError(w, http.StatusBadRequest, "Invalid bracket or match ID")
		return
	}
	var body struct {
		Choice int `json:"choice"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}
	if _, err := bracketService.CastMatchVote(h.Session, h.DB, gCtx.Guild, bracketID, matchID, gCtx.Session.UserID, body.Choice); err != nil {
		writeBracketServiceError(w, err)
		return
	}
	detail, err := bracketService.GetBracketDetail(h.DB, gCtx.Guild.GuildID, bracketID, gCtx.Session.UserID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, detail)
}

func (h *Handler) HandleAdvanceBracketMatch(w http.ResponseWriter, r *http.Request) {
	gCtx := auth.GetGuildCtx(r)
	bracketID, ok1 := parseUintPathParam(r, "bracketId")
	matchID, ok2 := parseUintPathParam(r, "matchId")
	if !ok1 || !ok2 {
		writeError(w, http.StatusBadRequest, "Invalid bracket or match ID")
		return
	}
	var body struct {
		WinnerEntrantID uint `json:"winnerEntrantId"`
	}
	if err := decodeJSON(r, &body); err != nil || body.WinnerEntrantID == 0 {
		writeError(w, http.StatusBadRequest, "winnerEntrantId is required")
		return
	}
	detail, err := bracketService.AdvanceMatchWinner(h.Session, h.DB, gCtx.Guild, bracketID, matchID, body.WinnerEntrantID, gCtx.Session.UserID, gCtx.Session.Username)
	if err != nil {
		writeBracketServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, detail)
}

func (h *Handler) HandleCloseBracketRound(w http.ResponseWriter, r *http.Request) {
	gCtx := auth.GetGuildCtx(r)
	bracketID, ok := parseUintPathParam(r, "bracketId")
	if !ok {
		writeError(w, http.StatusBadRequest, "Invalid bracket ID")
		return
	}
	detail, err := bracketService.CloseShowdownRound(h.Session, h.DB, gCtx.Guild, bracketID, gCtx.Session.UserID, gCtx.Session.Username)
	if err != nil {
		writeBracketServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, detail)
}

func (h *Handler) HandleGetBracketMatchSportsLines(w http.ResponseWriter, r *http.Request) {
	gCtx := auth.GetGuildCtx(r)
	bracketID, ok1 := parseUintPathParam(r, "bracketId")
	matchID, ok2 := parseUintPathParam(r, "matchId")
	if !ok1 || !ok2 {
		writeError(w, http.StatusBadRequest, "Invalid bracket or match ID")
		return
	}
	preview, err := bracketService.GetSportsMatchLinePreview(h.DB, gCtx.Guild, bracketID, matchID)
	if err != nil {
		writeBracketServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, preview)
}

func (h *Handler) HandleOpenBracketMatchBet(w http.ResponseWriter, r *http.Request) {
	gCtx := auth.GetGuildCtx(r)
	bracketID, ok1 := parseUintPathParam(r, "bracketId")
	matchID, ok2 := parseUintPathParam(r, "matchId")
	if !ok1 || !ok2 {
		writeError(w, http.StatusBadRequest, "Invalid bracket or match ID")
		return
	}
	var body struct {
		Odds1      int    `json:"odds1"`
		Odds2      int    `json:"odds2"`
		OddsPreset string `json:"oddsPreset"`
		BetType    string `json:"betType"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}
	detail, err := bracketService.OpenMatchupBet(h.Session, h.DB, gCtx.Guild, bracketID, matchID, body.Odds1, body.Odds2, body.OddsPreset, body.BetType, gCtx.Mutual.IsAdmin, gCtx.Session.UserID, gCtx.Session.Username)
	if err != nil {
		writeBracketServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, detail)
}

func (h *Handler) HandleListSportsBracketTemplates(w http.ResponseWriter, r *http.Request) {
	gCtx := auth.GetGuildCtx(r)
	if !gCtx.Guild.HasPremiumAccess() {
		writeJSON(w, http.StatusOK, map[string]any{
			"specs":       bracketService.SupportedSportsBracketSpecs(),
			"templates":   []any{},
			"requiresPro": true,
		})
		return
	}
	force := r.URL.Query().Get("refresh") == "1" && gCtx.Mutual.IsAdmin
	syncErrors := bracketService.DiscoverUpcomingSportsBrackets(h.Session, h.DB, force)
	templates, err := bracketService.ListSportsBracketTemplates(h.DB, false)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to list sports bracket templates")
		return
	}
	resp := map[string]any{
		"specs":       bracketService.SupportedSportsBracketSpecs(),
		"templates":   templates,
		"requiresPro": false,
	}
	if force && len(syncErrors) > 0 {
		resp["syncErrors"] = syncErrors
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *Handler) HandleLaunchSportsBracket(w http.ResponseWriter, r *http.Request) {
	gCtx := auth.GetGuildCtx(r)
	var req bracketService.LaunchSportsBracketRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}
	if strings.TrimSpace(req.ChannelID) != "" {
		if err := h.validateGuildChannel(gCtx.Guild.GuildID, req.ChannelID); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	detail, err := bracketService.LaunchSportsBracketForGuild(h.Session, h.DB, gCtx.Guild, gCtx.Session.UserID, gCtx.Session.Username, req)
	if err != nil {
		writeBracketServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, detail)
}

func (h *Handler) HandleOpenBracketRoundBets(w http.ResponseWriter, r *http.Request) {
	gCtx := auth.GetGuildCtx(r)
	bracketID, ok := parseUintPathParam(r, "bracketId")
	round, err := strconv.Atoi(r.PathValue("round"))
	if !ok || err != nil || round < 1 || round > 6 {
		writeError(w, http.StatusBadRequest, "Invalid bracket ID or round")
		return
	}
	var body struct {
		OddsPreset string `json:"oddsPreset"`
		BetType    string `json:"betType"`
	}
	_ = decodeJSON(r, &body)
	opened, detail, bErr := bracketService.OpenRoundMatchupBets(h.Session, h.DB, gCtx.Guild, bracketID, round, body.OddsPreset, body.BetType, gCtx.Session.UserID, gCtx.Session.Username)
	if bErr != nil {
		writeBracketServiceError(w, bErr)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"opened": opened,
		"detail": detail,
	})
}

func (h *Handler) HandleOpenBracketFutures(w http.ResponseWriter, r *http.Request) {
	gCtx := auth.GetGuildCtx(r)
	bracketID, ok := parseUintPathParam(r, "bracketId")
	if !ok {
		writeError(w, http.StatusBadRequest, "Invalid bracket ID")
		return
	}
	var body struct {
		OddsPreset string       `json:"oddsPreset"`
		CustomOdds map[uint]int `json:"customOdds"`
	}
	_ = decodeJSON(r, &body)
	detail, err := bracketService.OpenFuturesBet(h.Session, h.DB, gCtx.Guild, bracketID, body.OddsPreset, body.CustomOdds, gCtx.Session.UserID, gCtx.Session.Username)
	if err != nil {
		writeBracketServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, detail)
}

func (h *Handler) HandleSubmitBracketChallenge(w http.ResponseWriter, r *http.Request) {
	gCtx := auth.GetGuildCtx(r)
	bracketID, ok := parseUintPathParam(r, "bracketId")
	if !ok {
		writeError(w, http.StatusBadRequest, "Invalid bracket ID")
		return
	}
	var body struct {
		Picks map[string]uint `json:"picks"`
	}
	if err := decodeJSON(r, &body); err != nil || len(body.Picks) == 0 {
		writeError(w, http.StatusBadRequest, "picks map is required")
		return
	}
	detail, err := bracketService.SubmitChallengePicks(h.DB, gCtx.Guild, bracketID, gCtx.Session.UserID, gCtx.Session.Username, body.Picks)
	if err != nil {
		writeBracketServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, detail)
}

func (h *Handler) HandleDeleteBracket(w http.ResponseWriter, r *http.Request) {
	gCtx := auth.GetGuildCtx(r)
	bracketID, ok := parseUintPathParam(r, "bracketId")
	if !ok {
		writeError(w, http.StatusBadRequest, "Invalid bracket ID")
		return
	}
	if err := bracketService.DeleteOrCancelBracket(h.Session, h.DB, gCtx.Guild, bracketID); err != nil {
		writeBracketServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}
