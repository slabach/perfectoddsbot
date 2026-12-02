package betService

import (
	"errors"
	"fmt"
	"log"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"

	"perfectOddsBot/models"
	"perfectOddsBot/services/cardService"
	"perfectOddsBot/services/common"
	"perfectOddsBot/services/guildService"
	"perfectOddsBot/services/messageService"

	"github.com/bwmarrin/discordgo"
	"gorm.io/gorm"
)

const (
	MinCustomBetAutoLock = 5 * time.Minute
	MaxCustomBetAutoLock = 90 * 24 * time.Hour
)

var autoLockTokenRe = regexp.MustCompile(`(?i)(\d+(?:\.\d+)?)\s*(weeks?|wks?|w|days?|d|hours?|hrs?|h|minutes?|mins?|m)`)

// ParseAutoLockDuration parses a human-friendly auto-lock duration string (e.g. "30m", "2h", "2d",
// "1w", "1d 12h", or a bare number of hours like "48") and validates bounds (5m to 90d).
// Empty, "none", or "manual" returns (0, nil) meaning manual lock only.
func ParseAutoLockDuration(input string) (time.Duration, error) {
	raw := strings.TrimSpace(input)
	if raw == "" || strings.EqualFold(raw, "none") || strings.EqualFold(raw, "manual") {
		return 0, nil
	}

	var total time.Duration
	if bareHours, err := strconv.ParseFloat(raw, 64); err == nil {
		if math.IsNaN(bareHours) || math.IsInf(bareHours, 0) || bareHours <= 0 {
			return 0, errors.New("auto-lock duration must be positive")
		}
		total = time.Duration(math.Round(bareHours * float64(time.Hour)))
	} else {
		matches := autoLockTokenRe.FindAllStringSubmatchIndex(raw, -1)
		if len(matches) == 0 {
			return 0, errors.New("invalid auto-lock duration format (examples: 30m, 2h, 2d, 1w, 1d 12h)")
		}
		// Ensure no unrecognized garbage tokens remain between/outside matches
		covered := make([]bool, len(raw))
		for _, m := range matches {
			for idx := m[0]; idx < m[1]; idx++ {
				covered[idx] = true
			}
			val, err := strconv.ParseFloat(raw[m[2]:m[3]], 64)
			if err != nil || val <= 0 || math.IsNaN(val) || math.IsInf(val, 0) {
				return 0, errors.New("invalid number in auto-lock duration")
			}
			unit := strings.ToLower(raw[m[4]:m[5]])
			var mult time.Duration
			switch {
			case strings.HasPrefix(unit, "w"):
				mult = 7 * 24 * time.Hour
			case strings.HasPrefix(unit, "d"):
				mult = 24 * time.Hour
			case strings.HasPrefix(unit, "h"):
				mult = time.Hour
			case strings.HasPrefix(unit, "m"):
				mult = time.Minute
			default:
				return 0, errors.New("unsupported time unit in auto-lock duration")
			}
			total += time.Duration(math.Round(val * float64(mult)))
		}
		for idx, ch := range raw {
			if !covered[idx] && ch != ' ' && ch != '\t' && ch != ',' && ch != '+' {
				return 0, errors.New("invalid auto-lock duration format (examples: 30m, 2h, 2d, 1w, 1d 12h)")
			}
		}
	}

	if total < MinCustomBetAutoLock {
		return 0, errors.New("auto-lock duration must be at least 5 minutes")
	}
	if total > MaxCustomBetAutoLock {
		return 0, errors.New("auto-lock duration cannot exceed 90 days")
	}
	return total, nil
}

// BuildCustomBetEmbed constructs the Discord embed for an open or locked custom bet.
func BuildCustomBetEmbed(bet models.Bet, creatorFooter string, locked bool, color int) *discordgo.MessageEmbed {
	if color == 0 {
		color = 0x3498db
	}
	title := "📢 New Bet Created"
	if locked {
		title = "🔒 Custom Bet — Betting Closed"
		color = 0x3498db
	}

	fields := []*discordgo.MessageEmbedField{
		{
			Name:  fmt.Sprintf("1️⃣ %s", bet.Option1),
			Value: fmt.Sprintf("Odds: %s", common.FormatOdds(float64(bet.Odds1))),
		},
		{
			Name:  fmt.Sprintf("2️⃣ %s", bet.Option2),
			Value: fmt.Sprintf("Odds: %s", common.FormatOdds(float64(bet.Odds2))),
		},
	}

	if bet.GameStartDate != nil {
		unix := bet.GameStartDate.UTC().Unix()
		if locked {
			fields = append(fields, &discordgo.MessageEmbedField{
				Name:  "⏱️ Betting Closed",
				Value: fmt.Sprintf("<t:%d:f>", unix),
			})
		} else {
			fields = append(fields, &discordgo.MessageEmbedField{
				Name:  "⏱️ Betting Closes",
				Value: fmt.Sprintf("<t:%d:R> (<t:%d:f>)", unix, unix),
			})
		}
	}

	embed := &discordgo.MessageEmbed{
		Title:       title,
		Description: bet.Description,
		Fields:      fields,
		Color:       color,
	}
	if strings.TrimSpace(creatorFooter) != "" {
		embed.Footer = &discordgo.MessageEmbedFooter{Text: strings.TrimSpace(creatorFooter)}
	}
	return embed
}

