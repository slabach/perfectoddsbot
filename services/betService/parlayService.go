package betService

import (
	"errors"
	"fmt"
	"log"
	"math"
	"perfectOddsBot/models"
	"perfectOddsBot/services/cardService"
	"perfectOddsBot/services/cardService/cards"
	"perfectOddsBot/services/common"
	"perfectOddsBot/services/economyService"
	"perfectOddsBot/services/guildService"
	"perfectOddsBot/services/i18n"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/bwmarrin/discordgo"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	MinParlayLegs      = 2
	MaxParlayLegs      = 8
	parlayBoardPerPage = 4 // 4 matchups per page = 2 rows of 4 buttons (2 matchups per row)
)

// ParlayLegInput represents a single leg (bet ID + selected option 1 or 2) submitted to PlaceParlay.
type ParlayLegInput struct {
	BetID  uint `json:"betId"`
	Option int  `json:"option"`
}

// PlaceParlayResult is returned by PlaceParlay after an atomic commit.
type PlaceParlayResult struct {
	Parlay          models.Parlay
	BetsByID        map[uint]models.Bet
	RemainingPoints float64
	PotentialPayout float64
}

// ParlaySlipLeg is an in-progress leg in an interactive Discord Parlay Slip.
type ParlaySlipLeg struct {
	BetID        uint
	Option       int
	Description  string
	Option1      string
	Option2      string
	Odds1        int
	Odds2        int
	OptionName   string
	AmericanOdds int
}

// ParlaySlipSession holds the ephemeral Discord Parlay Builder state for a user interaction.
type ParlaySlipSession struct {
	GuildID     string
	Legs        []ParlaySlipLeg
	SearchQuery string
	Page        int
	Stage       string // "board" or "review"
	MessageID   string
	ChannelID   string
}

var (
	parlaySlipMap = make(map[string]*ParlaySlipSession)
	parlaySlipMu  sync.RWMutex
)

func GetParlaySlipSession(sessionID string) (*ParlaySlipSession, bool) {
	parlaySlipMu.RLock()
	defer parlaySlipMu.RUnlock()
	sess, exists := parlaySlipMap[sessionID]
	return sess, exists
}

func StoreParlaySlipSession(sessionID string, sess *ParlaySlipSession) {
	parlaySlipMu.Lock()
	defer parlaySlipMu.Unlock()
	parlaySlipMap[sessionID] = sess
}

func CleanupParlaySlipSession(sessionID string) {
	parlaySlipMu.Lock()
	defer parlaySlipMu.Unlock()
	delete(parlaySlipMap, sessionID)
}

func truncateRunes(s string, maxLen int) string {
	runes := []rune(s)
	if len(runes) <= maxLen {
		return s
	}
	if maxLen <= 3 {
		return string(runes[:maxLen])
	}
	return string(runes[:maxLen-3]) + "..."
}

