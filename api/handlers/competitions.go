package handlers

import (
	"errors"
	"net/http"
	"perfectOddsBot/api/auth"
	"perfectOddsBot/models"
	"perfectOddsBot/services/common"
	"perfectOddsBot/services/competitionService"
	"strconv"
	"strings"
	"time"

	"github.com/bwmarrin/discordgo"
	"gorm.io/gorm"
)

type competitionLeaderDTO struct {
	DiscordID string  `json:"discordId"`
	Username  string  `json:"username"`
	Points    float64 `json:"points"`
}

type pointsCompetitionDTO struct {
	ID                       uint                         `json:"id"`
	GuildID                  string                       `json:"guildId"`
	Name                     string                       `json:"name"`
	ChannelID                string                       `json:"channelId"`
	StartsAt                 time.Time                    `json:"startsAt"`
	EndsAt                   time.Time                    `json:"endsAt"`
	TiebreakMode             string                       `json:"tiebreakMode"`
	ResetOnStart             bool                         `json:"resetOnStart"`
	ResetOnEnd               bool                         `json:"resetOnEnd"`
	WinnerRoleID             *string                      `json:"winnerRoleId"`
	WinnerRoleName           string                       `json:"winnerRoleName"`
	RemoveRoleFromPrevWinner bool                         `json:"removeRoleFromPrevWinner"`
	Status                   string                       `json:"status"`
	IsLegacy                 bool                         `json:"isLegacy"`
	PeriodLabel              string                       `json:"periodLabel"`
	WinnerDiscordID          *string                      `json:"winnerDiscordId"`
	WinnerDiscordIDs         []string                     `json:"winnerDiscordIds"`
	WinnerNames              []string                     `json:"winnerNames"`
	WinnerNameFallback       string                       `json:"winnerNameFallback"`
	WinnerPoints             float64                      `json:"winnerPoints"`
	Notes                    string                       `json:"notes"`
	FinalStandings           []models.CompetitionStanding `json:"finalStandings"`
	Awards                   []models.CompetitionAward    `json:"awards"`
	CompletedAt              *time.Time                   `json:"completedAt"`
	CurrentLeader            *competitionLeaderDTO        `json:"currentLeader,omitempty"`
}

func competitionToDTO(db *gorm.DB, s *discordgo.Session, comp models.PointsCompetition) pointsCompetitionDTO {
	winnerIDs := comp.WinnerDiscordIDsSlice()
	winnerNames := make([]string, 0, len(winnerIDs))
	for _, id := range winnerIDs {
		name := ""
		if db != nil {
			name = common.GetUsernameWithDB(db, s, comp.GuildID, id)
		}
		if strings.TrimSpace(name) == "" {
			name = comp.WinnerNameFallback
		}
		if strings.TrimSpace(name) == "" {
			name = id
		}
		winnerNames = append(winnerNames, name)
	}
	if len(winnerNames) == 0 && strings.TrimSpace(comp.WinnerNameFallback) != "" {
		winnerNames = append(winnerNames, strings.TrimSpace(comp.WinnerNameFallback))
	}

	return pointsCompetitionDTO{
		ID:                       comp.ID,
		GuildID:                  comp.GuildID,
		Name:                     comp.Name,
		ChannelID:                comp.ChannelID,
		StartsAt:                 comp.StartsAt,
		EndsAt:                   comp.EndsAt,
		TiebreakMode:             comp.TiebreakMode,
		ResetOnStart:             comp.ResetOnStart,
		ResetOnEnd:               comp.ResetOnEnd,
		WinnerRoleID:             comp.WinnerRoleID,
		WinnerRoleName:           comp.WinnerRoleName,
		RemoveRoleFromPrevWinner: comp.RemoveRoleFromPrevWinner,
		Status:                   comp.Status,
		IsLegacy:                 comp.IsLegacy,
		PeriodLabel:              comp.PeriodLabel,
		WinnerDiscordID:          comp.WinnerDiscordID,
		WinnerDiscordIDs:         winnerIDs,
		WinnerNames:              winnerNames,
		WinnerNameFallback:       comp.WinnerNameFallback,
		WinnerPoints:             comp.WinnerPoints,
		Notes:                    comp.Notes,
		FinalStandings:           comp.FinalStandingsSlice(),
		Awards:                   comp.AwardsSlice(),
		CompletedAt:              comp.CompletedAt,
	}
}