// GetCustomBetComponents builds the Discord action row for a custom bet.
// Open bets with an auto-lock timer omit the manual Close Betting button (matching Rating O/U).
// Locked bets retain only the Resolve Bet button.
func GetCustomBetComponents(bet models.Bet, locked bool) []discordgo.MessageComponent {
	if locked {
		return []discordgo.MessageComponent{
			discordgo.ActionsRow{
				Components: []discordgo.MessageComponent{messageService.GetResolveButton(bet.ID)},
			},
		}
	}

	var buttons []discordgo.MessageComponent
	for _, b := range messageService.GetBetButtons(bet.Option1, bet.Option2, bet.ID) {
		buttons = append(buttons, b)
	}
	if bet.GameStartDate == nil {
		buttons = append(buttons, messageService.GetLockButton(bet.ID))
	}
	buttons = append(buttons, messageService.GetResolveButton(bet.ID))
	return []discordgo.MessageComponent{
		discordgo.ActionsRow{Components: buttons},
	}
}

// LockCustomBet atomically locks an open unpaid custom bet and silently edits its Discord message(s)
// to remove wager/lock buttons while keeping the Resolve Bet button active.
// Returns (true, nil) if this call transitioned the bet from active->locked, or (false, nil) if already locked/paid.
func LockCustomBet(s *discordgo.Session, db *gorm.DB, bet *models.Bet, creatorFooter string) (bool, error) {
	if db == nil || bet == nil || bet.Paid {
		return false, nil
	}
	res := db.Model(&models.Bet{}).
		Where("id = ? AND paid = ? AND active = ?", bet.ID, false, true).
		Update("active", false)
	if res.Error != nil {
		return false, res.Error
	}
	if res.RowsAffected == 0 {
		return false, nil
	}
	bet.Active = false

	if strings.TrimSpace(creatorFooter) == "" && bet.CreatedByDiscordID != nil && *bet.CreatedByDiscordID != "" {
		creatorName := common.GetUsernameWithDB(db, s, bet.GuildID, *bet.CreatedByDiscordID)
		if creatorName != "" {
			creatorFooter = fmt.Sprintf("Created by %s", creatorName)
		}
	}

	if s != nil {
		embed := BuildCustomBetEmbed(*bet, creatorFooter, true, 0x3498db)
		components := GetCustomBetComponents(*bet, true)
		if bet.MessageID != nil && bet.ChannelID != "" {
			if _, err := s.ChannelMessageEditComplex(&discordgo.MessageEdit{
				ID:         *bet.MessageID,
				Channel:    bet.ChannelID,
				Embeds:     &[]*discordgo.MessageEmbed{embed},
				Components: &components,
			}); err != nil {
				log.Printf("Error locking custom bet Discord message for bet %d: %v", bet.ID, err)
			}
		}

		var secondaryMsgs []models.BetMessage
		if err := db.Where("active = 1 AND bet_id = ?", bet.ID).Find(&secondaryMsgs).Error; err == nil {
			for _, msg := range secondaryMsgs {
				msg.Active = false
				_ = db.Save(&msg).Error
				if msg.MessageID == nil {
					continue
				}
				if _, err := s.ChannelMessageEditComplex(&discordgo.MessageEdit{
					ID:         *msg.MessageID,
					Channel:    msg.ChannelID,
					Embeds:     &[]*discordgo.MessageEmbed{embed},
					Components: &components,
				}); err != nil {
					log.Printf("Error locking secondary Discord message for bet %d: %v", bet.ID, err)
				}
			}
		}
	}

	return true, nil
}

type autoLockPreset struct {
	Label string
	Value string
}

var createBetAutoLockPresets = []autoLockPreset{
	{Label: "30 minutes", Value: "30m"},
	{Label: "1 hour", Value: "1h"},
	{Label: "3 hours", Value: "3h"},
	{Label: "6 hours", Value: "6h"},
	{Label: "12 hours", Value: "12h"},
	{Label: "1 day (24 hours)", Value: "1d"},
	{Label: "2 days (48 hours)", Value: "2d"},
	{Label: "3 days", Value: "3d"},
	{Label: "5 days", Value: "5d"},
	{Label: "7 days (1 week)", Value: "7d"},
	{Label: "14 days (2 weeks)", Value: "14d"},
	{Label: "30 days", Value: "30d"},
}

// HandleCreateBetAutocomplete serves preset auto-lock duration suggestions for /create-bet.
func HandleCreateBetAutocomplete(s *discordgo.Session, i *discordgo.InteractionCreate) {
	data := i.ApplicationCommandData()
	if data.Name != "create-bet" {
		return
	}
	var typed string
	var focusedName string
	for _, opt := range data.Options {
		if opt.Focused {
			focusedName = opt.Name
			typed = strings.TrimSpace(opt.StringValue())
			break
		}
	}
	if focusedName != "auto-lock" {
		return
	}

	q := strings.ToLower(typed)
	choices := make([]*discordgo.ApplicationCommandOptionChoice, 0, len(createBetAutoLockPresets)+1)
	if typed != "" {
		if dur, err := ParseAutoLockDuration(typed); err == nil && dur > 0 {
			choices = append(choices, &discordgo.ApplicationCommandOptionChoice{
				Name:  fmt.Sprintf("Custom: %s", typed),
				Value: typed,
			})
		}
	}
	for _, p := range createBetAutoLockPresets {
		if q == "" || strings.Contains(strings.ToLower(p.Label), q) || strings.Contains(strings.ToLower(p.Value), q) {
			choices = append(choices, &discordgo.ApplicationCommandOptionChoice{
				Name:  p.Label,
				Value: p.Value,
			})
		}
		if len(choices) >= 25 {
			break
		}
	}
	_ = s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionApplicationCommandAutocompleteResult,
		Data: &discordgo.InteractionResponseData{Choices: choices},
	})
}

// ValidateAmericanOdds ensures American odds are outside (-100, 100) and within sane bounds.
func ValidateAmericanOdds(odds int) bool {
	return (odds <= -100 && odds >= -100000) || (odds >= 100 && odds <= 100000)
}