// PlaceParlay atomically validates legs, checks user lockout & balance, deducts points,
// and creates the Parlay + ParlayEntry rows. Used by both Discord and the Web Portal.
func PlaceParlay(
	db *gorm.DB,
	guildID string,
	discordID string,
	username string,
	startingPoints float64,
	amount int,
	legs []ParlayLegInput,
) (*PlaceParlayResult, error) {
	if amount < 1 {
		return nil, errors.New("wager amount must be a positive whole number")
	}
	if len(legs) < MinParlayLegs {
		return nil, fmt.Errorf("a parlay requires at least %d legs", MinParlayLegs)
	}
	if len(legs) > MaxParlayLegs {
		return nil, fmt.Errorf("a parlay can have at most %d legs", MaxParlayLegs)
	}

	seenBets := make(map[uint]bool, len(legs))
	betIDs := make([]uint, 0, len(legs))
	for _, leg := range legs {
		if leg.BetID == 0 || (leg.Option != 1 && leg.Option != 2) {
			return nil, errors.New("each parlay leg must specify a valid bet and option (1 or 2)")
		}
		if seenBets[leg.BetID] {
			return nil, errors.New("cannot include the same bet multiple times in one parlay")
		}
		seenBets[leg.BetID] = true
		betIDs = append(betIDs, leg.BetID)
	}

	var out PlaceParlayResult
	err := db.Transaction(func(tx *gorm.DB) error {
		var bets []models.Bet
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("id IN ? AND guild_id = ?", betIDs, guildID).
			Find(&bets).Error; err != nil {
			return err
		}
		if len(bets) != len(betIDs) {
			return errors.New("one or more selected bets could not be found")
		}

		betsByID := make(map[uint]models.Bet, len(bets))
		nowUTC := time.Now().UTC()
		for _, b := range bets {
			if !b.Active || b.Paid || (b.GameStartDate != nil && nowUTC.After(*b.GameStartDate)) {
				return fmt.Errorf("bet #%d (%s) is no longer open for betting", b.ID, truncateRunes(b.Description, 50))
			}
			betsByID[b.ID] = b
		}

		var multiCounts []struct {
			BetID uint
			Cnt   int64
		}
		if err := tx.Model(&models.BetOption{}).
			Select("bet_id, COUNT(*) AS cnt").
			Where("bet_id IN ? AND deleted_at IS NULL", betIDs).
			Group("bet_id").
			Having("COUNT(*) >= 3").
			Scan(&multiCounts).Error; err == nil && len(multiCounts) > 0 {
			b := betsByID[multiCounts[0].BetID]
			return fmt.Errorf("bet #%d (%s) has 3+ options and cannot be combined into parlays yet", b.ID, truncateRunes(b.Description, 50))
		}

		var user models.User
		res := tx.FirstOrCreate(&user, models.User{DiscordID: discordID, GuildID: guildID})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 1 && startingPoints > 0 {
			user.Points = startingPoints
			if err := tx.Save(&user).Error; err != nil {
				return err
			}
		}
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&user, user.ID).Error; err != nil {
			return err
		}
		if user.BetLockoutUntil != nil && time.Now().Before(*user.BetLockoutUntil) {
			return fmt.Errorf("you are currently locked out from betting until %s", user.BetLockoutUntil.Format(time.Kitchen))
		}
		if user.Points < float64(amount) {
			return fmt.Errorf("insufficient points (balance: %.1f)", user.Points)
		}

		oddsList := make([]int, 0, len(legs))
		for _, leg := range legs {
			b := betsByID[leg.BetID]
			oddsList = append(oddsList, common.GetOddsFromBet(b, leg.Option))
		}
		oddsMultiplier := common.CalculateParlayOddsMultiplier(oddsList)

		now := time.Now()
		updates := map[string]interface{}{
			"points":         gorm.Expr("points - ?", float64(amount)),
			"last_active_at": &now,
		}
		if strings.TrimSpace(username) != "" {
			updates["username"] = username
		}
		deduct := tx.Model(&models.User{}).
			Where("id = ? AND points >= ?", user.ID, float64(amount)).
			Updates(updates)
		if deduct.Error != nil {
			return deduct.Error
		}
		if deduct.RowsAffected == 0 {
			return fmt.Errorf("insufficient points (balance: %.1f)", user.Points)
		}

		parlay := models.Parlay{
			UserID:    user.ID,
			GuildID:   guildID,
			Amount:    amount,
			TotalOdds: oddsMultiplier,
			Status:    "pending",
		}
		if err := tx.Create(&parlay).Error; err != nil {
			return err
		}

		entries := make([]models.ParlayEntry, 0, len(legs))
		for _, leg := range legs {
			b := betsByID[leg.BetID]
			var spreadCopy *float64
			if b.Spread != nil {
				v := *b.Spread
				spreadCopy = &v
			}
			entry := models.ParlayEntry{
				ParlayID:       parlay.ID,
				BetID:          b.ID,
				SelectedOption: leg.Option,
				Spread:         spreadCopy,
				AmericanOdds:   common.GetOddsFromBet(b, leg.Option),
				Resolved:       false,
				Won:            nil,
			}
			if err := tx.Create(&entry).Error; err != nil {
				return err
			}
			entry.Bet = b
			entries = append(entries, entry)
		}
		parlay.ParlayEntries = entries

		out = PlaceParlayResult{
			Parlay:          parlay,
			BetsByID:        betsByID,
			RemainingPoints: math.Round((user.Points-float64(amount))*10) / 10,
			PotentialPayout: common.CalculateParlayPayout(amount, oddsMultiplier),
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	economyService.RecordQuestEvent(db, guildID, discordID, models.QuestEventParlayPlaced, 1)
	economyService.RecordQuestEvent(db, guildID, discordID, models.QuestEventBetWagered, amount)
	return &out, nil
}

// BuildParlayTicketEmbed formats a public parlay ticket embed for the server's betting channel.
func BuildParlayTicketEmbed(bettorDisplay string, parlay models.Parlay, betsByID map[uint]models.Bet) *discordgo.MessageEmbed {
	potentialPayout := common.CalculateParlayPayout(parlay.Amount, parlay.TotalOdds)
	oddsStr := common.FormatParlayOdds(parlay.TotalOdds)

	var desc strings.Builder
	if strings.TrimSpace(bettorDisplay) != "" {
		desc.WriteString(fmt.Sprintf("**Bettor:** %s\n", bettorDisplay))
	}
	desc.WriteString(fmt.Sprintf("**Wager:** %d pts • **Odds:** %s • **To Win:** %.1f pts\n\n", parlay.Amount, oddsStr, potentialPayout))

	for idx, entry := range parlay.ParlayEntries {
		bet := entry.Bet
		if bet.ID == 0 && betsByID != nil {
			bet = betsByID[entry.BetID]
		}
		optName := bet.Option1
		if entry.SelectedOption == 2 {
			optName = bet.Option2
		}
		odds := entry.AmericanOdds
		if odds == 0 && bet.ID != 0 {
			odds = common.GetOddsFromBet(bet, entry.SelectedOption)
		}
		desc.WriteString(fmt.Sprintf("%d. **%s** (%s) — *%s*\n",
			idx+1,
			truncateRunes(optName, 60),
			common.FormatOdds(float64(odds)),
			truncateRunes(bet.Description, 70),
		))
	}

	return &discordgo.MessageEmbed{
		Title:       fmt.Sprintf("🎟️ %d-Leg Parlay Placed", len(parlay.ParlayEntries)),
		Description: desc.String(),
		Color:       0xff7346,
		Footer: &discordgo.MessageEmbedFooter{
			Text: fmt.Sprintf("Parlay #%d • Good luck!", parlay.ID),
		},
	}
}

// AnnounceParlayToChannel posts the public parlay ticket embed to the guild's betting channel.
func AnnounceParlayToChannel(
	s *discordgo.Session,
	db *gorm.DB,
	guildID string,
	fallbackChannelID string,
	bettorDisplay string,
	parlay models.Parlay,
	betsByID map[uint]models.Bet,
) {
	if s == nil {
		return
	}
	targetChannel := fallbackChannelID
	if db != nil {
		var g models.Guild
		if err := db.Where("guild_id = ?", guildID).First(&g).Error; err == nil && g.BetChannelID != "" {
			targetChannel = g.BetChannelID
		}
	}
	if targetChannel == "" {
		return
	}
	embed := BuildParlayTicketEmbed(bettorDisplay, parlay, betsByID)
	if _, err := s.ChannelMessageSendEmbed(targetChannel, embed); err != nil {
		log.Printf("Error posting public parlay ticket embed to channel %s: %v", targetChannel, err)
	}
}

func fetchOpenParlayBets(db *gorm.DB, guildID string) ([]models.Bet, error) {
	var allOpen []models.Bet
	if err := db.Where("active = ? AND paid = ? AND guild_id = ?", true, false, guildID).Order("id DESC").Find(&allOpen).Error; err != nil {
		return nil, err
	}
	multiBetIDs := make(map[uint]bool)
	if len(allOpen) > 0 {
		ids := make([]uint, 0, len(allOpen))
		for _, b := range allOpen {
			ids = append(ids, b.ID)
		}
		var multiRows []struct {
			BetID uint
		}
		if err := db.Model(&models.BetOption{}).
			Select("bet_id").
			Where("bet_id IN ? AND deleted_at IS NULL", ids).
			Group("bet_id").
			Having("COUNT(*) >= 3").
			Scan(&multiRows).Error; err == nil {
			for _, mr := range multiRows {
				multiBetIDs[mr.BetID] = true
			}
		}
	}
	nowUTC := time.Now().UTC()
	eligible := make([]models.Bet, 0, len(allOpen))
	for _, b := range allOpen {
		if multiBetIDs[b.ID] {
			continue
		}
		if b.GameStartDate != nil && nowUTC.After(*b.GameStartDate) {
			continue
		}
		eligible = append(eligible, b)
	}
	return eligible, nil
}

func filterParlayBets(openBets []models.Bet, query string, excludeBetIDs map[uint]bool) []models.Bet {
	q := strings.ToLower(strings.TrimSpace(query))
	qID := strings.TrimPrefix(q, "#")

	out := make([]models.Bet, 0, len(openBets))
	for _, bet := range openBets {
		if excludeBetIDs != nil && excludeBetIDs[bet.ID] {
			continue
		}
		if q == "" {
			out = append(out, bet)
			continue
		}
		idStr := strconv.Itoa(int(bet.ID))
		if idStr == qID ||
			strings.Contains(strings.ToLower(bet.Description), q) ||
			strings.Contains(strings.ToLower(bet.Option1), q) ||
			strings.Contains(strings.ToLower(bet.Option2), q) {
			out = append(out, bet)
		}
	}
	return out
}

func createProgressBar(selected, total int) string {
	if total <= 0 {
		return "▱▱▱▱▱▱▱▱▱▱ 0%"
	}
	filled := int(float64(selected) / float64(total) * 10)
	if filled > 10 {
		filled = 10
	}
	bar := strings.Repeat("▰", filled) + strings.Repeat("▱", 10-filled)
	percentage := int(float64(selected) / float64(total) * 100)
	return fmt.Sprintf("%s %d%% (%d/%d)", bar, percentage, selected, total)
}

func parlayLegCountBar(legs int) string {
	if legs < 0 {
		legs = 0
	}
	if legs > MaxParlayLegs {
		legs = MaxParlayLegs
	}
	return fmt.Sprintf("%s%s %d/%d legs", strings.Repeat("▰", legs), strings.Repeat("▱", MaxParlayLegs-legs), legs, MaxParlayLegs)
}

func digitEmoji(n int) string {
	switch n {
	case 1:
		return "1️⃣"
	case 2:
		return "2️⃣"
	case 3:
		return "3️⃣"
	case 4:
		return "4️⃣"
	case 5:
		return "5️⃣"
	case 6:
		return "6️⃣"
	case 7:
		return "7️⃣"
	case 8:
		return "8️⃣"
	default:
		return fmt.Sprintf("%d.", n)
	}
}

func buildParlayBoardResponseData(
	sessionID string,
	sess *ParlaySlipSession,
	openBets []models.Bet,
	warning string,
) *discordgo.InteractionResponseData {
	pickedOptionByBet := make(map[uint]int, len(sess.Legs))
	oddsList := make([]int, 0, len(sess.Legs))
	for _, leg := range sess.Legs {
		pickedOptionByBet[leg.BetID] = leg.Option
		oddsList = append(oddsList, leg.AmericanOdds)
	}

	matchingBets := filterParlayBets(openBets, sess.SearchQuery, nil)
	totalPages := (len(matchingBets) + parlayBoardPerPage - 1) / parlayBoardPerPage
	if totalPages < 1 {
		totalPages = 1
	}
	if sess.Page < 0 {
		sess.Page = 0
	}
	if sess.Page >= totalPages {
		sess.Page = totalPages - 1
	}

	var pageBets []models.Bet
	if len(matchingBets) > 0 {
		start := sess.Page * parlayBoardPerPage
		end := start + parlayBoardPerPage
		if end > len(matchingBets) {
			end = len(matchingBets)
		}
		pageBets = matchingBets[start:end]
	}

	var desc strings.Builder
	desc.WriteString(parlayLegCountBar(len(sess.Legs)))
	if len(sess.Legs) >= MinParlayLegs {
		mult := common.CalculateParlayOddsMultiplier(oddsList)
		desc.WriteString(fmt.Sprintf("  •  **Combined Odds: %s**", common.FormatParlayOdds(mult)))
	}
	desc.WriteString("\n")

	if sess.SearchQuery != "" {
		desc.WriteString(fmt.Sprintf("🔎 Filter: **%q** — %d match(es) (Page %d/%d)\n", sess.SearchQuery, len(matchingBets), sess.Page+1, totalPages))
	} else {
		desc.WriteString(fmt.Sprintf("📋 Page **%d/%d** • **%d** open bets\n", sess.Page+1, totalPages, len(openBets)))
	}

	if len(sess.Legs) > 0 {
		picks := make([]string, 0, len(sess.Legs))
		for _, leg := range sess.Legs {
			picks = append(picks, fmt.Sprintf("**%s** (%s)", truncateRunes(leg.OptionName, 28), common.FormatOdds(float64(leg.AmericanOdds))))
		}
		desc.WriteString("\n🎟️ **Slip:** " + strings.Join(picks, " • "))
	} else {
		desc.WriteString("\nTap any team button below to add legs to your parlay slip!")
	}

	if warning != "" {
		desc.WriteString("\n\n" + warning)
	}
	if len(matchingBets) == 0 {
		if sess.SearchQuery != "" {
			desc.WriteString(fmt.Sprintf("\n\nNo open bets matched **%q**. Click **Clear Filter** or try another search.", sess.SearchQuery))
		} else {
			desc.WriteString("\n\nNo open bets are currently available.")
		}
	}

	var fields []*discordgo.MessageEmbedField
	for idx, bet := range pageBets {
		betTitle := strings.TrimSpace(bet.Description)
		if betTitle == "" {
			betTitle = fmt.Sprintf("Bet #%d", bet.ID)
		}
		opt1 := strings.TrimSpace(bet.Option1)
		if opt1 == "" {
			opt1 = "Option 1"
		}
		opt2 := strings.TrimSpace(bet.Option2)
		if opt2 == "" {
			opt2 = "Option 2"
		}
		o1Str := common.FormatOdds(float64(bet.Odds1))
		o2Str := common.FormatOdds(float64(bet.Odds2))

		picked := pickedOptionByBet[bet.ID]
		var val string
		switch picked {
		case 1:
			val = fmt.Sprintf("✅ **%s** (%s)\n⚪ %s (%s)", opt1, o1Str, opt2, o2Str)
		case 2:
			val = fmt.Sprintf("⚪ %s (%s)\n✅ **%s** (%s)", opt1, o1Str, opt2, o2Str)
		default:
			val = fmt.Sprintf("🔹 %s (%s)\n🔸 %s (%s)", opt1, o1Str, opt2, o2Str)
		}

		fields = append(fields, &discordgo.MessageEmbedField{
			Name:   truncateRunes(fmt.Sprintf("%s %s", digitEmoji(idx+1), betTitle), 256),
			Value:  truncateRunes(val, 1024),
			Inline: true,
		})
	}

	color := 0x5865F2
	if len(sess.Legs) >= MinParlayLegs {
		color = 0x57F287
	}

	embed := &discordgo.MessageEmbed{
		Title:       "🎯 Parlay Sportsbook",
		Description: desc.String(),
		Fields:      fields,
		Color:       color,
		Footer: &discordgo.MessageEmbedFooter{
			Text: fmt.Sprintf("Tap team buttons to toggle picks • 2-%d legs • Tap Review Slip to confirm & flip sides", MaxParlayLegs),
		},
	}

	var components []discordgo.MessageComponent

	// Rows 0 & 1: 2 matchups (4 clickable team buttons) per row
	var currentRow []discordgo.MessageComponent
	for idx, bet := range pageBets {
		if len(currentRow) >= 4 {
			components = append(components, discordgo.ActionsRow{Components: currentRow})
			currentRow = []discordgo.MessageComponent{}
		}
		opt1 := strings.TrimSpace(bet.Option1)
		if opt1 == "" {
			opt1 = "Option 1"
		}
		opt2 := strings.TrimSpace(bet.Option2)
		if opt2 == "" {
			opt2 = "Option 2"
		}
		picked := pickedOptionByBet[bet.ID]
		style1 := discordgo.PrimaryButton
		style2 := discordgo.SecondaryButton
		if picked == 1 {
			style1 = discordgo.SuccessButton
		} else if picked == 2 {
			style2 = discordgo.SuccessButton
		}

		currentRow = append(currentRow,
			discordgo.Button{
				Label:    fmt.Sprintf("%s %s (%s)", digitEmoji(idx+1), truncateRunes(opt1, 52), common.FormatOdds(float64(bet.Odds1))),
				CustomID: fmt.Sprintf("parlay_board_pick_%s_%d_1", sessionID, bet.ID),
				Style:    style1,
			},
			discordgo.Button{
				Label:    fmt.Sprintf("%s %s (%s)", digitEmoji(idx+1), truncateRunes(opt2, 52), common.FormatOdds(float64(bet.Odds2))),
				CustomID: fmt.Sprintf("parlay_board_pick_%s_%d_2", sessionID, bet.ID),
				Style:    style2,
			},
		)
	}
	if len(currentRow) > 0 {
		components = append(components, discordgo.ActionsRow{Components: currentRow})
	}

	// Row 2: Navigation, Search, Clear Filter (if active), Review Slip (4 or 5 buttons <= 5 max)
	navButtons := []discordgo.MessageComponent{
		discordgo.Button{
			Label:    "◀ Prev",
			CustomID: fmt.Sprintf("parlay_board_prev_%s", sessionID),
			Style:    discordgo.SecondaryButton,
			Disabled: sess.Page == 0,
		},
		discordgo.Button{
			Label:    "Next ▶",
			CustomID: fmt.Sprintf("parlay_board_next_%s", sessionID),
			Style:    discordgo.SecondaryButton,
			Disabled: sess.Page >= totalPages-1,
		},
		discordgo.Button{
			Label:    "Search",
			CustomID: fmt.Sprintf("parlay_slip_search_%s", sessionID),
			Style:    discordgo.PrimaryButton,
			Emoji:    &discordgo.ComponentEmoji{Name: "🔍"},
		},
	}
	if sess.SearchQuery != "" {
		navButtons = append(navButtons, discordgo.Button{
			Label:    "Clear Filter",
			CustomID: fmt.Sprintf("parlay_slip_clearfilter_%s", sessionID),
			Style:    discordgo.SecondaryButton,
		})
	}
	navButtons = append(navButtons, discordgo.Button{
		Label:    fmt.Sprintf("Review Slip (%d) →", len(sess.Legs)),
		CustomID: fmt.Sprintf("parlay_board_review_%s", sessionID),
		Style:    discordgo.SuccessButton,
		Disabled: len(sess.Legs) < MinParlayLegs || len(sess.Legs) > MaxParlayLegs,
	})
	components = append(components, discordgo.ActionsRow{Components: navButtons})

	// Row 3: Cancel + Deep link to Web Portal Sportsbook
	portalURL := fmt.Sprintf("%s/?guild=%s&tab=betting", common.ResolveWebPortalURL(), sess.GuildID)
	components = append(components, discordgo.ActionsRow{
		Components: []discordgo.MessageComponent{
			discordgo.Button{
				Label:    "Cancel",
				CustomID: fmt.Sprintf("parlay_cancel_%s", sessionID),
				Style:    discordgo.DangerButton,
			},
			discordgo.Button{
				Label: "Build in Web Portal",
				Style: discordgo.LinkButton,
				URL:   portalURL,
				Emoji: &discordgo.ComponentEmoji{Name: "🌐"},
			},
		},
	})

	return &discordgo.InteractionResponseData{
		Content:    "",
		Embeds:     []*discordgo.MessageEmbed{embed},
		Components: components,
		Flags:      discordgo.MessageFlagsEphemeral,
	}
}

func buildParlayReviewResponseData(
	sessionID string,
	sess *ParlaySlipSession,
	warning string,
) *discordgo.InteractionResponseData {
	oddsList := make([]int, 0, len(sess.Legs))
	for _, leg := range sess.Legs {
		oddsList = append(oddsList, leg.AmericanOdds)
	}
	mult := common.CalculateParlayOddsMultiplier(oddsList)

	var desc strings.Builder
	desc.WriteString(createProgressBar(len(sess.Legs), len(sess.Legs)))
	desc.WriteString(fmt.Sprintf("\n\n🔥 **Combined Odds:** %s", common.FormatParlayOdds(mult)))
	desc.WriteString("\nTap any button below to flip a pick before placing, or go **Back to Board** to add/remove legs.")
	if warning != "" {
		desc.WriteString("\n\n" + warning)
	}

	var fields []*discordgo.MessageEmbedField
	var actionRows []discordgo.MessageComponent
	var currentRow []discordgo.MessageComponent

	for idx, leg := range sess.Legs {
		opt1 := leg.Option1
		opt2 := leg.Option2
		o1Str := common.FormatOdds(float64(leg.Odds1))
		o2Str := common.FormatOdds(float64(leg.Odds2))

		var fieldVal string
		if leg.Option == 1 {
			fieldVal = fmt.Sprintf("**%s**\n✅ **%s** (%s)\n⚪ %s (%s)", truncateRunes(leg.Description, 60), opt1, o1Str, opt2, o2Str)
		} else {
			fieldVal = fmt.Sprintf("**%s**\n⚪ %s (%s)\n✅ **%s** (%s)", truncateRunes(leg.Description, 60), opt1, o1Str, opt2, o2Str)
		}

		fields = append(fields, &discordgo.MessageEmbedField{
			Name:   fmt.Sprintf("Leg %d", idx+1),
			Value:  truncateRunes(fieldVal, 1024),
			Inline: true,
		})

		if len(currentRow) >= 4 {
			actionRows = append(actionRows, discordgo.ActionsRow{Components: currentRow})
			currentRow = []discordgo.MessageComponent{}
		}

		style1 := discordgo.PrimaryButton
		style2 := discordgo.SecondaryButton
		if leg.Option == 1 {
			style1 = discordgo.SuccessButton
		} else {
			style2 = discordgo.SuccessButton
		}

		currentRow = append(currentRow,
			discordgo.Button{
				Label:    fmt.Sprintf("%s %s", digitEmoji(idx+1), truncateRunes(opt1, 65)),
				CustomID: fmt.Sprintf("parlay_review_flip_%s_%d_1", sessionID, leg.BetID),
				Style:    style1,
			},
			discordgo.Button{
				Label:    fmt.Sprintf("%s %s", digitEmoji(idx+1), truncateRunes(opt2, 65)),
				CustomID: fmt.Sprintf("parlay_review_flip_%s_%d_2", sessionID, leg.BetID),
				Style:    style2,
			},
		)
	}
	if len(currentRow) > 0 {
		actionRows = append(actionRows, discordgo.ActionsRow{Components: currentRow})
	}

	actionRows = append(actionRows, discordgo.ActionsRow{
		Components: []discordgo.MessageComponent{
			discordgo.Button{
				Label:    "← Back to Board",
				CustomID: fmt.Sprintf("parlay_review_back_%s", sessionID),
				Style:    discordgo.SecondaryButton,
			},
			discordgo.Button{
				Label:    "Enter Wager",
				CustomID: fmt.Sprintf("parlay_slip_submit_%s", sessionID),
				Style:    discordgo.SuccessButton,
				Emoji:    &discordgo.ComponentEmoji{Name: "✅"},
				Disabled: len(sess.Legs) < MinParlayLegs || len(sess.Legs) > MaxParlayLegs,
			},
			discordgo.Button{
				Label:    "Cancel",
				CustomID: fmt.Sprintf("parlay_cancel_%s", sessionID),
				Style:    discordgo.DangerButton,
			},
		},
	})

	embed := &discordgo.MessageEmbed{
		Title:       fmt.Sprintf("🎯 Review Your %d-Leg Parlay", len(sess.Legs)),
		Description: desc.String(),
		Fields:      fields,
		Color:       0x57F287,
		Footer: &discordgo.MessageEmbedFooter{
			Text: fmt.Sprintf("%d/%d legs locked in • Tap any side to flip • Click Enter Wager when ready", len(sess.Legs), len(sess.Legs)),
		},
	}

	return &discordgo.InteractionResponseData{
		Content:    "",
		Embeds:     []*discordgo.MessageEmbed{embed},
		Components: actionRows,
		Flags:      discordgo.MessageFlagsEphemeral,
	}
}

func CreateParlaySelector(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB) {
	openBets, err := fetchOpenParlayBets(db, i.GuildID)
	if err != nil {
		common.SendError(s, i, err, db)
		return
	}
	var guild models.Guild
	var guildPtr *models.Guild
	if db != nil && i.GuildID != "" {
		if gErr := db.Where("guild_id = ?", i.GuildID).First(&guild).Error; gErr == nil {
			guildPtr = &guild
		}
	}
	loc := i18n.InteractionLocale(i, guildPtr)

	if len(openBets) < MinParlayLegs {
		err := s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseChannelMessageWithSource,
			Data: &discordgo.InteractionResponseData{
				Content: i18n.T(loc, "parlay.need_two", map[string]any{"count": len(openBets)}),
				Flags:   discordgo.MessageFlagsEphemeral,
			},
		})
		if err != nil {
			common.SendError(s, i, err, db)
		}
		return
	}

	sessionID := i.Interaction.ID
	sess := &ParlaySlipSession{
		GuildID:   i.GuildID,
		ChannelID: i.ChannelID,
		Stage:     "board",
		Page:      0,
		Legs:      []ParlaySlipLeg{},
	}
	StoreParlaySlipSession(sessionID, sess)

	data := buildParlayBoardResponseData(sessionID, sess, openBets, "")
	if err := s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseChannelMessageWithSource,
		Data: data,
	}); err != nil {
		CleanupParlaySlipSession(sessionID)
		common.SendError(s, i, err, db)
	}
}

