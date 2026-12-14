package watchlistService

import (
	"errors"
	"fmt"
	"log"
	"math"
	"perfectOddsBot/models"
	"perfectOddsBot/services/betService"
	"perfectOddsBot/services/cardService"
	"perfectOddsBot/services/common"
	"perfectOddsBot/services/guildService"
	"perfectOddsBot/services/messageService"
	"strconv"
	"strings"
	"time"

	"github.com/bwmarrin/discordgo"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var ErrNoRatingsSubmitted = errors.New("no server ratings have been submitted for this title yet")

func init() {
	// Register fair-safe spin pool lock & auto-settlement hooks with Phase 2's ExecuteWheelSpin.
	SetSpinHooks(LockSpinPoolsForList, SettleSpinPoolsForList)
}

type ParimutuelPayout struct {
	WagerID   uint
	UserID    uint
	DiscordID string
	Stake     float64
	Payout    float64
	IsRefund  bool
}

type ParimutuelSummary struct {
	TotalPool        float64
	WinningStake     float64
	RefundedAll      bool
	Payouts          []ParimutuelPayout
	WinningWagerCnt  int
	LosingWagerCnt   int
}

// ComputeParimutuelPayouts calculates proportional payouts for a wheel-spin prediction pool.
// If nobody backed the winning item, every wager is refunded 100%.
func ComputeParimutuelPayouts(wagers []models.WatchlistSpinWager, winnerItemID uint) ParimutuelSummary {
	summary := ParimutuelSummary{}
	if len(wagers) == 0 {
		return summary
	}

	for _, w := range wagers {
		summary.TotalPool += w.Amount
		if w.WatchlistItemID == winnerItemID {
			summary.WinningStake += w.Amount
			summary.WinningWagerCnt++
		} else {
			summary.LosingWagerCnt++
		}
	}

	if summary.WinningStake <= 0 {
		summary.RefundedAll = true
		for _, w := range wagers {
			summary.Payouts = append(summary.Payouts, ParimutuelPayout{
				WagerID:   w.ID,
				UserID:    w.UserID,
				DiscordID: w.DiscordID,
				Stake:     w.Amount,
				Payout:    math.Round(w.Amount*10) / 10,
				IsRefund:  true,
			})
		}
		return summary
	}

	for _, w := range wagers {
		if w.WatchlistItemID != winnerItemID {
			continue
		}
		share := (w.Amount / summary.WinningStake) * summary.TotalPool
		summary.Payouts = append(summary.Payouts, ParimutuelPayout{
			WagerID:   w.ID,
			UserID:    w.UserID,
			DiscordID: w.DiscordID,
			Stake:     w.Amount,
			Payout:    math.Round(share*10) / 10,
			IsRefund:  false,
		})
	}
	return summary
}

// EvaluateRatingOverUnder determines the winning option for a Rating Over/Under bet:
// 1 = Over, 2 = Under, 0 = exact push (refund).
func EvaluateRatingOverUnder(avgRating float64, line float64) int {
	// Compare at 1-decimal precision to avoid floating point artifacts.
	avgRounded := math.Round(avgRating*10) / 10
	lineRounded := math.Round(line*10) / 10
	if avgRounded > lineRounded {
		return 1
	}
	if avgRounded < lineRounded {
		return 2
	}
	return 0
}

func handleBetGroup(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB, guild *models.Guild, opts []*discordgo.ApplicationCommandInteractionDataOption) {
	if !common.IsAdmin(s, i) {
		respondEphemeral(s, i, "Only server admins can open watchlist bets.")
		return
	}
	if len(opts) == 0 {
		respondEphemeral(s, i, "Please specify a bet type (`rating-ou` or `spin-pool`).")
		return
	}

	action := opts[0]
	switch action.Name {
	case "rating-ou":
		handleCreateRatingOUBet(s, i, db, guild, action.Options)
	case "spin-pool":
		handleCreateSpinPool(s, i, db, guild, action.Options)
	default:
		respondEphemeral(s, i, fmt.Sprintf("Unknown bet subcommand `%s`.", action.Name))
	}
}

func handleCreateRatingOUBet(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB, guild *models.Guild, opts []*discordgo.ApplicationCommandInteractionDataOption) {
	m := optionMap(opts)
	userID, username := interactionUser(i)

	list, item, err := resolveListAndItem(db, guild, userID, getStringOpt(m, "list"), getStringOpt(m, "item"))
	if err != nil {
		respondEphemeral(s, i, err.Error())
		return
	}
	if list.IsPersonal {
		respondEphemeral(s, i, "Watchlist bets are only available on shared server lists.")
		return
	}
	if !list.BettingEnabled {
		respondEphemeral(s, i, fmt.Sprintf("Betting is disabled on **%s**. Enable it via `/watchlist lists config`.", list.Name))
		return
	}

	rawLine := getStringOpt(m, "line")
	line, err := ParseAndValidateScore(rawLine)
	if err != nil {
		respondEphemeral(s, i, fmt.Sprintf("Invalid Over/Under line: %v", err))
		return
	}

	oddsOver := -110
	oddsUnder := -110
	if v, ok := getIntOpt(m, "odds-over"); ok && v != 0 {
		oddsOver = v
	}
	if v, ok := getIntOpt(m, "odds-under"); ok && v != 0 {
		oddsUnder = v
	}

	sourceLabel := item.ExternalRatingLabel()
	opt1 := fmt.Sprintf("Over %.1f", line)
	opt2 := fmt.Sprintf("Under %.1f", line)
	refSuffix := ""
	if item.ExternalRating > 0 {
		refSuffix = fmt.Sprintf(" (%s: %.1f)", sourceLabel, item.ExternalRating)
	}
	description := fmt.Sprintf("Server Avg Rating for %s — Over or Under %.1f?%s", item.Title, line, refSuffix)
	itemID := item.ID
	lineCopy := line
	closeAt := time.Now().UTC().Add(48 * time.Hour)

	bet := models.Bet{
		Description:     description,
		Option1:         opt1,
		Option2:         opt2,
		Odds1:           oddsOver,
		Odds2:           oddsUnder,
		Active:          true,
		GuildID:         guild.GuildID,
		ChannelID:       i.ChannelID,
		GameStartDate:   &closeAt,
		AdminCreated:    true,
		WatchlistItemID: &itemID,
		RatingOverUnder: &lineCopy,
	}
	if err := db.Create(&bet).Error; err != nil {
		common.SendError(s, i, err, db)
		return
	}

	embed := BuildRatingOUBetEmbed(item, list.Name, line, oddsOver, oddsUnder, &closeAt, false)
	components := GetRatingOUBetComponents(opt1, opt2, bet.ID, false)

	if err := respondWithEmbed(s, i, embed, components, false); err != nil {
		common.SendError(s, i, err, db)
		return
	}

	if msg, err := s.InteractionResponse(i.Interaction); err == nil && msg != nil {
		msgID := msg.ID
		bet.MessageID = &msgID
		bet.ChannelID = msg.ChannelID
		db.Save(&bet)
	}

	LogActivity(db, guild.GuildID, &list.ID, userID, username, models.ActivityCategoryBet, "create_rating_bet", item.Title,
		fmt.Sprintf("Opened Rating Over/Under %.1f bet (#%d)", line, bet.ID))
}

// BuildRatingOUBetEmbed builds the Discord embed for a Movie Rating Over/Under bet (open or wagering-closed).
func BuildRatingOUBetEmbed(item *models.WatchlistItem, listName string, line float64, oddsOver, oddsUnder int, closesAt *time.Time, wageringClosed bool) *discordgo.MessageEmbed {
	opt1 := fmt.Sprintf("Over %.1f", line)
	opt2 := fmt.Sprintf("Under %.1f", line)

	titleText := "Watchlist Title"
	refSuffix := ""
	posterURL := ""
	if item != nil {
		titleText = item.Title
		posterURL = item.PosterURL
		if item.ExternalRating > 0 {
			refSuffix = fmt.Sprintf(" (%s: %.1f)", item.ExternalRatingLabel(), item.ExternalRating)
		}
	}
	if listName == "" {
		listName = "Watchlist"
	}

	fields := []*discordgo.MessageEmbedField{
		{Name: fmt.Sprintf("1️⃣ %s", opt1), Value: fmt.Sprintf("Odds: %s", common.FormatOdds(float64(oddsOver))), Inline: true},
		{Name: fmt.Sprintf("2️⃣ %s", opt2), Value: fmt.Sprintf("Odds: %s", common.FormatOdds(float64(oddsUnder))), Inline: true},
	}

	var embedTitle, embedDesc, footerText string
	var color int
	if wageringClosed {
		embedTitle = "🔒 Movie Rating O/U — Betting Closed"
		embedDesc = fmt.Sprintf("**Server Avg Rating for %s — Over or Under %.1f?**%s\nBetting is now closed. Admins can click **Resolve Bet** below to settle from current server ratings — otherwise it will auto-resolve on the next wheel spin.",
			titleText, line, refSuffix)
		footerText = fmt.Sprintf("%s • Rate via /watchlist rate or the web portal", listName)
		color = 0x3498db
	} else {
		embedTitle = "📢 Movie Rating Over/Under Bet"
		embedDesc = fmt.Sprintf("**Server Avg Rating for %s — Over or Under %.1f?**%s\n*(Exact %.1f tie pushes and refunds all wagers.)*",
			titleText, line, refSuffix, line)
		if closesAt != nil {
			unix := closesAt.UTC().Unix()
			fields = append(fields, &discordgo.MessageEmbedField{
				Name:   "⏱️ Betting Closes",
				Value:  fmt.Sprintf("<t:%d:R> (<t:%d:f>)", unix, unix),
				Inline: false,
			})
		}
		footerText = fmt.Sprintf("%s • Auto-resolves on next wheel spin if still open • Rate via /watchlist rate or the web portal", listName)
		color = ColorPerfectFallOrange
	}

	embed := &discordgo.MessageEmbed{
		Title:       embedTitle,
		Description: embedDesc,
		Fields:      fields,
		Color:       color,
		Footer:      &discordgo.MessageEmbedFooter{Text: footerText},
	}
	if posterURL != "" {
		embed.Thumbnail = &discordgo.MessageEmbedThumbnail{URL: posterURL}
	}
	return embed
}

// GetRatingOUBetComponents builds a single clean ActionsRow for Rating O/U bets:
// - While open: [Over] [Under] [✅ Resolve Bet] (no Close Betting button, no wordy second row)
// - Once wagering closes: [✅ Resolve Bet] only (admin-only auto-resolve from server ratings)
func GetRatingOUBetComponents(opt1, opt2 string, betID uint, wageringClosed bool) []discordgo.MessageComponent {
	resolveBtn := discordgo.Button{
		Label:    "Resolve Bet",
		Style:    discordgo.SecondaryButton,
		CustomID: fmt.Sprintf("wl_bet_autoresolve_%d", betID),
		Emoji:    &discordgo.ComponentEmoji{Name: "✅"},
	}
	if wageringClosed {
		return []discordgo.MessageComponent{
			discordgo.ActionsRow{Components: []discordgo.MessageComponent{resolveBtn}},
		}
	}

	var row []discordgo.MessageComponent
	for _, b := range messageService.GetBetButtons(opt1, opt2, betID) {
		row = append(row, b)
	}
	row = append(row, resolveBtn)
	return []discordgo.MessageComponent{
		discordgo.ActionsRow{Components: row},
	}
}

// CloseRatingOUBetWagering locks wagering on a Rating O/U bet and updates its Discord message(s)
// to remove the Over/Under buttons while keeping the admin Resolve Bet button.
func CloseRatingOUBetWagering(s *discordgo.Session, db *gorm.DB, bet *models.Bet) error {
	if bet == nil || bet.Paid {
		return nil
	}
	res := db.Model(&models.Bet{}).
		Where("id = ? AND paid = ? AND active = ?", bet.ID, false, true).
		Update("active", false)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return nil
	}
	bet.Active = false

	var item *models.WatchlistItem
	listName := "Watchlist"
	var listID *uint
	if bet.WatchlistItemID != nil {
		var loaded models.WatchlistItem
		if err := db.Preload("List").First(&loaded, *bet.WatchlistItemID).Error; err == nil {
			item = &loaded
			if loaded.List.Name != "" {
				listName = loaded.List.Name
			}
			lid := loaded.ListID
			listID = &lid
		}
	}

	line := 0.0
	if bet.RatingOverUnder != nil {
		line = *bet.RatingOverUnder
	}

	if s != nil {
		embed := BuildRatingOUBetEmbed(item, listName, line, bet.Odds1, bet.Odds2, bet.GameStartDate, true)
		components := GetRatingOUBetComponents(bet.Option1, bet.Option2, bet.ID, true)
		if bet.MessageID != nil && bet.ChannelID != "" {
			if _, err := s.ChannelMessageEditComplex(&discordgo.MessageEdit{
				ID:         *bet.MessageID,
				Channel:    bet.ChannelID,
				Embeds:     &[]*discordgo.MessageEmbed{embed},
				Components: &components,
			}); err != nil {
				log.Printf("Error auto-closing Rating O/U Discord message for bet %d: %v", bet.ID, err)
			}
		}

		var secondaryMsgs []models.BetMessage
		if err := db.Where("active = 1 AND bet_id = ?", bet.ID).Find(&secondaryMsgs).Error; err == nil {
			for _, msg := range secondaryMsgs {
				if msg.MessageID == nil {
					continue
				}
				if _, err := s.ChannelMessageEditComplex(&discordgo.MessageEdit{
					ID:         *msg.MessageID,
					Channel:    msg.ChannelID,
					Embeds:     &[]*discordgo.MessageEmbed{embed},
					Components: &components,
				}); err != nil {
					log.Printf("Error auto-closing secondary Rating O/U Discord message for bet %d: %v", bet.ID, err)
				}
			}
		}
	}

	targetTitle := bet.Description
	if item != nil && item.Title != "" {
		targetTitle = item.Title
	}
	LogActivity(db, bet.GuildID, listID, "scheduler", "Auto-Close", models.ActivityCategoryBet, "auto_close_rating_bet", targetTitle,
		fmt.Sprintf("Auto-closed wagering on Rating O/U bet #%d (awaiting resolution)", bet.ID))
	return nil
}

