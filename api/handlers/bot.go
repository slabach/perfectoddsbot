package handlers

import (
	"errors"
	"fmt"
	"math"
	"net/http"
	"perfectOddsBot/api/auth"
	"perfectOddsBot/models"
	"perfectOddsBot/services/betService"
	"perfectOddsBot/services/common"
	"perfectOddsBot/services/messageService"
	"perfectOddsBot/services/watchlistService"
	"strconv"
	"strings"
	"time"

	"github.com/bwmarrin/discordgo"
	"gorm.io/gorm"
)

func (h *Handler) HandleGuildLeaderboard(w http.ResponseWriter, r *http.Request) {
	gCtx := auth.GetGuildCtx(r)
	guildID := gCtx.Guild.GuildID

	var users []models.User
	h.DB.Where("guild_id = ?", guildID).Order("points DESC").Limit(100).Find(&users)

	type leaderRow struct {
		Rank            int     `json:"rank"`
		DiscordID       string  `json:"discordId"`
		Username        string  `json:"username"`
		Points          float64 `json:"points"`
		TotalBetsWon    int     `json:"totalBetsWon"`
		TotalBetsLost   int     `json:"totalBetsLost"`
		TotalPointsWon  float64 `json:"totalPointsWon"`
		TotalPointsLost float64 `json:"totalPointsLost"`
		TotalCardsDrawn int     `json:"totalCardsDrawn"`
		IsCurrentUser   bool    `json:"isCurrentUser"`
	}

	rows := make([]leaderRow, 0, len(users))
	var me *leaderRow
	for idx, u := range users {
		name := u.DiscordID
		if u.Username != nil && *u.Username != "" {
			name = *u.Username
		}
		row := leaderRow{
			Rank:            idx + 1,
			DiscordID:       u.DiscordID,
			Username:        name,
			Points:          math.Round(u.Points*10) / 10,
			TotalBetsWon:    u.TotalBetsWon,
			TotalBetsLost:   u.TotalBetsLost,
			TotalPointsWon:  math.Round(u.TotalPointsWon*10) / 10,
			TotalPointsLost: math.Round(u.TotalPointsLost*10) / 10,
			TotalCardsDrawn: u.TotalCardsDrawn,
			IsCurrentUser:   u.DiscordID == gCtx.Session.UserID,
		}
		if row.IsCurrentUser {
			rCopy := row
			me = &rCopy
		}
		rows = append(rows, row)
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"leaderboard": rows,
		"me":          me,
		"pool":        math.Round(gCtx.Guild.Pool*10) / 10,
	})
}