func parseBoardOrReviewPickID(customID string, prefix string) (string, uint, int, error) {
	rest := strings.TrimPrefix(customID, prefix)
	parts := strings.Split(rest, "_")
	if len(parts) != 3 {
		return "", 0, 0, fmt.Errorf("invalid parlay pick custom ID")
	}
	sessionID := parts[0]
	betID, err := strconv.Atoi(parts[1])
	if err != nil || betID <= 0 {
		return "", 0, 0, fmt.Errorf("invalid bet ID")
	}
	opt, err := strconv.Atoi(parts[2])
	if err != nil || (opt != 1 && opt != 2) {
		return "", 0, 0, fmt.Errorf("invalid option")
	}
	return sessionID, uint(betID), opt, nil
}

func HandleParlayBoardPick(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB, customID string) error {
	sessionID, betID, option, err := parseBoardOrReviewPickID(customID, "parlay_board_pick_")
	if err != nil {
		return err
	}

	openBets, err := fetchOpenParlayBets(db, i.GuildID)
	if err != nil {
		return err
	}
	var chosenBet *models.Bet
	for idx := range openBets {
		if openBets[idx].ID == betID {
			chosenBet = &openBets[idx]
			break
		}
	}

	parlaySlipMu.Lock()
	sess, exists := parlaySlipMap[sessionID]
	if !exists {
		parlaySlipMu.Unlock()
		return s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseChannelMessageWithSource,
			Data: &discordgo.InteractionResponseData{
				Content: "Parlay session expired. Please run `/create-parlay` again.",
				Flags:   discordgo.MessageFlagsEphemeral,
			},
		})
	}
	if i.Message != nil {
		sess.MessageID = i.Message.ID
		sess.ChannelID = i.ChannelID
	}

	warning := ""
	existingIdx := -1
	for idx, leg := range sess.Legs {
		if leg.BetID == betID {
			existingIdx = idx
			break
		}
	}

	if existingIdx >= 0 {
		if sess.Legs[existingIdx].Option == option {
			// Clicking the green selected side toggles it off
			sess.Legs = append(sess.Legs[:existingIdx], sess.Legs[existingIdx+1:]...)
		} else if chosenBet != nil {
			// Clicking the opposing side flips the pick in place
			optName := chosenBet.Option1
			if option == 2 {
				optName = chosenBet.Option2
			}
			sess.Legs[existingIdx].Option = option
			sess.Legs[existingIdx].OptionName = optName
			sess.Legs[existingIdx].AmericanOdds = common.GetOddsFromBet(*chosenBet, option)
		}
	} else {
		if chosenBet == nil {
			warning = "⚠️ That bet is no longer open."
		} else if len(sess.Legs) >= MaxParlayLegs {
			warning = fmt.Sprintf("⚠️ Max **%d** legs reached! Tap a green button to remove a leg, or click **Review Slip**.", MaxParlayLegs)
		} else {
			optName := chosenBet.Option1
			if option == 2 {
				optName = chosenBet.Option2
			}
			sess.Legs = append(sess.Legs, ParlaySlipLeg{
				BetID:        chosenBet.ID,
				Option:       option,
				Description:  chosenBet.Description,
				Option1:      chosenBet.Option1,
				Option2:      chosenBet.Option2,
				Odds1:        chosenBet.Odds1,
				Odds2:        chosenBet.Odds2,
				OptionName:   optName,
				AmericanOdds: common.GetOddsFromBet(*chosenBet, option),
			})
		}
	}

	sess.Stage = "board"
	data := buildParlayBoardResponseData(sessionID, sess, openBets, warning)
	parlaySlipMu.Unlock()

	return s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseUpdateMessage,
		Data: data,
	})
}