type RatingBetResolution struct {
	Pushed        bool
	NoRatings     bool
	WinningOption int
	WinnerLabel   string
	AverageRating float64
	RatingCount   int
	TotalPayout   float64
}

// AutoResolveRatingBet resolves a Movie Rating Over/Under bet strictly from current server ratings.
// Used by the web portal API and by the automatic wheel-spin resolver.
func AutoResolveRatingBet(
	s *discordgo.Session,
	db *gorm.DB,
	bet *models.Bet,
	fallbackChannelID string,
	actorID string,
	actorName string,
	triggerNote string,
	refundIfNoRatings bool,
) (*RatingBetResolution, error) {
	if bet == nil {
		return nil, errors.New("bet is required")
	}
	if bet.Paid {
		return nil, errors.New("bet is already resolved")
	}
	if bet.WatchlistItemID == nil || bet.RatingOverUnder == nil {
		return nil, errors.New("this bet is not linked to a Watchlist Rating Over/Under")
	}

	targetChan := bet.ChannelID
	if targetChan == "" {
		targetChan = fallbackChannelID
	}

	var listID *uint
	var item models.WatchlistItem
	if err := db.First(&item, *bet.WatchlistItemID).Error; err == nil {
		lid := item.ListID
		listID = &lid
	}

	var ratings []models.WatchlistRating
	db.Where("watchlist_item_id = ?", *bet.WatchlistItemID).Find(&ratings)
	if len(ratings) == 0 {
		if !refundIfNoRatings {
			return nil, ErrNoRatingsSubmitted
		}
		if err := RefundBinaryBetPush(db, bet); err != nil {
			return nil, err
		}
		finalizePushedWatchlistBet(s, db, bet.ID, "No server ratings submitted (wagers refunded)")
		if s != nil {
			messageService.CloseBetMessages(s, db, *bet, "🤝 Bet Auto-Closed (No Ratings Submitted) — Wagers Refunded")
			if targetChan != "" {
				desc := fmt.Sprintf("**%s**\nNo server ratings were submitted before the next wheel spin — all wagers have been refunded.", bet.Description)
				if triggerNote != "" {
					desc = fmt.Sprintf("**%s**\nNo server ratings were submitted (%s) — all wagers have been refunded.", bet.Description, triggerNote)
				}
				_, _ = s.ChannelMessageSendEmbed(targetChan, &discordgo.MessageEmbed{
					Title:       "🤝 Rating O/U Bet Refunded",
					Description: desc,
					Color:       0x3498db,
				})
			}
		}
		LogActivity(db, bet.GuildID, listID, actorID, actorName, models.ActivityCategoryBet, "auto_resolve_rating_bet", bet.Description,
			fmt.Sprintf("Auto-closed bet #%d with 0 ratings — refunded all wagers", bet.ID))
		return &RatingBetResolution{Pushed: true, NoRatings: true}, nil
	}

	sum := 0.0
	for _, r := range ratings {
		sum += r.Score
	}
	avg := math.Round((sum/float64(len(ratings)))*10) / 10
	outcome := EvaluateRatingOverUnder(avg, *bet.RatingOverUnder)

	if outcome == 0 {
		if err := RefundBinaryBetPush(db, bet); err != nil {
			return nil, err
		}
		finalizePushedWatchlistBet(s, db, bet.ID, fmt.Sprintf("Rating O/U pushed (Avg %.1f == %.1f)", avg, *bet.RatingOverUnder))
		if s != nil {
			messageService.CloseBetMessages(s, db, *bet, fmt.Sprintf("🤝 Bet Pushed (Avg %.1f == %.1f) — Wagers Refunded", avg, *bet.RatingOverUnder))
			if targetChan != "" {
				desc := fmt.Sprintf("**%s**\nServer average was **%.1f / 10** (%d ratings) — exact push against **%.1f**! All wagers have been refunded.",
					bet.Description, avg, len(ratings), *bet.RatingOverUnder)
				if triggerNote != "" {
					desc += fmt.Sprintf("\n*(%s)*", triggerNote)
				}
				_, _ = s.ChannelMessageSendEmbed(targetChan, &discordgo.MessageEmbed{
					Title:       "🤝 Rating O/U Bet Pushed",
					Description: desc,
					Color:       0x3498db,
				})
			}
		}
		LogActivity(db, bet.GuildID, listID, actorID, actorName, models.ActivityCategoryBet, "auto_resolve_rating_bet", bet.Description,
			fmt.Sprintf("Pushed bet #%d (avg %.1f == %.1f, %d ratings) — refunded wagers", bet.ID, avg, *bet.RatingOverUnder, len(ratings)))
		return &RatingBetResolution{
			Pushed:        true,
			AverageRating: avg,
			RatingCount:   len(ratings),
		}, nil
	}

	settled, err := betService.SettleBetByID(s, db, bet.GuildID, bet.ID, outcome)
	if err != nil {
		return nil, err
	}
	bet.Active = false
	bet.Paid = true

	winLabel := settled.WinningOptionName
	totalPayout := settled.TotalPayout

	summary := fmt.Sprintf("Server avg: **%.1f / 10** (%d ratings) vs **%.1f** line → Winner: **%s**",
		avg, len(ratings), *bet.RatingOverUnder, winLabel)
	if triggerNote != "" {
		summary += fmt.Sprintf("\n*(%s)*", triggerNote)
	}

	if s != nil {
		messageService.CloseBetMessages(s, db, *bet, fmt.Sprintf("🏁 Bet Resolved — Winner: %s (Avg %.1f)", winLabel, avg))
		if targetChan != "" {
			resEmbed := messageService.BuildBetResolutionEmbed(
				bet.Description,
				summary,
				totalPayout,
				settled.WinnersList,
				settled.LosersList,
			)
			_, _ = s.ChannelMessageSendEmbed(targetChan, resEmbed)
		}
	}

	LogActivity(db, bet.GuildID, listID, actorID, actorName, models.ActivityCategoryBet, "auto_resolve_rating_bet", bet.Description,
		fmt.Sprintf("Resolved bet #%d: avg %.1f (%d ratings) -> %s (payout %.1f pts)", bet.ID, avg, len(ratings), winLabel, totalPayout))

	return &RatingBetResolution{
		Pushed:        false,
		WinningOption: outcome,
		WinnerLabel:   winLabel,
		AverageRating: avg,
		RatingCount:   len(ratings),
		TotalPayout:   math.Round(totalPayout*10) / 10,
	}, nil
}

