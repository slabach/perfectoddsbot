package handlers

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math"
	"net/http"
	"perfectOddsBot/api/auth"
	"perfectOddsBot/models"
	"perfectOddsBot/services/betService"
	"perfectOddsBot/services/cardService/cards"
	"perfectOddsBot/services/common"
	"perfectOddsBot/services/extService"
	"perfectOddsBot/services/messageService"
	"perfectOddsBot/services/watchlistService"
	"strconv"
	"strings"
	"time"

	"github.com/bwmarrin/discordgo"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// ValidateAmericanOdds ensures non-zero American odds are outside (-100, 100) and within sane bounds.
func ValidateAmericanOdds(odds int) bool {
	return (odds <= -100 && odds >= -100000) || (odds >= 100 && odds <= 100000)
}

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

	// Return ALL open bets (no 50-bet cutoff for high-volume servers) plus up to 30 recent locked/resolved bets.
	var openBets []models.Bet
	h.DB.Where("guild_id = ? AND active = ? AND paid = ?", guildID, true, false).
		Order("created_at DESC").
		Find(&openBets)

	var closedBets []models.Bet
	h.DB.Where("guild_id = ? AND (active = ? OR paid = ?)", guildID, false, true).
		Order("paid ASC, created_at DESC").
		Limit(30).
		Find(&closedBets)

	bets := make([]models.Bet, 0, len(openBets)+len(closedBets))
	bets = append(bets, openBets...)
	bets = append(bets, closedBets...)

	var currentUser models.User
	h.DB.Where("guild_id = ? AND discord_id = ?", guildID, gCtx.Session.UserID).First(&currentUser)

	type betEntryDTO struct {
		ID     uint `json:"id"`
		Option int  `json:"option"`
		Amount int  `json:"amount"`
	}
	type betDTO struct {
		ID                 uint          `json:"id"`
		Description        string        `json:"description"`
		Option1            string        `json:"option1"`
		Option2            string        `json:"option2"`
		Odds1              int           `json:"odds1"`
		Odds2              int           `json:"odds2"`
		Active             bool          `json:"active"`
		Paid               bool          `json:"paid"`
		BetsOption1        int           `json:"betsOption1"`
		BetsOption2        int           `json:"betsOption2"`
		WatchlistItemID    *uint         `json:"watchlistItemId"`
		RatingOverUnder    *float64      `json:"ratingOverUnder"`
		Sport              string        `json:"sport,omitempty"`
		CfbdID             *string       `json:"cfbdId"`
		EspnID             *string       `json:"espnId"`
		CreatedByDiscordID *string       `json:"createdByDiscordId"`
		CanManage          bool          `json:"canManage"`
		ClosesAt           *time.Time    `json:"closesAt"`
		CreatedAt          time.Time     `json:"createdAt"`
		MyEntries          []betEntryDTO `json:"myEntries"`
	}

	memberRoles := h.resolveMemberRoles(guildID, gCtx.Session.UserID)

	outBets := make([]betDTO, 0, len(bets))
	betOpt1 := make(map[uint]int, len(bets))
	betOpt2 := make(map[uint]int, len(bets))
	if len(bets) > 0 {
		betIDs := make([]uint, 0, len(bets))
		for _, b := range bets {
			betIDs = append(betIDs, b.ID)
		}
		type optCntRow struct {
			BetID  uint
			Option int
			Cnt    int
		}
		var rows []optCntRow
		h.DB.Model(&models.BetEntry{}).
			Select("bet_id, `option`, COUNT(*) AS cnt").
			Where("bet_id IN ?", betIDs).
			Group("bet_id, `option`").
			Scan(&rows)
		for _, r := range rows {
			if r.Option == 1 {
				betOpt1[r.BetID] = r.Cnt
			} else if r.Option == 2 {
				betOpt2[r.BetID] = r.Cnt
			}
		}
	}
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
		opt1Count := betOpt1[b.ID]
		opt2Count := betOpt2[b.ID]
		if opt1Count == 0 && opt2Count == 0 && (b.BetsOption1 > 0 || b.BetsOption2 > 0) {
			opt1Count = b.BetsOption1
			opt2Count = b.BetsOption2
		}
		isCustomBet := b.CfbdID == nil && b.EspnID == nil && !(b.WatchlistItemID != nil && b.RatingOverUnder != nil)
		canManage := false
		if isCustomBet {
			canManage = gCtx.Guild.CanManageCustomBet(gCtx.Mutual.IsAdmin, gCtx.Session.UserID, memberRoles, b.CreatedByDiscordID)
		} else if b.WatchlistItemID != nil && b.RatingOverUnder != nil {
			canManage = gCtx.Mutual.IsAdmin
		}
		outBets = append(outBets, betDTO{
			ID:                 b.ID,
			Description:        b.Description,
			Option1:            b.Option1,
			Option2:            b.Option2,
			Odds1:              b.Odds1,
			Odds2:              b.Odds2,
			Active:             b.Active,
			Paid:               b.Paid,
			BetsOption1:        opt1Count,
			BetsOption2:        opt2Count,
			WatchlistItemID:    b.WatchlistItemID,
			RatingOverUnder:    b.RatingOverUnder,
			Sport:              b.EffectiveSport(),
			CfbdID:             b.CfbdID,
			EspnID:             b.EspnID,
			CreatedByDiscordID: b.CreatedByDiscordID,
			CanManage:          canManage,
			ClosesAt:           b.GameStartDate,
			CreatedAt:          b.CreatedAt,
			MyEntries:          myEntries,
		})
	}

	var spinPools []models.WatchlistSpinPool
	h.DB.Preload("Wagers").Where("guild_id = ?", guildID).Order("resolved ASC, created_at DESC").Limit(10).Find(&spinPools)

	var myOpenTicketsCount int64
	if currentUser.ID > 0 {
		var openStraightCnt int64
		h.DB.Model(&models.BetEntry{}).
			Joins("JOIN bets ON bets.id = bet_entries.bet_id AND bets.deleted_at IS NULL").
			Where("bet_entries.user_id = ? AND bets.guild_id = ? AND bets.paid = ?", currentUser.ID, guildID, false).
			Count(&openStraightCnt)

		var openParlayCnt int64
		h.DB.Model(&models.Parlay{}).
			Where("user_id = ? AND guild_id = ? AND status IN ?", currentUser.ID, guildID, []string{"pending", "partial"}).
			Count(&openParlayCnt)

		myOpenTicketsCount = openStraightCnt + openParlayCnt
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"bets":               outBets,
		"spinPools":          spinPools,
		"userPoints":         math.Round(currentUser.Points*10) / 10,
		"myOpenTicketsCount": myOpenTicketsCount,
	})
}

