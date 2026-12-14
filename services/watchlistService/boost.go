package watchlistService

import (
	"crypto/rand"
	"errors"
	"fmt"
	"math"
	"math/big"
	"perfectOddsBot/models"
	"perfectOddsBot/services/common"
	"perfectOddsBot/services/i18n"
	"strings"

	"github.com/bwmarrin/discordgo"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var (
	ErrBoostDisabledOnList      = errors.New("wheel boost tickets are disabled on this list")
	ErrBoostPersonalUnsupported = errors.New("personal watchlists do not support wheel boost tickets")
	ErrBoostItemNotQueued       = errors.New("only unwatched queued titles can be boosted")
	ErrBoostSpinPoolActive      = errors.New("wheel boosts are blocked while an open Spin Prediction Pool exists on this list")
	ErrBoostMaxPerUser          = errors.New("you have reached the maximum boosts per user for this spin cycle")
	ErrBoostItemMaxWeight       = errors.New("this title has already reached its maximum wheel weight")
	ErrNoBoostTickets           = errors.New("you do not have any Wheel Boost Tickets (buy one in the Store)")
)

type ItemSpinOdds struct {
	ItemID     uint     `json:"itemId"`
	Weight     float64  `json:"weight"`
	BaseWeight float64  `json:"baseWeight"`
	OddsPct    float64  `json:"oddsPct"`
	BoostCount int      `json:"boostCount"`
	Boosters   []string `json:"boosters"`
	UserBoosts int      `json:"userBoosts"`
}

// ComputeListSpinOdds returns live weight & odds breakdown for every candidate on a list.
func ComputeListSpinOdds(
	db *gorm.DB,
	list *models.WatchlistList,
	candidates []models.WatchlistItem,
	currentUserID string,
) (map[uint]ItemSpinOdds, float64, error) {
	out := make(map[uint]ItemSpinOdds, len(candidates))
	n := len(candidates)
	if n == 0 {
		return out, 0, nil
	}

	if list == nil || !list.SpinRiggingEnabled || db == nil {
		pct := 100.0 / float64(n)
		for _, c := range candidates {
			out[c.ID] = ItemSpinOdds{
				ItemID:     c.ID,
				Weight:     1.0,
				BaseWeight: 1.0,
				OddsPct:    pct,
			}
		}
		return out, float64(n), nil
	}

	var boosts []models.WatchlistSpinBoost
	if err := db.Where("list_id = ? AND consumed_at IS NULL AND deleted_at IS NULL", list.ID).
		Order("id ASC").
		Find(&boosts).Error; err != nil {
		return nil, 0, err
	}

	maxW := list.EffectiveMaxWeightPerItem()
	deltas := make(map[uint]float64)
	counts := make(map[uint]int)
	userCounts := make(map[uint]int)
	boosterSets := make(map[uint]map[string]bool)
	boosterLists := make(map[uint][]string)

	for _, b := range boosts {
		if b.WeightDelta <= 0 {
			continue
		}
		deltas[b.ItemID] += b.WeightDelta
		counts[b.ItemID]++
		if currentUserID != "" && b.UserDiscordID == currentUserID {
			userCounts[b.ItemID]++
		}
		name := strings.TrimSpace(b.Username)
		if name == "" {
			name = b.UserDiscordID
		}
		if name != "" {
			if boosterSets[b.ItemID] == nil {
				boosterSets[b.ItemID] = make(map[string]bool)
			}
			if !boosterSets[b.ItemID][name] {
				boosterSets[b.ItemID][name] = true
				boosterLists[b.ItemID] = append(boosterLists[b.ItemID], name)
			}
		}
	}

	totalWeight := 0.0
	for _, c := range candidates {
		w := 1.0 + deltas[c.ID]
		if w > maxW {
			w = maxW
		}
		totalWeight += w
		out[c.ID] = ItemSpinOdds{
			ItemID:     c.ID,
			Weight:     math.Round(w*100) / 100,
			BaseWeight: 1.0,
			BoostCount: counts[c.ID],
			Boosters:   boosterLists[c.ID],
			UserBoosts: userCounts[c.ID],
		}
	}

	if totalWeight <= 0 {
		totalWeight = float64(n)
	}
	for id, entry := range out {
		entry.OddsPct = math.Round(((entry.Weight/totalWeight)*100)*10) / 10
		out[id] = entry
	}
	return out, totalWeight, nil
}

// SelectWeightedCandidate chooses a candidate proportional to scaled integer weights via crypto/rand.
func SelectWeightedCandidate(items []models.WatchlistItem, weights map[uint]float64) (*models.WatchlistItem, error) {
	if len(items) == 0 {
		return nil, errors.New("no unwatched candidates available to spin")
	}
	if len(items) == 1 {
		return &items[0], nil
	}
	if len(weights) == 0 {
		return SelectUniformCandidate(items)
	}

	scaled := make([]int64, len(items))
	var total int64
	allEqual := true
	firstW := int64(0)
	for i, it := range items {
		w := weights[it.ID]
		if w <= 0 {
			w = 1.0
		}
		s := int64(math.Round(w * 1000))
		if s < 1000 {
			s = 1000
		}
		scaled[i] = s
		total += s
		if i == 0 {
			firstW = s
		} else if s != firstW {
			allEqual = false
		}
	}
	if allEqual || total <= 0 {
		return SelectUniformCandidate(items)
	}

	nBig, err := rand.Int(rand.Reader, big.NewInt(total))
	if err != nil {
		return nil, fmt.Errorf("failed generating weighted selection: %w", err)
	}
	target := nBig.Int64()
	var running int64
	for i := range items {
		running += scaled[i]
		if target < running {
			return &items[i], nil
		}
	}
	return &items[len(items)-1], nil
}

func ApplyWheelBoostTicket(
	db *gorm.DB,
	guild *models.Guild,
	list *models.WatchlistList,
	item *models.WatchlistItem,
	userDiscordID string,
	username string,
) (*ItemSpinOdds, int, error) {
	if db == nil || guild == nil || list == nil || item == nil {
		return nil, 0, errors.New("guild, list, and item are required")
	}
	if list.IsPersonal {
		return nil, 0, ErrBoostPersonalUnsupported
	}
	if !list.SpinRiggingEnabled {
		return nil, 0, ErrBoostDisabledOnList
	}
	if item.Status != models.WatchlistStatusUnwatched || item.ListID != list.ID {
		return nil, 0, ErrBoostItemNotQueued
	}

	var openPools int64
	db.Model(&models.WatchlistSpinPool{}).
		Where("list_id = ? AND resolved = ? AND deleted_at IS NULL", list.ID, false).
		Count(&openPools)
	if openPools > 0 {
		return nil, 0, ErrBoostSpinPoolActive
	}

	maxPerUser := list.EffectiveMaxBoostsPerUser()
	maxWeight := list.EffectiveMaxWeightPerItem()
	stepWeight := list.EffectiveWeightPerTicket()

	err := db.Transaction(func(tx *gorm.DB) error {
		var lockedList models.WatchlistList
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("id = ? AND deleted_at IS NULL", list.ID).
			First(&lockedList).Error; err != nil {
			return err
		}
		if !lockedList.SpinRiggingEnabled {
			return ErrBoostDisabledOnList
		}

		var openPoolsTx int64
		if err := tx.Model(&models.WatchlistSpinPool{}).
			Where("list_id = ? AND resolved = ? AND deleted_at IS NULL", lockedList.ID, false).
			Count(&openPoolsTx).Error; err != nil {
			return err
		}
		if openPoolsTx > 0 {
			return ErrBoostSpinPoolActive
		}

		var lockedItem models.WatchlistItem
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("id = ? AND list_id = ? AND status = ? AND deleted_at IS NULL", item.ID, lockedList.ID, models.WatchlistStatusUnwatched).
			First(&lockedItem).Error; err != nil {
			return ErrBoostItemNotQueued
		}

		maxPerUser = lockedList.EffectiveMaxBoostsPerUser()
		maxWeight = lockedList.EffectiveMaxWeightPerItem()
		stepWeight = lockedList.EffectiveWeightPerTicket()

		var myBoostCount int64
		if err := tx.Model(&models.WatchlistSpinBoost{}).
			Where("list_id = ? AND user_discord_id = ? AND consumed_at IS NULL AND deleted_at IS NULL", lockedList.ID, userDiscordID).
			Count(&myBoostCount).Error; err != nil {
			return err
		}
		if int(myBoostCount) >= maxPerUser {
			return fmt.Errorf("%w (%d/%d used on %s)", ErrBoostMaxPerUser, myBoostCount, maxPerUser, lockedList.Name)
		}

		var itemBoostSum struct {
			Sum float64
		}
		if err := tx.Model(&models.WatchlistSpinBoost{}).
			Select("COALESCE(SUM(weight_delta), 0) as sum").
			Where("item_id = ? AND consumed_at IS NULL AND deleted_at IS NULL", lockedItem.ID).
			Scan(&itemBoostSum).Error; err != nil {
			return err
		}
		currentWeight := 1.0 + itemBoostSum.Sum
		if currentWeight >= maxWeight {
			return fmt.Errorf("%w (cap %.1fx)", ErrBoostItemMaxWeight, maxWeight)
		}

		delta := stepWeight
		if currentWeight+delta > maxWeight {
			delta = maxWeight - currentWeight
		}

		if !common.ConsumeUserStoreItem(tx, guild.GuildID, userDiscordID, models.UtilityWheelBoostTicket) {
			return ErrNoBoostTickets
		}

		boostRow := models.WatchlistSpinBoost{
			ListID:        lockedList.ID,
			ItemID:        lockedItem.ID,
			GuildID:       guild.GuildID,
			UserDiscordID: userDiscordID,
			Username:      username,
			WeightDelta:   delta,
			SpinCycleNum:  lockedList.SpinCount + 1,
		}
		return tx.Create(&boostRow).Error
	})
	if err != nil {
		return nil, common.CountUserStoreItem(db, guild.GuildID, userDiscordID, models.UtilityWheelBoostTicket), err
	}

	var candidates []models.WatchlistItem
	db.Where("list_id = ? AND status = ?", list.ID, models.WatchlistStatusUnwatched).Find(&candidates)
	oddsMap, _, _ := ComputeListSpinOdds(db, list, candidates, userDiscordID)
	itemOdds := oddsMap[item.ID]
	remaining := common.CountUserStoreItem(db, guild.GuildID, userDiscordID, models.UtilityWheelBoostTicket)

	LogActivity(db, guild.GuildID, &list.ID, userDiscordID, username, models.ActivityCategorySpin, "boost_item", item.Title,
		fmt.Sprintf("Applied Wheel Boost Ticket (%.2fx weight, %.1f%% odds)", itemOdds.Weight, itemOdds.OddsPct))

	return &itemOdds, remaining, nil
}

func handleBoost(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB, guild *models.Guild, opts []*discordgo.ApplicationCommandInteractionDataOption) {
	m := optionMap(opts)
	userID, username := interactionUser(i)
	loc := i18n.InteractionLocale(i, guild)

	list, item, err := resolveListAndItem(db, guild, userID, getStringOpt(m, "list"), getStringOpt(m, "item"))
	if err != nil {
		respondEphemeral(s, i, err.Error())
		return
	}

	odds, remaining, err := ApplyWheelBoostTicket(db, guild, list, item, userID, username)
	if err != nil {
		respondEphemeral(s, i, fmt.Sprintf("❌ %v", err))
		return
	}

	respondEphemeral(s, i, i18n.T(loc, "watchlist.boosted", map[string]any{
		"title":     item.Title,
		"list":      list.Name,
		"weight":    fmt.Sprintf("%.2f", odds.Weight),
		"odds":      fmt.Sprintf("%.1f", odds.OddsPct),
		"remaining": remaining,
	}))
}