func (h *Handler) HandleGuildBets(w http.ResponseWriter, r *http.Request) {
	gCtx := auth.GetGuildCtx(r)
	guildID := gCtx.Guild.GuildID

	var bets []models.Bet
	h.DB.Where("guild_id = ?", guildID).Order("paid ASC, active DESC, created_at DESC").Limit(50).Find(&bets)

	var currentUser models.User
	h.DB.Where("guild_id = ? AND discord_id = ?", guildID, gCtx.Session.UserID).First(&currentUser)

	type betEntryDTO struct {
		ID     uint `json:"id"`
		Option int  `json:"option"`
		Amount int  `json:"amount"`
	}
	type betDTO struct {
		ID              uint          `json:"id"`
		Description     string        `json:"description"`
		Option1         string        `json:"option1"`
		Option2         string        `json:"option2"`
		Odds1           int           `json:"odds1"`
		Odds2           int           `json:"odds2"`
		Active          bool          `json:"active"`
		Paid            bool          `json:"paid"`
		BetsOption1     int           `json:"betsOption1"`
		BetsOption2     int           `json:"betsOption2"`
		WatchlistItemID *uint         `json:"watchlistItemId"`
		RatingOverUnder *float64      `json:"ratingOverUnder"`
		CfbdID          *string       `json:"cfbdId"`
		EspnID          *string       `json:"espnId"`
		ClosesAt        *time.Time    `json:"closesAt"`
		CreatedAt       time.Time     `json:"createdAt"`
		MyEntries       []betEntryDTO `json:"myEntries"`
	}

	outBets := make([]betDTO, 0, len(bets))
	for _, b := range bets {
		var myEntries []betEntryDTO
		if currentUser.ID > 0 {
			var entries []models.BetEntry
			h.DB.Where("bet_id = ? AND user_id = ?", b.ID, currentUser.ID).Find(&entries)
			for _, e := range entries {
				myEntries = append(myEntries, betEntryDTO{ID: e.ID, Option: e.Option, Amount: e.Amount})
			}
		}
		if myEntries == nil {
			myEntries = []betEntryDTO{}
		}
		outBets = append(outBets, betDTO{
			ID:              b.ID,
			Description:     b.Description,
			Option1:         b.Option1,
			Option2:         b.Option2,
			Odds1:           b.Odds1,
			Odds2:           b.Odds2,
			Active:          b.Active,
			Paid:            b.Paid,
			BetsOption1:     b.BetsOption1,
			BetsOption2:     b.BetsOption2,
			WatchlistItemID: b.WatchlistItemID,
			RatingOverUnder: b.RatingOverUnder,
			CfbdID:          b.CfbdID,
			EspnID:          b.EspnID,
			ClosesAt:        b.GameStartDate,
			CreatedAt:       b.CreatedAt,
			MyEntries:       myEntries,
		})
	}

	var spinPools []models.WatchlistSpinPool
	h.DB.Preload("Wagers").Where("guild_id = ?", guildID).Order("resolved ASC, created_at DESC").Limit(10).Find(&spinPools)

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"bets":       outBets,
		"spinPools":  spinPools,
		"userPoints": math.Round(currentUser.Points*10) / 10,
	})
}