// AutoResolvePendingRatingBetsForList automatically resolves any unresolved Rating O/U bets
// on prior titles for a list when the next wheel spin runs.
func AutoResolvePendingRatingBetsForList(s *discordgo.Session, db *gorm.DB, list *models.WatchlistList, winner *models.WatchlistItem) {
	if db == nil || list == nil {
		return
	}

	var pendingBets []models.Bet
	q := db.Joins("JOIN watchlist_items ON watchlist_items.id = bets.watchlist_item_id").
		Where("bets.guild_id = ? AND bets.paid = ? AND bets.rating_over_under IS NOT NULL AND watchlist_items.list_id = ?",
			list.GuildID, false, list.ID)
	if winner != nil && winner.ID > 0 {
		q = q.Where("bets.watchlist_item_id <> ?", winner.ID)
	}
	if err := q.Find(&pendingBets).Error; err != nil {
		log.Printf("Error querying pending Rating O/U bets on spin for list %d: %v", list.ID, err)
		return
	}
	if len(pendingBets) == 0 {
		return
	}

	fallbackChan := list.ChannelID
	var guild models.Guild
	if err := db.Where("guild_id = ?", list.GuildID).First(&guild).Error; err == nil {
		if guild.BetChannelID != "" {
			fallbackChan = guild.BetChannelID
		} else if fallbackChan == "" {
			fallbackChan = guild.WatchlistChannelID
		}
	}

	for idx := range pendingBets {
		b := &pendingBets[idx]
		if _, err := AutoResolveRatingBet(s, db, b, fallbackChan, "scheduler", "Wheel Spin Auto-Resolve", "Auto-resolved on next wheel spin", true); err != nil {
			log.Printf("Error auto-resolving pending Rating O/U bet %d on wheel spin: %v", b.ID, err)
		}
	}
}