// CustomBetCreateDeniedMessage returns a clear user-facing message explaining why custom bet creation was blocked.
func CustomBetCreateDeniedMessage(guild *models.Guild) string {
	switch guild.NormalizedCustomBetsMode() {
	case models.CustomBetsModeRoles:
		return "Your server limits custom bet creation to admins and designated roles. An admin can update this in Server Settings in the web portal."
	default:
		return "Your server limits custom bet creation to admins. An admin can change this in Server Settings in the web portal."
	}
}

// RecordBetIntegrityAlertIfNeeded audits non-admin custom bet resolutions and creates an admin-only
// alert if the resolver had a winning straight wager or winning parlay leg on the bet they resolved.
func RecordBetIntegrityAlertIfNeeded(
	db *gorm.DB,
	bet models.Bet,
	winningOption int,
	winningOptionName string,
	resolverDiscordID string,
	resolverUsername string,
	resolverIsAdmin bool,
	source string,
) {
	if db == nil || resolverIsAdmin || strings.TrimSpace(resolverDiscordID) == "" {
		return
	}
	// Only audit custom bets (not auto-resolved sports or watchlist rating O/U bets)
	if bet.CfbdID != nil || bet.EspnID != nil || (bet.WatchlistItemID != nil && bet.RatingOverUnder != nil) {
		return
	}

	var resolverUser models.User
	if err := db.Where("guild_id = ? AND discord_id = ?", bet.GuildID, resolverDiscordID).First(&resolverUser).Error; err != nil || resolverUser.ID == 0 {
		return
	}

	// Check winning straight wagers by resolver on this bet
	var winningEntries []models.BetEntry
	db.Where("bet_id = ? AND user_id = ? AND `option` = ?", bet.ID, resolverUser.ID, winningOption).Find(&winningEntries)
	straightPayoutWon := 0.0
	for _, entry := range winningEntries {
		straightPayoutWon += common.CalculatePayout(entry.Amount, winningOption, bet)
	}

	// Check winning parlay legs by resolver on this bet
	var winningParlayCount int64
	db.Model(&models.ParlayEntry{}).
		Joins("JOIN parlays ON parlays.id = parlay_entries.parlay_id AND parlays.deleted_at IS NULL").
		Where("parlay_entries.bet_id = ? AND parlay_entries.selected_option = ? AND parlays.user_id = ? AND parlays.guild_id = ?",
			bet.ID, winningOption, resolverUser.ID, bet.GuildID).
		Count(&winningParlayCount)

	if len(winningEntries) == 0 && winningParlayCount == 0 {
		return
	}

	createdBy := ""
	resolverCreatedBet := false
	if bet.CreatedByDiscordID != nil {
		createdBy = *bet.CreatedByDiscordID
		resolverCreatedBet = createdBy == resolverDiscordID
	}

	severity := models.IntegritySeverityMedium
	if resolverCreatedBet {
		severity = models.IntegritySeverityHigh
	}

	if strings.TrimSpace(resolverUsername) == "" {
		if resolverUser.Username != nil && *resolverUser.Username != "" {
			resolverUsername = *resolverUser.Username
		} else {
			resolverUsername = resolverDiscordID
		}
	}

	createdByUsername := ""
	if resolverCreatedBet {
		createdByUsername = resolverUsername
	} else if createdBy != "" {
		var creatorUser models.User
		if err := db.Where("guild_id = ? AND discord_id = ?", bet.GuildID, createdBy).First(&creatorUser).Error; err == nil && creatorUser.Username != nil && *creatorUser.Username != "" {
			createdByUsername = *creatorUser.Username
		} else {
			createdByUsername = createdBy
		}
	}

	alert := models.BetIntegrityAlert{
		GuildID:             bet.GuildID,
		BetID:               bet.ID,
		BetDescription:      bet.Description,
		WinningOption:       winningOption,
		WinningOptionName:   winningOptionName,
		CreatedByDiscordID:  createdBy,
		CreatedByUsername:   createdByUsername,
		ResolvedByDiscordID: resolverDiscordID,
		ResolvedByUsername:  resolverUsername,
		ResolverCreatedBet:  resolverCreatedBet,
		Severity:            severity,
		StraightPayoutWon:   math.Round(straightPayoutWon*10) / 10,
		WinningParlayCount:  int(winningParlayCount),
		Source:              source,
		Reviewed:            false,
	}
	if err := db.Create(&alert).Error; err != nil {
		fmt.Printf("Error recording bet integrity alert for bet %d: %v\n", bet.ID, err)
	}
}