func (h *Handler) HandleCreateWebBet(w http.ResponseWriter, r *http.Request) {
	gCtx := auth.GetGuildCtx(r)
	var body struct {
		Description string `json:"description"`
		Option1     string `json:"option1"`
		Option2     string `json:"option2"`
		Odds1       int    `json:"odds1"`
		Odds2       int    `json:"odds2"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}
	body.Description = strings.TrimSpace(body.Description)
	body.Option1 = strings.TrimSpace(body.Option1)
	body.Option2 = strings.TrimSpace(body.Option2)
	if body.Description == "" || body.Option1 == "" || body.Option2 == "" {
		writeError(w, http.StatusBadRequest, "Description, option1, and option2 are required")
		return
	}
	if body.Odds1 == 0 {
		body.Odds1 = -110
	}
	if body.Odds2 == 0 {
		body.Odds2 = -110
	}

	channelID := gCtx.Guild.BetChannelID
	if channelID == "" {
		channelID = gCtx.Guild.WatchlistChannelID
	}

	bet := models.Bet{
		Description:  body.Description,
		Option1:      body.Option1,
		Option2:      body.Option2,
		Odds1:        body.Odds1,
		Odds2:        body.Odds2,
		Active:       true,
		GuildID:      gCtx.Guild.GuildID,
		ChannelID:    channelID,
		AdminCreated: true,
	}
	if err := h.DB.Create(&bet).Error; err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	if h.Session != nil && channelID != "" {
		embed := &discordgo.MessageEmbed{
			Title:       "📢 New Bet Created",
			Description: bet.Description,
			Fields: []*discordgo.MessageEmbedField{
				{Name: fmt.Sprintf("1️⃣ %s", bet.Option1), Value: fmt.Sprintf("Odds: %s", common.FormatOdds(float64(bet.Odds1)))},
				{Name: fmt.Sprintf("2️⃣ %s", bet.Option2), Value: fmt.Sprintf("Odds: %s", common.FormatOdds(float64(bet.Odds2)))},
			},
			Color: 0xff7346,
		}
		var buttons []discordgo.MessageComponent
		for _, b := range messageService.GetBetButtons(bet.Option1, bet.Option2, bet.ID) {
			buttons = append(buttons, b)
		}
		buttons = append(buttons, messageService.GetLockButton(bet.ID), messageService.GetResolveButton(bet.ID))

		if msg, sendErr := h.Session.ChannelMessageSendComplex(channelID, &discordgo.MessageSend{
			Embeds:     []*discordgo.MessageEmbed{embed},
			Components: []discordgo.MessageComponent{discordgo.ActionsRow{Components: buttons}},
		}); sendErr == nil && msg != nil {
			msgID := msg.ID
			bet.MessageID = &msgID
			h.DB.Save(&bet)
		}
	}

	watchlistService.LogActivity(h.DB, gCtx.Guild.GuildID, nil, gCtx.Session.UserID, gCtx.Session.DisplayName,
		models.ActivityCategoryBet, "create_bet", bet.Description, "Created from web console")

	writeJSON(w, http.StatusCreated, map[string]interface{}{"bet": bet})
}

func (h *Handler) HandleCreateRatingOUBet(w http.ResponseWriter, r *http.Request) {
	gCtx := auth.GetGuildCtx(r)
	var body struct {
		ItemID       uint     `json:"itemId"`
		Line         *float64 `json:"line"`
		OddsOver     int      `json:"oddsOver"`
		OddsUnder    int      `json:"oddsUnder"`
		CloseInHours float64  `json:"closeInHours"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}
	if body.ItemID == 0 {
		writeError(w, http.StatusBadRequest, "Select a watchlist title first")
		return
	}
	if body.CloseInHours < 0.5 || body.CloseInHours > 720 {
		writeError(w, http.StatusBadRequest, "Choose how long until betting auto-closes (between 0.5 and 720 hours)")
		return
	}

	var item models.WatchlistItem
	if err := h.DB.Preload("List").Where("id = ? AND guild_id = ?", body.ItemID, gCtx.Guild.GuildID).First(&item).Error; err != nil {
		writeError(w, http.StatusNotFound, "Watchlist title not found")
		return
	}
	if item.List.IsPersonal {
		writeError(w, http.StatusBadRequest, "Rating bets are only available for shared server watchlists")
		return
	}

	line := math.Round(item.ExternalRating*10) / 10
	if body.Line != nil && *body.Line > 0 {
		line = math.Round((*body.Line)*10) / 10
	}
	if line < 1.0 || line > 10.0 {
		writeError(w, http.StatusBadRequest, "Over/Under line must be between 1.0 and 10.0 (this title has no IMDb/TMDB score yet — enter a line manually)")
		return
	}

	oddsOver := body.OddsOver
	if oddsOver == 0 {
		oddsOver = -110
	}
	oddsUnder := body.OddsUnder
	if oddsUnder == 0 {
		oddsUnder = -110
	}

	sourceLabel := item.ExternalRatingLabel()
	opt1 := fmt.Sprintf("Over %.1f", line)
	opt2 := fmt.Sprintf("Under %.1f", line)
	refSuffix := ""
	if item.ExternalRating > 0 {
		refSuffix = fmt.Sprintf(" (%s: %.1f)", sourceLabel, item.ExternalRating)
	}
	description := fmt.Sprintf("Server Avg Rating for %s — Over or Under %.1f?%s", item.Title, line, refSuffix)

	channelID := gCtx.Guild.BetChannelID
	if channelID == "" {
		channelID = item.List.ChannelID
	}
	if channelID == "" {
		channelID = gCtx.Guild.WatchlistChannelID
	}

	closeAt := time.Now().UTC().Add(time.Duration(body.CloseInHours * float64(time.Hour)))
	itemID := item.ID
	lineCopy := line
	bet := models.Bet{
		Description:     description,
		Option1:         opt1,
		Option2:         opt2,
		Odds1:           oddsOver,
		Odds2:           oddsUnder,
		Active:          true,
		GuildID:         gCtx.Guild.GuildID,
		ChannelID:       channelID,
		GameStartDate:   &closeAt,
		AdminCreated:    true,
		WatchlistItemID: &itemID,
		RatingOverUnder: &lineCopy,
	}
	if err := h.DB.Create(&bet).Error; err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	if h.Session != nil && channelID != "" {
		embed := watchlistService.BuildRatingOUBetEmbed(&item, item.List.Name, line, oddsOver, oddsUnder, &closeAt, false)
		components := watchlistService.GetRatingOUBetComponents(opt1, opt2, bet.ID, false)

		if msg, sendErr := h.Session.ChannelMessageSendComplex(channelID, &discordgo.MessageSend{
			Embeds:     []*discordgo.MessageEmbed{embed},
			Components: components,
		}); sendErr == nil && msg != nil {
			msgID := msg.ID
			bet.MessageID = &msgID
			bet.ChannelID = msg.ChannelID
			h.DB.Save(&bet)
		}
	}

	watchlistService.LogActivity(h.DB, gCtx.Guild.GuildID, &item.ListID, gCtx.Session.UserID, gCtx.Session.DisplayName,
		models.ActivityCategoryBet, "create_rating_bet", item.Title,
		fmt.Sprintf("Opened Rating Over/Under %.1f (%s) bet (#%d, closes in %.1fh)", line, sourceLabel, bet.ID, body.CloseInHours))

	writeJSON(w, http.StatusCreated, map[string]interface{}{
		"bet":      bet,
		"line":     line,
		"closesAt": closeAt,
	})
}