func HandleParlayBoardNav(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB, customID string) error {
	var sessionID string
	delta := 0
	if strings.HasPrefix(customID, "parlay_board_prev_") {
		sessionID = strings.TrimPrefix(customID, "parlay_board_prev_")
		delta = -1
	} else if strings.HasPrefix(customID, "parlay_board_next_") {
		sessionID = strings.TrimPrefix(customID, "parlay_board_next_")
		delta = 1
	} else {
		return fmt.Errorf("invalid parlay board nav custom ID")
	}

	openBets, err := fetchOpenParlayBets(db, i.GuildID)
	if err != nil {
		return err
	}

	parlaySlipMu.Lock()
	sess, exists := parlaySlipMap[sessionID]
	if !exists {
		parlaySlipMu.Unlock()
		return s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseChannelMessageWithSource,
			Data: &discordgo.InteractionResponseData{
				Content: "Parlay session expired. Please run `/create-parlay` again.",
				Flags:   discordgo.MessageFlagsEphemeral,
			},
		})
	}
	sess.Stage = "board"
	sess.Page += delta
	data := buildParlayBoardResponseData(sessionID, sess, openBets, "")
	parlaySlipMu.Unlock()

	return s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseUpdateMessage,
		Data: data,
	})
}

func HandleParlayBoardReview(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB, customID string) error {
	sessionID := strings.TrimPrefix(customID, "parlay_board_review_")

	parlaySlipMu.Lock()
	sess, exists := parlaySlipMap[sessionID]
	if !exists {
		parlaySlipMu.Unlock()
		return s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseChannelMessageWithSource,
			Data: &discordgo.InteractionResponseData{
				Content: "Parlay session expired. Please run `/create-parlay` again.",
				Flags:   discordgo.MessageFlagsEphemeral,
			},
		})
	}
	if len(sess.Legs) < MinParlayLegs {
		parlaySlipMu.Unlock()
		return s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseChannelMessageWithSource,
			Data: &discordgo.InteractionResponseData{
				Content: fmt.Sprintf("Pick at least %d legs before reviewing your slip.", MinParlayLegs),
				Flags:   discordgo.MessageFlagsEphemeral,
			},
		})
	}
	sess.Stage = "review"
	data := buildParlayReviewResponseData(sessionID, sess, "")
	parlaySlipMu.Unlock()

	return s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseUpdateMessage,
		Data: data,
	})
}

