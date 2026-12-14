package handlers

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"perfectOddsBot/api/auth"
	"perfectOddsBot/models"
	cardService "perfectOddsBot/services/cardService"
	"perfectOddsBot/services/cardService/cards"
	"perfectOddsBot/services/common"
	"perfectOddsBot/services/interactionService/cardSelection"
	"perfectOddsBot/services/watchlistService"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/bwmarrin/discordgo"
	"gorm.io/gorm"
)

var discordMentionRe = regexp.MustCompile(`<@!?(\d+)>`)

func (h *Handler) formatPortalMessage(guildID, msg string) string {
	if msg == "" || h.DB == nil {
		return msg
	}
	return discordMentionRe.ReplaceAllStringFunc(msg, func(match string) string {
		sub := discordMentionRe.FindStringSubmatch(match)
		if len(sub) < 2 {
			return match
		}
		uid := sub[1]
		name := common.GetUsernameWithDB(h.DB, h.Session, guildID, uid)
		if name == "" || name == uid {
			return match
		}
		return "@" + name
	})
}

func cardRarityColorAndIcon(rarity string, cardID uint) (string, string) {
	if c := cardService.GetCardByID(cardID); c != nil {
		rName := rarity
		if c.CardRarity.ID != 0 && c.CardRarity.Name != "" {
			rName = c.CardRarity.Name
		} else if c.Rarity != "" {
			rName = c.Rarity
		}
		colorHex, icon := cardService.DefaultRarityMeta(rName)
		if c.CardRarity.ID != 0 {
			if c.CardRarity.Color != "" {
				colorHex = cardService.RarityColorHex(c.CardRarity.Color)
			}
			if c.CardRarity.Icon != "" {
				icon = c.CardRarity.Icon
			}
		}
		return colorHex, icon
	}
	return cardService.DefaultRarityMeta(rarity)
}

type pendingDrawDTO struct {
	Token           string                       `json:"token"`
	CardID          uint                         `json:"cardId"`
	CardCode        string                       `json:"cardCode"`
	CardName        string                       `json:"cardName"`
	CardDescription string                       `json:"cardDescription"`
	Rarity          string                       `json:"rarity"`
	RarityColor     string                       `json:"rarityColor"`
	RarityIcon      string                       `json:"rarityIcon"`
	Expansion       string                       `json:"expansion"`
	FlavorText      string                       `json:"flavorText"`
	Source          string                       `json:"source"`
	Kind            string                       `json:"kind"`
	Prompt          string                       `json:"prompt"`
	MagicianNote    string                       `json:"magicianNote,omitempty"`
	Choices         []cardSelection.PortalChoice `json:"choices"`
	ExpiresAt       time.Time                    `json:"expiresAt"`
}

func (h *Handler) buildPendingDrawDTO(guildID, userID string, p *cardSelection.PendingDraw) (*pendingDrawDTO, string, error) {
	if p == nil {
		return nil, "", nil
	}
	card := cardService.GetCardByID(p.CardID)
	if card == nil {
		return nil, "", fmt.Errorf("card not found")
	}
	prompt, choices, fizzleMsg, err := cardSelection.BuildPendingChoices(h.DB, h.Session, guildID, userID, card, p.PendingKind, p.TargetUserID)
	if err != nil {
		return nil, "", err
	}
	if fizzleMsg != "" {
		return nil, fizzleMsg, nil
	}
	if p.Prompt != "" {
		prompt = p.Prompt
	}
	return &pendingDrawDTO{
		Token:           p.Token,
		CardID:          p.CardID,
		CardCode:        p.CardCode,
		CardName:        p.CardName,
		CardDescription: p.CardDescription,
		Rarity:          p.Rarity,
		RarityColor:     p.RarityColor,
		RarityIcon:      p.RarityIcon,
		Expansion:       p.Expansion,
		FlavorText:      p.FlavorText,
		Source:          p.Source,
		Kind:            p.PendingKind,
		Prompt:          prompt,
		MagicianNote:    p.MagicianNote,
		Choices:         choices,
		ExpiresAt:       p.ExpiresAt,
	}, "", nil
}

func (h *Handler) buildDrawStatusPayload(guild *models.Guild, userID string) map[string]interface{} {
	preview, err := cardService.GetDrawCostPreview(h.DB, h.Session, guild, userID)
	if err != nil {
		preview = &cardService.DrawPreview{
			BaseCost:        guild.CardDrawCost,
			NextCost:        guild.CardDrawCost,
			CooldownMinutes: guild.CardDrawCooldownMinutes,
			CostModifiers:   []string{},
			CanDraw:         guild.CardDrawingEnabled,
		}
	}

	var pendingDTO *pendingDrawDTO
	if pending := cardSelection.GetPendingDrawForUser(guild.GuildID, userID); pending != nil {
		dto, fizzle, bErr := h.buildPendingDrawDTO(guild.GuildID, userID, pending)
		if bErr == nil && dto != nil {
			pendingDTO = dto
		} else if fizzle != "" {
			cardSelection.ForfeitPendingDraw(pending.Token, guild.GuildID, userID)
		}
	}

	return map[string]interface{}{
		"userPoints":          math.Round(preview.UserPoints*10) / 10,
		"baseCost":            preview.BaseCost,
		"nextCost":            math.Round(preview.NextCost*10) / 10,
		"drawCountInCycle":    preview.DrawCountInCycle,
		"cooldownMinutes":     preview.CooldownMinutes,
		"cycleResetsAt":       preview.CycleResetsAt,
		"timeoutUntil":        preview.TimeoutUntil,
		"costModifiers":       preview.CostModifiers,
		"canDraw":             preview.CanDraw && pendingDTO == nil,
		"disabledReason":      preview.DisabledReason,
		"concreteShoesActive": preview.ConcreteShoesActive,
		"hoochActive":         preview.HoochActive,
		"pendingDraw":         pendingDTO,
	}
}