func (h *Handler) HandlePlaceWebBetWager(w http.ResponseWriter, r *http.Request) {
	gCtx := auth.GetGuildCtx(r)
	betID, err := strconv.ParseUint(r.PathValue("betId"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "Invalid bet ID")
		return
	}

	var body struct {
		Option int `json:"option"`
		Amount int `json:"amount"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}
	if (body.Option != 1 && body.Option != 2) || body.Amount < 1 {
		writeError(w, http.StatusBadRequest, "Valid option (1 or 2) and positive whole point amount required")
		return
	}

	var bet models.Bet
	if err := h.DB.Where("id = ? AND guild_id = ?", betID, gCtx.Guild.GuildID).First(&bet).Error; err != nil {
		writeError(w, http.StatusNotFound, "Bet not found")
		return
	}
	if !bet.Active || bet.Paid || (bet.WatchlistItemID != nil && bet.GameStartDate != nil && time.Now().UTC().After(*bet.GameStartDate)) {
		writeError(w, http.StatusBadRequest, "This bet is closed")
		return
	}

	var updatedBalance float64
	err = h.DB.Transaction(func(tx *gorm.DB) error {
		var user models.User
		res := tx.FirstOrCreate(&user, models.User{DiscordID: gCtx.Session.UserID, GuildID: gCtx.Guild.GuildID})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 1 {
			user.Points = gCtx.Guild.StartingPoints
		}
		if user.BetLockoutUntil != nil && time.Now().Before(*user.BetLockoutUntil) {
			return fmt.Errorf("you are currently locked out from betting until %s", user.BetLockoutUntil.Format(time.Kitchen))
		}
		if user.Points < float64(body.Amount) {
			return fmt.Errorf("insufficient points (balance: %.1f)", user.Points)
		}

		user.Points -= float64(body.Amount)
		name := gCtx.Session.DisplayName
		user.Username = &name
		if err := tx.Save(&user).Error; err != nil {
			return err
		}
		updatedBalance = user.Points

		entry := models.BetEntry{
			UserID: user.ID,
			BetID:  bet.ID,
			Option: body.Option,
			Amount: body.Amount,
		}
		if err := tx.Create(&entry).Error; err != nil {
			return err
		}

		if body.Option == 1 {
			bet.BetsOption1++
		} else {
			bet.BetsOption2++
		}
		return tx.Save(&bet).Error
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"ok":         true,
		"userPoints": math.Round(updatedBalance*10) / 10,
	})
}

func (h *Handler) resolveBinaryBet(gCtx *auth.GuildRequestContext, bet *models.Bet, winningOption int, resolutionSummary string) (string, float64, error) {
	totalPayout := 0.0
	var winnersLines, losersLines []string

	err := h.DB.Transaction(func(tx *gorm.DB) error {
		var entries []models.BetEntry
		if err := tx.Where("bet_id = ?", bet.ID).Find(&entries).Error; err != nil {
			return err
		}
		for _, entry := range entries {
			var user models.User
			if err := tx.First(&user, entry.UserID).Error; err != nil {
				continue
			}
			uname := user.DiscordID
			if user.Username != nil && *user.Username != "" {
				uname = *user.Username
			}
			if entry.Option == winningOption {
				payout := common.CalculatePayout(entry.Amount, entry.Option, *bet)
				user.Points += payout
				user.TotalBetsWon++
				user.TotalPointsWon += payout
				totalPayout += payout
				winnersLines = append(winnersLines, fmt.Sprintf("%s — Won **%.1f** pts", uname, payout))
			} else {
				user.TotalBetsLost++
				user.TotalPointsLost += float64(entry.Amount)
				losersLines = append(losersLines, fmt.Sprintf("%s — Lost **%d** pts", uname, entry.Amount))
			}
			if err := tx.Save(&user).Error; err != nil {
				return err
			}
		}
		bet.Active = false
		bet.Paid = true
		return tx.Save(bet).Error
	})
	if err != nil {
		return "", 0, err
	}

	winLabel := bet.Option1
	if winningOption == 2 {
		winLabel = bet.Option2
	}

	if h.Session != nil {
		messageService.CloseBetMessages(h.Session, h.DB, *bet, fmt.Sprintf("🏁 Bet Resolved — Winner: %s", winLabel))
		targetChan := bet.ChannelID
		if targetChan == "" {
			targetChan = gCtx.Guild.BetChannelID
		}
		if targetChan != "" {
			resEmbed := messageService.BuildBetResolutionEmbed(
				bet.Description,
				resolutionSummary,
				totalPayout,
				strings.Join(winnersLines, "\n"),
				strings.Join(losersLines, "\n"),
			)
			_, _ = h.Session.ChannelMessageSendEmbed(targetChan, resEmbed)
		}
	}

	watchlistService.LogActivity(h.DB, gCtx.Guild.GuildID, nil, gCtx.Session.UserID, gCtx.Session.DisplayName,
		models.ActivityCategoryBet, "resolve_bet", bet.Description, fmt.Sprintf("Winner: %s (payout %.1f pts)", winLabel, totalPayout))

	return winLabel, math.Round(totalPayout*10) / 10, nil
}

func (h *Handler) HandleResolveWebBet(w http.ResponseWriter, r *http.Request) {
	gCtx := auth.GetGuildCtx(r)
	betID, err := strconv.ParseUint(r.PathValue("betId"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "Invalid bet ID")
		return
	}

	var body struct {
		WinningOption int `json:"winningOption"`
	}
	if err := decodeJSON(r, &body); err != nil || (body.WinningOption != 1 && body.WinningOption != 2) {
		writeError(w, http.StatusBadRequest, "winningOption must be 1 or 2")
		return
	}

	var bet models.Bet
	if err := h.DB.Where("id = ? AND guild_id = ?", betID, gCtx.Guild.GuildID).First(&bet).Error; err != nil {
		writeError(w, http.StatusNotFound, "Bet not found")
		return
	}
	if bet.Paid {
		writeError(w, http.StatusBadRequest, "Bet is already resolved")
		return
	}
	if bet.WatchlistItemID != nil && bet.RatingOverUnder != nil {
		writeError(w, http.StatusBadRequest, "Movie Rating Over/Under bets always resolve automatically from current server ratings")
		return
	}
	if bet.CfbdID != nil || bet.EspnID != nil {
		writeError(w, http.StatusBadRequest, "CFB and CBB bets resolve automatically when the game finishes")
		return
	}

	winLabelPreview := bet.Option1
	if body.WinningOption == 2 {
		winLabelPreview = bet.Option2
	}
	winLabel, totalPayout, err := h.resolveBinaryBet(gCtx, &bet, body.WinningOption,
		fmt.Sprintf("Winning option: **%s** (resolved via web console)", winLabelPreview))
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"ok":          true,
		"winner":      winLabel,
		"totalPayout": totalPayout,
	})
}

func (h *Handler) HandleAutoResolveRatingBet(w http.ResponseWriter, r *http.Request) {
	gCtx := auth.GetGuildCtx(r)
	betID, err := strconv.ParseUint(r.PathValue("betId"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "Invalid bet ID")
		return
	}

	var bet models.Bet
	if err := h.DB.Where("id = ? AND guild_id = ?", betID, gCtx.Guild.GuildID).First(&bet).Error; err != nil {
		writeError(w, http.StatusNotFound, "Bet not found")
		return
	}
	if bet.Paid {
		writeError(w, http.StatusBadRequest, "Bet is already resolved")
		return
	}
	if bet.WatchlistItemID == nil || bet.RatingOverUnder == nil {
		writeError(w, http.StatusBadRequest, "This bet is not linked to a Watchlist Rating Over/Under")
		return
	}

	res, err := watchlistService.AutoResolveRatingBet(
		h.Session,
		h.DB,
		&bet,
		gCtx.Guild.BetChannelID,
		gCtx.Session.UserID,
		gCtx.Session.DisplayName,
		"Resolved from server ratings via web portal",
		false,
	)
	if err != nil {
		if errors.Is(err, watchlistService.ErrNoRatingsSubmitted) {
			writeError(w, http.StatusBadRequest, "No server ratings have been submitted for this title yet. Collect at least 1 rating first.")
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"ok":            true,
		"pushed":        res.Pushed,
		"winner":        res.WinnerLabel,
		"averageRating": res.AverageRating,
		"ratingCount":   res.RatingCount,
		"totalPayout":   res.TotalPayout,
	})
}

func (h *Handler) HandleListCFBGames(w http.ResponseWriter, r *http.Request) {
	gCtx := auth.GetGuildCtx(r)
	if !gCtx.Guild.PremiumEnabled {
		writeError(w, http.StatusForbidden, betService.ErrPremiumRequired.Error())
		return
	}
	forceRefresh := r.URL.Query().Get("refresh") == "1"
	games, err := betService.ListUpcomingCFBGames(h.DB, gCtx.Guild.GuildID, forceRefresh)
	if err != nil {
		writeError(w, http.StatusBadGateway, fmt.Sprintf("Failed to load CFB games: %v", err))
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"games": games,
	})
}

func (h *Handler) HandleListCBBGames(w http.ResponseWriter, r *http.Request) {
	gCtx := auth.GetGuildCtx(r)
	if !gCtx.Guild.PremiumEnabled {
		writeError(w, http.StatusForbidden, betService.ErrPremiumRequired.Error())
		return
	}
	forceRefresh := r.URL.Query().Get("refresh") == "1"
	games, err := betService.ListUpcomingCBBGames(h.DB, gCtx.Guild.GuildID, forceRefresh)
	if err != nil {
		writeError(w, http.StatusBadGateway, fmt.Sprintf("Failed to load CBB games: %v", err))
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"games": games,
	})
}

func (h *Handler) HandleCreateCFBBet(w http.ResponseWriter, r *http.Request) {
	h.handleCreateSportsBet(w, r, "cfb")
}

func (h *Handler) HandleCreateCBBBet(w http.ResponseWriter, r *http.Request) {
	h.handleCreateSportsBet(w, r, "cbb")
}

func (h *Handler) handleCreateSportsBet(w http.ResponseWriter, r *http.Request, sport string) {
	gCtx := auth.GetGuildCtx(r)
	if !gCtx.Guild.PremiumEnabled {
		writeError(w, http.StatusForbidden, betService.ErrPremiumRequired.Error())
		return
	}

	var body struct {
		GameID  string `json:"gameId"`
		BetType string `json:"betType"` // "ats" or "moneyline"
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}
	gameID, err := strconv.Atoi(strings.TrimSpace(body.GameID))
	if err != nil || gameID <= 0 {
		writeError(w, http.StatusBadRequest, "Valid gameId is required")
		return
	}
	betType := strings.ToLower(strings.TrimSpace(body.BetType))
	if betType == "" {
		betType = "ats"
	}
	if betType != "ats" && betType != "moneyline" && betType != "ml" {
		writeError(w, http.StatusBadRequest, "betType must be 'ats' or 'moneyline'")
		return
	}

	var bet *models.Bet
	if sport == "cfb" {
		bet, err = betService.CreateCFBBetForGuild(h.Session, h.DB, gCtx.Guild, gameID, betType, gCtx.Mutual.IsAdmin)
	} else {
		bet, err = betService.CreateCBBBetForGuild(h.Session, h.DB, gCtx.Guild, gameID, betType, gCtx.Mutual.IsAdmin)
	}
	if err != nil {
		if errors.Is(err, betService.ErrPremiumRequired) {
			writeError(w, http.StatusForbidden, err.Error())
			return
		}
		if errors.Is(err, betService.ErrSportsBetAlreadyExists) {
			writeError(w, http.StatusConflict, err.Error())
			return
		}
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	action := "create_cfb_bet"
	if sport == "cbb" {
		action = "create_cbb_bet"
	}
	typeLabel := "ATS"
	if bet.Spread == nil {
		typeLabel = "Moneyline"
	}
	watchlistService.LogActivity(h.DB, gCtx.Guild.GuildID, nil, gCtx.Session.UserID, gCtx.Session.DisplayName,
		models.ActivityCategoryBet, action, bet.Description,
		fmt.Sprintf("Opened %s %s bet (#%d) from web portal", strings.ToUpper(sport), typeLabel, bet.ID))

	writeJSON(w, http.StatusCreated, map[string]interface{}{
		"bet": bet,
	})
}

func (h *Handler) HandleGuildCards(w http.ResponseWriter, r *http.Request) {
	gCtx := auth.GetGuildCtx(r)
	guildID := gCtx.Guild.GuildID

	var currentUser models.User
	h.DB.Where("guild_id = ? AND discord_id = ?", guildID, gCtx.Session.UserID).First(&currentUser)

	type invCardDTO struct {
		ID          uint       `json:"id"`
		CardID      uint       `json:"cardId"`
		Code        string     `json:"code"`
		Name        string     `json:"name"`
		Description string     `json:"description"`
		Rarity      string     `json:"rarity"`
		Expansion   string     `json:"expansion"`
		ExpiresAt   *time.Time `json:"expiresAt"`
	}

	inventoryOut := make([]invCardDTO, 0)
	if currentUser.ID > 0 {
		var invRows []models.UserInventory
		h.DB.Where("user_id = ? AND guild_id = ?", currentUser.ID, guildID).Find(&invRows)
		if len(invRows) > 0 {
			cardIDs := make([]uint, 0, len(invRows))
			for _, row := range invRows {
				cardIDs = append(cardIDs, row.CardID)
			}
			var cards []models.Card
			h.DB.Where("id IN ?", cardIDs).Find(&cards)
			cardMap := make(map[uint]models.Card, len(cards))
			for _, c := range cards {
				cardMap[c.ID] = c
			}
			for _, row := range invRows {
				c := cardMap[row.CardID]
				inventoryOut = append(inventoryOut, invCardDTO{
					ID:          row.ID,
					CardID:      row.CardID,
					Code:        row.CardCode,
					Name:        c.Name,
					Description: c.Description,
					Rarity:      c.Rarity,
					Expansion:   c.Expansion,
					ExpiresAt:   row.ExpiresAt,
				})
			}
		}
	}

	var history []models.CardPlayHistory
	h.DB.Where("guild_id = ?", guildID).Order("created_at DESC").Limit(40).Find(&history)

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"inventory": inventoryOut,
		"history":   history,
		"config": map[string]interface{}{
			"cardDrawingEnabled":  gCtx.Guild.CardDrawingEnabled,
			"cardDrawCost":        gCtx.Guild.CardDrawCost,
			"pool":                math.Round(gCtx.Guild.Pool*10) / 10,
			"tarotExpansion":      gCtx.Guild.TarotExpansion,
			"collegiateExpansion": gCtx.Guild.CollegiateExpansion,
			"syndicateExpansion":  gCtx.Guild.SyndicateExpansion,
		},
	})
}