func CreateCustomBet(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB) {
	guild, guildErr := guildService.GetGuildInfo(s, db, i.GuildID, i.ChannelID)
	if guildErr != nil {
		common.SendError(s, i, guildErr, db)
		return
	}

	isAdmin := common.IsAdmin(s, i)
	var memberRoles []string
	var creatorID string
	var creatorName string
	if i.Member != nil {
		memberRoles = i.Member.Roles
		if i.Member.User != nil {
			creatorID = i.Member.User.ID
			creatorName = common.GetUsernameFromUser(i.Member.User)
		}
	}

	if !guild.CanCreateCustomBet(isAdmin, memberRoles) {
		portalURL := fmt.Sprintf("%s/?guild=%s&tab=settings", common.ResolveWebPortalURL(), i.GuildID)
		err := s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseChannelMessageWithSource,
			Data: &discordgo.InteractionResponseData{
				Content: CustomBetCreateDeniedMessage(guild),
				Components: []discordgo.MessageComponent{
					discordgo.ActionsRow{
						Components: []discordgo.MessageComponent{
							discordgo.Button{
								Label: "Open Web Portal",
								Style: discordgo.LinkButton,
								URL:   portalURL,
								Emoji: &discordgo.ComponentEmoji{Name: "🌐"},
							},
						},
					},
				},
				Flags: discordgo.MessageFlagsEphemeral,
			},
		})
		if err != nil {
			common.SendError(s, i, err, db)
		}
		return
	}

	var description, option1, option2, autoLockRaw string
	odds1 := -110
	odds2 := -110
	for _, opt := range i.ApplicationCommandData().Options {
		if opt == nil {
			continue
		}
		switch opt.Name {
		case "description":
			description = strings.TrimSpace(opt.StringValue())
		case "option1":
			option1 = strings.TrimSpace(opt.StringValue())
		case "option2":
			option2 = strings.TrimSpace(opt.StringValue())
		case "odds1":
			odds1 = int(opt.IntValue())
		case "odds2":
			odds2 = int(opt.IntValue())
		case "auto-lock":
			autoLockRaw = strings.TrimSpace(opt.StringValue())
		}
	}

	if description == "" || option1 == "" || option2 == "" {
		_ = s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseChannelMessageWithSource,
			Data: &discordgo.InteractionResponseData{
				Content: "Description, option 1, and option 2 are required.",
				Flags:   discordgo.MessageFlagsEphemeral,
			},
		})
		return
	}
	if len([]rune(description)) > 250 || len([]rune(option1)) > 75 || len([]rune(option2)) > 75 {
		_ = s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseChannelMessageWithSource,
			Data: &discordgo.InteractionResponseData{
				Content: "Description (max 250 chars) or options (max 75 chars) are too long.",
				Flags:   discordgo.MessageFlagsEphemeral,
			},
		})
		return
	}
	if !ValidateAmericanOdds(odds1) || !ValidateAmericanOdds(odds2) {
		_ = s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseChannelMessageWithSource,
			Data: &discordgo.InteractionResponseData{
				Content: "Odds must be valid American odds (between -100000 and -100, or +100 and +100000).",
				Flags:   discordgo.MessageFlagsEphemeral,
			},
		})
		return
	}

	var gameStartDate *time.Time
	if autoLockRaw != "" {
		dur, parseErr := ParseAutoLockDuration(autoLockRaw)
		if parseErr != nil {
			_ = s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
				Type: discordgo.InteractionResponseChannelMessageWithSource,
				Data: &discordgo.InteractionResponseData{
					Content: fmt.Sprintf("Invalid `auto-lock` value: %s. Try values like `30m`, `2h`, `2d`, `1w`, or `30d` (between 5 minutes and 90 days).", parseErr.Error()),
					Flags:   discordgo.MessageFlagsEphemeral,
				},
			})
			return
		}
		if dur > 0 {
			lockAt := time.Now().UTC().Add(dur)
			gameStartDate = &lockAt
		}
	}

	guildID := i.GuildID
	var createdByPtr *string
	if creatorID != "" {
		c := creatorID
		createdByPtr = &c
	}

	bet := models.Bet{
		Description:        description,
		Option1:            option1,
		Option2:            option2,
		Odds1:              odds1,
		Odds2:              odds2,
		Active:             true,
		GuildID:            guildID,
		ChannelID:          i.ChannelID,
		AdminCreated:       isAdmin,
		CreatedByDiscordID: createdByPtr,
		GameStartDate:      gameStartDate,
	}
	db.Create(&bet)

	creatorFooter := ""
	if creatorName != "" {
		creatorFooter = fmt.Sprintf("Created by %s", creatorName)
	}
	embed := BuildCustomBetEmbed(bet, creatorFooter, false, 0x3498db)
	components := GetCustomBetComponents(bet, false)

	err := s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseChannelMessageWithSource,
		Data: &discordgo.InteractionResponseData{
			Embeds:     []*discordgo.MessageEmbed{embed},
			Components: components,
		},
	})
	if err != nil {
		common.SendError(s, i, err, db)
		return
	}

	msg, err := s.InteractionResponse(i.Interaction)
	if err != nil {
		common.SendError(s, i, err, db)
		return
	}

	if bet.MessageID == nil {
		bet.MessageID = &msg.ID
		db.Save(&bet)
	}
}

var ErrBetAlreadyResolved = errors.New("bet not found or already resolved")

type SettlementResult struct {
	Bet               models.Bet
	WinningOptionName string
	TotalPayout       float64
	WinnersList       string
	LosersList        string
}