func describeAttachedBet(row models.UserInventory, betMap map[uint]models.Bet, entryMap map[uint]models.BetEntry) string {
	if row.TargetBetID == nil {
		return ""
	}
	bet, ok := betMap[*row.TargetBetID]
	if !ok || strings.TrimSpace(bet.Description) == "" {
		return fmt.Sprintf("Bet #%d", *row.TargetBetID)
	}
	desc := strings.TrimSpace(bet.Description)
	if row.TargetEntryID != nil {
		if entry, eOK := entryMap[*row.TargetEntryID]; eOK {
			if pick := strings.TrimSpace(bet.OptionLabel(entry.Option)); pick != "" {
				return fmt.Sprintf("%s (%s)", desc, pick)
			}
		}
	}
	return desc
}

func buildAttachmentLabel(
	db *gorm.DB,
	s *discordgo.Session,
	guildID string,
	row models.UserInventory,
	betMap map[uint]models.Bet,
	entryMap map[uint]models.BetEntry,
	parlayMap map[uint]models.Parlay,
) string {
	if row.CardID == cards.LoadedDiceCardID && row.BetAmount > 0 {
		if row.TargetBetID != nil {
			return fmt.Sprintf("%.2fx on %s", row.BetAmount, describeAttachedBet(row, betMap, entryMap))
		}
		return fmt.Sprintf("Loaded Dice (%.2fx)", row.BetAmount)
	}
	if row.CardID == cards.TheChariotCardID && row.TimesApplied > 0 {
		return fmt.Sprintf("Chariot (%d/3 draws used)", row.TimesApplied)
	}
	if row.CardID == cards.BrassKnucklesCardID && row.TargetBetID != nil {
		targetBet := describeAttachedBet(row, betMap, entryMap)
		if row.TargetUserID != nil && *row.TargetUserID != "" {
			name := common.GetUsernameWithDB(db, s, guildID, *row.TargetUserID)
			if name == "" {
				name = *row.TargetUserID
			}
			return fmt.Sprintf("vs %s on %s", name, targetBet)
		}
		return fmt.Sprintf("On %s", targetBet)
	}
	if row.TargetBetID != nil {
		return fmt.Sprintf("On %s", describeAttachedBet(row, betMap, entryMap))
	}
	if row.TargetParlayID != nil {
		if parlay, ok := parlayMap[*row.TargetParlayID]; ok {
			return fmt.Sprintf("Insuring %d-leg parlay (%d pts)", len(parlay.ParlayEntries), parlay.Amount)
		}
		return fmt.Sprintf("Insuring Parlay #%d", *row.TargetParlayID)
	}
	if row.TargetUserID != nil && *row.TargetUserID != "" {
		name := common.GetUsernameWithDB(db, s, guildID, *row.TargetUserID)
		if name == "" {
			name = *row.TargetUserID
		}
		return fmt.Sprintf("Linked to %s", name)
	}
	if row.ExpiresAt != nil {
		return "Active Timed Effect"
	}
	return "Active Effect"
}