func handleAutoResolveRatingBetButton(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB, customID string) error {
	if !common.IsAdmin(s, i) {
		respondEphemeral(s, i, "Only server admins can resolve watchlist bets.")
		return nil
	}

	betID, err := strconv.Atoi(strings.TrimPrefix(customID, "wl_bet_autoresolve_"))
	if err != nil {
		return nil
	}

	var bet models.Bet
	if err := db.Where("id = ? AND guild_id = ?", betID, i.GuildID).First(&bet).Error; err != nil {
		respondEphemeral(s, i, "Bet not found.")
		return nil
	}
	if bet.Paid {
		respondEphemeral(s, i, "This bet has already been resolved and paid out.")
		return nil
	}
	if bet.WatchlistItemID == nil || bet.RatingOverUnder == nil {
		respondEphemeral(s, i, "This bet is not linked to a Watchlist Rating Over/Under.")
		return nil
	}

	var ratings []models.WatchlistRating
	db.Where("watchlist_item_id = ?", *bet.WatchlistItemID).Find(&ratings)
	if len(ratings) == 0 {
		respondEphemeral(s, i, "No server ratings have been submitted for this title yet! Collect at least 1 rating via `/watchlist rate` first.")
		return nil
	}

	sum := 0.0
	for _, r := range ratings {
		sum += r.Score
	}
	avg := math.Round((sum/float64(len(ratings)))*10) / 10
	outcome := EvaluateRatingOverUnder(avg, *bet.RatingOverUnder)

	if outcome == 0 {
		if err := RefundBinaryBetPush(db, &bet); err != nil {
			if errors.Is(err, betService.ErrBetAlreadyResolved) {
				respondEphemeral(s, i, "This bet has already been resolved and paid out.")
				return nil
			}
			return err
		}
		finalizePushedWatchlistBet(s, db, bet.ID, fmt.Sprintf("Rating O/U pushed (Avg %.1f == %.1f)", avg, *bet.RatingOverUnder))
		messageService.CloseBetMessages(s, db, bet, fmt.Sprintf("🤝 Bet Pushed (Avg %.1f == %.1f) — Wagers Refunded", avg, *bet.RatingOverUnder))
		respondEphemeral(s, i, fmt.Sprintf("🤝 Server average rating was **%.1f / 10** (%d ratings) — exact push against %.1f! All wagers have been refunded.", avg, len(ratings), *bet.RatingOverUnder))
		return nil
	}

	settled, err := betService.SettleBetByID(s, db, i.GuildID, bet.ID, outcome)
	if err != nil {
		if errors.Is(err, betService.ErrBetAlreadyResolved) {
			respondEphemeral(s, i, "This bet has already been resolved and paid out.")
			return nil
		}
		return err
	}

	summary := fmt.Sprintf("Server avg: **%.1f / 10** (%d ratings) vs **%.1f** line → Winner: **%s**",
		avg, len(ratings), *bet.RatingOverUnder, settled.WinningOptionName)
	embed := messageService.BuildBetResolutionEmbed(
		settled.Bet.Description,
		summary,
		settled.TotalPayout,
		settled.WinnersList,
		settled.LosersList,
	)
	_ = respondWithEmbed(s, i, embed, nil, false)
	messageService.CloseBetMessages(s, db, settled.Bet, fmt.Sprintf("🏁 Bet Resolved — Winner: %s (Avg %.1f)", settled.WinningOptionName, avg))
	return nil
}