func (h *Handler) HandleCreateWebBet(w http.ResponseWriter, r *http.Request) {
	gCtx := auth.GetGuildCtx(r)
	memberRoles := h.resolveMemberRoles(gCtx.Guild.GuildID, gCtx.Session.UserID)
	if !gCtx.Guild.CanCreateCustomBet(gCtx.Mutual.IsAdmin, memberRoles) {
		writeError(w, http.StatusForbidden, betService.CustomBetCreateDeniedMessage(gCtx.Guild))
		return
	}

	var body struct {
		Description   string   `json:"description"`
		Option1       string   `json:"option1"`
		Option2       string   `json:"option2"`
		Odds1         int      `json:"odds1"`
		Odds2         int      `json:"odds2"`
		AutoLockHours *float64 `json:"autoLockHours,omitempty"`
		ClosesAt      *string  `json:"closesAt,omitempty"`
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
	if len([]rune(body.Description)) > 250 || len([]rune(body.Option1)) > 75 || len([]rune(body.Option2)) > 75 {
		writeError(w, http.StatusBadRequest, "Description (max 250 chars) or options (max 75 chars) are too long")
		return
	}
	if body.Odds1 == 0 {
		body.Odds1 = -110
	}
	if body.Odds2 == 0 {
		body.Odds2 = -110
	}
	if !ValidateAmericanOdds(body.Odds1) || !ValidateAmericanOdds(body.Odds2) {
		writeError(w, http.StatusBadRequest, "Odds must be valid American odds (<= -100 or >= +100)")
		return
	}

	var gameStartDate *time.Time
	nowUTC := time.Now().UTC()
	if body.ClosesAt != nil && strings.TrimSpace(*body.ClosesAt) != "" {
		parsed, err := time.Parse(time.RFC3339, strings.TrimSpace(*body.ClosesAt))
		if err != nil {
			writeError(w, http.StatusBadRequest, "closesAt must be a valid RFC3339 timestamp")
			return
		}
		parsedUTC := parsed.UTC()
		diff := parsedUTC.Sub(nowUTC)
		if diff < 4*time.Minute {
			writeError(w, http.StatusBadRequest, "Auto-lock time must be at least 5 minutes in the future")
			return
		}
		if diff > betService.MaxCustomBetAutoLock+time.Minute {
			writeError(w, http.StatusBadRequest, "Auto-lock time cannot be more than 90 days in the future")
			return
		}
		gameStartDate = &parsedUTC
	} else if body.AutoLockHours != nil {
		hrs := *body.AutoLockHours
		if math.IsNaN(hrs) || math.IsInf(hrs, 0) || hrs < 0 {
			writeError(w, http.StatusBadRequest, "autoLockHours must be a valid positive number")
			return
		}
		if hrs > 0 {
			dur := time.Duration(math.Round(hrs * float64(time.Hour)))
			if dur < betService.MinCustomBetAutoLock {
				writeError(w, http.StatusBadRequest, "Auto-lock duration must be at least 5 minutes")
				return
			}
			if dur > betService.MaxCustomBetAutoLock {
				writeError(w, http.StatusBadRequest, "Auto-lock duration cannot exceed 90 days (2160 hours)")
				return
			}
			lockAt := nowUTC.Add(dur)
			gameStartDate = &lockAt
		}
	}

	channelID := gCtx.Guild.BetChannelID
	if channelID == "" {
		channelID = gCtx.Guild.WatchlistChannelID
	}

	creatorID := gCtx.Session.UserID
	bet := models.Bet{
		Description:        body.Description,
		Option1:            body.Option1,
		Option2:            body.Option2,
		Odds1:              body.Odds1,
		Odds2:              body.Odds2,
		Active:             true,
		GuildID:            gCtx.Guild.GuildID,
		ChannelID:          channelID,
		AdminCreated:       gCtx.Mutual.IsAdmin,
		CreatedByDiscordID: &creatorID,
		GameStartDate:      gameStartDate,
	}
	if err := h.DB.Create(&bet).Error; err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	if h.Session != nil && channelID != "" {
		footer := fmt.Sprintf("Created by %s via web portal", gCtx.Session.DisplayName)
		embed := betService.BuildCustomBetEmbed(bet, footer, false, 0xff7346)
		components := betService.GetCustomBetComponents(bet, false)

		if msg, sendErr := h.Session.ChannelMessageSendComplex(channelID, &discordgo.MessageSend{
			Embeds:     []*discordgo.MessageEmbed{embed},
			Components: components,
		}); sendErr == nil && msg != nil {
			msgID := msg.ID
			bet.MessageID = &msgID
			h.DB.Save(&bet)
		}
	}

	activityDetails := "Created from web console"
	if bet.GameStartDate != nil {
		activityDetails = fmt.Sprintf("Created from web console (auto-locks %s UTC)", bet.GameStartDate.UTC().Format("Jan 2 15:04"))
	}
	watchlistService.LogActivity(h.DB, gCtx.Guild.GuildID, nil, gCtx.Session.UserID, gCtx.Session.DisplayName,
		models.ActivityCategoryBet, "create_bet", bet.Description, activityDetails)

	writeJSON(w, http.StatusCreated, map[string]interface{}{
		"bet":      bet,
		"closesAt": bet.GameStartDate,
	})
}

func (h *Handler) HandleCreateRatingOUBet(w http.ResponseWriter, r *http.Request) {
	gCtx := auth.GetGuildCtx(r)
	if !gCtx.Guild.WatchlistExpansion {
		writeError(w, http.StatusForbidden, "Watchlist features are disabled for this server")
		return
	}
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
		writeError(w, http.StatusBadRequest, "Over/Under line must be between 1.0 and 10.0 (this title has no IMDb score yet — enter a line manually)")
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
	if !ValidateAmericanOdds(oddsOver) || !ValidateAmericanOdds(oddsUnder) {
		writeError(w, http.StatusBadRequest, "Odds must be valid American odds (<= -100 or >= +100)")
		return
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

	var updatedBalance float64
	notFound := false
	err = h.DB.Transaction(func(tx *gorm.DB) error {
		var bet models.Bet
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("id = ? AND guild_id = ?", betID, gCtx.Guild.GuildID).
			First(&bet).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				notFound = true
			}
			return errors.New("Bet not found")
		}
		if !bet.Active || bet.Paid || (bet.GameStartDate != nil && time.Now().UTC().After(*bet.GameStartDate)) {
			return errors.New("This bet is closed")
		}

		var user models.User
		res := tx.FirstOrCreate(&user, models.User{DiscordID: gCtx.Session.UserID, GuildID: gCtx.Guild.GuildID})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 1 {
			user.Points = gCtx.Guild.StartingPoints
			if err := tx.Save(&user).Error; err != nil {
				return err
			}
		}
		// Lock user row to serialize concurrent balance checks & deductions.
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&user, user.ID).Error; err != nil {
			return err
		}
		if user.BetLockoutUntil != nil && time.Now().Before(*user.BetLockoutUntil) {
			return fmt.Errorf("you are currently locked out from betting until %s", user.BetLockoutUntil.Format(time.Kitchen))
		}
		if user.Points < float64(body.Amount) {
			return fmt.Errorf("insufficient points (balance: %.1f)", user.Points)
		}

		name := gCtx.Session.DisplayName
		now := time.Now()
		deduct := tx.Model(&models.User{}).
			Where("id = ? AND points >= ?", user.ID, float64(body.Amount)).
			Updates(map[string]interface{}{
				"points":         gorm.Expr("points - ?", float64(body.Amount)),
				"username":       name,
				"last_active_at": &now,
			})
		if deduct.Error != nil {
			return deduct.Error
		}
		if deduct.RowsAffected == 0 {
			return fmt.Errorf("insufficient points (balance: %.1f)", user.Points)
		}
		updatedBalance = user.Points - float64(body.Amount)

		entry := models.BetEntry{
			UserID: user.ID,
			BetID:  bet.ID,
			Option: body.Option,
			Amount: body.Amount,
		}
		if bet.Spread != nil {
			s := *bet.Spread
			entry.Spread = &s
		}
		if entryOdds := common.GetOddsFromBet(bet, body.Option); entryOdds != 0 {
			entry.Odds = &entryOdds
		}
		if err := tx.Create(&entry).Error; err != nil {
			return err
		}

		col := "bets_option1"
		if body.Option == 2 {
			col = "bets_option2"
		}
		return tx.Model(&models.Bet{}).
			Where("id = ?", bet.ID).
			UpdateColumn(col, gorm.Expr(col+" + 1")).Error
	})
	if err != nil {
		if notFound {
			writeError(w, http.StatusNotFound, "Bet not found")
			return
		}
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"ok":         true,
		"userPoints": math.Round(updatedBalance*10) / 10,
	})
}