func (h *Handler) HandleGuildCards(w http.ResponseWriter, r *http.Request) {
	gCtx := auth.GetGuildCtx(r)
	guildID := gCtx.Guild.GuildID
	userID := gCtx.Session.UserID

	var currentUser models.User
	h.DB.Where("guild_id = ? AND discord_id = ?", guildID, userID).First(&currentUser)

	type invCardDTO struct {
		ID              uint       `json:"id"`
		CardID          uint       `json:"cardId"`
		Code            string     `json:"code"`
		Name            string     `json:"name"`
		Description     string     `json:"description"`
		Rarity          string     `json:"rarity"`
		RarityColor     string     `json:"rarityColor"`
		RarityIcon      string     `json:"rarityIcon"`
		Expansion       string     `json:"expansion"`
		FlavorText      string     `json:"flavorText"`
		ExpiresAt       *time.Time `json:"expiresAt"`
		TimesApplied    int        `json:"timesApplied,omitempty"`
		UserPlayable    bool       `json:"userPlayable"`
		IsEffect        bool       `json:"isEffect"`
		AttachmentLabel string     `json:"attachmentLabel,omitempty"`
	}

	now := time.Now()
	inventoryOut := make([]invCardDTO, 0)
	if currentUser.ID > 0 {
		var invRows []models.UserInventory
		h.DB.Where("user_id = ? AND guild_id = ? AND deleted_at IS NULL", currentUser.ID, guildID).Find(&invRows)
		if len(invRows) > 0 {
			cardIDs := make([]uint, 0, len(invRows))
			targetBetIDs := make([]uint, 0)
			targetEntryIDs := make([]uint, 0)
			targetParlayIDs := make([]uint, 0)
			for _, row := range invRows {
				cardIDs = append(cardIDs, row.CardID)
				if row.TargetBetID != nil && *row.TargetBetID > 0 {
					targetBetIDs = append(targetBetIDs, *row.TargetBetID)
				}
				if row.TargetEntryID != nil && *row.TargetEntryID > 0 {
					targetEntryIDs = append(targetEntryIDs, *row.TargetEntryID)
				}
				if row.TargetParlayID != nil && *row.TargetParlayID > 0 {
					targetParlayIDs = append(targetParlayIDs, *row.TargetParlayID)
				}
			}
			var dbCards []models.Card
			h.DB.Where("id IN ?", cardIDs).Preload("CardRarity").Find(&dbCards)
			cardMap := make(map[uint]models.Card, len(dbCards))
			for _, c := range dbCards {
				cardMap[c.ID] = c
			}
			betMap := make(map[uint]models.Bet)
			if len(targetBetIDs) > 0 {
				var targetBets []models.Bet
				h.DB.Preload("Options").Where("id IN ?", targetBetIDs).Find(&targetBets)
				for _, b := range targetBets {
					betMap[b.ID] = b
				}
			}
			entryMap := make(map[uint]models.BetEntry)
			if len(targetEntryIDs) > 0 {
				var targetEntries []models.BetEntry
				h.DB.Where("id IN ?", targetEntryIDs).Find(&targetEntries)
				for _, e := range targetEntries {
					entryMap[e.ID] = e
				}
			}
			parlayMap := make(map[uint]models.Parlay)
			if len(targetParlayIDs) > 0 {
				var targetParlays []models.Parlay
				h.DB.Where("id IN ?", targetParlayIDs).Preload("ParlayEntries").Find(&targetParlays)
				for _, p := range targetParlays {
					parlayMap[p.ID] = p
				}
			}
			for _, row := range invRows {
				if row.ExpiresAt != nil && row.ExpiresAt.Before(now) {
					continue
				}
				c := cardMap[row.CardID]
				regCard := cardService.GetCardByID(row.CardID)
				name := c.Name
				desc := c.Description
				rarity := c.Rarity
				expansion := c.Expansion
				flavor := c.FlavorText
				userPlayable := c.UserPlayable
				if regCard != nil {
					if name == "" {
						name = regCard.Name
					}
					if desc == "" {
						desc = regCard.Description
					}
					if rarity == "" {
						rarity = regCard.Rarity
					}
					if expansion == "" {
						expansion = regCard.Expansion
					}
					if flavor == "" {
						flavor = regCard.FlavorText
					}
					userPlayable = regCard.UserPlayable
				}
				if c.CardRarity.ID != 0 && c.CardRarity.Name != "" {
					rarity = c.CardRarity.Name
				}
				if rarity == "" {
					rarity = "Common"
				}
				colorHex, icon := cardRarityColorAndIcon(rarity, row.CardID)
				isHeld := cards.IsHeldCopy(row)
				var attachLabel string
				if !isHeld {
					attachLabel = buildAttachmentLabel(h.DB, h.Session, guildID, row, betMap, entryMap, parlayMap)
				}
				inventoryOut = append(inventoryOut, invCardDTO{
					ID:              row.ID,
					CardID:          row.CardID,
					Code:            row.CardCode,
					Name:            name,
					Description:     desc,
					Rarity:          rarity,
					RarityColor:     colorHex,
					RarityIcon:      icon,
					Expansion:       expansion,
					FlavorText:      flavor,
					ExpiresAt:       row.ExpiresAt,
					TimesApplied:    row.TimesApplied,
					UserPlayable:    userPlayable && isHeld,
					IsEffect:        !isHeld,
					AttachmentLabel: attachLabel,
				})
			}
		}
	}

	var recentDraws []models.CardDrawHistory
	h.DB.Where("guild_id = ?", guildID).Order("created_at DESC").Limit(50).Find(&recentDraws)
	type recentDrawDTO struct {
		ID            uint      `json:"id"`
		UserDiscordID string    `json:"userDiscordId"`
		Username      string    `json:"username"`
		CardID        uint      `json:"cardId"`
		CardName      string    `json:"cardName"`
		Rarity        string    `json:"rarity"`
		RarityColor   string    `json:"rarityColor"`
		RarityIcon    string    `json:"rarityIcon"`
		Expansion     string    `json:"expansion"`
		Cost          float64   `json:"cost"`
		CreatedAt     time.Time `json:"createdAt"`
	}
	recentOut := make([]recentDrawDTO, 0, len(recentDraws))
	for _, d := range recentDraws {
		uname := strings.TrimSpace(d.Username)
		if uname == "" {
			uname = common.GetUsernameWithDB(h.DB, h.Session, guildID, d.UserDiscordID)
		}
		if uname == "" {
			uname = "Member"
		}
		r := d.Rarity
		if r == "" {
			r = "Common"
		}
		colorHex, icon := cardRarityColorAndIcon(r, d.CardID)
		recentOut = append(recentOut, recentDrawDTO{
			ID:            d.ID,
			UserDiscordID: d.UserDiscordID,
			Username:      uname,
			CardID:        d.CardID,
			CardName:      d.CardName,
			Rarity:        r,
			RarityColor:   colorHex,
			RarityIcon:    icon,
			Expansion:     d.Expansion,
			Cost:          d.Cost,
			CreatedAt:     d.CreatedAt,
		})
	}

	var history []models.CardPlayHistory
	h.DB.Where("guild_id = ? AND target_user_id = ? AND played_by_user_id <> ?",
		guildID, userID, userID).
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

	storeCatalog, err := cardService.ListStoreCards(h.DB, gCtx.Guild, userID)
	if err != nil {
		storeCatalog = &cardService.StoreCatalog{Items: []cardService.StoreCardItem{}}
	}

	poolDrainActive := gCtx.Guild.PoolDrainUntil != nil && now.Before(*gCtx.Guild.PoolDrainUntil)

	customCardsOut := make([]map[string]interface{}, 0)
	if gCtx.Guild.HasPremiumAccess() {
		if rows, ccErr := cardService.ListGuildCustomCards(h.DB, guildID, true); ccErr == nil {
			for _, cc := range rows {
				colorHex, icon := cardService.DefaultRarityMeta(cc.Rarity)
				customCardsOut = append(customCardsOut, map[string]interface{}{
					"id":          cc.ID,
					"name":        cc.Name,
					"description": cc.Description,
					"flavorText":  cc.FlavorText,
					"rarity":      cc.Rarity,
					"rarityColor": colorHex,
					"rarityIcon":  icon,
					"effectType":  cc.EffectType,
					"effectValue": cc.EffectValue,
					"weight":      cc.Weight,
					"enabled":     cc.Enabled,
				})
			}
		}
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"inventory":   inventoryOut,
		"drawStatus":  h.buildDrawStatusPayload(gCtx.Guild, userID),
		"store":       storeCatalog,
		"customCards": customCardsOut,
		"recentDraws": recentOut,
		"history":     historyOut,
		"config": map[string]interface{}{
			"cardDrawingEnabled":      gCtx.Guild.CardDrawingEnabled,
			"cardDrawCost":            gCtx.Guild.CardDrawCost,
			"cardDrawCooldownMinutes": gCtx.Guild.CardDrawCooldownMinutes,
			"pool":                    math.Round(gCtx.Guild.Pool*10) / 10,
			"tarotExpansion":          gCtx.Guild.TarotExpansion,
			"collegiateExpansion":     gCtx.Guild.CollegiateExpansion,
			"syndicateExpansion":      gCtx.Guild.SyndicateExpansion,
			"cardChannelConfigured":   strings.TrimSpace(gCtx.Guild.CardChannelID) != "",
			"betChannelConfigured":    strings.TrimSpace(gCtx.Guild.BetChannelID) != "",
			"poolDrainActive":         poolDrainActive,
		},
	})
}