func HandleParlayReviewFlip(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB, customID string) error {
	sessionID, betID, option, err := parseBoardOrReviewPickID(customID, "parlay_review_flip_")
	if err != nil {
		return err
	}

	parlaySlipMu.Lock()
	sess, exists := parlaySlipMap[sessionID]
	if !exists {
		parlaySlipMu.Unlock()
		return s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseChannelMessageWithSource,
			Data: &discordgo.InteractionResponseData{
				Content: "Parlay session expired. Please run `/create-parlay` again.",
				Flags:   discordgo.MessageFlagsEphemeral,
			},
		})
	}
	for idx := range sess.Legs {
		if sess.Legs[idx].BetID == betID {
			sess.Legs[idx].Option = option
			if option == 1 {
				sess.Legs[idx].OptionName = sess.Legs[idx].Option1
				sess.Legs[idx].AmericanOdds = sess.Legs[idx].Odds1
			} else {
				sess.Legs[idx].OptionName = sess.Legs[idx].Option2
				sess.Legs[idx].AmericanOdds = sess.Legs[idx].Odds2
			}
			break
		}
	}
	sess.Stage = "review"
	data := buildParlayReviewResponseData(sessionID, sess, "")
	parlaySlipMu.Unlock()

	return s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseUpdateMessage,
		Data: data,
	})
}

func HandleParlayReviewBack(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB, customID string) error {
	sessionID := strings.TrimPrefix(customID, "parlay_review_back_")

	openBets, err := fetchOpenParlayBets(db, i.GuildID)
	if err != nil {
		return err
	}

	parlaySlipMu.Lock()
	sess, exists := parlaySlipMap[sessionID]
	if !exists {
		parlaySlipMu.Unlock()
		return s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseChannelMessageWithSource,
			Data: &discordgo.InteractionResponseData{
				Content: "Parlay session expired. Please run `/create-parlay` again.",
				Flags:   discordgo.MessageFlagsEphemeral,
			},
		})
	}
	sess.Stage = "board"
	data := buildParlayBoardResponseData(sessionID, sess, openBets, "")
	parlaySlipMu.Unlock()

	return s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseUpdateMessage,
		Data: data,
	})
}

func HandleParlaySlipSearchOpen(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB, customID string) error {
	sessionID := strings.TrimPrefix(customID, "parlay_slip_search_")

	sess, exists := GetParlaySlipSession(sessionID)
	if !exists {
		return s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseChannelMessageWithSource,
			Data: &discordgo.InteractionResponseData{
				Content: "Parlay session expired. Please run `/create-parlay` again.",
				Flags:   discordgo.MessageFlagsEphemeral,
			},
		})
	}

	return s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseModal,
		Data: &discordgo.InteractionResponseData{
			Title:    "Search Open Bets",
			CustomID: fmt.Sprintf("parlay_slip_search_modal_%s", sessionID),
			Components: []discordgo.MessageComponent{
				discordgo.ActionsRow{
					Components: []discordgo.MessageComponent{
						discordgo.TextInput{
							CustomID:    "parlay_search_query",
							Label:       "Team, keyword, or Bet #ID",
							Style:       discordgo.TextInputShort,
							Placeholder: "e.g. Ohio State, Over, or #42",
							Value:       sess.SearchQuery,
							Required:    false,
							MaxLength:   60,
						},
					},
				},
			},
		},
	})
}

func HandleParlaySlipSearchSubmit(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB, customID string) error {
	sessionID := strings.TrimPrefix(customID, "parlay_slip_search_modal_")
	query := strings.TrimSpace(i.ModalSubmitData().Components[0].(*discordgo.ActionsRow).Components[0].(*discordgo.TextInput).Value)

	openBets, err := fetchOpenParlayBets(db, i.GuildID)
	if err != nil {
		return err
	}

	parlaySlipMu.Lock()
	sess, exists := parlaySlipMap[sessionID]
	if !exists {
		parlaySlipMu.Unlock()
		return s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseChannelMessageWithSource,
			Data: &discordgo.InteractionResponseData{
				Content: "Parlay session expired. Please run `/create-parlay` again.",
				Flags:   discordgo.MessageFlagsEphemeral,
			},
		})
	}
	sess.SearchQuery = query
	sess.Page = 0
	sess.Stage = "board"
	data := buildParlayBoardResponseData(sessionID, sess, openBets, "")
	parlaySlipMu.Unlock()

	return s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseUpdateMessage,
		Data: data,
	})
}

func HandleParlaySlipClearFilter(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB, customID string) error {
	sessionID := strings.TrimPrefix(customID, "parlay_slip_clearfilter_")

	openBets, err := fetchOpenParlayBets(db, i.GuildID)
	if err != nil {
		return err
	}

	parlaySlipMu.Lock()
	sess, exists := parlaySlipMap[sessionID]
	if !exists {
		parlaySlipMu.Unlock()
		return s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseChannelMessageWithSource,
			Data: &discordgo.InteractionResponseData{
				Content: "Parlay session expired. Please run `/create-parlay` again.",
				Flags:   discordgo.MessageFlagsEphemeral,
			},
		})
	}
	sess.SearchQuery = ""
	sess.Page = 0
	sess.Stage = "board"
	data := buildParlayBoardResponseData(sessionID, sess, openBets, "")
	parlaySlipMu.Unlock()

	return s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseUpdateMessage,
		Data: data,
	})
}

func HandleParlaySlipSubmit(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB, customID string) error {
	sessionID := strings.TrimPrefix(customID, "parlay_slip_submit_")

	parlaySlipMu.Lock()
	sess, exists := parlaySlipMap[sessionID]
	var legsCopy []ParlaySlipLeg
	if exists {
		if i.Message != nil {
			sess.MessageID = i.Message.ID
			sess.ChannelID = i.ChannelID
		}
		legsCopy = append([]ParlaySlipLeg(nil), sess.Legs...)
	}
	parlaySlipMu.Unlock()

	if !exists {
		return s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseChannelMessageWithSource,
			Data: &discordgo.InteractionResponseData{
				Content: "Parlay session expired. Please run `/create-parlay` again.",
				Flags:   discordgo.MessageFlagsEphemeral,
			},
		})
	}

	if len(legsCopy) < MinParlayLegs {
		return s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseChannelMessageWithSource,
			Data: &discordgo.InteractionResponseData{
				Content: fmt.Sprintf("Please add at least %d legs before placing your parlay.", MinParlayLegs),
				Flags:   discordgo.MessageFlagsEphemeral,
			},
		})
	}

	var user models.User
	if err := db.FirstOrCreate(&user, models.User{DiscordID: i.Member.User.ID, GuildID: i.GuildID}).Error; err != nil {
		return err
	}

	oddsList := make([]int, 0, len(legsCopy))
	for _, leg := range legsCopy {
		oddsList = append(oddsList, leg.AmericanOdds)
	}
	oddsMultiplier := common.CalculateParlayOddsMultiplier(oddsList)
	modalTitle := truncateRunes(fmt.Sprintf("Parlay Wager (%s)", common.FormatParlayOdds(oddsMultiplier)), 45)

	return s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseModal,
		Data: &discordgo.InteractionResponseData{
			Title:    modalTitle,
			CustomID: fmt.Sprintf("parlay_amount_%s", sessionID),
			Components: []discordgo.MessageComponent{
				discordgo.ActionsRow{
					Components: []discordgo.MessageComponent{
						discordgo.TextInput{
							CustomID:    "parlay_amount_input",
							Label:       fmt.Sprintf("Bet Amount (Max: %.0f pts)", math.Floor(user.Points)),
							Style:       discordgo.TextInputShort,
							Placeholder: "Enter whole point amount",
							Required:    true,
						},
					},
				},
			},
		},
	})
}