// SettleBetByID atomically claims an unpaid bet, runs all active PerfectOddsBot card effects,
// updates user balances & guild pool, clears bet card attachments, and updates parlays.
// Shared across Discord resolution, web portal resolution, and wheel-spin auto-resolve.
func SettleBetByID(s *discordgo.Session, db *gorm.DB, guildID string, betID uint, winningOption int) (*SettlementResult, error) {
	claim := db.Model(&models.Bet{}).
		Where("id = ? AND guild_id = ? AND paid = ?", betID, guildID, false).
		Updates(map[string]interface{}{
			"paid":   true,
			"active": false,
		})
	if claim.Error != nil {
		return nil, claim.Error
	}
	if claim.RowsAffected == 0 {
		return nil, ErrBetAlreadyResolved
	}

	var bet models.Bet
	if err := db.First(&bet, "id = ? AND guild_id = ?", betID, guildID).Error; err != nil {
		return nil, err
	}

	var guild *models.Guild
	if s != nil {
		var err error
		guild, err = guildService.GetGuildInfo(s, db, bet.GuildID, bet.ChannelID)
		if err != nil {
			return nil, err
		}
	} else {
		var g models.Guild
		if err := db.Where("guild_id = ?", bet.GuildID).First(&g).Error; err != nil {
			return nil, err
		}
		guild = &g
	}

	winnersList := ""
	loserList := ""

	var entries []models.BetEntry
	db.Where("bet_id = ? AND deleted_at IS NULL", bet.ID).Find(&entries)
	_ = cardService.ConsumeFixForBet(db, bet.ID)

	totalPayout := 0.0
	totalWinningPayouts := 0.0
	lostPoolAmount := 0.0
	winnerDiscordIDs := make(map[string]float64)

	consumer := func(db *gorm.DB, user models.User, cardID uint) error {
		return cardService.PlayCardFromInventory(s, db, user, cardID)
	}

	for _, entry := range entries {
		var user models.User
		db.First(&user, "id = ?", entry.UserID)
		if user.ID == 0 {
			continue
		}

		if entry.Option == winningOption {
			payout := common.CalculatePayout(entry.Amount, winningOption, bet)
			if diced, diceOn, diceErr := cardService.ApplyLoadedDice(db, user, entry.ID, payout); diceErr == nil && diceOn {
				payout = diced
			}

			unoApplied, isWinAfterUno, err := cardService.ApplyUnoReverseIfApplicable(db, user, bet.ID, true)
			if err != nil {
				return nil, fmt.Errorf("error checking Uno Reverse: %w", err)
			}

			if unoApplied && !isWinAfterUno {
				db.Model(&models.User{}).Where("id = ?", user.ID).Updates(map[string]interface{}{
					"total_bets_lost":   gorm.Expr("total_bets_lost + 1"),
					"total_points_lost": gorm.Expr("total_points_lost + ?", float64(entry.Amount)),
				})
				lostPoolAmount += float64(entry.Amount)
				cardService.FinishSyndicateLoss(db, user, entry, float64(entry.Amount))
				continue
			}

			_, _, antiAntiBetLosers, antiAntiBetApplied, err := cardService.ApplyAntiAntiBetIfApplicable(db, user, true)
			if err != nil {
				return nil, fmt.Errorf("error checking Anti-Anti-Bet: %w", err)
			}
			if antiAntiBetApplied {
				for _, loser := range antiAntiBetLosers {
					cardHolderUsername := common.GetUsernameWithDB(db, s, user.GuildID, loser.DiscordID)
					loserList += fmt.Sprintf("%s - **Lost $%.1f** (Anti-Anti-Bet!)\n", cardHolderUsername, loser.Payout)
				}
			}

			modifiedPayout, hasDoubleDown, err := cardService.ApplyDoubleDownIfAvailable(db, consumer, user, payout)
			if err != nil {
				return nil, fmt.Errorf("error checking Double Down: %w", err)
			}

			payoutAfterDoubleDown := modifiedPayout

			modifiedPayout, hasGambler, err := cardService.ApplyGamblerIfAvailable(db, consumer, user, modifiedPayout, true)
			if err != nil {
				return nil, fmt.Errorf("error checking Gambler: %w", err)
			}

			modifiedPayout, hasHomeFieldAdvantage, err := cardService.ApplyHomeFieldAdvantageIfApplicable(db, user, modifiedPayout)
			if err != nil {
				return nil, fmt.Errorf("error checking Home Field Advantage: %w", err)
			}

			modifiedPayout, hasRoughingTheKicker, err := cardService.ApplyRoughingTheKickerIfApplicable(db, user, modifiedPayout)
			if err != nil {
				return nil, fmt.Errorf("error checking Roughing the Kicker: %w", err)
			}

			modifiedPayout, hasHeismanCampaign, err := cardService.ApplyHeismanCampaignIfApplicable(db, user, modifiedPayout)
			if err != nil {
				return nil, fmt.Errorf("error checking Heisman Campaign: %w", err)
			}

			_, insuranceApplied, err := cardService.ApplyBetInsuranceIfApplicable(db, consumer, user, 0, true)
			if err != nil {
				return nil, fmt.Errorf("error checking Bet Insurance: %w", err)
			}

			modifiedPayout, knuckleSteal := cardService.FinishSyndicateWin(db, user, entry, modifiedPayout)
			db.Model(&models.User{}).Where("id = ?", user.ID).Updates(map[string]interface{}{
				"points":           gorm.Expr("points + ?", modifiedPayout+knuckleSteal),
				"total_bets_won":   gorm.Expr("total_bets_won + 1"),
				"total_points_won": gorm.Expr("total_points_won + ?", modifiedPayout),
			})
			totalPayout += modifiedPayout
			totalWinningPayouts += modifiedPayout
			winnerDiscordIDs[user.DiscordID] += modifiedPayout

			if modifiedPayout > 0 {
				username := common.GetUsernameWithDB(db, s, user.GuildID, user.DiscordID)
				doubleDownMsg := ""
				if hasDoubleDown {
					doubleDownMsg = " (Double Down: 2x payout!)"
				}
				gamblerMsg := ""
				if hasGambler {
					if modifiedPayout > payoutAfterDoubleDown {
						gamblerMsg = " (The Gambler: 2x payout!)"
					} else {
						gamblerMsg = " (The Gambler: consumed, no double)"
					}
				}
				hfaMsg := ""
				if hasHomeFieldAdvantage {
					hfaMsg = " (Home Field Advantage: +15!)"
				}
				rtkMsg := ""
				if hasRoughingTheKicker {
					rtkMsg = " (Roughing the Kicker: -15% payout)"
				}
				heismanMsg := ""
				if hasHeismanCampaign {
					heismanMsg = " (Heisman Campaign: -15% payout)"
				}
				insuranceMsg := ""
				if insuranceApplied {
					insuranceMsg = " (Bet Insurance: consumed)"
				}
				winnersList += fmt.Sprintf("%s - Won $%.1f%s%s%s%s%s%s\n", username, modifiedPayout, doubleDownMsg, gamblerMsg, hfaMsg, rtkMsg, heismanMsg, insuranceMsg)
			}
		} else {
			unoApplied, isWinAfterUno, err := cardService.ApplyUnoReverseIfApplicable(db, user, bet.ID, false)
			if err != nil {
				return nil, fmt.Errorf("error checking Uno Reverse: %w", err)
			}

			if unoApplied && isWinAfterUno {
				payout := common.CalculatePayout(entry.Amount, entry.Option, bet)
				if diced, diceOn, diceErr := cardService.ApplyLoadedDice(db, user, entry.ID, payout); diceErr == nil && diceOn {
					payout = diced
				}

				modifiedPayout, hasDoubleDown, err := cardService.ApplyDoubleDownIfAvailable(db, consumer, user, payout)
				if err != nil {
					return nil, fmt.Errorf("error checking Double Down: %w", err)
				}

				payoutAfterDoubleDown := modifiedPayout

				modifiedPayout, hasGambler, err := cardService.ApplyGamblerIfAvailable(db, consumer, user, modifiedPayout, true)
				if err != nil {
					return nil, fmt.Errorf("error checking Gambler: %w", err)
				}

				modifiedPayout, hasHomeFieldAdvantage, err := cardService.ApplyHomeFieldAdvantageIfApplicable(db, user, modifiedPayout)
				if err != nil {
					return nil, fmt.Errorf("error checking Home Field Advantage: %w", err)
				}

				modifiedPayout, hasRoughingTheKicker, err := cardService.ApplyRoughingTheKickerIfApplicable(db, user, modifiedPayout)
				if err != nil {
					return nil, fmt.Errorf("error checking Roughing the Kicker: %w", err)
				}

				modifiedPayout, hasHeismanCampaign, err := cardService.ApplyHeismanCampaignIfApplicable(db, user, modifiedPayout)
				if err != nil {
					return nil, fmt.Errorf("error checking Heisman Campaign: %w", err)
				}

				hedgeRefund, hedgeApplied, err := cardService.ApplyEmotionalHedgeIfApplicable(db, consumer, user, bet, entry.Option, float64(entry.Amount), 0)
				if err != nil {
					return nil, fmt.Errorf("error checking Emotional Hedge: %w", err)
				}

				_, insuranceApplied, err := cardService.ApplyBetInsuranceIfApplicable(db, consumer, user, 0, true)
				if err != nil {
					return nil, fmt.Errorf("error checking Bet Insurance: %w", err)
				}

				modifiedPayout, knuckleSteal := cardService.FinishSyndicateWin(db, user, entry, modifiedPayout)
				pointsCredit := modifiedPayout + knuckleSteal
				if hedgeApplied && hedgeRefund > 0 {
					pointsCredit += hedgeRefund
				}
				db.Model(&models.User{}).Where("id = ?", user.ID).Updates(map[string]interface{}{
					"points":           gorm.Expr("points + ?", pointsCredit),
					"total_bets_won":   gorm.Expr("total_bets_won + 1"),
					"total_points_won": gorm.Expr("total_points_won + ?", modifiedPayout),
				})
				totalPayout += modifiedPayout + hedgeRefund
				totalWinningPayouts += modifiedPayout + hedgeRefund
				winnerDiscordIDs[user.DiscordID] += modifiedPayout + hedgeRefund

				username := common.GetUsernameWithDB(db, s, user.GuildID, user.DiscordID)

				doubleDownMsg := ""
				if hasDoubleDown {
					doubleDownMsg = " (Double Down: 2x payout!)"
				}
				gamblerMsg := ""
				if hasGambler {
					if modifiedPayout > payoutAfterDoubleDown {
						gamblerMsg = " (The Gambler: 2x payout!)"
					} else {
						gamblerMsg = " (The Gambler: consumed, no double)"
					}
				}
				hfaMsg := ""
				if hasHomeFieldAdvantage {
					hfaMsg = " (Home Field Advantage: +15!)"
				}
				rtkMsg := ""
				if hasRoughingTheKicker {
					rtkMsg = " (Roughing the Kicker: -15% payout)"
				}
				heismanMsg := ""
				if hasHeismanCampaign {
					heismanMsg = " (Heisman Campaign: -15% payout)"
				}
				hedgeMsg := ""
				if hedgeApplied && hedgeRefund > 0 {
					hedgeMsg = fmt.Sprintf(" (Emotional Hedge: Refunding $%.1f)", hedgeRefund)
				} else if hedgeApplied {
					hedgeMsg = " (Emotional Hedge: consumed)"
				}
				insuranceMsg := ""
				if insuranceApplied {
					insuranceMsg = " (Bet Insurance: consumed)"
				}

				winnersList += fmt.Sprintf("%s - Won $%.1f (Uno Reverse!)%s%s%s%s%s%s%s\n", username, modifiedPayout, doubleDownMsg, gamblerMsg, hfaMsg, rtkMsg, heismanMsg, hedgeMsg, insuranceMsg)
				continue
			}

			antiAntiBetPayout, antiAntiBetWinners, _, antiAntiBetApplied, err := cardService.ApplyAntiAntiBetIfApplicable(db, user, false)
			if err != nil {
				return nil, fmt.Errorf("error checking Anti-Anti-Bet: %w", err)
			}
			if antiAntiBetApplied && antiAntiBetPayout > 0 {
				totalPayout += antiAntiBetPayout
				for _, winner := range antiAntiBetWinners {
					username := common.GetUsernameWithDB(db, s, user.GuildID, winner.DiscordID)
					winnersList += fmt.Sprintf("%s - Won $%.1f (Anti-Anti-Bet!)\n", username, winner.Payout)
				}
			}

			jailRefund, jailApplied, err := cardService.ApplyGetOutOfJailIfApplicable(db, consumer, user, float64(entry.Amount))
			if err != nil {
				return nil, fmt.Errorf("error checking Get Out of Jail Free: %w", err)
			}

			if jailApplied && jailRefund > 0 {
				db.Model(&models.User{}).Where("id = ?", user.ID).UpdateColumn("points", gorm.Expr("points + ?", jailRefund))
				cardService.FinishSyndicateLoss(db, user, entry, 0)
				username := common.GetUsernameWithDB(db, s, user.GuildID, user.DiscordID)
				loserList += fmt.Sprintf("%s - **Lost $%.1f** (Get Out of Jail Free: Full refund!)\n", username, float64(entry.Amount))
				continue
			}

			insuranceRefund, insuranceApplied, err := cardService.ApplyBetInsuranceIfApplicable(db, consumer, user, float64(entry.Amount), false)
			if err != nil {
				return nil, fmt.Errorf("error checking Bet Insurance: %w", err)
			}

			lossAmount := float64(entry.Amount)
			modifiedLoss, hasGambler, err := cardService.ApplyGamblerIfAvailable(db, consumer, user, -lossAmount, false)
			if err != nil {
				return nil, fmt.Errorf("error checking Gambler: %w", err)
			}

			actualLoss := lossAmount
			if hasGambler && modifiedLoss < -lossAmount {
				actualLoss = -modifiedLoss
			}

			userUpdates := map[string]interface{}{
				"total_bets_lost":   gorm.Expr("total_bets_lost + 1"),
				"total_points_lost": gorm.Expr("total_points_lost + ?", actualLoss),
			}
			if insuranceApplied && insuranceRefund > 0 {
				userUpdates["points"] = gorm.Expr("points + ?", insuranceRefund)
				lostPoolAmount -= insuranceRefund
			}
			db.Model(&models.User{}).Where("id = ?", user.ID).Updates(userUpdates)
			lostPoolAmount += actualLoss

			username := common.GetUsernameWithDB(db, s, user.GuildID, user.DiscordID)
			lossNote := ""
			if insuranceApplied && insuranceRefund > 0 {
				lossNote = fmt.Sprintf(" (Bet Insurance: refunded $%.1f)", insuranceRefund)
			}
			loserList += fmt.Sprintf("%s - **Lost $%.1f**%s\n", username, actualLoss, lossNote)

			unreimbursed := lossAmount
			if insuranceApplied && insuranceRefund > 0 {
				unreimbursed -= insuranceRefund
			}
			if unreimbursed < 0 {
				unreimbursed = 0
			}
			cardService.FinishSyndicateLoss(db, user, entry, unreimbursed)
		}
	}

	if totalWinningPayouts > 0 {
		vampirePayout, vampireWinners, vampireApplied, err := cardService.ApplyVampireIfApplicable(db, bet.GuildID, totalWinningPayouts, winnerDiscordIDs)
		if err != nil {
			return nil, fmt.Errorf("error checking Vampire: %w", err)
		}
		if vampireApplied && vampirePayout > 0 {
			totalPayout += vampirePayout
			for _, winner := range vampireWinners {
				username := common.GetUsernameWithDB(db, s, bet.GuildID, winner.DiscordID)
				winnersList += fmt.Sprintf("%s - Won $%.1f (Vampire)\n", username, winner.Payout)
			}
		}

		loversPayout, loversWinners, loversApplied, err := cardService.ApplyTheLoversIfApplicable(db, bet.GuildID, winnerDiscordIDs)
		if err != nil {
			return nil, fmt.Errorf("error checking The Lovers: %w", err)
		}
		if loversApplied && loversPayout > 0 {
			totalPayout += loversPayout
			for _, winner := range loversWinners {
				username := common.GetUsernameWithDB(db, s, bet.GuildID, winner.DiscordID)
				winnersList += fmt.Sprintf("%s - Won $%.1f (The Lovers)\n", username, winner.Payout)
			}
		}

		devilDiverted, devilDivertedList, devilApplied, err := cardService.ApplyTheDevilIfApplicable(db, bet.GuildID, winnerDiscordIDs)
		if err != nil {
			return nil, fmt.Errorf("error checking The Devil: %w", err)
		}
		if devilApplied && devilDiverted > 0 {
			totalPayout -= devilDiverted
			for _, diverted := range devilDivertedList {
				username := common.GetUsernameWithDB(db, s, bet.GuildID, diverted.DiscordID)
				netAmount := winnerDiscordIDs[diverted.DiscordID]
				grossAmount := netAmount + diverted.Diverted
				oldStr := fmt.Sprintf("%s - Won $%.1f", username, grossAmount)
				newStr := fmt.Sprintf("%s - Won $%.1f ($%.1f diverted to pool via The Devil)", username, netAmount, diverted.Diverted)
				winnersList = strings.Replace(winnersList, oldStr, newStr, 1)
			}
		}

		emperorDiverted, emperorDivertedList, emperorApplied, err := cardService.ApplyTheEmperorIfApplicable(db, bet.GuildID, winnerDiscordIDs)
		if err != nil {
			return nil, fmt.Errorf("error checking The Emperor: %w", err)
		}
		if emperorApplied && emperorDiverted > 0 {
			totalPayout -= emperorDiverted
			for _, diverted := range emperorDivertedList {
				username := common.GetUsernameWithDB(db, s, bet.GuildID, diverted.DiscordID)
				netAmount := winnerDiscordIDs[diverted.DiscordID]
				grossAmount := netAmount + diverted.Diverted
				oldStr := fmt.Sprintf("%s - Won $%.1f", username, grossAmount)
				newStr := fmt.Sprintf("%s - Won $%.1f ($%.1f diverted to pool via The Emperor)", username, netAmount, diverted.Diverted)
				winnersList = strings.Replace(winnersList, oldStr, newStr, 1)
			}
		}
	}

	if lostPoolAmount > 0 && guild != nil {
		db.Model(&models.Guild{}).Where("id = ?", guild.ID).UpdateColumn("pool", gorm.Expr("pool + ?", lostPoolAmount))
	}

	bet.Active = false
	bet.Paid = true
	_ = cardService.ClearBetAttachments(db, bet.ID)

	if err := UpdateParlaysOnBetResolution(s, db, bet.ID, winningOption, 0); err != nil {
		fmt.Printf("Error updating parlays for bet %d: %v\n", bet.ID, err)
	}

	winningOptionName := bet.Option1
	if winningOption == 2 {
		winningOptionName = bet.Option2
	}

	return &SettlementResult{
		Bet:               bet,
		WinningOptionName: winningOptionName,
		TotalPayout:       totalPayout,
		WinnersList:       strings.TrimSpace(winnersList),
		LosersList:        strings.TrimSpace(loserList),
	}, nil
}