func cardDTOFromModel(c *models.Card) map[string]interface{} {
	if c == nil {
		return map[string]interface{}{}
	}
	rarity := c.Rarity
	if c.CardRarity.ID != 0 && c.CardRarity.Name != "" {
		rarity = c.CardRarity.Name
	}
	if rarity == "" {
		rarity = "Common"
	}
	colorHex, icon := cardRarityColorAndIcon(rarity, c.ID)
	return map[string]interface{}{
		"id":             c.ID,
		"code":           c.Code,
		"name":           c.Name,
		"description":    c.Description,
		"rarity":         rarity,
		"rarityColor":    colorHex,
		"rarityIcon":     icon,
		"expansion":      c.Expansion,
		"flavorText":     c.FlavorText,
		"userPlayable":   c.UserPlayable,
		"addToInventory": c.AddToInventory,
	}
}

func (h *Handler) finishOutcomeResponse(w http.ResponseWriter, r *http.Request, gCtx *auth.GuildRequestContext, outcome *cardService.DrawOutcome, source string) {
	guild := &outcome.Guild
	guildID := guild.GuildID
	userID := gCtx.Session.UserID
	actorName := strings.TrimSpace(gCtx.Session.DisplayName)
	if actorName == "" {
		actorName = gCtx.Session.Username
	}

	if outcome.PendingKind != "" {
		prompt, choices, fizzleMsg, bErr := cardSelection.BuildPendingChoices(h.DB, h.Session, guildID, userID, outcome.Card, outcome.PendingKind, "")
		if bErr != nil {
			writeError(w, http.StatusInternalServerError, bErr.Error())
			return
		}
		if fizzleMsg != "" {
			fizzleResult := &models.CardResult{
				Message:     fizzleMsg,
				PointsDelta: outcome.Result.PointsDelta,
				PoolDelta:   outcome.Result.PoolDelta,
			}
			embed := cardService.BuildCardDrawEmbedForGuild(guild, outcome.Card, fizzleResult, outcome.User, outcome.Username, "", guild.Pool, outcome.DrawCost, outcome.PoolShare, outcome.BagmanCut, outcome.DonorName, outcome.IsStorePurchase)
			posted, warn := cardService.PostCardMessage(h.Session, h.DB, guild, "", embed)

			actAction := "draw_card"
			if source == "store" {
				actAction = "buy_card"
			}
			watchlistService.LogActivity(h.DB, guildID, nil, userID, actorName,
				models.ActivityCategoryCard, actAction, outcome.Card.Name, h.formatPortalMessage(guildID, fizzleMsg))

			writeJSON(w, http.StatusOK, map[string]interface{}{
				"card":      cardDTOFromModel(outcome.Card),
				"source":    source,
				"drawCost":  outcome.DrawCost,
				"poolShare": outcome.PoolShare,
				"bagmanCut": outcome.BagmanCut,
				"donorName": outcome.DonorName,
				"result": map[string]interface{}{
					"message":           h.formatPortalMessage(guildID, fizzleMsg),
					"pointsDelta":       outcome.Result.PointsDelta,
					"poolDelta":         outcome.Result.PoolDelta,
					"targetPointsDelta": 0,
				},
				"userPoints":     math.Round(outcome.User.Points*10) / 10,
				"pool":           math.Round(guild.Pool*10) / 10,
				"discordPosted":  posted,
				"discordWarning": warn,
				"nextDrawStatus": h.buildDrawStatusPayload(guild, userID),
			})
			return
		}

		rName := outcome.Card.Rarity
		if outcome.Card.CardRarity.ID != 0 && outcome.Card.CardRarity.Name != "" {
			rName = outcome.Card.CardRarity.Name
		}
		if rName == "" {
			rName = "Common"
		}
		colorHex, icon := cardRarityColorAndIcon(rName, outcome.Card.ID)

		pending := cardSelection.CreatePendingDraw(&cardSelection.PendingDraw{
			GuildID:         guildID,
			UserID:          userID,
			CardID:          outcome.Card.ID,
			CardCode:        outcome.Card.Code,
			CardName:        outcome.Card.Name,
			CardDescription: outcome.Card.Description,
			Rarity:          rName,
			RarityColor:     colorHex,
			RarityIcon:      icon,
			Expansion:       outcome.Card.Expansion,
			FlavorText:      outcome.Card.FlavorText,
			Source:          source,
			PendingKind:     outcome.PendingKind,
			Prompt:          prompt,
			DrawCost:        outcome.DrawCost,
			PoolShare:       outcome.PoolShare,
			BagmanCut:       outcome.BagmanCut,
			DonorName:       outcome.DonorName,
		})

		pendingPayload := &pendingDrawDTO{
			Token:           pending.Token,
			CardID:          pending.CardID,
			CardCode:        pending.CardCode,
			CardName:        pending.CardName,
			CardDescription: pending.CardDescription,
			Rarity:          pending.Rarity,
			RarityColor:     pending.RarityColor,
			RarityIcon:      pending.RarityIcon,
			Expansion:       pending.Expansion,
			FlavorText:      pending.FlavorText,
			Source:          pending.Source,
			Kind:            pending.PendingKind,
			Prompt:          pending.Prompt,
			Choices:         choices,
			ExpiresAt:       pending.ExpiresAt,
		}

		writeJSON(w, http.StatusOK, map[string]interface{}{
			"card":           cardDTOFromModel(outcome.Card),
			"source":         source,
			"drawCost":       outcome.DrawCost,
			"poolShare":      outcome.PoolShare,
			"bagmanCut":      outcome.BagmanCut,
			"donorName":      outcome.DonorName,
			"userPoints":     math.Round(outcome.User.Points*10) / 10,
			"pool":           math.Round(guild.Pool*10) / 10,
			"pending":        pendingPayload,
			"nextDrawStatus": h.buildDrawStatusPayload(guild, userID),
		})
		return
	}

	posted, warn := cardService.PostCardMessage(h.Session, h.DB, guild, outcome.RickRollURL, outcome.Embed)

	actAction := "draw_card"
	verb := "Drew"
	if source == "store" {
		actAction = "buy_card"
		verb = "Purchased"
	}
	actDetail := fmt.Sprintf("%s from portal (-%.0f pts)", verb, outcome.DrawCost)
	if outcome.Result != nil && outcome.Result.Message != "" {
		actDetail = h.formatPortalMessage(guildID, outcome.Result.Message)
	}
	watchlistService.LogActivity(h.DB, guildID, nil, userID, actorName,
		models.ActivityCategoryCard, actAction, outcome.Card.Name, actDetail)

	resultMsg := ""
	var ptsDelta, poolDelta, targetPtsDelta float64
	if outcome.Result != nil {
		resultMsg = h.formatPortalMessage(guildID, outcome.Result.Message)
		ptsDelta = outcome.Result.PointsDelta
		poolDelta = outcome.Result.PoolDelta
		targetPtsDelta = outcome.Result.TargetPointsDelta
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"card":      cardDTOFromModel(outcome.Card),
		"source":    source,
		"drawCost":  outcome.DrawCost,
		"poolShare": outcome.PoolShare,
		"bagmanCut": outcome.BagmanCut,
		"donorName": outcome.DonorName,
		"result": map[string]interface{}{
			"message":           resultMsg,
			"pointsDelta":       ptsDelta,
			"poolDelta":         poolDelta,
			"targetUsername":    outcome.TargetUsername,
			"targetPointsDelta": targetPtsDelta,
		},
		"userPoints":     math.Round(outcome.User.Points*10) / 10,
		"pool":           math.Round(guild.Pool*10) / 10,
		"spyKidsInfo":    outcome.SpyKidsInfo,
		"rickRollUrl":    outcome.RickRollURL,
		"discordPosted":  posted,
		"discordWarning": warn,
		"nextDrawStatus": h.buildDrawStatusPayload(guild, userID),
	})
}