func RefundBinaryBetPush(db *gorm.DB, bet *models.Bet) error {
	return db.Transaction(func(tx *gorm.DB) error {
		claim := tx.Model(&models.Bet{}).
			Where("id = ? AND paid = ?", bet.ID, false).
			Updates(map[string]interface{}{
				"paid":   true,
				"active": false,
			})
		if claim.Error != nil {
			return claim.Error
		}
		if claim.RowsAffected == 0 {
			return betService.ErrBetAlreadyResolved
		}

		var entries []models.BetEntry
		if err := tx.Where("bet_id = ?", bet.ID).Find(&entries).Error; err != nil {
			return err
		}
		for _, entry := range entries {
			if err := tx.Model(&models.User{}).
				Where("id = ?", entry.UserID).
				UpdateColumn("points", gorm.Expr("points + ?", float64(entry.Amount))).Error; err != nil {
				return err
			}
		}
		bet.Active = false
		bet.Paid = true
		return nil
	})
}

func finalizePushedWatchlistBet(s *discordgo.Session, db *gorm.DB, betID uint, reason string) {
	if _, retErr := cardService.ReturnBetAttachmentsOnPush(db, betID); retErr != nil {
		log.Printf("Error returning card attachments for pushed watchlist bet %d: %v", betID, retErr)
	}
	_ = cardService.ClearBetAttachments(db, betID)
	if parlayErr := betService.VoidParlayLegsOnBetPush(s, db, betID, reason); parlayErr != nil {
		log.Printf("Error voiding parlay legs for pushed watchlist bet %d: %v", betID, parlayErr)
	}
}

func handleCreateSpinPool(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB, guild *models.Guild, opts []*discordgo.ApplicationCommandInteractionDataOption) {
	m := optionMap(opts)
	userID, username := interactionUser(i)

	list, err := ResolveTargetList(db, guild, userID, getStringOpt(m, "list"))
	if err != nil {
		respondEphemeral(s, i, err.Error())
		return
	}
	if list.IsPersonal {
		respondEphemeral(s, i, "Spin prediction pools are only available on shared server lists.")
		return
	}
	if !list.BettingEnabled {
		respondEphemeral(s, i, fmt.Sprintf("Betting is disabled on **%s**. Enable it via `/watchlist lists config`.", list.Name))
		return
	}
	if list.SpinRiggingEnabled {
		respondEphemeral(s, i, fmt.Sprintf("Spin Prediction Pools are disabled on **%s** because Wheel Boosts are enabled.", list.Name))
		return
	}

	var existingOpen int64
	db.Model(&models.WatchlistSpinPool{}).Where("list_id = ? AND resolved = ?", list.ID, false).Count(&existingOpen)
	if existingOpen > 0 {
		respondEphemeral(s, i, fmt.Sprintf("**%s** already has an active Wheel-Spin Prediction Pool open.", list.Name))
		return
	}

	var candidates []models.WatchlistItem
	db.Where("list_id = ? AND status = ?", list.ID, models.WatchlistStatusUnwatched).Order("id ASC").Find(&candidates)
	if len(candidates) < 2 {
		respondEphemeral(s, i, fmt.Sprintf("**%s** needs at least 2 unwatched entries to open a spin prediction pool.", list.Name))
		return
	}

	pool := models.WatchlistSpinPool{
		ListID:    list.ID,
		GuildID:   guild.GuildID,
		ChannelID: i.ChannelID,
		Locked:    false,
		Resolved:  false,
		TotalPool: 0,
	}
	if err := db.Create(&pool).Error; err != nil {
		common.SendError(s, i, err, db)
		return
	}

	embed := BuildSpinPoolEmbed(list, &pool, candidates, nil, nil)
	components := BuildSpinPoolComponents(&pool, candidates)

	if err := respondWithEmbed(s, i, embed, components, false); err != nil {
		common.SendError(s, i, err, db)
		return
	}

	if msg, err := s.InteractionResponse(i.Interaction); err == nil && msg != nil {
		pool.MessageID = msg.ID
		pool.ChannelID = msg.ChannelID
		db.Model(&pool).Updates(map[string]interface{}{"message_id": msg.ID, "channel_id": msg.ChannelID})
	}

	LogActivity(db, guild.GuildID, &list.ID, userID, username, models.ActivityCategoryBet, "create_spin_pool", list.Name,
		fmt.Sprintf("Opened Wheel-Spin Prediction Pool #%d (%d candidates)", pool.ID, len(candidates)))
}