func HandleParlayAmount(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB, customID string) error {
	sessionID := strings.TrimPrefix(customID, "parlay_amount_")

	parlaySlipMu.RLock()
	sess, exists := parlaySlipMap[sessionID]
	var legs []ParlayLegInput
	var channelID string
	if exists {
		channelID = sess.ChannelID
		legs = make([]ParlayLegInput, 0, len(sess.Legs))
		for _, leg := range sess.Legs {
			legs = append(legs, ParlayLegInput{BetID: leg.BetID, Option: leg.Option})
		}
	}
	parlaySlipMu.RUnlock()

	if !exists {
		return s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseChannelMessageWithSource,
			Data: &discordgo.InteractionResponseData{
				Content: "Parlay session expired. Please run `/create-parlay` again.",
				Flags:   discordgo.MessageFlagsEphemeral,
			},
		})
	}

	amountStr := strings.TrimSpace(i.ModalSubmitData().Components[0].(*discordgo.ActionsRow).Components[0].(*discordgo.TextInput).Value)
	amount, err := strconv.Atoi(amountStr)
	if err != nil || amount <= 0 {
		return s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseChannelMessageWithSource,
			Data: &discordgo.InteractionResponseData{
				Content: "Invalid bet amount. Please enter a positive whole number.",
				Flags:   discordgo.MessageFlagsEphemeral,
			},
		})
	}

	var startingPoints float64
	var guild models.Guild
	if err := db.Where("guild_id = ?", i.GuildID).First(&guild).Error; err == nil {
		startingPoints = guild.StartingPoints
	}

	username := common.GetUsernameFromUser(i.Member.User)
	placed, err := PlaceParlay(db, i.GuildID, i.Member.User.ID, username, startingPoints, amount, legs)
	if err != nil {
		return s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseChannelMessageWithSource,
			Data: &discordgo.InteractionResponseData{
				Content: fmt.Sprintf("Could not place parlay: %s", err.Error()),
				Flags:   discordgo.MessageFlagsEphemeral,
			},
		})
	}

	CleanupParlaySlipSession(sessionID)

	var summary strings.Builder
	summary.WriteString("**Parlay Placed Successfully!**\n\n")
	for idx, entry := range placed.Parlay.ParlayEntries {
		bet := entry.Bet
		optName := bet.Option1
		if entry.SelectedOption == 2 {
			optName = bet.Option2
		}
		summary.WriteString(fmt.Sprintf("%d. **%s** (%s) — *%s*\n",
			idx+1, optName, common.FormatOdds(float64(entry.AmericanOdds)), bet.Description))
	}
	summary.WriteString(fmt.Sprintf("\n**Amount:** %d points\n", placed.Parlay.Amount))
	summary.WriteString(fmt.Sprintf("**Combined Odds:** %s\n", common.FormatParlayOdds(placed.Parlay.TotalOdds)))
	summary.WriteString(fmt.Sprintf("**Potential Payout:** %.1f points\n", placed.PotentialPayout))
	summary.WriteString(fmt.Sprintf("**Remaining Points:** %.1f", placed.RemainingPoints))

	successEmbed := &discordgo.MessageEmbed{
		Title:       fmt.Sprintf("✅ %d-Leg Parlay Placed", len(placed.Parlay.ParlayEntries)),
		Description: summary.String(),
		Color:       0x57F287,
	}

	// Update the ephemeral parlay slip directly into the receipt (falls back to new ephemeral if needed)
	if err := s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseUpdateMessage,
		Data: &discordgo.InteractionResponseData{
			Content:    "",
			Embeds:     []*discordgo.MessageEmbed{successEmbed},
			Components: []discordgo.MessageComponent{},
			Flags:      discordgo.MessageFlagsEphemeral,
		},
	}); err != nil {
		_ = s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseChannelMessageWithSource,
			Data: &discordgo.InteractionResponseData{
				Embeds: []*discordgo.MessageEmbed{successEmbed},
				Flags:  discordgo.MessageFlagsEphemeral,
			},
		})
	}

	if channelID == "" {
		channelID = i.ChannelID
	}
	bettorMention := fmt.Sprintf("<@%s>", i.Member.User.ID)
	AnnounceParlayToChannel(s, db, i.GuildID, channelID, bettorMention, placed.Parlay, placed.BetsByID)

	return nil
}

func HandleParlayCancel(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB, customID string) error {
	sessionID := strings.TrimPrefix(customID, "parlay_cancel_")
	CleanupParlaySlipSession(sessionID)

	return s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseUpdateMessage,
		Data: &discordgo.InteractionResponseData{
			Content:    "❌ Parlay creation cancelled.",
			Embeds:     []*discordgo.MessageEmbed{},
			Components: []discordgo.MessageComponent{},
			Flags:      discordgo.MessageFlagsEphemeral,
		},
	})
}

func evaluateParlayLegWin(bet models.Bet, entry models.ParlayEntry, winningOption int, scoreDiff int) bool {
	if bet.Spread == nil {
		return winningOption > 0 && entry.SelectedOption == winningOption
	}
	if scoreDiff == 0 {
		return winningOption > 0 && entry.SelectedOption == winningOption
	}
	var entrySpread float64
	if entry.Spread != nil {
		entrySpread = *entry.Spread
	} else {
		entrySpread = *bet.Spread
	}
	return common.CalculateBetEntryWin(entry.SelectedOption, scoreDiff, entrySpread)
}