func (h *Handler) HandleDrawCard(w http.ResponseWriter, r *http.Request) {
	gCtx := auth.GetGuildCtx(r)
	guildID := gCtx.Guild.GuildID
	userID := gCtx.Session.UserID

	if cardSelection.HasActivePendingDraw(guildID, userID) {
		writeError(w, http.StatusConflict, "Finish or forfeit your pending card before drawing another.")
		return
	}

	displayName := strings.TrimSpace(gCtx.Session.DisplayName)
	if displayName == "" {
		displayName = gCtx.Session.Username
	}

	outcome, err := cardService.ExecuteCardDraw(h.Session, h.DB, gCtx.Guild, userID, displayName)
	if err != nil {
		var timeoutErr *cardService.DrawTimedOutError
		var ptsErr *cardService.InsufficientPointsError
		switch {
		case errors.Is(err, cardService.ErrCardDrawingDisabled):
			writeError(w, http.StatusForbidden, err.Error())
		case errors.As(err, &timeoutErr):
			writeError(w, http.StatusTooManyRequests, timeoutErr.Error())
		case errors.As(err, &ptsErr):
			writeError(w, http.StatusBadRequest, ptsErr.Error())
		default:
			writeError(w, http.StatusInternalServerError, err.Error())
		}
		return
	}

	h.finishOutcomeResponse(w, r, gCtx, outcome, "draw")
}