func BuildSpinPoolEmbed(list *models.WatchlistList, pool *models.WatchlistSpinPool, candidates []models.WatchlistItem, wagers []models.WatchlistSpinWager, summary *ParimutuelSummary) *discordgo.MessageEmbed {
	stakeByItem := make(map[uint]float64)
	bettorsByItem := make(map[uint]int)
	for _, w := range wagers {
		stakeByItem[w.WatchlistItemID] += w.Amount
		bettorsByItem[w.WatchlistItemID]++
	}

	var lines []string
	for _, it := range candidates {
		stake := stakeByItem[it.ID]
		winMark := ""
		if pool.WinnerItemID != nil && *pool.WinnerItemID == it.ID {
			winMark = " 🏆"
		}
		if stake > 0 && pool.TotalPool > 0 {
			mult := pool.TotalPool / stake
			lines = append(lines, fmt.Sprintf("• **%s**%s — `%.0f pts` (%d wager(s) • **%.2fx** payout)", it.Title, winMark, stake, bettorsByItem[it.ID], mult))
		} else {
			lines = append(lines, fmt.Sprintf("• **%s**%s — `0 pts`", it.Title, winMark))
		}
	}

	statusStr := "🟢 Open — Pick a title below to wager points!"
	color := ColorPerfectFallOrange
	if pool.Resolved {
		statusStr = "🏁 Settled"
		color = ColorPerfectFallWin
	} else if pool.Locked {
		statusStr = "🔒 Locked — Waiting for wheel spin!"
		color = ColorPerfectFallNavy
	}

	desc := fmt.Sprintf("%s\n**Total Pool:** `%.1f pts` • **Wagers:** `%d`\n*Parimutuel pool — winners split the entire pot proportionally. If nobody picks the winner, everyone is refunded 100%%. Zero impact on wheel RNG.*\n\n%s",
		statusStr, pool.TotalPool, len(wagers), strings.Join(lines, "\n"))

	fields := []*discordgo.MessageEmbedField{}
	if summary != nil {
		if summary.RefundedAll {
			fields = append(fields, &discordgo.MessageEmbedField{
				Name:  "Outcome",
				Value: "No one backed the winning title — **all wagers refunded 100%**!",
			})
		} else if len(summary.Payouts) > 0 {
			var winners []string
			for _, p := range summary.Payouts {
				winners = append(winners, fmt.Sprintf("<@%s>: `+%.1f pts` (bet %.0f)", p.DiscordID, p.Payout, p.Stake))
			}
			fields = append(fields, &discordgo.MessageEmbedField{
				Name:  "🏆 Pool Winners",
				Value: truncate(strings.Join(winners, "\n"), 1024),
			})
		}
	}

	return &discordgo.MessageEmbed{
		Title:       fmt.Sprintf("🎰 Wheel-Spin Prediction Pool — %s", list.Name),
		Description: truncate(desc, 3800),
		Color:       color,
		Fields:      fields,
		Footer: &discordgo.MessageEmbedFooter{
			Text: fmt.Sprintf("Pool #%d • Auto-locks & settles when %s spins", pool.ID, list.Name),
		},
	}
}

func BuildSpinPoolComponents(pool *models.WatchlistSpinPool, candidates []models.WatchlistItem) []discordgo.MessageComponent {
	if pool.Resolved {
		return []discordgo.MessageComponent{}
	}

	var rows []discordgo.MessageComponent
	if !pool.Locked && len(candidates) > 0 {
		limit := len(candidates)
		if limit > 25 {
			limit = 25
		}
		menuOpts := make([]discordgo.SelectMenuOption, 0, limit)
		for _, it := range candidates[:limit] {
			desc := "Back this title to win the next spin"
			if it.AddedByUsername != "" {
				desc = fmt.Sprintf("Submitted by %s", it.AddedByUsername)
			}
			menuOpts = append(menuOpts, discordgo.SelectMenuOption{
				Label:       truncate(it.Title, 100),
				Value:       strconv.FormatUint(uint64(it.ID), 10),
				Description: truncate(desc, 100),
			})
		}
		rows = append(rows, discordgo.ActionsRow{
			Components: []discordgo.MessageComponent{
				discordgo.SelectMenu{
					CustomID:    fmt.Sprintf("wl_pool_pick_%d", pool.ID),
					Placeholder: "Choose a title to wager points on...",
					Options:     menuOpts,
				},
			},
		})
	}

	var adminButtons []discordgo.MessageComponent
	if !pool.Locked {
		adminButtons = append(adminButtons, discordgo.Button{
			Label:    "Lock Pool (Admin)",
			Style:    discordgo.SecondaryButton,
			CustomID: fmt.Sprintf("wl_pool_lock_%d", pool.ID),
			Emoji:    &discordgo.ComponentEmoji{Name: "🔒"},
		})
	}
	adminButtons = append(adminButtons, discordgo.Button{
		Label:    "Cancel & Refund (Admin)",
		Style:    discordgo.DangerButton,
		CustomID: fmt.Sprintf("wl_pool_cancel_%d", pool.ID),
		Emoji:    &discordgo.ComponentEmoji{Name: "❌"},
	})

	rows = append(rows, discordgo.ActionsRow{Components: adminButtons})
	return rows
}

func PlaceSpinPoolWager(db *gorm.DB, guild *models.Guild, pool *models.WatchlistSpinPool, item *models.WatchlistItem, userID string, username string, amount float64) (*models.WatchlistSpinWager, error) {
	if pool.Resolved {
		return nil, errors.New("this prediction pool is already settled")
	}
	if pool.Locked {
		return nil, errors.New("this prediction pool is locked")
	}
	if amount < 1 || math.IsNaN(amount) || math.IsInf(amount, 0) {
		return nil, errors.New("wager amount must be at least 1 point")
	}
	amount = math.Floor(amount)

	var wager models.WatchlistSpinWager
	err := db.Transaction(func(tx *gorm.DB) error {
		var lockedPool models.WatchlistSpinPool
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&lockedPool, pool.ID).Error; err != nil {
			return err
		}
		if lockedPool.Resolved {
			return errors.New("this prediction pool is already settled")
		}
		if lockedPool.Locked {
			return errors.New("this prediction pool is locked")
		}

		var user models.User
		res := tx.FirstOrCreate(&user, models.User{DiscordID: userID, GuildID: guild.GuildID})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 1 {
			user.Points = guild.StartingPoints
			if err := tx.Save(&user).Error; err != nil {
				return err
			}
		}

		updates := map[string]interface{}{
			"points": gorm.Expr("points - ?", amount),
		}
		if username != "" {
			updates["username"] = username
		}
		deduct := tx.Model(&models.User{}).
			Where("id = ? AND points >= ?", user.ID, amount).
			Updates(updates)
		if deduct.Error != nil {
			return deduct.Error
		}
		if deduct.RowsAffected == 0 {
			return fmt.Errorf("insufficient points (tried to wager **%.0f** pts)", amount)
		}

		wager = models.WatchlistSpinWager{
			PoolID:          pool.ID,
			UserID:          user.ID,
			DiscordID:       userID,
			WatchlistItemID: item.ID,
			Amount:          amount,
		}
		if err := tx.Create(&wager).Error; err != nil {
			return err
		}

		pool.TotalPool = lockedPool.TotalPool + amount
		return tx.Model(&models.WatchlistSpinPool{}).
			Where("id = ?", pool.ID).
			UpdateColumn("total_pool", gorm.Expr("total_pool + ?", amount)).Error
	})
	if err != nil {
		return nil, err
	}

	LogActivity(db, guild.GuildID, &pool.ListID, userID, username, models.ActivityCategoryBet, "spin_wager", item.Title,
		fmt.Sprintf("Wagered %.0f pts on Pool #%d", amount, pool.ID))
	return &wager, nil
}