func UpdateParlaysOnBetResolution(s *discordgo.Session, db *gorm.DB, betID uint, winningOption int, scoreDiff int) error {
	var parlayEntries []models.ParlayEntry
	result := db.Where("bet_id = ? AND resolved = ?", betID, false).Find(&parlayEntries)
	if result.Error != nil {
		return result.Error
	}

	var bet models.Bet
	if err := db.First(&bet, betID).Error; err != nil {
		return err
	}

	for _, entry := range parlayEntries {
		var parlay models.Parlay
		db.Preload("ParlayEntries").Preload("ParlayEntries.Bet").First(&parlay, entry.ParlayID)
		previousStatus := parlay.Status

		allResolved := true
		hasLoss := false
		lossCount := 0
		for _, pe := range parlay.ParlayEntries {
			if pe.ID == entry.ID {
				continue
			}
			if pe.Pushed {
				continue
			}
			if !pe.Resolved {
				allResolved = false
			}
			if pe.Won != nil && !*pe.Won {
				hasLoss = true
				lossCount++
			}
		}
		speakeasy, speakeasyErr := cardService.ParlayHasSpeakeasy(db, parlay.ID)
		if speakeasyErr != nil {
			log.Printf("Error checking Speakeasy for parlay %d: %v", parlay.ID, speakeasyErr)
			speakeasy = false
		}
		if hasLoss && !speakeasy {
			entry.Resolved = true
			db.Save(&entry)
			continue
		}

		won := evaluateParlayLegWin(bet, entry, winningOption, scoreDiff)
		entry.Resolved = true
		entry.Won = &won
		db.Save(&entry)
		for i := range parlay.ParlayEntries {
			if parlay.ParlayEntries[i].ID == entry.ID {
				parlay.ParlayEntries[i].Won = &won
				parlay.ParlayEntries[i].Resolved = true
			}
		}
		if !won {
			lossCount++
			hasLoss = true
		}

		if !won && !speakeasy {
			parlay.Status = "lost"
			db.Save(&parlay)

			if previousStatus != "lost" && previousStatus != "won" {
				var user models.User
				db.First(&user, parlay.UserID)
				user.TotalBetsLost++
				user.TotalPointsLost += float64(parlay.Amount)
				db.Save(&user)
				_, _ = cardService.ApplyDonLossBill(db, user, float64(parlay.Amount))

				guild, guildErr := guildService.GetGuildInfo(s, db, parlay.GuildID, "")
				if guildErr == nil {
					db.Model(&models.Guild{}).Where("id = ?", guild.ID).UpdateColumn("pool", gorm.Expr("pool + ?", float64(parlay.Amount)))
				}
				SendParlayResolutionNotification(s, db, parlay, false)
			}
		} else if allResolved && speakeasy && lossCount >= 2 {
			parlay.Status = "lost"
			db.Save(&parlay)
			_ = cardService.ConsumeParlaySpeakeasy(db, parlay.ID)
			if previousStatus != "lost" && previousStatus != "won" {
				var user models.User
				db.First(&user, parlay.UserID)
				user.TotalBetsLost++
				user.TotalPointsLost += float64(parlay.Amount)
				db.Save(&user)
				_, _ = cardService.ApplyDonLossBill(db, user, float64(parlay.Amount))
				guild, guildErr := guildService.GetGuildInfo(s, db, parlay.GuildID, "")
				if guildErr == nil {
					db.Model(&models.Guild{}).Where("id = ?", guild.ID).UpdateColumn("pool", gorm.Expr("pool + ?", float64(parlay.Amount)))
				}
				SendParlayResolutionNotification(s, db, parlay, false)
			}
		} else if allResolved && (!hasLoss || (speakeasy && lossCount == 1)) {
			parlay.Status = "won"
			db.Save(&parlay)

			var user models.User
			db.First(&user, parlay.UserID)
			payout := common.CalculateParlayPayout(parlay.Amount, parlay.TotalOdds)
			if speakeasy && lossCount == 1 {
				legDecimal := speakeasyLegDecimal(parlay)
				if repriced, ok := cards.SpeakeasyPayout(parlay.Amount, parlay.TotalOdds, legDecimal); ok {
					payout = repriced
				} else {
					parlay.Status = "lost"
					db.Save(&parlay)
					_ = cardService.ConsumeParlaySpeakeasy(db, parlay.ID)
					user.TotalBetsLost++
					user.TotalPointsLost += float64(parlay.Amount)
					db.Save(&user)
					_, _ = cardService.ApplyDonLossBill(db, user, float64(parlay.Amount))
					guild, guildErr := guildService.GetGuildInfo(s, db, parlay.GuildID, "")
					if guildErr == nil {
						db.Model(&models.Guild{}).Where("id = ?", guild.ID).UpdateColumn("pool", gorm.Expr("pool + ?", float64(parlay.Amount)))
					}
					SendParlayResolutionNotification(s, db, parlay, false)
					continue
				}
				_ = cardService.ConsumeParlaySpeakeasy(db, parlay.ID)
			} else if speakeasy {
				_ = cardService.ConsumeParlaySpeakeasy(db, parlay.ID)
			}
			var err error
			payout, _, err = cardService.ApplyHeismanCampaignIfApplicable(db, user, payout)
			if err != nil {
				log.Printf("Error applying Heisman Campaign card for parlay ID %d, user ID %d, payout %.2f: %v", parlay.ID, parlay.UserID, payout, err)
				return fmt.Errorf("failed to apply Heisman Campaign card for parlay %d (user %d): %w", parlay.ID, parlay.UserID, err)
			}
			payout, _, err = cardService.ApplyDonWinTax(db, user, float64(parlay.Amount), payout)
			if err != nil {
				log.Printf("Error applying The Don's Favor to parlay %d: %v", parlay.ID, err)
			}
			user.Points += payout
			user.TotalBetsWon++
			user.TotalPointsWon += payout
			db.Save(&user)

			if previousStatus != "lost" && previousStatus != "won" {
				SendParlayResolutionNotification(s, db, parlay, true, payout)
				economyService.RecordQuestEvent(db, parlay.GuildID, user.DiscordID, models.QuestEventParlayWon, 1)
				if pts := int(math.Round(payout)); pts >= 1 {
					economyService.RecordQuestEvent(db, parlay.GuildID, user.DiscordID, models.QuestEventBetWonPoints, pts)
				}
			}
		} else {
			parlay.Status = "partial"
			db.Save(&parlay)
		}
	}

	return nil
}

func speakeasyLegDecimal(parlay models.Parlay) float64 {
	for _, leg := range parlay.ParlayEntries {
		if !leg.Pushed && leg.Won != nil && !*leg.Won {
			odds := leg.AmericanOdds
			if odds == 0 && leg.Bet.ID != 0 {
				odds = common.GetOddsFromBet(leg.Bet, leg.SelectedOption)
			}
			return cards.AmericanToDecimal(odds)
		}
	}
	return 0
}

// VoidParlayLegsOnBetPush handles a pushed/cancelled/postponed sports bet using standard sportsbook rules:
// voids the pushed leg, recalculates parlay multiplier from the remaining non-pushed legs, settles the parlay
// if all remaining legs have already resolved, or refunds the stake if every leg in the parlay was voided.
func VoidParlayLegsOnBetPush(s *discordgo.Session, db *gorm.DB, betID uint, reason string) error {
	var parlayEntries []models.ParlayEntry
	if err := db.Where("bet_id = ? AND resolved = ?", betID, false).Find(&parlayEntries).Error; err != nil {
		return err
	}

	for _, entry := range parlayEntries {
		var parlay models.Parlay
		if err := db.Preload("ParlayEntries").Preload("ParlayEntries.Bet").First(&parlay, entry.ParlayID).Error; err != nil {
			continue
		}
		previousStatus := parlay.Status
		if previousStatus == "won" || previousStatus == "lost" || previousStatus == "push" {
			entry.Resolved = true
			entry.Pushed = true
			entry.Won = nil
			db.Save(&entry)
			continue
		}

		entry.Resolved = true
		entry.Pushed = true
		entry.Won = nil
		db.Save(&entry)

		remainingOdds := make([]int, 0, len(parlay.ParlayEntries))
		activeLegs := 0
		allResolved := true
		hasLoss := false
		lossCount := 0
		for idx := range parlay.ParlayEntries {
			pe := &parlay.ParlayEntries[idx]
			if pe.ID == entry.ID {
				pe.Resolved = true
				pe.Pushed = true
				pe.Won = nil
			}
			if pe.Pushed {
				continue
			}
			activeLegs++
			odds := pe.AmericanOdds
			if odds == 0 && pe.Bet.ID != 0 {
				odds = common.GetOddsFromBet(pe.Bet, pe.SelectedOption)
			}
			if odds != 0 {
				remainingOdds = append(remainingOdds, odds)
			}
			if !pe.Resolved {
				allResolved = false
			}
			if pe.Won != nil && !*pe.Won {
				hasLoss = true
				lossCount++
			}
		}

		// Case 1: All legs in the parlay pushed/voided -> full stake refund & return Speakeasy if attached.
		if activeLegs == 0 {
			returnedSpeakeasy, returnErr := cardService.ReturnParlaySpeakeasy(db, parlay.ID)
			if returnErr != nil {
				log.Printf("Error returning Speakeasy for pushed parlay %d: %v", parlay.ID, returnErr)
			}
			parlay.TotalOdds = 1.0
			parlay.Status = "push"
			db.Omit(clause.Associations).Save(&parlay)

			var user models.User
			if err := db.First(&user, parlay.UserID).Error; err == nil && user.ID != 0 {
				user.Points += float64(parlay.Amount)
				db.Save(&user)
			}
			sendParlayPushRefundNotification(s, db, parlay, reason, returnedSpeakeasy)
			continue
		}

		// Recalculate parlay multiplier from the remaining non-pushed legs.
		parlay.TotalOdds = common.CalculateParlayOddsMultiplier(remainingOdds)

		speakeasy, speakeasyErr := cardService.ParlayHasSpeakeasy(db, parlay.ID)
		if speakeasyErr != nil {
			speakeasy = false
		}
		// Speakeasy insurance only applies when 2+ active legs remain; a 1-leg parlay cannot insure itself.
		if speakeasy && activeLegs == 1 {
			if _, returnErr := cardService.ReturnParlaySpeakeasy(db, parlay.ID); returnErr != nil {
				log.Printf("Error returning Speakeasy for 1-leg parlay %d: %v", parlay.ID, returnErr)
			}
			speakeasy = false
		}

		if allResolved && (!hasLoss || (speakeasy && lossCount == 1)) {
			parlay.Status = "won"
			db.Omit(clause.Associations).Save(&parlay)

			var user models.User
			db.First(&user, parlay.UserID)
			payout := common.CalculateParlayPayout(parlay.Amount, parlay.TotalOdds)
			if speakeasy && lossCount == 1 {
				legDecimal := speakeasyLegDecimal(parlay)
				if repriced, ok := cards.SpeakeasyPayout(parlay.Amount, parlay.TotalOdds, legDecimal); ok {
					payout = repriced
				} else {
					parlay.Status = "lost"
					db.Omit(clause.Associations).Save(&parlay)
					_ = cardService.ConsumeParlaySpeakeasy(db, parlay.ID)
					user.TotalBetsLost++
					user.TotalPointsLost += float64(parlay.Amount)
					db.Save(&user)
					_, _ = cardService.ApplyDonLossBill(db, user, float64(parlay.Amount))
					if guild, guildErr := guildService.GetGuildInfo(s, db, parlay.GuildID, ""); guildErr == nil {
						db.Model(&models.Guild{}).Where("id = ?", guild.ID).UpdateColumn("pool", gorm.Expr("pool + ?", float64(parlay.Amount)))
					}
					SendParlayResolutionNotification(s, db, parlay, false)
					continue
				}
				_ = cardService.ConsumeParlaySpeakeasy(db, parlay.ID)
			} else if speakeasy {
				_ = cardService.ConsumeParlaySpeakeasy(db, parlay.ID)
			}
			var err error
			payout, _, err = cardService.ApplyHeismanCampaignIfApplicable(db, user, payout)
			if err != nil {
				log.Printf("Error applying Heisman Campaign card for pushed parlay %d: %v", parlay.ID, err)
			}
			payout, _, err = cardService.ApplyDonWinTax(db, user, float64(parlay.Amount), payout)
			if err != nil {
				log.Printf("Error applying The Don's Favor to pushed parlay %d: %v", parlay.ID, err)
			}
			user.Points += payout
			user.TotalBetsWon++
			user.TotalPointsWon += payout
			db.Save(&user)
			SendParlayResolutionNotification(s, db, parlay, true, payout)
		} else if allResolved && hasLoss {
			parlay.Status = "lost"
			db.Omit(clause.Associations).Save(&parlay)
			if speakeasy {
				_ = cardService.ConsumeParlaySpeakeasy(db, parlay.ID)
			}
			var user models.User
			db.First(&user, parlay.UserID)
			user.TotalBetsLost++
			user.TotalPointsLost += float64(parlay.Amount)
			db.Save(&user)
			_, _ = cardService.ApplyDonLossBill(db, user, float64(parlay.Amount))
			if guild, guildErr := guildService.GetGuildInfo(s, db, parlay.GuildID, ""); guildErr == nil {
				db.Model(&models.Guild{}).Where("id = ?", guild.ID).UpdateColumn("pool", gorm.Expr("pool + ?", float64(parlay.Amount)))
			}
			SendParlayResolutionNotification(s, db, parlay, false)
		} else {
			if parlay.Status == "pending" {
				parlay.Status = "partial"
			}
			db.Omit(clause.Associations).Save(&parlay)
		}
	}

	return nil
}