func (h *Handler) HandleBuyStoreCard(w http.ResponseWriter, r *http.Request) {
	gCtx := auth.GetGuildCtx(r)
	guildID := gCtx.Guild.GuildID
	userID := gCtx.Session.UserID

	if cardSelection.HasActivePendingDraw(guildID, userID) {
		writeError(w, http.StatusConflict, "Finish or forfeit your pending card before purchasing another.")
		return
	}

	var body struct {
		CardID uint `json:"cardId"`
	}
	if err := decodeJSON(r, &body); err != nil || body.CardID == 0 {
		writeError(w, http.StatusBadRequest, "Valid cardId is required")
		return
	}

	displayName := strings.TrimSpace(gCtx.Session.DisplayName)
	if displayName == "" {
		displayName = gCtx.Session.Username
	}

	outcome, err := cardService.ExecuteStorePurchase(h.Session, h.DB, gCtx.Guild, userID, displayName, body.CardID)
	if err != nil {
		var timeoutErr *cardService.DrawTimedOutError
		var ptsErr *cardService.InsufficientPointsError
		switch {
		case errors.Is(err, cardService.ErrCardDrawingDisabled), errors.Is(err, cardService.ErrConcreteShoesBlocked):
			writeError(w, http.StatusForbidden, err.Error())
		case errors.Is(err, cardService.ErrStoreCardUnavailable):
			writeError(w, http.StatusNotFound, err.Error())
		case errors.As(err, &timeoutErr):
			writeError(w, http.StatusTooManyRequests, timeoutErr.Error())
		case errors.As(err, &ptsErr):
			writeError(w, http.StatusBadRequest, ptsErr.Error())
		default:
			writeError(w, http.StatusInternalServerError, err.Error())
		}
		return
	}

	h.finishOutcomeResponse(w, r, gCtx, outcome, "store")
}