func (h *Handler) resolveBinaryBet(gCtx *auth.GuildRequestContext, bet *models.Bet, winningOption int, resolutionSummary string) (string, float64, error) {
	settled, err := betService.SettleBetByID(h.Session, h.DB, gCtx.Guild.GuildID, bet.ID, winningOption)
	if err != nil {
		return "", 0, err
	}

	winLabel := settled.WinningOptionName
	totalPayout := settled.TotalPayout

	if h.Session != nil {
		messageService.CloseBetMessages(h.Session, h.DB, settled.Bet, fmt.Sprintf("🏁 Bet Resolved — Winner: %s", winLabel))
		targetChan := settled.Bet.ChannelID
		if targetChan == "" {
			targetChan = gCtx.Guild.BetChannelID
		}
		if targetChan != "" {
			resEmbed := messageService.BuildBetResolutionEmbed(
				settled.Bet.Description,
				resolutionSummary,
				totalPayout,
				settled.WinnersList,
				settled.LosersList,
			)
			_, _ = h.Session.ChannelMessageSendEmbed(targetChan, resEmbed)
		}
	}

	watchlistService.LogActivity(h.DB, gCtx.Guild.GuildID, nil, gCtx.Session.UserID, gCtx.Session.DisplayName,
		models.ActivityCategoryBet, "resolve_bet", settled.Bet.Description, fmt.Sprintf("Winner: %s (payout %.1f pts)", winLabel, totalPayout))

	return winLabel, math.Round(totalPayout*10) / 10, nil
}