func (h *Handler) HandleGetGuildRoles(w http.ResponseWriter, r *http.Request) {
	gCtx := auth.GetGuildCtx(r)
	guildID := gCtx.Guild.GuildID

	insp, err := competitionService.InspectGuildRoles(h.Session, guildID)
	if err != nil {
		writeError(w, http.StatusBadGateway, "Failed to load Discord roles: "+err.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"botHasManageRoles":  insp.BotHasManageRoles,
		"botHighestPosition": insp.BotHighestPosition,
		"botRoleName":        insp.BotRoleName,
		"setupInstructions":  insp.SetupInstructions,
		"roles":              insp.Roles,
		"channels":           h.fetchGuildTextChannels(guildID),
	})
}

func (h *Handler) HandleGetCompetitions(w http.ResponseWriter, r *http.Request) {
	gCtx := auth.GetGuildCtx(r)
	guildID := gCtx.Guild.GuildID

	var active *pointsCompetitionDTO
	var activeRow models.PointsCompetition
	if err := h.DB.Where("guild_id = ? AND is_legacy = ? AND status IN ?",
		guildID, false, []string{models.CompetitionStatusActive, models.CompetitionStatusCompleting}).
		Order("id DESC").
		First(&activeRow).Error; err == nil {
		dto := competitionToDTO(h.DB, h.Session, activeRow)
		var leader models.User
		if uErr := h.DB.Where("guild_id = ? AND deleted_at IS NULL", guildID).
			Order("points DESC, id ASC").
			First(&leader).Error; uErr == nil && leader.ID > 0 {
			name := leader.DiscordID
			if leader.Username != nil && strings.TrimSpace(*leader.Username) != "" {
				name = strings.TrimSpace(*leader.Username)
			}
			dto.CurrentLeader = &competitionLeaderDTO{
				DiscordID: leader.DiscordID,
				Username:  name,
				Points:    leader.Points,
			}
		}
		active = &dto
	}

	var historyRows []models.PointsCompetition
	h.DB.Where("guild_id = ? AND status = ?", guildID, models.CompetitionStatusCompleted).
		Order("COALESCE(completed_at, created_at) DESC, id DESC").
		Limit(50).
		Find(&historyRows)

	history := make([]pointsCompetitionDTO, 0, len(historyRows))
	for _, row := range historyRows {
		history = append(history, competitionToDTO(h.DB, h.Session, row))
	}

	hof := competitionService.BuildHallOfFame(h.DB, h.Session, guildID, historyRows)
	openBetsCount := competitionService.CountOpenBets(h.DB, guildID)

	startingPts := gCtx.Guild.StartingPoints
	if startingPts <= 0 {
		startingPts = 1000
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"active":           active,
		"history":          history,
		"hallOfFame":       hof,
		"openBetsCount":    openBetsCount,
		"startingPoints":   startingPts,
		"defaultChannelId": strings.TrimSpace(gCtx.Guild.BetChannelID),
	})
}