func refreshSpinPoolMessage(s *discordgo.Session, db *gorm.DB, pool *models.WatchlistSpinPool, summary *ParimutuelSummary) {
	if s == nil || pool == nil || pool.ChannelID == "" || pool.MessageID == "" {
		return
	}
	var list models.WatchlistList
	if err := db.First(&list, pool.ListID).Error; err != nil {
		return
	}
	var candidates []models.WatchlistItem
	db.Where("list_id = ? AND (status = ? OR id = ?)", list.ID, models.WatchlistStatusUnwatched, pool.WinnerItemID).
		Order("id ASC").Find(&candidates)
	var wagers []models.WatchlistSpinWager
	db.Where("pool_id = ?", pool.ID).Find(&wagers)

	embed := BuildSpinPoolEmbed(&list, pool, candidates, wagers, summary)
	components := BuildSpinPoolComponents(pool, candidates)
	_, _ = s.ChannelMessageEditComplex(&discordgo.MessageEdit{
		ID:         pool.MessageID,
		Channel:    pool.ChannelID,
		Embeds:     &[]*discordgo.MessageEmbed{embed},
		Components: &components,
	})
}

func handleSpinPoolPickSelect(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB, customID string) error {
	poolID, err := strconv.ParseUint(strings.TrimPrefix(customID, "wl_pool_pick_"), 10, 64)
	if err != nil {
		return nil
	}
	values := i.MessageComponentData().Values
	if len(values) == 0 {
		return nil
	}
	itemID, err := strconv.ParseUint(values[0], 10, 64)
	if err != nil {
		return nil
	}

	var pool models.WatchlistSpinPool
	if err := db.First(&pool, poolID).Error; err != nil {
		respondEphemeral(s, i, "Prediction pool not found.")
		return nil
	}
	if pool.Locked || pool.Resolved {
		respondEphemeral(s, i, "This prediction pool is no longer accepting wagers.")
		return nil
	}

	var item models.WatchlistItem
	if err := db.First(&item, itemID).Error; err != nil {
		respondEphemeral(s, i, "Title not found.")
		return nil
	}

	return s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseModal,
		Data: &discordgo.InteractionResponseData{
			CustomID: fmt.Sprintf("wl_pool_wager_%d_%d", pool.ID, item.ID),
			Title:    truncate(fmt.Sprintf("Back: %s", item.Title), 45),
			Components: []discordgo.MessageComponent{
				discordgo.ActionsRow{
					Components: []discordgo.MessageComponent{
						discordgo.TextInput{
							CustomID:    "amount",
							Label:       "Wager Amount (whole points)",
							Style:       discordgo.TextInputShort,
							Placeholder: "e.g. 50",
							Required:    true,
							MinLength:   1,
							MaxLength:   9,
						},
					},
				},
			},
		},
	})
}

func handleSpinPoolWagerModal(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB, customID string) error {
	parts := strings.Split(strings.TrimPrefix(customID, "wl_pool_wager_"), "_")
	if len(parts) != 2 {
		return nil
	}
	poolID, err := strconv.ParseUint(parts[0], 10, 64)
	if err != nil {
		return nil
	}
	itemID, err := strconv.ParseUint(parts[1], 10, 64)
	if err != nil {
		return nil
	}

	var pool models.WatchlistSpinPool
	if err := db.First(&pool, poolID).Error; err != nil {
		respondEphemeral(s, i, "Prediction pool not found.")
		return nil
	}
	var item models.WatchlistItem
	if err := db.First(&item, itemID).Error; err != nil {
		respondEphemeral(s, i, "Title not found.")
		return nil
	}
	guild, err := guildService.GetGuildInfo(s, db, i.GuildID, i.ChannelID)
	if err != nil {
		return err
	}

	rawAmt := ""
	for _, comp := range i.ModalSubmitData().Components {
		if row, ok := comp.(*discordgo.ActionsRow); ok {
			for _, inner := range row.Components {
				if ti, ok := inner.(*discordgo.TextInput); ok && ti.CustomID == "amount" {
					rawAmt = strings.TrimSpace(ti.Value)
				}
			}
		}
	}
	amt, err := strconv.ParseFloat(rawAmt, 64)
	if err != nil || amt < 1 {
		respondEphemeral(s, i, "Please enter a valid positive number of points.")
		return nil
	}

	userID, username := interactionUser(i)
	wager, err := PlaceSpinPoolWager(db, guild, &pool, &item, userID, username, amt)
	if err != nil {
		respondEphemeral(s, i, err.Error())
		return nil
	}

	refreshSpinPoolMessage(s, db, &pool, nil)
	respondEphemeral(s, i, fmt.Sprintf("🎰 Wagered **%.0f pts** on **%s** in Pool #%d! (Pool total: **%.1f pts**)", wager.Amount, item.Title, pool.ID, pool.TotalPool))
	return nil
}

func handleSpinPoolLockButton(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB, customID string) error {
	if !common.IsAdmin(s, i) {
		respondEphemeral(s, i, "Only server admins can lock a prediction pool.")
		return nil
	}
	poolID, err := strconv.ParseUint(strings.TrimPrefix(customID, "wl_pool_lock_"), 10, 64)
	if err != nil {
		return nil
	}

	var pool models.WatchlistSpinPool
	if err := db.First(&pool, poolID).Error; err != nil {
		respondEphemeral(s, i, "Pool not found.")
		return nil
	}
	pool.Locked = true
	db.Save(&pool)
	refreshSpinPoolMessage(s, db, &pool, nil)
	respondEphemeral(s, i, fmt.Sprintf("🔒 Pool #%d is now locked.", pool.ID))
	return nil
}