func (h *Handler) HandleLockWebBet(w http.ResponseWriter, r *http.Request) {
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
	if bet.CfbdID != nil || bet.EspnID != nil || (bet.WatchlistItemID != nil && bet.RatingOverUnder != nil) {
		writeError(w, http.StatusBadRequest, "Sports and Movie Rating O/U bets lock automatically on schedule")
		return
	}

	memberRoles := h.resolveMemberRoles(gCtx.Guild.GuildID, gCtx.Session.UserID)
	if !gCtx.Guild.CanManageCustomBet(gCtx.Mutual.IsAdmin, gCtx.Session.UserID, memberRoles, bet.CreatedByDiscordID) {
		writeError(w, http.StatusForbidden, "You are not authorized to lock this custom bet")
		return
	}

	if bet.GameStartDate != nil {
		writeError(w, http.StatusBadRequest, "Bets with an auto-lock timer cannot be locked early")
		return
	}
	if bet.Paid || !bet.Active {
		writeError(w, http.StatusConflict, "Bet is already locked or resolved")
		return
	}

	locked, lockErr := betService.LockCustomBet(h.Session, h.DB, &bet, "")
	if lockErr != nil {
		writeError(w, http.StatusInternalServerError, lockErr.Error())
		return
	}
	if !locked {
		writeError(w, http.StatusConflict, "Bet is already locked or resolved")
		return
	}

	watchlistService.LogActivity(h.DB, gCtx.Guild.GuildID, nil, gCtx.Session.UserID, gCtx.Session.DisplayName,
		models.ActivityCategoryBet, "lock_bet", bet.Description, "Locked from web console")

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"locked": true,
		"betId":  bet.ID,
	})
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
	if bet.IsSportsBet() {
		writeError(w, http.StatusBadRequest, "Sports bets resolve automatically when the game finishes")
		return
	}

	memberRoles := h.resolveMemberRoles(gCtx.Guild.GuildID, gCtx.Session.UserID)
	if !gCtx.Guild.CanManageCustomBet(gCtx.Mutual.IsAdmin, gCtx.Session.UserID, memberRoles, bet.CreatedByDiscordID) {
		writeError(w, http.StatusForbidden, "You are not authorized to resolve this bet")
		return
	}

	winLabelPreview := bet.Option1
	if body.WinningOption == 2 {
		winLabelPreview = bet.Option2
	}
	winLabel, totalPayout, err := h.resolveBinaryBet(gCtx, &bet, body.WinningOption,
		fmt.Sprintf("Winning option: **%s** (resolved via web console)", winLabelPreview))
	if err != nil {
		if errors.Is(err, betService.ErrBetAlreadyResolved) {
			writeError(w, http.StatusBadRequest, "Bet is already resolved")
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	betService.RecordBetIntegrityAlertIfNeeded(
		h.DB,
		bet,
		body.WinningOption,
		winLabel,
		gCtx.Session.UserID,
		gCtx.Session.DisplayName,
		gCtx.Mutual.IsAdmin,
		"web",
	)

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
		if errors.Is(err, betService.ErrBetAlreadyResolved) {
			writeError(w, http.StatusBadRequest, "Bet is already resolved")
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
	h.handleListSportsGamesForSport(w, r, "cfb")
}

func (h *Handler) HandleListCBBGames(w http.ResponseWriter, r *http.Request) {
	h.handleListSportsGamesForSport(w, r, "cbb")
}

func (h *Handler) HandleListSportsGames(w http.ResponseWriter, r *http.Request) {
	h.handleListSportsGamesForSport(w, r, r.PathValue("sport"))
}

func (h *Handler) handleListSportsGamesForSport(w http.ResponseWriter, r *http.Request, sportParam string) {
	gCtx := auth.GetGuildCtx(r)
	if !gCtx.Guild.HasPremiumAccess() {
		writeError(w, http.StatusForbidden, betService.ErrPremiumRequired.Error())
		return
	}
	cfg, ok := extService.GetSportConfig(sportParam)
	if !ok {
		writeError(w, http.StatusBadRequest, "Unsupported sport")
		return
	}
	if cfg.Key == "cfb" && !extService.IsCFBInSeason(time.Now().UTC()) {
		writeJSON(w, http.StatusOK, map[string]interface{}{
			"games":     []betService.SportsGameOption{},
			"offseason": true,
			"message":   extService.ErrCFBOffseason.Error(),
		})
		return
	}
	forceRefresh := gCtx.Mutual.IsAdmin && r.URL.Query().Get("refresh") == "1"
	games, err := betService.ListUpcomingSportsGames(h.DB, gCtx.Guild.GuildID, cfg.Key, forceRefresh)
	if err != nil {
		log.Printf("HandleListSportsGames(%s) guild=%s error: %v", cfg.Key, gCtx.Guild.GuildID, err)
		writeError(w, http.StatusBadGateway, fmt.Sprintf("Failed to load %s games: %v", cfg.DisplayName, err))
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

func (h *Handler) HandleCreateSportsBet(w http.ResponseWriter, r *http.Request) {
	h.handleCreateSportsBet(w, r, r.PathValue("sport"))
}

func (h *Handler) handleCreateSportsBet(w http.ResponseWriter, r *http.Request, sport string) {
	gCtx := auth.GetGuildCtx(r)
	if !gCtx.Guild.HasPremiumAccess() {
		writeError(w, http.StatusForbidden, betService.ErrPremiumRequired.Error())
		return
	}
	cfg, ok := extService.GetSportConfig(sport)
	if !ok {
		writeError(w, http.StatusBadRequest, "Unsupported sport")
		return
	}

	var body struct {
		GameID        string `json:"gameId"`
		CompetitionID string `json:"competitionId,omitempty"`
		BetType       string `json:"betType"` // "ats" or "moneyline"
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}
	gameID := strings.TrimSpace(body.GameID)
	if gameID == "" {
		writeError(w, http.StatusBadRequest, "Valid gameId is required")
		return
	}
	betType := strings.ToLower(strings.TrimSpace(body.BetType))
	if cfg.IsCombat {
		betType = "moneyline"
	} else if betType == "" {
		betType = "ats"
	}
	if betType != "ats" && betType != "moneyline" && betType != "ml" {
		writeError(w, http.StatusBadRequest, "betType must be 'ats' or 'moneyline'")
		return
	}

	bet, err := betService.CreateSportsBetForGuild(h.Session, h.DB, gCtx.Guild, cfg.Key, gameID, strings.TrimSpace(body.CompetitionID), betType, gCtx.Mutual.IsAdmin)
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

	action := fmt.Sprintf("create_%s_bet", cfg.Key)
	typeLabel := "ATS"
	if bet.Spread == nil {
		typeLabel = "Moneyline"
	}
	watchlistService.LogActivity(h.DB, gCtx.Guild.GuildID, nil, gCtx.Session.UserID, gCtx.Session.DisplayName,
		models.ActivityCategoryBet, action, bet.Description,
		fmt.Sprintf("Opened %s %s bet (#%d) from web portal", cfg.DisplayName, typeLabel, bet.ID))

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
	h.DB.Where("guild_id = ? AND target_user_id = ? AND played_by_user_id <> ?",
		guildID, gCtx.Session.UserID, gCtx.Session.UserID).
		Order("created_at DESC").Limit(40).Find(&history)

	playerNameMap := make(map[string]string)
	if len(history) > 0 {
		playerIDSet := make(map[string]struct{}, len(history))
		playerIDs := make([]string, 0, len(history))
		for _, row := range history {
			uid := strings.TrimSpace(row.PlayedByUserID)
			if uid == "" {
				continue
			}
			if _, seen := playerIDSet[uid]; !seen {
				playerIDSet[uid] = struct{}{}
				playerIDs = append(playerIDs, uid)
			}
		}
		if len(playerIDs) > 0 {
			var players []models.User
			h.DB.Select("discord_id, username").
				Where("guild_id = ? AND discord_id IN ?", guildID, playerIDs).
				Find(&players)
			for _, u := range players {
				if u.Username != nil && strings.TrimSpace(*u.Username) != "" {
					playerNameMap[u.DiscordID] = strings.TrimSpace(*u.Username)
				}
			}
		}
	}

	type cardHistoryDTO struct {
		ID               uint      `json:"id"`
		CardName         string    `json:"cardName"`
		PlayedByUserID   string    `json:"playedByUserId"`
		PlayedByUsername string    `json:"playedByUsername"`
		PointsBefore     float64   `json:"pointsBefore"`
		PointsAfter      float64   `json:"pointsAfter"`
		PointsDelta      float64   `json:"pointsDelta"`
		HandCardsGained  []string  `json:"handCardsGained,omitempty"`
		HandCardsLost    []string  `json:"handCardsLost,omitempty"`
		BetsResolved     []uint    `json:"betsResolved,omitempty"`
		CreatedAt        time.Time `json:"createdAt"`
	}

	historyOut := make([]cardHistoryDTO, 0, len(history))
	for _, row := range history {
		playedByName := playerNameMap[row.PlayedByUserID]
		if playedByName == "" && strings.TrimSpace(row.PlayedByUserID) != "" && h.Session != nil {
			playedByName = common.GetUsernameWithDB(h.DB, h.Session, guildID, row.PlayedByUserID)
		}
		if playedByName == "" {
			playedByName = "Another member"
		}

		var gained, lost []string
		var resolved []uint
		if s := strings.TrimSpace(row.HandCardsGained); s != "" && s != "null" {
			_ = json.Unmarshal([]byte(s), &gained)
		}
		if s := strings.TrimSpace(row.HandCardsLost); s != "" && s != "null" {
			_ = json.Unmarshal([]byte(s), &lost)
		}
		if s := strings.TrimSpace(row.BetsResolved); s != "" && s != "null" {
			_ = json.Unmarshal([]byte(s), &resolved)
		}

		historyOut = append(historyOut, cardHistoryDTO{
			ID:               row.ID,
			CardName:         row.CardName,
			PlayedByUserID:   row.PlayedByUserID,
			PlayedByUsername: playedByName,
			PointsBefore:     math.Round(row.PointsBefore*10) / 10,
			PointsAfter:      math.Round(row.PointsAfter*10) / 10,
			PointsDelta:      math.Round(row.PointsDelta*10) / 10,
			HandCardsGained:  gained,
			HandCardsLost:    lost,
			BetsResolved:     resolved,
			CreatedAt:        row.CreatedAt,
		})
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"inventory": inventoryOut,
		"history":   historyOut,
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

type parlayLegDTO struct {
	ID                 uint     `json:"id"`
	BetID              uint     `json:"betId"`
	Description        string   `json:"description"`
	SelectedOption     int      `json:"selectedOption"`
	SelectedOptionName string   `json:"selectedOptionName"`
	AmericanOdds       int      `json:"americanOdds"`
	Spread             *float64 `json:"spread,omitempty"`
	Resolved           bool     `json:"resolved"`
	Won                *bool    `json:"won"`
	Pushed             bool     `json:"pushed,omitempty"`
	BetActive          bool     `json:"betActive"`
	BetPaid            bool     `json:"betPaid"`
}

type parlayTicketDTO struct {
	ID              uint           `json:"id"`
	Amount          int            `json:"amount"`
	TotalOdds       float64        `json:"totalOdds"`
	AmericanOdds    int            `json:"americanOdds"`
	FormattedOdds   string         `json:"formattedOdds"`
	PotentialPayout float64        `json:"potentialPayout"`
	Status          string         `json:"status"`
	Insured         bool           `json:"insured"`
	WonLegs         int            `json:"wonLegs"`
	LostLegs        int            `json:"lostLegs"`
	PendingLegs     int            `json:"pendingLegs"`
	CreatedAt       time.Time      `json:"createdAt"`
	Legs            []parlayLegDTO `json:"legs"`
}

type straightTicketDTO struct {
	ID              uint       `json:"id"`
	BetID           uint       `json:"betId"`
	Description     string     `json:"description"`
	Option          int        `json:"option"`
	OptionName      string     `json:"optionName"`
	Odds            int        `json:"odds"`
	Spread          *float64   `json:"spread,omitempty"`
	Amount          int        `json:"amount"`
	PotentialPayout float64    `json:"potentialPayout"`
	Status          string     `json:"status"` // "open", "locked", "resolved"
	BetType         string     `json:"betType"`
	ClosesAt        *time.Time `json:"closesAt,omitempty"`
	CreatedAt       time.Time  `json:"createdAt"`
}

func classifyBetType(b models.Bet) string {
	if b.WatchlistItemID != nil && b.RatingOverUnder != nil {
		return "rating-ou"
	}
	if eff := b.EffectiveSport(); eff != "" {
		return eff
	}
	return "custom"
}

func buildParlayTicketDTO(p models.Parlay, insured bool) parlayTicketDTO {
	legs := make([]parlayLegDTO, 0, len(p.ParlayEntries))
	wonLegs, lostLegs, pendingLegs := 0, 0, 0
	for _, entry := range p.ParlayEntries {
		optName := entry.Bet.Option1
		if entry.SelectedOption == 2 {
			optName = entry.Bet.Option2
		}
		odds := entry.AmericanOdds
		if odds == 0 && entry.Bet.ID != 0 {
			odds = common.GetOddsFromBet(entry.Bet, entry.SelectedOption)
		}
		if entry.Resolved {
			if entry.Won != nil && *entry.Won {
				wonLegs++
			} else {
				lostLegs++
			}
		} else {
			pendingLegs++
		}
		legs = append(legs, parlayLegDTO{
			ID:                 entry.ID,
			BetID:              entry.BetID,
			Description:        entry.Bet.Description,
			SelectedOption:     entry.SelectedOption,
			SelectedOptionName: optName,
			AmericanOdds:       odds,
			Spread:             entry.Spread,
			Resolved:           entry.Resolved,
			Won:                entry.Won,
			Pushed:             entry.Pushed,
			BetActive:          entry.Bet.Active,
			BetPaid:            entry.Bet.Paid,
		})
	}
	return parlayTicketDTO{
		ID:              p.ID,
		Amount:          p.Amount,
		TotalOdds:       math.Round(p.TotalOdds*100) / 100,
		AmericanOdds:    common.ParlayMultiplierToAmerican(p.TotalOdds),
		FormattedOdds:   common.FormatParlayOdds(p.TotalOdds),
		PotentialPayout: math.Round(common.CalculateParlayPayout(p.Amount, p.TotalOdds)*10) / 10,
		Status:          p.Status,
		Insured:         insured,
		WonLegs:         wonLegs,
		LostLegs:        lostLegs,
		PendingLegs:     pendingLegs,
		CreatedAt:       p.CreatedAt,
		Legs:            legs,
	}
}

func (h *Handler) HandleMyBets(w http.ResponseWriter, r *http.Request) {
	gCtx := auth.GetGuildCtx(r)
	guildID := gCtx.Guild.GuildID

	var currentUser models.User
	if err := h.DB.Where("guild_id = ? AND discord_id = ?", guildID, gCtx.Session.UserID).First(&currentUser).Error; err != nil {
		writeJSON(w, http.StatusOK, map[string]interface{}{
			"straightBets": []straightTicketDTO{},
			"parlays":      []parlayTicketDTO{},
			"userPoints":   0,
		})
		return
	}

	// Straight wagers: all open/locked + up to 50 recent resolved
	var openEntries []models.BetEntry
	h.DB.Preload("Bet").
		Joins("JOIN bets ON bets.id = bet_entries.bet_id AND bets.deleted_at IS NULL").
		Where("bet_entries.user_id = ? AND bets.guild_id = ? AND bets.paid = ?", currentUser.ID, guildID, false).
		Order("bet_entries.created_at DESC").
		Find(&openEntries)

	var settledEntries []models.BetEntry
	h.DB.Preload("Bet").
		Joins("JOIN bets ON bets.id = bet_entries.bet_id AND bets.deleted_at IS NULL").
		Where("bet_entries.user_id = ? AND bets.guild_id = ? AND bets.paid = ?", currentUser.ID, guildID, true).
		Order("bet_entries.created_at DESC").
		Limit(50).
		Find(&settledEntries)

	allEntries := make([]models.BetEntry, 0, len(openEntries)+len(settledEntries))
	allEntries = append(allEntries, openEntries...)
	allEntries = append(allEntries, settledEntries...)

	straightOut := make([]straightTicketDTO, 0, len(allEntries))
	for _, entry := range allEntries {
		bet := entry.Bet
		optName := bet.Option1
		if entry.Option == 2 {
			optName = bet.Option2
		}
		odds := common.GetOddsFromBet(bet, entry.Option)
		status := "resolved"
		if !bet.Paid {
			if bet.Active {
				status = "open"
			} else {
				status = "locked"
			}
		}
		payout := 0.0
		if odds != 0 {
			payout = common.CalculatePayout(entry.Amount, entry.Option, bet)
		}
		straightOut = append(straightOut, straightTicketDTO{
			ID:              entry.ID,
			BetID:           entry.BetID,
			Description:     bet.Description,
			Option:          entry.Option,
			OptionName:      optName,
			Odds:            odds,
			Spread:          entry.Spread,
			Amount:          entry.Amount,
			PotentialPayout: math.Round(payout*10) / 10,
			Status:          status,
			BetType:         classifyBetType(bet),
			ClosesAt:        bet.GameStartDate,
			CreatedAt:       entry.CreatedAt,
		})
	}

	// Parlays: all active (pending/partial) + up to 50 recent settled (won/lost)
	var activeParlays []models.Parlay
	h.DB.Preload("ParlayEntries").Preload("ParlayEntries.Bet").
		Where("user_id = ? AND guild_id = ? AND status IN ?", currentUser.ID, guildID, []string{"pending", "partial"}).
		Order("created_at DESC").
		Find(&activeParlays)

	var settledParlays []models.Parlay
	h.DB.Preload("ParlayEntries").Preload("ParlayEntries.Bet").
		Where("user_id = ? AND guild_id = ? AND status NOT IN ?", currentUser.ID, guildID, []string{"pending", "partial"}).
		Order("created_at DESC").
		Limit(50).
		Find(&settledParlays)

	allParlays := make([]models.Parlay, 0, len(activeParlays)+len(settledParlays))
	allParlays = append(allParlays, activeParlays...)
	allParlays = append(allParlays, settledParlays...)

	// Batch-check Speakeasy Parlay insurance rows
	insuredSet := make(map[uint]bool)
	if len(allParlays) > 0 {
		parlayIDs := make([]uint, 0, len(allParlays))
		for _, p := range allParlays {
			parlayIDs = append(parlayIDs, p.ID)
		}
		var insuredRows []models.UserInventory
		h.DB.Select("target_parlay_id").
			Where("card_id = ? AND target_parlay_id IN ?", cards.SpeakeasyParlayCardID, parlayIDs).
			Find(&insuredRows)
		for _, row := range insuredRows {
			if row.TargetParlayID != nil {
				insuredSet[*row.TargetParlayID] = true
			}
		}
	}

	parlaysOut := make([]parlayTicketDTO, 0, len(allParlays))
	for _, p := range allParlays {
		parlaysOut = append(parlaysOut, buildParlayTicketDTO(p, insuredSet[p.ID]))
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"straightBets": straightOut,
		"parlays":      parlaysOut,
		"userPoints":   math.Round(currentUser.Points*10) / 10,
	})
}

func (h *Handler) HandleCreateWebParlay(w http.ResponseWriter, r *http.Request) {
	gCtx := auth.GetGuildCtx(r)

	var body struct {
		Amount int                         `json:"amount"`
		Legs   []betService.ParlayLegInput `json:"legs"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}

	placed, err := betService.PlaceParlay(
		h.DB,
		gCtx.Guild.GuildID,
		gCtx.Session.UserID,
		gCtx.Session.DisplayName,
		gCtx.Guild.StartingPoints,
		body.Amount,
		body.Legs,
	)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	bettorMention := fmt.Sprintf("<@%s>", gCtx.Session.UserID)
	betService.AnnounceParlayToChannel(h.Session, h.DB, gCtx.Guild.GuildID, "", bettorMention, placed.Parlay, placed.BetsByID)

	watchlistService.LogActivity(
		h.DB,
		gCtx.Guild.GuildID,
		nil,
		gCtx.Session.UserID,
		gCtx.Session.DisplayName,
		models.ActivityCategoryBet,
		"create_parlay",
		fmt.Sprintf("%d-Leg Parlay (%s)", len(placed.Parlay.ParlayEntries), common.FormatParlayOdds(placed.Parlay.TotalOdds)),
		fmt.Sprintf("%d pts -> %.1f pts potential", placed.Parlay.Amount, placed.PotentialPayout),
	)

	writeJSON(w, http.StatusCreated, map[string]interface{}{
		"ok":         true,
		"parlay":     buildParlayTicketDTO(placed.Parlay, false),
		"userPoints": placed.RemainingPoints,
	})
}