func (h *Handler) HandleResolveCardDraw(w http.ResponseWriter, r *http.Request) {
	gCtx := auth.GetGuildCtx(r)
	guildID := gCtx.Guild.GuildID
	userID := gCtx.Session.UserID

	var body struct {
		Token     string `json:"token"`
		Selection string `json:"selection"`
		Cancel    bool   `json:"cancel"`
		Forfeit   bool   `json:"forfeit"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}
	token := strings.TrimSpace(body.Token)
	if token == "" {
		writeError(w, http.StatusBadRequest, "token is required")
		return
	}

	if body.Forfeit {
		forfeited, ok := cardSelection.ForfeitPendingDraw(token, guildID, userID)
		if !ok {
			writeError(w, http.StatusNotFound, "Pending card not found or already expired")
			return
		}
		actorName := strings.TrimSpace(gCtx.Session.DisplayName)
		if actorName == "" {
			actorName = gCtx.Session.Username
		}
		watchlistService.LogActivity(h.DB, guildID, nil, userID, actorName,
			models.ActivityCategoryCard, "forfeit_card", forfeited.CardName, "Forfeited pending card selection from portal")

		writeJSON(w, http.StatusOK, map[string]interface{}{
			"forfeited":      true,
			"message":        fmt.Sprintf("Forfeited %s.", forfeited.CardName),
			"nextDrawStatus": h.buildDrawStatusPayload(gCtx.Guild, userID),
		})
		return
	}

	pending, ok := cardSelection.ConsumePendingDraw(token, guildID, userID)
	if !ok {
		writeError(w, http.StatusNotFound, "Pending card selection not found or expired")
		return
	}

	res, err := cardSelection.ResolvePortalDrawSelection(h.Session, h.DB, pending, body.Selection, body.Cancel)
	if err != nil {
		var valErr *cardSelection.PortalValidationError
		if errors.As(err, &valErr) {
			cardSelection.RestorePendingDraw(pending)
			writeError(w, http.StatusBadRequest, valErr.Message)
			return
		}
		cardSelection.RestorePendingDraw(pending)
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	if res.NextPending != nil {
		updated := cardSelection.UpdatePendingDrawForFollowup(res.NextPending)
		nextPayload := &pendingDrawDTO{
			Token:           updated.Token,
			CardID:          updated.CardID,
			CardCode:        updated.CardCode,
			CardName:        updated.CardName,
			CardDescription: updated.CardDescription,
			Rarity:          updated.Rarity,
			RarityColor:     updated.RarityColor,
			RarityIcon:      updated.RarityIcon,
			Expansion:       updated.Expansion,
			FlavorText:      updated.FlavorText,
			Source:          updated.Source,
			Kind:            updated.PendingKind,
			Prompt:          updated.Prompt,
			MagicianNote:    updated.MagicianNote,
			Choices:         res.NextChoices,
			ExpiresAt:       updated.ExpiresAt,
		}
		writeJSON(w, http.StatusOK, map[string]interface{}{
			"pending":        nextPayload,
			"nextDrawStatus": h.buildDrawStatusPayload(gCtx.Guild, userID),
		})
		return
	}

	var posted bool
	var warn string
	if !res.SkipPublicPost && !res.Cancelled && res.Embed != nil {
		posted, warn = cardService.PostCardMessage(h.Session, h.DB, gCtx.Guild, "", res.Embed)
	}

	formattedMsg := h.formatPortalMessage(guildID, res.Message)
	if !res.Cancelled {
		actorName := strings.TrimSpace(gCtx.Session.DisplayName)
		if actorName == "" {
			actorName = gCtx.Session.Username
		}
		cardName := pending.CardName
		if res.Card != nil && res.Card.Name != "" {
			cardName = res.Card.Name
		}
		detail := formattedMsg
		if res.SkipPublicPost {
			detail = "Resolved privately in portal"
		}
		watchlistService.LogActivity(h.DB, guildID, nil, userID, actorName,
			models.ActivityCategoryCard, "resolve_card", cardName, detail)
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"message":           formattedMsg,
		"pointsDelta":       res.PointsDelta,
		"poolDelta":         res.PoolDelta,
		"targetUsername":    res.TargetUsername,
		"targetPointsDelta": res.TargetPointsDelta,
		"userPoints":        math.Round(res.UserPoints*10) / 10,
		"pool":              math.Round(res.Pool*10) / 10,
		"privateReveal":     res.PrivateReveal,
		"cancelled":         res.Cancelled,
		"discordPosted":     posted,
		"discordWarning":    warn,
		"nextDrawStatus":    h.buildDrawStatusPayload(gCtx.Guild, userID),
	})
}

func (h *Handler) HandleGetPlayCardOptions(w http.ResponseWriter, r *http.Request) {
	gCtx := auth.GetGuildCtx(r)
	guildID := gCtx.Guild.GuildID
	userID := gCtx.Session.UserID

	cardIDVal, err := strconv.ParseUint(r.PathValue("cardId"), 10, 64)
	if err != nil || cardIDVal == 0 {
		writeError(w, http.StatusBadRequest, "Invalid card ID")
		return
	}

	mode := strings.TrimSpace(r.URL.Query().Get("mode"))
	var entryID uint
	if entryStr := strings.TrimSpace(r.URL.Query().Get("entryId")); entryStr != "" {
		if parsed, pErr := strconv.ParseUint(entryStr, 10, 64); pErr == nil {
			entryID = uint(parsed)
		}
	}

	opts, err := cardSelection.GetPortalPlayOptions(h.DB, h.Session, guildID, userID, uint(cardIDVal), mode, entryID)
	if err != nil {
		var valErr *cardSelection.PortalValidationError
		if errors.As(err, &valErr) {
			writeError(w, http.StatusBadRequest, valErr.Message)
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, opts)
}

func (h *Handler) HandlePlayCard(w http.ResponseWriter, r *http.Request) {
	gCtx := auth.GetGuildCtx(r)
	guildID := gCtx.Guild.GuildID
	userID := gCtx.Session.UserID

	var req cardSelection.PortalPlayRequest
	if err := decodeJSON(r, &req); err != nil || req.CardID == 0 {
		writeError(w, http.StatusBadRequest, "Valid cardId is required")
		return
	}

	res, err := cardSelection.ExecutePortalCardPlay(h.Session, h.DB, guildID, userID, req)
	if err != nil {
		var valErr *cardSelection.PortalValidationError
		if errors.As(err, &valErr) {
			writeError(w, http.StatusBadRequest, valErr.Message)
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	if !res.Fizzled {
		actorName := strings.TrimSpace(gCtx.Session.DisplayName)
		if actorName == "" {
			actorName = gCtx.Session.Username
		}
		cardName := fmt.Sprintf("Card #%d", req.CardID)
		if c := cardService.GetCardByID(req.CardID); c != nil && c.Name != "" {
			cardName = c.Name
		}
		detail := h.formatPortalMessage(guildID, res.Message)
		if req.CardID == cards.LookoutBoyCardID {
			detail = "Played Lookout Boy from portal"
		}
		watchlistService.LogActivity(h.DB, guildID, nil, userID, actorName,
			models.ActivityCategoryCard, "play_card", cardName, detail)
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"message":       h.formatPortalMessage(guildID, res.Message),
		"fizzled":       res.Fizzled,
		"privateReveal": res.PrivateReveal,
		"pointsDelta":   res.PointsDelta,
		"userPoints":    math.Round(res.UserPoints*10) / 10,
		"pool":          math.Round(res.Pool*10) / 10,
	})
}

func customCardDTO(cc models.GuildCustomCard) map[string]interface{} {
	colorHex, icon := cardService.DefaultRarityMeta(cc.Rarity)
	return map[string]interface{}{
		"id":                 cc.ID,
		"guildId":            cc.GuildID,
		"name":               cc.Name,
		"description":        cc.Description,
		"flavorText":         cc.FlavorText,
		"rarity":             cc.Rarity,
		"rarityColor":        colorHex,
		"rarityIcon":         icon,
		"effectType":         cc.EffectType,
		"effectValue":        cc.EffectValue,
		"weight":             cc.Weight,
		"enabled":            cc.Enabled,
		"createdByDiscordId": cc.CreatedByDiscordID,
		"createdAt":          cc.CreatedAt,
	}
}

func (h *Handler) HandleGetMarketplace(w http.ResponseWriter, r *http.Request) {
	gCtx := auth.GetGuildCtx(r)
	payload, err := cardService.ListMarketplace(h.DB, gCtx.Guild, gCtx.Session.UserID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, payload)
}

func (h *Handler) HandleCreateMarketListing(w http.ResponseWriter, r *http.Request) {
	gCtx := auth.GetGuildCtx(r)
	var body struct {
		InventoryID uint    `json:"inventoryId"`
		Price       float64 `json:"price"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}
	sellerName := strings.TrimSpace(gCtx.Session.DisplayName)
	if sellerName == "" {
		sellerName = gCtx.Session.Username
	}
	listing, err := cardService.CreateMarketListing(h.DB, gCtx.Guild, gCtx.Session.UserID, sellerName, body.InventoryID, body.Price)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	watchlistService.LogActivity(h.DB, gCtx.Guild.GuildID, nil, gCtx.Session.UserID, sellerName,
		models.ActivityCategoryCard, "market_list", listing.CardName,
		fmt.Sprintf("Listed for %s", common.FormatCurrency(gCtx.Guild, listing.Price)))
	writeJSON(w, http.StatusCreated, map[string]any{"listing": listing})
}