func handleSpinPoolCancelButton(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB, customID string) error {
	if !common.IsAdmin(s, i) {
		respondEphemeral(s, i, "Only server admins can cancel a prediction pool.")
		return nil
	}
	poolID, err := strconv.ParseUint(strings.TrimPrefix(customID, "wl_pool_cancel_"), 10, 64)
	if err != nil {
		return nil
	}

	var pool models.WatchlistSpinPool
	if err := db.First(&pool, poolID).Error; err != nil {
		respondEphemeral(s, i, "Pool not found.")
		return nil
	}
	if pool.Resolved {
		respondEphemeral(s, i, "This pool is already settled.")
		return nil
	}

	err = db.Transaction(func(tx *gorm.DB) error {
		claim := tx.Model(&models.WatchlistSpinPool{}).
			Where("id = ? AND resolved = ?", pool.ID, false).
			Updates(map[string]interface{}{"locked": true, "resolved": true})
		if claim.Error != nil {
			return claim.Error
		}
		if claim.RowsAffected == 0 {
			return betService.ErrBetAlreadyResolved
		}

		var wagers []models.WatchlistSpinWager
		if err := tx.Where("pool_id = ? AND paid = ?", pool.ID, false).Find(&wagers).Error; err != nil {
			return err
		}
		for _, w := range wagers {
			if err := tx.Model(&models.User{}).Where("id = ?", w.UserID).
				UpdateColumn("points", gorm.Expr("points + ?", w.Amount)).Error; err != nil {
				return err
			}
			if err := tx.Model(&models.WatchlistSpinWager{}).Where("id = ?", w.ID).Update("paid", true).Error; err != nil {
				return err
			}
		}
		pool.Locked = true
		pool.Resolved = true
		return nil
	})
	if err != nil {
		if errors.Is(err, betService.ErrBetAlreadyResolved) {
			respondEphemeral(s, i, "This pool is already settled.")
			return nil
		}
		return err
	}

	refreshSpinPoolMessage(s, db, &pool, &ParimutuelSummary{RefundedAll: true})
	respondEphemeral(s, i, fmt.Sprintf("❌ Pool #%d cancelled and all wagers refunded.", pool.ID))
	return nil
}

// LockSpinPoolsForList locks any open WatchlistSpinPool right before ExecuteWheelSpin draws.
func LockSpinPoolsForList(s *discordgo.Session, db *gorm.DB, list *models.WatchlistList, _ *models.WatchlistItem) {
	if db == nil || list == nil {
		return
	}
	var openPools []models.WatchlistSpinPool
	db.Where("list_id = ? AND resolved = ? AND locked = ?", list.ID, false, false).Find(&openPools)
	for idx := range openPools {
		p := &openPools[idx]
		p.Locked = true
		db.Model(p).Update("locked", true)
		refreshSpinPoolMessage(s, db, p, nil)
	}
}

// SettleSpinPoolsForList settles any locked/unresolved WatchlistSpinPool immediately after ExecuteWheelSpin reveals the winner.
func SettleSpinPoolsForList(s *discordgo.Session, db *gorm.DB, list *models.WatchlistList, winner *models.WatchlistItem) {
	if db == nil || list == nil || winner == nil {
		return
	}
	var pools []models.WatchlistSpinPool
	db.Where("list_id = ? AND resolved = ?", list.ID, false).Find(&pools)

	for idx := range pools {
		pool := &pools[idx]
		var summary ParimutuelSummary
		var wagers []models.WatchlistSpinWager
		winnerID := winner.ID
		alreadySettled := false

		err := db.Transaction(func(tx *gorm.DB) error {
			claim := tx.Model(&models.WatchlistSpinPool{}).
				Where("id = ? AND resolved = ?", pool.ID, false).
				Updates(map[string]interface{}{
					"locked":         true,
					"resolved":       true,
					"winner_item_id": winnerID,
				})
			if claim.Error != nil {
				return claim.Error
			}
			if claim.RowsAffected == 0 {
				alreadySettled = true
				return nil
			}

			if err := tx.Where("pool_id = ? AND paid = ?", pool.ID, false).Find(&wagers).Error; err != nil {
				return err
			}
			summary = ComputeParimutuelPayouts(wagers, winner.ID)

			for _, p := range summary.Payouts {
				if err := tx.Model(&models.User{}).Where("id = ?", p.UserID).
					UpdateColumn("points", gorm.Expr("points + ?", p.Payout)).Error; err != nil {
					return err
				}
			}
			if len(wagers) > 0 {
				if err := tx.Model(&models.WatchlistSpinWager{}).Where("pool_id = ?", pool.ID).Update("paid", true).Error; err != nil {
					return err
				}
			}
			pool.Locked = true
			pool.Resolved = true
			pool.WinnerItemID = &winnerID
			return nil
		})
		if err != nil {
			log.Printf("Error settling spin pool %d: %v", pool.ID, err)
			continue
		}
		if alreadySettled {
			continue
		}

		LogActivity(db, pool.GuildID, &pool.ListID, "scheduler", "Spin Pool", models.ActivityCategoryBet, "settle_spin_pool", winner.Title,
			fmt.Sprintf("Settled Pool #%d (total=%.1f pts, winners=%d, refundedAll=%v)", pool.ID, summary.TotalPool, summary.WinningWagerCnt, summary.RefundedAll))

		refreshSpinPoolMessage(s, db, pool, &summary)

		if s != nil && pool.ChannelID != "" && len(wagers) > 0 {
			var lines []string
			if summary.RefundedAll {
				lines = append(lines, fmt.Sprintf("No one backed **%s** — all **%.1f pts** in wagers were refunded 100%%!", winner.Title, summary.TotalPool))
			} else {
				for _, p := range summary.Payouts {
					lines = append(lines, fmt.Sprintf("• <@%s> won **+%.1f pts** (wagered %.0f pts)", p.DiscordID, p.Payout, p.Stake))
				}
			}
			_, _ = s.ChannelMessageSendEmbed(pool.ChannelID, &discordgo.MessageEmbed{
				Title:       fmt.Sprintf("🏁 Spin Pool #%d Settled — %s", pool.ID, winner.Title),
				Description: strings.Join(lines, "\n"),
				Color:       ColorPerfectFallWin,
				Footer:      &discordgo.MessageEmbedFooter{Text: fmt.Sprintf("Total Pool: %.1f pts • %s", summary.TotalPool, list.Name)},
			})
		}
	}

	// Auto-resolve any unresolved Rating Over/Under bets from prior picks on this list.
	AutoResolvePendingRatingBetsForList(s, db, list, winner)
}