func (h *Handler) HandleStartCompetition(w http.ResponseWriter, r *http.Request) {
	gCtx := auth.GetGuildCtx(r)
	guildID := gCtx.Guild.GuildID

	var body struct {
		Name                     string `json:"name"`
		EndsAt                   string `json:"endsAt"`
		TiebreakMode             string `json:"tiebreakMode"`
		ChannelID                string `json:"channelId"`
		ResetOnStart             bool   `json:"resetOnStart"`
		ResetOnEnd               bool   `json:"resetOnEnd"`
		WinnerRoleID             string `json:"winnerRoleId"`
		RemoveRoleFromPrevWinner *bool  `json:"removeRoleFromPrevWinner"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}

	if err := h.validateGuildChannel(guildID, body.ChannelID); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	endsAt, err := competitionService.ParseCompetitionEndDate(body.EndsAt, time.Now().UTC())
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	removePrev := true
	if body.RemoveRoleFromPrevWinner != nil {
		removePrev = *body.RemoveRoleFromPrevWinner
	}

	actorName := gCtx.Session.DisplayName
	if strings.TrimSpace(actorName) == "" {
		actorName = gCtx.Session.Username
	}

	comp, openBetsCount, err := competitionService.StartCompetition(h.Session, h.DB, competitionService.StartParams{
		GuildID:                  guildID,
		Name:                     body.Name,
		ChannelID:                body.ChannelID,
		StartedByDiscordID:       gCtx.Session.UserID,
		StartedByName:            actorName,
		EndsAt:                   endsAt,
		TiebreakMode:             body.TiebreakMode,
		ResetOnStart:             body.ResetOnStart,
		ResetOnEnd:               body.ResetOnEnd,
		WinnerRoleID:             body.WinnerRoleID,
		RemoveRoleFromPrevWinner: removePrev,
	})
	if err != nil {
		if errors.Is(err, competitionService.ErrActiveCompetitionExists) {
			writeError(w, http.StatusConflict, err.Error())
			return
		}
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	writeJSON(w, http.StatusCreated, map[string]interface{}{
		"competition":   competitionToDTO(h.DB, h.Session, *comp),
		"openBetsCount": openBetsCount,
	})
}

func (h *Handler) HandleAddLegacyCompetition(w http.ResponseWriter, r *http.Request) {
	gCtx := auth.GetGuildCtx(r)
	guildID := gCtx.Guild.GuildID

	var body struct {
		Name               string  `json:"name"`
		PeriodLabel        string  `json:"periodLabel"`
		CompletedAt        string  `json:"completedAt"`
		WinnerDiscordID    string  `json:"winnerDiscordId"`
		WinnerNameFallback string  `json:"winnerNameFallback"`
		WinnerPoints       float64 `json:"winnerPoints"`
		Notes              string  `json:"notes"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}

	completedAt, err := competitionService.ParseLegacyEndDate(body.CompletedAt)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	actorName := gCtx.Session.DisplayName
	if strings.TrimSpace(actorName) == "" {
		actorName = gCtx.Session.Username
	}

	comp, err := competitionService.AddLegacyWinner(h.DB, h.Session, competitionService.LegacyWinnerParams{
		GuildID:            guildID,
		ActorDiscordID:     gCtx.Session.UserID,
		ActorName:          actorName,
		Name:               body.Name,
		PeriodLabel:        body.PeriodLabel,
		CompletedAt:        completedAt,
		WinnerDiscordID:    body.WinnerDiscordID,
		WinnerNameFallback: body.WinnerNameFallback,
		WinnerPoints:       body.WinnerPoints,
		Notes:              body.Notes,
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	writeJSON(w, http.StatusCreated, map[string]interface{}{
		"competition": competitionToDTO(h.DB, h.Session, *comp),
	})
}

func (h *Handler) HandleUpdateLegacyCompetition(w http.ResponseWriter, r *http.Request) {
	gCtx := auth.GetGuildCtx(r)
	guildID := gCtx.Guild.GuildID

	compID, err := strconv.ParseUint(r.PathValue("compId"), 10, 64)
	if err != nil || compID == 0 {
		writeError(w, http.StatusBadRequest, "Invalid competition id")
		return
	}

	var body struct {
		Name               string  `json:"name"`
		PeriodLabel        string  `json:"periodLabel"`
		CompletedAt        string  `json:"completedAt"`
		WinnerDiscordID    string  `json:"winnerDiscordId"`
		WinnerNameFallback string  `json:"winnerNameFallback"`
		WinnerPoints       float64 `json:"winnerPoints"`
		Notes              string  `json:"notes"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}

	completedAt, err := competitionService.ParseLegacyEndDate(body.CompletedAt)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	actorName := gCtx.Session.DisplayName
	if strings.TrimSpace(actorName) == "" {
		actorName = gCtx.Session.Username
	}

	comp, err := competitionService.UpdateLegacyWinner(h.DB, h.Session, guildID, uint(compID), competitionService.LegacyWinnerParams{
		GuildID:            guildID,
		ActorDiscordID:     gCtx.Session.UserID,
		ActorName:          actorName,
		Name:               body.Name,
		PeriodLabel:        body.PeriodLabel,
		CompletedAt:        completedAt,
		WinnerDiscordID:    body.WinnerDiscordID,
		WinnerNameFallback: body.WinnerNameFallback,
		WinnerPoints:       body.WinnerPoints,
		Notes:              body.Notes,
	})
	if err != nil {
		if errors.Is(err, competitionService.ErrCompetitionNotFound) {
			writeError(w, http.StatusNotFound, err.Error())
			return
		}
		if errors.Is(err, competitionService.ErrNotLegacyCompetition) {
			writeError(w, http.StatusForbidden, err.Error())
			return
		}
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"competition": competitionToDTO(h.DB, h.Session, *comp),
	})
}

func (h *Handler) HandleEndCompetition(w http.ResponseWriter, r *http.Request) {
	gCtx := auth.GetGuildCtx(r)
	guildID := gCtx.Guild.GuildID

	compID, err := strconv.ParseUint(r.PathValue("compId"), 10, 64)
	if err != nil || compID == 0 {
		writeError(w, http.StatusBadRequest, "Invalid competition id")
		return
	}

	var existing models.PointsCompetition
	if err := h.DB.Where("id = ? AND guild_id = ?", compID, guildID).First(&existing).Error; err != nil {
		writeError(w, http.StatusNotFound, "Competition not found")
		return
	}

	comp, err := competitionService.CompleteCompetition(h.Session, h.DB, uint(compID), gCtx.Session.UserID)
	if err != nil {
		if errors.Is(err, competitionService.ErrCompetitionNotActive) {
			writeError(w, http.StatusConflict, err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"competition": competitionToDTO(h.DB, h.Session, *comp),
	})
}

func (h *Handler) HandleDeleteOrCancelCompetition(w http.ResponseWriter, r *http.Request) {
	gCtx := auth.GetGuildCtx(r)
	guildID := gCtx.Guild.GuildID

	compID, err := strconv.ParseUint(r.PathValue("compId"), 10, 64)
	if err != nil || compID == 0 {
		writeError(w, http.StatusBadRequest, "Invalid competition id")
		return
	}

	var existing models.PointsCompetition
	if err := h.DB.Where("id = ? AND guild_id = ?", compID, guildID).First(&existing).Error; err != nil {
		writeError(w, http.StatusNotFound, "Competition not found")
		return
	}

	if existing.IsLegacy {
		if err := competitionService.DeleteLegacyWinner(h.DB, guildID, uint(compID)); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]interface{}{"ok": true, "deleted": true})
		return
	}

	if existing.Status == models.CompetitionStatusActive {
		comp, err := competitionService.CancelCompetition(h.DB, guildID, uint(compID))
		if err != nil {
			writeError(w, http.StatusConflict, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]interface{}{
			"ok":          true,
			"cancelled":   true,
			"competition": competitionToDTO(h.DB, h.Session, *comp),
		})
		return
	}

	writeError(w, http.StatusBadRequest, "Completed bot-tracked competitions are read-only history and cannot be deleted")
}