func ResolveBetByID(s *discordgo.Session, i *discordgo.InteractionCreate, betID int, winningOption int, db *gorm.DB) {
	res, err := SettleBetByID(s, db, i.GuildID, uint(betID), winningOption)
	if err != nil {
		if errors.Is(err, ErrBetAlreadyResolved) {
			if respErr := s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
				Type: discordgo.InteractionResponseChannelMessageWithSource,
				Data: &discordgo.InteractionResponseData{
					Content: "Bet not found or already resolved.",
					Flags:   discordgo.MessageFlagsEphemeral,
				},
			}); respErr != nil {
				common.SendError(s, i, respErr, db)
			}
			return
		}
		common.SendError(s, i, err, db)
		return
	}

	if i.Member != nil && i.Member.User != nil {
		RecordBetIntegrityAlertIfNeeded(
			db,
			res.Bet,
			winningOption,
			res.WinningOptionName,
			i.Member.User.ID,
			common.GetUsernameFromUser(i.Member.User),
			common.IsAdmin(s, i),
			"discord",
		)
	}

	embed := messageService.BuildBetResolutionEmbed(
		res.Bet.Description,
		fmt.Sprintf("Winning option: **%s**", res.WinningOptionName),
		res.TotalPayout,
		res.WinnersList,
		res.LosersList,
	)
	if err := s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseChannelMessageWithSource,
		Data: &discordgo.InteractionResponseData{
			Embeds: []*discordgo.MessageEmbed{embed},
		},
	}); err != nil {
		common.SendError(s, i, err, db)
		return
	}
}