func sendParlayPushRefundNotification(s *discordgo.Session, db *gorm.DB, parlay models.Parlay, reason string, returnedSpeakeasy bool) {
	if s == nil {
		return
	}
	guild, err := guildService.GetGuildInfo(s, db, parlay.GuildID, "")
	if err != nil || guild.BetChannelID == "" {
		return
	}
	var user models.User
	db.First(&user, parlay.UserID)
	if user.ID == 0 {
		return
	}
	desc := fmt.Sprintf("<@%s> All legs in your parlay pushed/voided — your **%d point** stake has been refunded.", user.DiscordID, parlay.Amount)
	if strings.TrimSpace(reason) != "" {
		desc += fmt.Sprintf("\n\n**Reason:** %s", reason)
	}
	if returnedSpeakeasy {
		desc += "\n\n🥃 Your **Speakeasy Parlay** card was returned to your inventory."
	}
	embed := &discordgo.MessageEmbed{
		Title:       "🤝 Parlay Refunded (Push / Void)",
		Description: desc,
		Color:       0x95a5a6,
	}
	_, _ = s.ChannelMessageSendComplex(guild.BetChannelID, &discordgo.MessageSend{
		Embeds: []*discordgo.MessageEmbed{embed},
	})
}

func SendParlayResolutionNotification(s *discordgo.Session, db *gorm.DB, parlay models.Parlay, won bool, actualPayoutWhenWon ...float64) {
	if s == nil {
		return
	}
	guild, err := guildService.GetGuildInfo(s, db, parlay.GuildID, "")
	if err != nil || guild.BetChannelID == "" {
		return
	}

	var user models.User
	db.First(&user, parlay.UserID)
	if user.ID == 0 {
		return
	}

	var title string
	var color int
	var description strings.Builder

	if won {
		title = "🎉 Parlay Hit!"
		color = 0x57F287
		payout := common.CalculateParlayPayout(parlay.Amount, parlay.TotalOdds)
		if len(actualPayoutWhenWon) > 0 {
			payout = actualPayoutWhenWon[0]
		}
		description.WriteString(fmt.Sprintf("<@%s> Your parlay has been **won**!\n\n", user.DiscordID))
		description.WriteString(fmt.Sprintf("**Amount Wagered:** %d points\n", parlay.Amount))
		description.WriteString(fmt.Sprintf("**Combined Odds:** %s\n", common.FormatParlayOdds(parlay.TotalOdds)))
		description.WriteString(fmt.Sprintf("**Payout:** %.1f points\n", payout))
	} else {
		title = "💔 Parlay Lost"
		color = 0xED4245
		description.WriteString(fmt.Sprintf("<@%s> Your parlay has been **lost**.\n\n", user.DiscordID))
		description.WriteString(fmt.Sprintf("**Amount Wagered:** %d points\n", parlay.Amount))
		description.WriteString(fmt.Sprintf("**Combined Odds:** %s\n", common.FormatParlayOdds(parlay.TotalOdds)))
	}

	description.WriteString("\n**Parlay Details:**\n")
	for idx, entry := range parlay.ParlayEntries {
		optionName := entry.Bet.Option1
		if entry.SelectedOption == 2 {
			optionName = entry.Bet.Option2
		}

		status := "✅ Won"
		if entry.Pushed {
			status = "🤝 Pushed (Void)"
		} else if entry.Won != nil && !*entry.Won {
			status = "❌ Lost"
		} else if !entry.Resolved {
			status = "⏳ Pending"
		}

		description.WriteString(fmt.Sprintf("%d. %s: **%s** - %s\n", idx+1, entry.Bet.Description, optionName, status))
	}

	embed := &discordgo.MessageEmbed{
		Title:       title,
		Description: description.String(),
		Color:       color,
	}

	_, err = s.ChannelMessageSendComplex(guild.BetChannelID, &discordgo.MessageSend{
		Embeds: []*discordgo.MessageEmbed{embed},
	})
	if err != nil {
		fmt.Printf("Error sending parlay resolution notification: %v\n", err)
	}
}

func buildUserParlayEmbeds(db *gorm.DB, guildPtr *models.Guild, loc, discordUserID, guildID string) ([]*discordgo.MessageEmbed, error) {
	if db == nil || strings.TrimSpace(discordUserID) == "" || strings.TrimSpace(guildID) == "" {
		return nil, nil
	}
	var user models.User
	if err := db.Where("discord_id = ? AND guild_id = ?", discordUserID, guildID).First(&user).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}

	var parlays []models.Parlay
	if err := db.Preload("ParlayEntries").Preload("ParlayEntries.Bet").Preload("ParlayEntries.Bet.Options").
		Where("user_id = ? AND guild_id = ? AND status IN ?", user.ID, guildID, []string{"pending", "partial"}).
		Find(&parlays).Error; err != nil {
		return nil, err
	}
	if len(parlays) == 0 {
		return nil, nil
	}

	embeds := make([]*discordgo.MessageEmbed, 0, len(parlays))
	for parlayIdx, parlay := range parlays {
		potentialPayout := common.CalculateParlayPayout(parlay.Amount, parlay.TotalOdds)

		description := i18n.T(loc, "parlay.card_desc", map[string]any{
			"amount": common.FormatCurrency(guildPtr, float64(parlay.Amount)),
			"odds":   common.FormatParlayOdds(parlay.TotalOdds),
			"payout": common.FormatCurrency(guildPtr, potentialPayout),
		})

		var fields []*discordgo.MessageEmbedField
		for entryIdx, entry := range parlay.ParlayEntries {
			optionName := entry.Bet.OptionLabel(entry.SelectedOption)
			if optionName == "" {
				optionName = entry.Bet.Option1
				if entry.SelectedOption == 2 {
					optionName = entry.Bet.Option2
				}
			}

			status := i18n.T(loc, "parlay.status_pending")
			if entry.Pushed {
				status = i18n.T(loc, "parlay.status_pushed")
			} else if entry.Resolved {
				if entry.Won != nil && *entry.Won {
					status = i18n.T(loc, "parlay.status_won")
				} else {
					status = i18n.T(loc, "parlay.status_lost")
				}
			}

			fieldValue := fmt.Sprintf("**%s**\n%s", optionName, status)
			fields = append(fields, &discordgo.MessageEmbedField{
				Name:   i18n.T(loc, "parlay.leg_title", map[string]any{"num": entryIdx + 1, "desc": entry.Bet.Description}),
				Value:  fieldValue,
				Inline: false,
			})
		}

		embed := &discordgo.MessageEmbed{
			Title:       i18n.T(loc, "parlay.card_title", map[string]any{"num": parlayIdx + 1}),
			Description: description,
			Fields:      fields,
			Color:       0x5865F2,
		}
		embeds = append(embeds, embed)
	}
	return embeds, nil
}