func (h *Handler) HandleBuyMarketListing(w http.ResponseWriter, r *http.Request) {
	gCtx := auth.GetGuildCtx(r)
	listingID, ok := parseUintPath(r, "listingId")
	if !ok {
		writeError(w, http.StatusBadRequest, "Invalid listingId")
		return
	}
	buyerName := strings.TrimSpace(gCtx.Session.DisplayName)
	if buyerName == "" {
		buyerName = gCtx.Session.Username
	}
	listing, newBalance, err := cardService.BuyMarketListing(h.DB, gCtx.Guild, gCtx.Session.UserID, buyerName, listingID)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	watchlistService.LogActivity(h.DB, gCtx.Guild.GuildID, nil, gCtx.Session.UserID, buyerName,
		models.ActivityCategoryCard, "market_buy", listing.CardName,
		fmt.Sprintf("Bought from %s for %s", listing.SellerUsername, common.FormatCurrency(gCtx.Guild, listing.Price)))
	writeJSON(w, http.StatusOK, map[string]any{
		"listing":    listing,
		"newBalance": newBalance,
	})
}

func (h *Handler) HandleCancelMarketListing(w http.ResponseWriter, r *http.Request) {
	gCtx := auth.GetGuildCtx(r)
	listingID, ok := parseUintPath(r, "listingId")
	if !ok {
		writeError(w, http.StatusBadRequest, "Invalid listingId")
		return
	}
	if err := cardService.CancelMarketListing(h.DB, gCtx.Guild, gCtx.Session.UserID, gCtx.Mutual.IsAdmin, listingID); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (h *Handler) HandleListCustomCards(w http.ResponseWriter, r *http.Request) {
	gCtx := auth.GetGuildCtx(r)
	rows, err := cardService.ListGuildCustomCards(h.DB, gCtx.Guild.GuildID, !gCtx.Mutual.IsAdmin)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	out := make([]map[string]interface{}, 0, len(rows))
	for _, cc := range rows {
		out = append(out, customCardDTO(cc))
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"cards":          out,
		"maxCards":       models.MaxCustomCardsPerGuild,
		"premiumEnabled": gCtx.Guild.HasPremiumAccess(),
	})
}

func (h *Handler) HandleCreateCustomCard(w http.ResponseWriter, r *http.Request) {
	gCtx := auth.GetGuildCtx(r)
	var body cardService.CustomCardInput
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}
	cc, err := cardService.CreateGuildCustomCard(h.DB, gCtx.Guild, body, gCtx.Session.UserID)
	if err != nil {
		status := http.StatusBadRequest
		if !gCtx.Guild.HasPremiumAccess() {
			status = http.StatusForbidden
		}
		writeError(w, status, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]interface{}{"card": customCardDTO(*cc)})
}

func (h *Handler) HandleUpdateCustomCard(w http.ResponseWriter, r *http.Request) {
	gCtx := auth.GetGuildCtx(r)
	customID, ok := parseUintPath(r, "customCardId")
	if !ok {
		writeError(w, http.StatusBadRequest, "Invalid customCardId")
		return
	}
	var body cardService.CustomCardInput
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload")
		return
	}
	cc, err := cardService.UpdateGuildCustomCard(h.DB, gCtx.Guild, customID, body)
	if err != nil {
		status := http.StatusBadRequest
		if !gCtx.Guild.HasPremiumAccess() {
			status = http.StatusForbidden
		}
		writeError(w, status, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"card": customCardDTO(*cc)})
}

func (h *Handler) HandleDeleteCustomCard(w http.ResponseWriter, r *http.Request) {
	gCtx := auth.GetGuildCtx(r)
	customID, ok := parseUintPath(r, "customCardId")
	if !ok {
		writeError(w, http.StatusBadRequest, "Invalid customCardId")
		return
	}
	if err := cardService.DeleteGuildCustomCard(h.DB, gCtx.Guild.GuildID, customID); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"ok": true})
}