func MyOpenBets(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB) {
	var bets []models.BetEntry
	userID := i.Member.User.ID

	result := db.
		Preload("Bet").
		Joins("JOIN bets ON bet_entries.bet_id = bets.id").
		Joins("JOIN users ON bet_entries.user_id = users.id").
		Where("users.discord_id = ? AND bets.paid = 0 AND bets.guild_id = ? and bet_entries.deleted_at is null", userID, i.GuildID).
		Find(&bets)
	if result.Error != nil {
		err := s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseChannelMessageWithSource,
			Data: &discordgo.InteractionResponseData{
				Content: "Error finding active bets.",
				Flags:   discordgo.MessageFlagsEphemeral,
			},
		})
		if err != nil {
			common.SendError(s, i, err, db)
			return
		}
		return
	}

	if len(bets) == 0 {
		embed := &discordgo.MessageEmbed{
			Title:       "📊 Your Active Bets",
			Description: "You have no active bets.",
			Color:       0x5865F2,
		}
		err := s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseChannelMessageWithSource,
			Data: &discordgo.InteractionResponseData{
				Embeds: []*discordgo.MessageEmbed{embed},
				Flags:  discordgo.MessageFlagsEphemeral,
			},
		})
		if err != nil {
			common.SendError(s, i, err, db)
		}
		return
	}

	var fields []*discordgo.MessageEmbedField
	for idx, bet := range bets {
		var fieldValue string
		var optionName string

		if bet.Spread != nil {
			if bet.Option == 1 {
				optionName = fmt.Sprintf("Home %s", common.FormatOdds(*bet.Spread))
			} else {
				spreadVal := *bet.Spread * -1
				optionName = fmt.Sprintf("Away %s", common.FormatOdds(spreadVal))
			}
		} else {
			if bet.Option == 1 {
				optionName = bet.Bet.Option1
			} else {
				optionName = bet.Bet.Option2
			}
		}

		fieldValue = fmt.Sprintf("**%s**\n💰 Amount: %d points", optionName, bet.Amount)

		fieldName := fmt.Sprintf("%d. %s", idx+1, bet.Bet.Description)

		fields = append(fields, &discordgo.MessageEmbedField{
			Name:   fieldName,
			Value:  fieldValue,
			Inline: false,
		})
	}

	embed := &discordgo.MessageEmbed{
		Title:       fmt.Sprintf("📊 Your Active Bets (%d)", len(bets)),
		Description: "Here are your currently active bets:",
		Fields:      fields,
		Color:       0x5865F2,
	}

	err := s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseChannelMessageWithSource,
		Data: &discordgo.InteractionResponseData{
			Embeds: []*discordgo.MessageEmbed{embed},
			Flags:  discordgo.MessageFlagsEphemeral,
		},
	})
	if err != nil {
		common.SendError(s, i, err, db)
		return
	}
}
