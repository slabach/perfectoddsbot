package economyService

import (
	"errors"
	"fmt"
	"math"
	"perfectOddsBot/models"
	"perfectOddsBot/services/common"
	"perfectOddsBot/services/guildService"
	"strconv"
	"strings"
	"time"

	"github.com/bwmarrin/discordgo"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type questTargetOption struct {
	Target      int     // count target when PointScaled == false
	StartingPct float64 // fraction of guild.StartingPoints when PointScaled == true
	BaseReward  float64
}

type weeklyQuestDef struct {
	Key          string
	EventType    string
	Module       string // "core" | "cards" | "watchlist" | "chat_drops"
	Tier         string // "habit" (Slot 1) | "betting" (Slot 2) | "activity" (Slot 3)
	Title        string
	SingularDesc string
	DescTemplate string
	OncePerDay   bool
	PointScaled  bool
	Options      []questTargetOption
}

var weeklyQuestCatalog = []weeklyQuestDef{
	// ── Tier: habit (Slot 1 — multi-day check-ins & presence; impossible in 1 sitting) ──
	{
		Key:          "daily_checkin",
		EventType:    models.QuestEventDailyClaim,
		Module:       "core",
		Tier:         "habit",
		Title:        "Streak Keeper",
		DescTemplate: "Claim /daily check-in rewards on %d different days this week",
		OncePerDay:   true,
		Options: []questTargetOption{
			{Target: 4, BaseReward: 175},
			{Target: 5, BaseReward: 210},
			{Target: 6, BaseReward: 260},
		},
	},
	{
		Key:          "chat_active_days",
		EventType:    models.QuestEventChatActiveDay,
		Module:       "core",
		Tier:         "habit",
		Title:        "Server Regular",
		DescTemplate: "Send a message in server chat on %d different days this week",
		OncePerDay:   true,
		Options: []questTargetOption{
			{Target: 3, BaseReward: 150},
			{Target: 4, BaseReward: 190},
			{Target: 5, BaseReward: 240},
		},
	},
	{
		Key:          "bet_active_days",
		EventType:    models.QuestEventBetActiveDay,
		Module:       "core",
		Tier:         "habit",
		Title:        "Daily Action",
		DescTemplate: "Place a bet on %d different days this week",
		OncePerDay:   true,
		Options: []questTargetOption{
			{Target: 2, BaseReward: 165},
			{Target: 3, BaseReward: 220},
		},
	},
	{
		Key:          "duel_active_days",
		EventType:    models.QuestEventDuelActiveDay,
		Module:       "core",
		Tier:         "habit",
		Title:        "Arena Regular",
		DescTemplate: "Complete a P2P /duel on %d different days this week",
		OncePerDay:   true,
		Options: []questTargetOption{
			{Target: 3, BaseReward: 175},
			{Target: 4, BaseReward: 225},
		},
	},
	{
		Key:          "tip_active_days",
		EventType:    models.QuestEventTipSent,
		Module:       "core",
		Tier:         "habit",
		Title:        "Generous Spirit",
		DescTemplate: "Send a /tip to another member on %d different days this week",
		OncePerDay:   true,
		Options: []questTargetOption{
			{Target: 3, BaseReward: 160},
			{Target: 4, BaseReward: 210},
		},
	},
	{
		Key:          "card_draw_days",
		EventType:    models.QuestEventCardDrawDay,
		Module:       "cards",
		Tier:         "habit",
		Title:        "Daily Dealer",
		DescTemplate: "Draw a card on %d different days this week",
		OncePerDay:   true,
		Options: []questTargetOption{
			{Target: 3, BaseReward: 175},
			{Target: 4, BaseReward: 225},
		},
	},

	// ── Tier: betting (Slot 2 — straight bets, parlays, underdogs, points, duels) ──
	{
		Key:          "bet_wins",
		EventType:    models.QuestEventBetWon,
		Module:       "core",
		Tier:         "betting",
		Title:        "Sharp Handicapper",
		SingularDesc: "Win a settled bet this week",
		DescTemplate: "Win %d settled bets this week",
		Options: []questTargetOption{
			{Target: 1, BaseReward: 175},
			{Target: 2, BaseReward: 235},
			{Target: 3, BaseReward: 300},
		},
	},
	{
		Key:          "bet_volume",
		EventType:    models.QuestEventBetPlaced,
		Module:       "core",
		Tier:         "betting",
		Title:        "Skin in the Game",
		SingularDesc: "Place a bet on a server market this week",
		DescTemplate: "Place %d bets on server markets this week",
		Options: []questTargetOption{
			{Target: 1, BaseReward: 150},
			{Target: 2, BaseReward: 185},
			{Target: 3, BaseReward: 220},
			{Target: 4, BaseReward: 260},
		},
	},
	{
		Key:          "bet_wager_total",
		EventType:    models.QuestEventBetWagered,
		Module:       "core",
		Tier:         "betting",
		Title:        "High Roller",
		DescTemplate: "Wager %s total across bets & parlays this week",
		PointScaled:  true,
		Options: []questTargetOption{
			{StartingPct: 0.50, BaseReward: 190},
			{StartingPct: 0.75, BaseReward: 235},
			{StartingPct: 1.00, BaseReward: 285},
		},
	},
	{
		Key:          "bet_won_points",
		EventType:    models.QuestEventBetWonPoints,
		Module:       "core",
		Tier:         "betting",
		Title:        "Big Cashout",
		DescTemplate: "Win %s total from settled bets & parlays this week",
		PointScaled:  true,
		Options: []questTargetOption{
			{StartingPct: 0.50, BaseReward: 210},
			{StartingPct: 0.75, BaseReward: 260},
			{StartingPct: 1.00, BaseReward: 315},
		},
	},
	{
		Key:          "underdog_win",
		EventType:    models.QuestEventUnderdogBetWon,
		Module:       "core",
		Tier:         "betting",
		Title:        "Longshot Hunter",
		SingularDesc: "Win an underdog bet (+150 odds or longer) this week",
		DescTemplate: "Win %d underdog bets (+150 odds or longer) this week",
		Options: []questTargetOption{
			{Target: 1, BaseReward: 240},
		},
	},
	{
		Key:          "parlay_place",
		EventType:    models.QuestEventParlayPlaced,
		Module:       "core",
		Tier:         "betting",
		Title:        "Parlay Builder",
		SingularDesc: "Place a multi-leg parlay this week",
		DescTemplate: "Place %d multi-leg parlays this week",
		Options: []questTargetOption{
			{Target: 1, BaseReward: 175},
			{Target: 2, BaseReward: 245},
		},
	},
	{
		Key:          "parlay_win",
		EventType:    models.QuestEventParlayWon,
		Module:       "core",
		Tier:         "betting",
		Title:        "Parlay Legend",
		SingularDesc: "Cash a winning parlay ticket this week",
		DescTemplate: "Cash %d winning parlay tickets this week",
		Options: []questTargetOption{
			{Target: 1, BaseReward: 300},
		},
	},
	{
		Key:          "duel_wins",
		EventType:    models.QuestEventDuelWon,
		Module:       "core",
		Tier:         "betting",
		Title:        "Duel Champion",
		DescTemplate: "Win %d P2P /duel wagers this week",
		Options: []questTargetOption{
			{Target: 2, BaseReward: 175},
			{Target: 3, BaseReward: 225},
			{Target: 4, BaseReward: 285},
		},
	},
	{
		Key:          "duel_rps_wins",
		EventType:    models.QuestEventDuelRPSWon,
		Module:       "core",
		Tier:         "betting",
		Title:        "Mind Reader",
		DescTemplate: "Win %d Rock-Paper-Scissors /duel matches this week",
		Options: []questTargetOption{
			{Target: 2, BaseReward: 180},
			{Target: 3, BaseReward: 235},
		},
	},

	// ── Tier: activity (Slot 3 — deeper community, store, cards, clubs, brackets & drops) ──
	{
		Key:          "chat_messages",
		EventType:    models.QuestEventChatMessage,
		Module:       "core",
		Tier:         "activity",
		Title:        "Server Chatterbox",
		DescTemplate: "Send %d messages in server channels this week",
		Options: []questTargetOption{
			{Target: 100, BaseReward: 160},
			{Target: 150, BaseReward: 200},
			{Target: 225, BaseReward: 250},
		},
	},
	{
		Key:          "duel_luck_wins",
		EventType:    models.QuestEventDuelLuckWon,
		Module:       "core",
		Tier:         "activity",
		Title:        "Lady Luck",
		DescTemplate: "Win %d Coin Flip or Dice /duel matches this week",
		Options: []questTargetOption{
			{Target: 2, BaseReward: 175},
			{Target: 3, BaseReward: 225},
		},
	},
	{
		Key:          "tip_volume",
		EventType:    models.QuestEventTipPoints,
		Module:       "core",
		Tier:         "activity",
		Title:        "Big Tipper",
		DescTemplate: "Tip %s total to other server members this week",
		PointScaled:  true,
		Options: []questTargetOption{
			{StartingPct: 0.15, BaseReward: 160},
			{StartingPct: 0.25, BaseReward: 200},
			{StartingPct: 0.40, BaseReward: 250},
		},
	},
	{
		Key:          "store_shopper",
		EventType:    models.QuestEventStorePurchase,
		Module:       "core",
		Tier:         "activity",
		Title:        "Window Shopper",
		SingularDesc: "Buy an item from the Server Store this week",
		DescTemplate: "Buy %d items from the Server Store this week",
		Options: []questTargetOption{
			{Target: 1, BaseReward: 175},
			{Target: 2, BaseReward: 240},
		},
	},
	{
		Key:          "card_draws",
		EventType:    models.QuestEventCardDrawn,
		Module:       "cards",
		Tier:         "activity",
		Title:        "Deck Explorer",
		DescTemplate: "Draw %d modifier cards this week",
		Options: []questTargetOption{
			{Target: 4, BaseReward: 175},
			{Target: 5, BaseReward: 215},
			{Target: 7, BaseReward: 270},
		},
	},
	{
		Key:          "card_plays",
		EventType:    models.QuestEventCardPlayed,
		Module:       "cards",
		Tier:         "activity",
		Title:        "Card Shark",
		DescTemplate: "Play or trigger %d cards from your hand this week",
		Options: []questTargetOption{
			{Target: 2, BaseReward: 175},
			{Target: 3, BaseReward: 220},
			{Target: 4, BaseReward: 275},
		},
	},
	{
		Key:          "card_rare_pull",
		EventType:    models.QuestEventCardRarePulled,
		Module:       "cards",
		Tier:         "activity",
		Title:        "Rare Pull",
		SingularDesc: "Draw a Rare, Epic, or Mythic card this week",
		DescTemplate: "Draw %d Rare, Epic, or Mythic cards this week",
		Options: []questTargetOption{
			{Target: 1, BaseReward: 215},
			{Target: 2, BaseReward: 310},
		},
	},
	{
		Key:          "wl_rate",
		EventType:    models.QuestEventWatchlistRated,
		Module:       "watchlist",
		Tier:         "activity",
		Title:        "Club Critic",
		SingularDesc: "Rate an unrated title on the server Watchlist / Club this week",
		DescTemplate: "Rate %d unrated titles on the server Watchlist / Club this week",
		Options: []questTargetOption{
			{Target: 1, BaseReward: 150},
			{Target: 2, BaseReward: 215},
		},
	},
	{
		Key:          "wl_milestone",
		EventType:    models.QuestEventWatchlistMilestone,
		Module:       "watchlist",
		Tier:         "activity",
		Title:        "Club Night",
		SingularDesc: "Complete an episode or chapter checkpoint in the server Club this week",
		DescTemplate: "Complete %d episodes or chapter checkpoints in the server Club this week",
		Options: []questTargetOption{
			{Target: 1, BaseReward: 165},
			{Target: 2, BaseReward: 225},
		},
	},
	{
		Key:          "wl_poll_vote",
		EventType:    models.QuestEventWatchlistPollVoted,
		Module:       "watchlist",
		Tier:         "activity",
		Title:        "Ballot Box",
		SingularDesc: "Vote in an open Watchlist / Club poll this week",
		DescTemplate: "Vote in %d Watchlist / Club polls this week",
		Options: []questTargetOption{
			{Target: 1, BaseReward: 150},
		},
	},
	{
		Key:          "bracket_vote",
		EventType:    models.QuestEventBracketVoted,
		Module:       "core",
		Tier:         "activity",
		Title:        "Bracket Judge",
		SingularDesc: "Cast a Showdown bracket matchup vote this week",
		DescTemplate: "Cast %d Showdown bracket matchup votes this week",
		Options: []questTargetOption{
			{Target: 1, BaseReward: 150},
			{Target: 2, BaseReward: 185},
			{Target: 4, BaseReward: 235},
		},
	},
	{
		Key:          "drop_claims",
		EventType:    models.QuestEventChatDropClaimed,
		Module:       "chat_drops",
		Tier:         "activity",
		Title:        "Drop Hunter",
		DescTemplate: "Claim %d Active Chat Drops in server chat this week",
		Options: []questTargetOption{
			{Target: 2, BaseReward: 185},
			{Target: 3, BaseReward: 235},
			{Target: 4, BaseReward: 285},
		},
	},
	{
		Key:          "drop_flash_win",
		EventType:    models.QuestEventChatDropFlashWon,
		Module:       "chat_drops",
		Tier:         "activity",
		Title:        "Quick Draw",
		SingularDesc: "Win a Flash Challenge chat drop this week",
		DescTemplate: "Win %d Flash Challenge chat drops this week",
		Options: []questTargetOption{
			{Target: 1, BaseReward: 215},
			{Target: 2, BaseReward: 300},
		},
	},
}

const (
	weeklyAllBonusBaseReward = 350.0
	maxWeeklyQuestRerolls    = 1
)

type WeeklyQuestDTO struct {
	ID          uint       `json:"id"`
	Slot        int        `json:"slot"`
	QuestKey    string     `json:"questKey"`
	Title       string     `json:"title"`
	Description string     `json:"description"`
	Target      int        `json:"target"`
	Progress    int        `json:"progress"`
	Reward      float64    `json:"reward"`
	Completed   bool       `json:"completed"`
	Claimed     bool       `json:"claimed"`
	Claimable   bool       `json:"claimable"`
	CompletedAt *time.Time `json:"completedAt,omitempty"`
	ClaimedAt   *time.Time `json:"claimedAt,omitempty"`
}

type WeeklyQuestsDTO struct {
	Enabled          bool             `json:"enabled"`
	WeekStart        string           `json:"weekStart"`
	ResetsAt         time.Time        `json:"resetsAt"`
	Quests           []WeeklyQuestDTO `json:"quests"`
	BonusQuest       *WeeklyQuestDTO  `json:"bonusQuest,omitempty"`
	ClaimableCount   int              `json:"claimableCount"`
	RerollsRemaining int              `json:"rerollsRemaining"`
	UserBalance      float64          `json:"userBalance"`
}

// CurrentQuestWeekStart returns the Monday 00:00:00 UTC date key and next Monday reset timestamp.
func CurrentQuestWeekStart(now time.Time) (string, time.Time) {
	u := now.UTC()
	offset := (int(u.Weekday()) + 6) % 7 // Monday = 0 .. Sunday = 6
	monday := time.Date(u.Year(), u.Month(), u.Day()-offset, 0, 0, 0, 0, time.UTC)
	return monday.Format("2006-01-02"), monday.AddDate(0, 0, 7)
}

func eligibleWeeklyQuestDefs(guild *models.Guild) []weeklyQuestDef {
	out := make([]weeklyQuestDef, 0, len(weeklyQuestCatalog))
	for _, q := range weeklyQuestCatalog {
		switch q.Module {
		case "core":
			out = append(out, q)
		case "cards":
			if guild != nil && guild.CardDrawingEnabled {
				out = append(out, q)
			}
		case "watchlist":
			if guild != nil && guild.WatchlistExpansion {
				out = append(out, q)
			}
		case "chat_drops":
			if guild != nil && guild.ChatDropsEnabled {
				out = append(out, q)
			}
		}
	}
	return out
}

func scaleQuestReward(base, mult float64) float64 {
	if mult <= 0 {
		mult = 1.0
	}
	v := math.Round(base * mult)
	if v < 5 {
		v = 5
	}
	return v
}

func toQuestDTO(q models.UserWeeklyQuest) WeeklyQuestDTO {
	completed := q.CompletedAt != nil || q.Progress >= q.Target
	claimed := q.ClaimedAt != nil
	return WeeklyQuestDTO{
		ID:          q.ID,
		Slot:        q.Slot,
		QuestKey:    q.QuestKey,
		Title:       q.Title,
		Description: q.Description,
		Target:      q.Target,
		Progress:    q.Progress,
		Reward:      q.Reward,
		Completed:   completed,
		Claimed:     claimed,
		Claimable:   completed && !claimed,
		CompletedAt: q.CompletedAt,
		ClaimedAt:   q.ClaimedAt,
	}
}

func catalogQuestDefByKey(key string) (weeklyQuestDef, bool) {
	for _, q := range weeklyQuestCatalog {
		if q.Key == key {
			return q, true
		}
	}
	return weeklyQuestDef{}, false
}

func isCurrentCatalogQuestKey(key string) bool {
	_, ok := catalogQuestDefByKey(key)
	return ok
}

type userQuestAvailability struct {
	EnabledStoreItems     int64
	UnratedWatchlist      int64
	UncompletedMilestones int64
	OpenWatchlistPolls    int64
	OpenShowdownMatches   int64
}

func scalePointTarget(startingPoints, pct float64) int {
	base := startingPoints
	if base <= 0 {
		base = 1000
	}
	raw := base * pct
	step := 10.0
	switch {
	case raw >= 2000:
		step = 100
	case raw >= 500:
		step = 50
	case raw >= 100:
		step = 25
	}
	v := int(math.Round(raw/step) * step)
	if v < 10 {
		v = 10
	}
	return v
}

func loadUserQuestAvailability(tx *gorm.DB, guild *models.Guild, userDiscordID string) userQuestAvailability {
	var avail userQuestAvailability
	if tx == nil || guild == nil || strings.TrimSpace(guild.GuildID) == "" || strings.TrimSpace(userDiscordID) == "" {
		return avail
	}
	_ = tx.Table("guild_store_items").
		Where("guild_id = ? AND enabled = ? AND deleted_at IS NULL AND (stock_remaining IS NULL OR stock_remaining > 0)", guild.GuildID, true).
		Count(&avail.EnabledStoreItems).Error

	nowUTC := time.Now().UTC()
	if guild.WatchlistExpansion {
		_ = tx.Table("watchlist_items AS wi").
			Joins("INNER JOIN watchlist_lists AS wl ON wl.id = wi.list_id AND wl.deleted_at IS NULL AND wl.is_personal = ?", false).
			Joins("LEFT JOIN watchlist_ratings AS wr ON wr.watchlist_item_id = wi.id AND wr.user_discord_id = ? AND wr.deleted_at IS NULL", userDiscordID).
			Where("wi.guild_id = ? AND wi.deleted_at IS NULL AND wr.id IS NULL", guild.GuildID).
			Count(&avail.UnratedWatchlist).Error

		_ = tx.Table("watchlist_milestones AS wm").
			Joins("INNER JOIN watchlist_items AS wi ON wi.id = wm.watchlist_item_id AND wi.deleted_at IS NULL").
			Joins("INNER JOIN watchlist_lists AS wl ON wl.id = wi.list_id AND wl.deleted_at IS NULL AND wl.is_personal = ?", false).
			Joins("LEFT JOIN watchlist_milestone_progresses AS wmp ON wmp.milestone_id = wm.id AND wmp.user_discord_id = ? AND wmp.completed = ? AND wmp.deleted_at IS NULL", userDiscordID, true).
			Where("wm.guild_id = ? AND wm.dropped_at IS NOT NULL AND wm.deleted_at IS NULL AND wmp.id IS NULL", guild.GuildID).
			Count(&avail.UncompletedMilestones).Error

		_ = tx.Table("watchlist_polls AS wp").
			Joins("LEFT JOIN watchlist_poll_votes AS wpv ON wpv.poll_id = wp.id AND wpv.user_discord_id = ? AND wpv.deleted_at IS NULL", userDiscordID).
			Where("wp.guild_id = ? AND wp.closed = ? AND wp.deleted_at IS NULL AND (wp.expires_at IS NULL OR wp.expires_at > ?) AND wpv.id IS NULL",
				guild.GuildID, false, nowUTC).
			Count(&avail.OpenWatchlistPolls).Error
	}

	_ = tx.Table("bracket_matches AS bm").
		Joins("INNER JOIN brackets AS b ON b.id = bm.bracket_id AND b.deleted_at IS NULL AND b.guild_id = ? AND b.mode = ? AND b.status = ?", guild.GuildID, "showdown", "active").
		Joins("LEFT JOIN bracket_votes AS bv ON bv.match_id = bm.id AND bv.user_discord_id = ? AND bv.deleted_at IS NULL", userDiscordID).
		Where("bm.status = ? AND bm.deleted_at IS NULL AND bm.entrant1_id IS NOT NULL AND bm.entrant2_id IS NOT NULL AND bv.id IS NULL", "open").
		Count(&avail.OpenShowdownMatches).Error

	return avail
}

func loadPreviousWeekQuestKeys(tx *gorm.DB, guildID, userDiscordID, weekStart string) map[string]bool {
	avoid := map[string]bool{}
	if tx == nil || strings.TrimSpace(guildID) == "" || strings.TrimSpace(userDiscordID) == "" {
		return avoid
	}
	parsed, err := time.Parse("2006-01-02", weekStart)
	if err != nil {
		return avoid
	}
	prevWeek := parsed.AddDate(0, 0, -7).Format("2006-01-02")
	var keys []string
	if err := tx.Model(&models.UserWeeklyQuest{}).
		Where("guild_id = ? AND user_discord_id = ? AND week_start = ? AND slot > 0", guildID, userDiscordID, prevWeek).
		Pluck("quest_key", &keys).Error; err == nil {
		for _, k := range keys {
			avoid[k] = true
		}
	}
	return avoid
}

func remainingUTCDaysInWeek(weekStart string, now time.Time) int {
	ws, err := time.Parse("2006-01-02", weekStart)
	if err != nil {
		return 7
	}
	endUTC := ws.AddDate(0, 0, 7)
	nowUTC := now.UTC()
	todayUTC := time.Date(nowUTC.Year(), nowUTC.Month(), nowUTC.Day(), 0, 0, 0, 0, time.UTC)
	days := int(endUTC.Sub(todayUTC) / (24 * time.Hour))
	if days < 1 {
		return 1
	}
	if days > 7 {
		return 7
	}
	return days
}

func isQuestModuleDisabled(guild *models.Guild, def weeklyQuestDef) bool {
	if guild == nil {
		return false
	}
	switch def.Module {
	case "cards":
		if !guild.CardDrawingEnabled {
			return true
		}
	case "watchlist":
		if !guild.WatchlistExpansion {
			return true
		}
	case "chat_drops":
		if !guild.ChatDropsEnabled {
			return true
		}
	}
	if def.Key == "drop_flash_win" && guild.EffectiveChatDropMode() == models.ChatDropModeQuickClaim {
		return true
	}
	return false
}

func filterEligibleQuestsForAvailability(guild *models.Guild, defs []weeklyQuestDef, avail userQuestAvailability) []weeklyQuestDef {
	return filterEligibleQuestsForAvailabilityWithDays(guild, defs, avail, 7)
}

func filterEligibleQuestsForAvailabilityWithDays(guild *models.Guild, defs []weeklyQuestDef, avail userQuestAvailability, daysRemaining int) []weeklyQuestDef {
	out := make([]weeklyQuestDef, 0, len(defs))
	for _, q := range defs {
		if isQuestModuleDisabled(guild, q) {
			continue
		}
		if q.OncePerDay && daysRemaining > 0 && len(q.Options) > 0 && q.Options[0].Target > daysRemaining {
			continue
		}
		switch q.Key {
		case "store_shopper":
			if avail.EnabledStoreItems < 1 {
				continue
			}
		case "wl_rate":
			if avail.UnratedWatchlist < 1 {
				continue
			}
		case "wl_milestone":
			if avail.UncompletedMilestones < 1 {
				continue
			}
		case "wl_poll_vote":
			if avail.OpenWatchlistPolls < 1 {
				continue
			}
		case "bracket_vote":
			if avail.OpenShowdownMatches < 1 {
				continue
			}
		case "drop_flash_win":
			if guild == nil || guild.EffectiveChatDropMode() == models.ChatDropModeQuickClaim {
				continue
			}
		}
		out = append(out, q)
	}
	return out
}

func tierForQuestSlot(slot int) string {
	switch slot {
	case 1:
		return "habit"
	case 2:
		return "betting"
	default:
		return "activity"
	}
}

func pickSlotQuestDef(eligible []weeklyQuestDef, slot int, usedKeys, avoidKeys map[string]bool) (weeklyQuestDef, bool) {
	wantTier := tierForQuestSlot(slot)
	// 1. Matching tier, fresh from last week
	for _, def := range eligible {
		if !usedKeys[def.Key] && !avoidKeys[def.Key] && def.Tier == wantTier {
			return def, true
		}
	}
	// 2. Matching tier, allow repeat if pool exhausted
	for _, def := range eligible {
		if !usedKeys[def.Key] && def.Tier == wantTier {
			return def, true
		}
	}
	// 3. Any tier, fresh from last week
	for _, def := range eligible {
		if !usedKeys[def.Key] && !avoidKeys[def.Key] {
			return def, true
		}
	}
	// 4. Any unused
	for _, def := range eligible {
		if !usedKeys[def.Key] {
			return def, true
		}
	}
	return weeklyQuestDef{}, false
}

func capOptionsByMaxTarget(opts []questTargetOption, maxAvailable int64) []questTargetOption {
	if maxAvailable <= 0 {
		return opts
	}
	var capped []questTargetOption
	for _, o := range opts {
		if int64(o.Target) <= maxAvailable {
			capped = append(capped, o)
		}
	}
	if len(capped) > 0 {
		return capped
	}
	return opts
}

func isLiveGatedQuestKey(key string) bool {
	switch key {
	case "bracket_vote", "wl_rate", "wl_milestone", "wl_poll_vote", "store_shopper":
		return true
	default:
		return false
	}
}

func isUnstartedGatedQuestImpossible(r models.UserWeeklyQuest, avail userQuestAvailability) bool {
	if r.Progress > 0 || r.ClaimedAt != nil {
		return false
	}
	switch r.QuestKey {
	case "bracket_vote":
		return int64(r.Target) > avail.OpenShowdownMatches
	case "wl_rate":
		return int64(r.Target) > avail.UnratedWatchlist
	case "wl_milestone":
		return int64(r.Target) > avail.UncompletedMilestones
	case "wl_poll_vote":
		return avail.OpenWatchlistPolls < 1
	case "store_shopper":
		return avail.EnabledStoreItems < 1
	default:
		return false
	}
}

func materializeQuestDef(guild *models.Guild, def weeklyQuestDef, avail userQuestAvailability, mult float64) (int, float64, string) {
	return materializeQuestDefWithDays(guild, def, avail, mult, 7)
}

func materializeQuestDefWithDays(guild *models.Guild, def weeklyQuestDef, avail userQuestAvailability, mult float64, daysRemaining int) (int, float64, string) {
	opts := def.Options
	if def.OncePerDay && daysRemaining > 0 {
		opts = capOptionsByMaxTarget(opts, int64(daysRemaining))
	}
	switch def.Key {
	case "wl_rate":
		opts = capOptionsByMaxTarget(opts, avail.UnratedWatchlist)
	case "wl_milestone":
		opts = capOptionsByMaxTarget(opts, avail.UncompletedMilestones)
	case "bracket_vote":
		opts = capOptionsByMaxTarget(opts, avail.OpenShowdownMatches)
	}
	if len(opts) == 0 {
		opts = []questTargetOption{{Target: 1, BaseReward: 150}}
	}
	opt := opts[cryptoRandInt(len(opts))]
	target := opt.Target
	var desc string
	if def.PointScaled {
		starting := 1000.0
		if guild != nil && guild.StartingPoints > 0 {
			starting = guild.StartingPoints
		}
		target = scalePointTarget(starting, opt.StartingPct)
		desc = fmt.Sprintf(def.DescTemplate, common.FormatCurrency(guild, float64(target)))
	} else {
		if target <= 0 {
			target = 1
		}
		if target == 1 && def.SingularDesc != "" {
			desc = def.SingularDesc
		} else {
			desc = fmt.Sprintf(def.DescTemplate, target)
		}
	}
	reward := scaleQuestReward(opt.BaseReward, mult)
	return target, reward, desc
}

func ensureUserWeeklyQuestsTx(tx *gorm.DB, guild *models.Guild, userDiscordID, weekStart string) ([]models.UserWeeklyQuest, error) {
	var rows []models.UserWeeklyQuest
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("guild_id = ? AND user_discord_id = ? AND week_start = ?", guild.GuildID, userDiscordID, weekStart).
		Order("slot ASC").Find(&rows).Error; err != nil {
		return nil, err
	}

	nowUTC := time.Now().UTC()
	daysRemaining := remainingUTCDaysInWeek(weekStart, nowUTC)
	mult := guild.EffectiveWeeklyQuestMultiplier()

	var avail userQuestAvailability
	availLoaded := false
	ensureAvail := func() userQuestAvailability {
		if !availLoaded {
			avail = loadUserQuestAvailability(tx, guild, userDiscordID)
			availLoaded = true
		}
		return avail
	}

	// Refresh unstarted retired/impossible/disabled/unreachable quests and ensure unclaimed rewards stay scaled properly.
	replacedAny := false
	kept := make([]models.UserWeeklyQuest, 0, len(rows))
	for _, r := range rows {
		if r.Slot == 0 {
			wantBonus := scaleQuestReward(weeklyAllBonusBaseReward, mult)
			if r.ClaimedAt == nil && r.Reward < wantBonus {
				r.Reward = wantBonus
				_ = tx.Model(&r).Update("reward", wantBonus).Error
			}
			kept = append(kept, r)
			continue
		}
		def, ok := catalogQuestDefByKey(r.QuestKey)
		if !ok {
			if r.Progress == 0 && r.ClaimedAt == nil {
				_ = tx.Unscoped().Delete(&r).Error
				replacedAny = true
				continue
			}
			kept = append(kept, r)
			continue
		}
		if r.Progress == 0 && r.ClaimedAt == nil {
			impossible := (isLiveGatedQuestKey(r.QuestKey) && isUnstartedGatedQuestImpossible(r, ensureAvail())) ||
				isQuestModuleDisabled(guild, def) ||
				(def.OncePerDay && r.Target > daysRemaining)
			if impossible {
				_ = tx.Unscoped().Delete(&r).Error
				replacedAny = true
				continue
			}
		}
		// Ensure reward is at least the minimum option reward scaled cleanly for this server
		minReward := scaleQuestReward(def.Options[0].BaseReward, mult)
		if r.ClaimedAt == nil && r.Reward < minReward {
			r.Reward = minReward
			_ = tx.Model(&r).Update("reward", minReward).Error
		}
		kept = append(kept, r)
	}
	if replacedAny {
		rows = kept
	}

	if len(rows) < 4 {
		existingSlots := make(map[int]bool, len(rows))
		usedKeys := make(map[string]bool, len(rows))
		for _, r := range rows {
			existingSlots[r.Slot] = true
			usedKeys[r.QuestKey] = true
		}

		ensureAvail()
		avoidKeys := loadPreviousWeekQuestKeys(tx, guild.GuildID, userDiscordID, weekStart)
		eligible := filterEligibleQuestsForAvailabilityWithDays(guild, eligibleWeeklyQuestDefs(guild), avail, daysRemaining)
		// Shuffle eligible defs securely with cryptoRandInt
		for idx := len(eligible) - 1; idx > 0; idx-- {
			j := cryptoRandInt(idx + 1)
			eligible[idx], eligible[j] = eligible[j], eligible[idx]
		}

		toCreate := make([]models.UserWeeklyQuest, 0, 4)

		for slot := 1; slot <= 3; slot++ {
			if existingSlots[slot] {
				continue
			}
			def, ok := pickSlotQuestDef(eligible, slot, usedKeys, avoidKeys)
			if !ok {
				continue
			}
			usedKeys[def.Key] = true
			target, reward, desc := materializeQuestDefWithDays(guild, def, avail, mult, daysRemaining)
			toCreate = append(toCreate, models.UserWeeklyQuest{
				GuildID:       guild.GuildID,
				UserDiscordID: userDiscordID,
				WeekStart:     weekStart,
				Slot:          slot,
				QuestKey:      def.Key,
				EventType:     def.EventType,
				Title:         def.Title,
				Description:   desc,
				Target:        target,
				Progress:      0,
				Reward:        reward,
				OncePerDay:    def.OncePerDay,
			})
		}

		if !existingSlots[0] {
			toCreate = append(toCreate, models.UserWeeklyQuest{
				GuildID:       guild.GuildID,
				UserDiscordID: userDiscordID,
				WeekStart:     weekStart,
				Slot:          0,
				QuestKey:      "weekly_all_3",
				EventType:     "bonus_all_3",
				Title:         "Weekly Sweep Bonus",
				Description:   "Complete all 3 weekly quests before Monday 00:00 UTC",
				Target:        3,
				Progress:      0,
				Reward:        scaleQuestReward(weeklyAllBonusBaseReward, mult),
			})
		}

		if len(toCreate) > 0 {
			for idx := range toCreate {
				_ = tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&toCreate[idx]).Error
			}
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
				Where("guild_id = ? AND user_discord_id = ? AND week_start = ?", guild.GuildID, userDiscordID, weekStart).
				Order("slot ASC").Find(&rows).Error; err != nil {
				return nil, err
			}
		}
	}

	// Reconcile Slot 0 Sweep Bonus progress & completion from Slots 1-3.
	var bonusRow *models.UserWeeklyQuest
	completedCount := 0
	for idx := range rows {
		if rows[idx].Slot == 0 {
			bonusRow = &rows[idx]
		} else if rows[idx].CompletedAt != nil || rows[idx].Progress >= rows[idx].Target {
			completedCount++
		}
	}
	if bonusRow != nil && (bonusRow.Progress != completedCount || (completedCount >= bonusRow.Target && bonusRow.CompletedAt == nil)) {
		bonusRow.Progress = completedCount
		if bonusRow.Progress > bonusRow.Target {
			bonusRow.Progress = bonusRow.Target
		}
		if bonusRow.Progress >= bonusRow.Target && bonusRow.CompletedAt == nil {
			tNow := nowUTC
			bonusRow.CompletedAt = &tNow
		}
		_ = tx.Model(bonusRow).Updates(map[string]any{
			"progress":     bonusRow.Progress,
			"completed_at": bonusRow.CompletedAt,
		}).Error
	}
	return rows, nil
}

// GetOrCreateUserWeeklyQuests returns the user's 3 weekly quests + bonus quest for the active week.
func GetOrCreateUserWeeklyQuests(db *gorm.DB, guild *models.Guild, userDiscordID string, now time.Time) (*WeeklyQuestsDTO, error) {
	if db == nil || guild == nil || strings.TrimSpace(userDiscordID) == "" {
		return nil, errors.New("db, guild, and userDiscordID are required")
	}
	weekStart, resetsAt := CurrentQuestWeekStart(now)
	out := &WeeklyQuestsDTO{
		Enabled:   guild.WeeklyQuestsEnabled,
		WeekStart: weekStart,
		ResetsAt:  resetsAt,
		Quests:    []WeeklyQuestDTO{},
	}

	var u models.User
	if err := db.Where("guild_id = ? AND discord_id = ?", guild.GuildID, userDiscordID).First(&u).Error; err == nil {
		out.UserBalance = u.Points
	} else {
		out.UserBalance = guild.StartingPoints
	}

	if !guild.WeeklyQuestsEnabled {
		return out, nil
	}

	var rows []models.UserWeeklyQuest
	if err := db.Transaction(func(tx *gorm.DB) error {
		var err error
		rows, err = ensureUserWeeklyQuestsTx(tx, guild, userDiscordID, weekStart)
		return err
	}); err != nil {
		return nil, err
	}

	claimable := 0
	for _, r := range rows {
		dto := toQuestDTO(r)
		if dto.Claimable {
			claimable++
		}
		if r.Slot == 0 {
			copyDTO := dto
			out.BonusQuest = &copyDTO
			rem := maxWeeklyQuestRerolls - r.RerollsUsed
			if rem < 0 {
				rem = 0
			}
			out.RerollsRemaining = rem
		} else {
			out.Quests = append(out.Quests, dto)
		}
	}
	out.ClaimableCount = claimable
	return out, nil
}

func questMatchesEvent(questEventType, incomingEventType string) bool {
	if questEventType == incomingEventType {
		return true
	}
	switch incomingEventType {
	case models.QuestEventChatMessage:
		return questEventType == models.QuestEventChatActiveDay
	case models.QuestEventBetPlaced:
		return questEventType == models.QuestEventBetActiveDay
	case models.QuestEventDuelPlayed:
		return questEventType == models.QuestEventDuelActiveDay
	case models.QuestEventCardDrawn:
		return questEventType == models.QuestEventCardDrawDay
	default:
		return false
	}
}

func applyQuestEventProgress(r *models.UserWeeklyQuest, eventType string, delta int, now time.Time) bool {
	if r == nil || r.CompletedAt != nil || r.Progress >= r.Target || delta <= 0 {
		return false
	}
	if !questMatchesEvent(r.EventType, eventType) {
		return false
	}
	if r.OncePerDay {
		todayUTC := now.UTC().Format("2006-01-02")
		if r.LastProgressedDate == todayUTC {
			return false
		}
		r.LastProgressedDate = todayUTC
		delta = 1
	}
	r.Progress += delta
	if r.Progress >= r.Target {
		r.Progress = r.Target
		tNow := now
		r.CompletedAt = &tNow
	}
	return true
}

// RecordQuestEvent increments any matching weekly quests for the user and updates the Slot 0 Sweep Bonus.
func RecordQuestEvent(db *gorm.DB, guildID, userDiscordID, eventType string, delta int) {
	if db == nil || strings.TrimSpace(guildID) == "" || strings.TrimSpace(userDiscordID) == "" || eventType == "" || delta <= 0 {
		return
	}

	var guild models.Guild
	if err := db.Where("guild_id = ?", guildID).First(&guild).Error; err != nil {
		return
	}
	if !guild.WeeklyQuestsEnabled {
		return
	}

	now := time.Now().UTC()
	weekStart, _ := CurrentQuestWeekStart(now)

	_ = db.Transaction(func(tx *gorm.DB) error {
		rows, err := ensureUserWeeklyQuestsTx(tx, &guild, userDiscordID, weekStart)
		if err != nil {
			return err
		}

		completedCount := 0
		var bonusRow *models.UserWeeklyQuest
		for idx := range rows {
			r := &rows[idx]
			if r.Slot == 0 {
				bonusRow = r
				continue
			}
			if applyQuestEventProgress(r, eventType, delta, now) {
				if err := tx.Model(r).Updates(map[string]any{
					"progress":             r.Progress,
					"last_progressed_date": r.LastProgressedDate,
					"completed_at":         r.CompletedAt,
				}).Error; err != nil {
					return err
				}
			}
			if r.CompletedAt != nil || r.Progress >= r.Target {
				completedCount++
			}
		}

		if bonusRow != nil && (bonusRow.Progress != completedCount || (completedCount >= bonusRow.Target && bonusRow.CompletedAt == nil)) {
			bonusRow.Progress = completedCount
			if bonusRow.Progress > bonusRow.Target {
				bonusRow.Progress = bonusRow.Target
			}
			if bonusRow.Progress >= bonusRow.Target && bonusRow.CompletedAt == nil {
				tNow := now
				bonusRow.CompletedAt = &tNow
			}
			_ = tx.Model(bonusRow).Updates(map[string]any{
				"progress":     bonusRow.Progress,
				"completed_at": bonusRow.CompletedAt,
			}).Error
		}
		return nil
	})
}

// ClaimWeeklyQuest marks one completed quest claimed and credits points atomically.
func ClaimWeeklyQuest(db *gorm.DB, guild *models.Guild, userDiscordID string, questID uint) (*WeeklyQuestsDTO, float64, error) {
	if db == nil || guild == nil || strings.TrimSpace(userDiscordID) == "" || questID == 0 {
		return nil, 0, errors.New("invalid quest claim request")
	}
	if !guild.WeeklyQuestsEnabled {
		return nil, 0, errors.New("weekly quests are disabled for this server")
	}

	now := time.Now().UTC()
	weekStart, _ := CurrentQuestWeekStart(now)
	var rewardPaid float64
	err := db.Transaction(func(tx *gorm.DB) error {
		var q models.UserWeeklyQuest
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("id = ? AND guild_id = ? AND user_discord_id = ? AND week_start = ?", questID, guild.GuildID, userDiscordID, weekStart).
			First(&q).Error; err != nil {
			return errors.New("quest not found")
		}
		if q.ClaimedAt != nil {
			return errors.New("quest reward already claimed")
		}
		if q.CompletedAt == nil && q.Progress < q.Target {
			return errors.New("quest is not completed yet")
		}

		var u models.User
		res := tx.Where(models.User{DiscordID: userDiscordID, GuildID: guild.GuildID}).
			Attrs(models.User{Points: guild.StartingPoints}).
			FirstOrCreate(&u)
		if res.Error != nil {
			return res.Error
		}
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&u, u.ID).Error; err != nil {
			return err
		}
		u.Points += q.Reward
		if err := tx.Save(&u).Error; err != nil {
			return err
		}
		q.ClaimedAt = &now
		if err := tx.Model(&q).Update("claimed_at", &now).Error; err != nil {
			return err
		}
		rewardPaid = q.Reward
		return nil
	})
	if err != nil {
		return nil, 0, err
	}

	dto, err := GetOrCreateUserWeeklyQuests(db, guild, userDiscordID, now)
	return dto, rewardPaid, err
}

// ClaimAllWeeklyQuests claims every completed, unclaimed quest (including Sweep Bonus if unlocked).
func ClaimAllWeeklyQuests(db *gorm.DB, guild *models.Guild, userDiscordID string) (*WeeklyQuestsDTO, float64, int, error) {
	if db == nil || guild == nil || strings.TrimSpace(userDiscordID) == "" {
		return nil, 0, 0, errors.New("invalid quest claim request")
	}
	if !guild.WeeklyQuestsEnabled {
		return nil, 0, 0, errors.New("weekly quests are disabled for this server")
	}

	now := time.Now().UTC()
	weekStart, _ := CurrentQuestWeekStart(now)
	var totalPaid float64
	var claimedCount int

	err := db.Transaction(func(tx *gorm.DB) error {
		var rows []models.UserWeeklyQuest
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("guild_id = ? AND user_discord_id = ? AND week_start = ? AND claimed_at IS NULL",
				guild.GuildID, userDiscordID, weekStart).
			Find(&rows).Error; err != nil {
			return err
		}
		for _, r := range rows {
			if r.CompletedAt != nil || r.Progress >= r.Target {
				totalPaid += r.Reward
				claimedCount++
				if err := tx.Model(&r).Update("claimed_at", &now).Error; err != nil {
					return err
				}
			}
		}
		if claimedCount == 0 {
			return errors.New("no completed quests ready to claim")
		}

		var u models.User
		res := tx.Where(models.User{DiscordID: userDiscordID, GuildID: guild.GuildID}).
			Attrs(models.User{Points: guild.StartingPoints}).
			FirstOrCreate(&u)
		if res.Error != nil {
			return res.Error
		}
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&u, u.ID).Error; err != nil {
			return err
		}
		u.Points += totalPaid
		return tx.Save(&u).Error
	})
	if err != nil {
		return nil, 0, 0, err
	}

	dto, err := GetOrCreateUserWeeklyQuests(db, guild, userDiscordID, now)
	return dto, totalPaid, claimedCount, err
}

// RerollWeeklyQuest consumes the user's weekly free reroll (1/week) to swap an uncompleted quest.
func RerollWeeklyQuest(db *gorm.DB, guild *models.Guild, userDiscordID string, questID uint) (*WeeklyQuestsDTO, error) {
	if db == nil || guild == nil || strings.TrimSpace(userDiscordID) == "" || questID == 0 {
		return nil, errors.New("invalid quest reroll request")
	}
	if !guild.WeeklyQuestsEnabled {
		return nil, errors.New("weekly quests are disabled for this server")
	}

	now := time.Now().UTC()
	weekStart, _ := CurrentQuestWeekStart(now)

	err := db.Transaction(func(tx *gorm.DB) error {
		var rows []models.UserWeeklyQuest
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("guild_id = ? AND user_discord_id = ? AND week_start = ?", guild.GuildID, userDiscordID, weekStart).
			Order("slot ASC").Find(&rows).Error; err != nil {
			return err
		}

		var bonusRow, targetRow *models.UserWeeklyQuest
		usedKeys := make(map[string]bool, len(rows))
		for idx := range rows {
			r := &rows[idx]
			if r.Slot == 0 {
				bonusRow = r
				continue
			}
			usedKeys[r.QuestKey] = true
			if r.ID == questID {
				targetRow = r
			}
		}
		if bonusRow == nil || targetRow == nil {
			return errors.New("quest not found for this week")
		}
		if bonusRow.RerollsUsed >= maxWeeklyQuestRerolls {
			return errors.New("you already used your free weekly reroll")
		}
		if targetRow.ClaimedAt != nil || targetRow.CompletedAt != nil || targetRow.Progress >= targetRow.Target {
			return errors.New("cannot reroll a completed or claimed quest")
		}

		daysRemaining := remainingUTCDaysInWeek(weekStart, now)
		avail := loadUserQuestAvailability(tx, guild, userDiscordID)
		avoidKeys := loadPreviousWeekQuestKeys(tx, guild.GuildID, userDiscordID, weekStart)
		eligible := filterEligibleQuestsForAvailabilityWithDays(guild, eligibleWeeklyQuestDefs(guild), avail, daysRemaining)
		for idx := len(eligible) - 1; idx > 0; idx-- {
			j := cryptoRandInt(idx + 1)
			eligible[idx], eligible[j] = eligible[j], eligible[idx]
		}

		def, ok := pickSlotQuestDef(eligible, targetRow.Slot, usedKeys, avoidKeys)
		if !ok {
			return errors.New("no other eligible quests available to reroll into right now")
		}

		mult := guild.EffectiveWeeklyQuestMultiplier()
		newTarget, newReward, newDesc := materializeQuestDefWithDays(guild, def, avail, mult, daysRemaining)

		if err := tx.Model(targetRow).Updates(map[string]any{
			"quest_key":            def.Key,
			"event_type":           def.EventType,
			"title":                def.Title,
			"description":          newDesc,
			"target":               newTarget,
			"progress":             0,
			"reward":               newReward,
			"once_per_day":         def.OncePerDay,
			"last_progressed_date": "",
			"completed_at":         nil,
			"claimed_at":           nil,
		}).Error; err != nil {
			return err
		}

		return tx.Model(bonusRow).Update("rerolls_used", bonusRow.RerollsUsed+1).Error
	})
	if err != nil {
		return nil, err
	}

	return GetOrCreateUserWeeklyQuests(db, guild, userDiscordID, now)
}

func formatQuestProgressBar(progress, target int) string {
	if target <= 0 {
		target = 1
	}
	filled := (progress * 8) / target
	if filled > 8 {
		filled = 8
	}
	if filled < 0 {
		filled = 0
	}
	return strings.Repeat("█", filled) + strings.Repeat("░", 8-filled)
}

func buildQuestsEmbedAndComponents(guild *models.Guild, dto *WeeklyQuestsDTO) (*discordgo.MessageEmbed, []discordgo.MessageComponent) {
	if !dto.Enabled {
		return &discordgo.MessageEmbed{
			Title:       "📋 Weekly Quests",
			Description: "Weekly Quests are currently turned off by this server's admins.",
			Color:       0x64748b,
		}, nil
	}

	fields := make([]*discordgo.MessageEmbedField, 0, 4)
	var claimButtons []discordgo.MessageComponent

	for _, q := range dto.Quests {
		statusBadge := fmt.Sprintf("`%s` **%d/%d**", formatQuestProgressBar(q.Progress, q.Target), q.Progress, q.Target)
		if q.Claimed {
			statusBadge = "✅ **Claimed**"
		} else if q.Claimable {
			statusBadge = "🎁 **Ready to Claim!**"
			claimButtons = append(claimButtons, discordgo.Button{
				Label:    fmt.Sprintf("Claim %s", q.Title),
				Style:    discordgo.SuccessButton,
				CustomID: fmt.Sprintf("quest_claim_%d", q.ID),
			})
		}
		fields = append(fields, &discordgo.MessageEmbedField{
			Name:   fmt.Sprintf("%s — %s", q.Title, common.FormatCurrency(guild, q.Reward)),
			Value:  fmt.Sprintf("%s\n%s", q.Description, statusBadge),
			Inline: false,
		})
	}

	if dto.BonusQuest != nil {
		bq := dto.BonusQuest
		bBadge := fmt.Sprintf("`%s` **%d/%d**", formatQuestProgressBar(bq.Progress, bq.Target), bq.Progress, bq.Target)
		if bq.Claimed {
			bBadge = "✅ **Bonus Claimed**"
		} else if bq.Claimable {
			bBadge = "🏆 **Bonus Ready!**"
			claimButtons = append(claimButtons, discordgo.Button{
				Label:    fmt.Sprintf("Claim Bonus (%s)", common.FormatCurrency(guild, bq.Reward)),
				Style:    discordgo.SuccessButton,
				CustomID: fmt.Sprintf("quest_claim_%d", bq.ID),
			})
		}
		fields = append(fields, &discordgo.MessageEmbedField{
			Name:   fmt.Sprintf("🏆 %s — %s", bq.Title, common.FormatCurrency(guild, bq.Reward)),
			Value:  fmt.Sprintf("%s\n%s", bq.Description, bBadge),
			Inline: false,
		})
	}

	if dto.ClaimableCount > 1 {
		claimButtons = append([]discordgo.MessageComponent{
			discordgo.Button{
				Label:    fmt.Sprintf("Claim All (%d)", dto.ClaimableCount),
				Style:    discordgo.PrimaryButton,
				CustomID: "quest_claim_all",
				Emoji:    &discordgo.ComponentEmoji{Name: "✨"},
			},
		}, claimButtons...)
	}
	if len(claimButtons) > 5 {
		claimButtons = claimButtons[:5]
	}

	var comps []discordgo.MessageComponent
	if len(claimButtons) > 0 {
		comps = append(comps, discordgo.ActionsRow{Components: claimButtons})
	}
	if dto.RerollsRemaining > 0 {
		var rerollBtns []discordgo.MessageComponent
		for _, q := range dto.Quests {
			if !q.Completed && !q.Claimed {
				label := fmt.Sprintf("Reroll: %s", q.Title)
				if len(label) > 80 {
					label = label[:80]
				}
				rerollBtns = append(rerollBtns, discordgo.Button{
					Label:    label,
					Style:    discordgo.SecondaryButton,
					CustomID: fmt.Sprintf("quest_reroll_%d", q.ID),
					Emoji:    &discordgo.ComponentEmoji{Name: "🔄"},
				})
			}
		}
		if len(rerollBtns) > 0 {
			if len(rerollBtns) > 5 {
				rerollBtns = rerollBtns[:5]
			}
			comps = append(comps, discordgo.ActionsRow{Components: rerollBtns})
		}
	}

	rerollText := ""
	if dto.RerollsRemaining > 0 {
		rerollText = fmt.Sprintf(" · 🔄 **%d free reroll** left", dto.RerollsRemaining)
	}

	embed := &discordgo.MessageEmbed{
		Title:       "📋 Weekly Quests",
		Description: fmt.Sprintf("Week of **%s** · Resets <t:%d:R>%s\nBalance: **%s**", dto.WeekStart, dto.ResetsAt.Unix(), rerollText, common.FormatCurrency(guild, dto.UserBalance)),
		Fields:      fields,
		Color:       0xff7346,
	}
	return embed, comps
}

// HandleQuestsCommand serves `/quests` with 1-click claim buttons.
func HandleQuestsCommand(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB) {
	if i.Member == nil || i.Member.User == nil {
		return
	}
	guild, err := guildService.GetGuildInfo(s, db, i.GuildID, i.ChannelID)
	if err != nil {
		common.SendError(s, i, err, db)
		return
	}
	dto, err := GetOrCreateUserWeeklyQuests(db, guild, i.Member.User.ID, time.Now().UTC())
	if err != nil {
		common.SendError(s, i, err, db)
		return
	}
	embed, comps := buildQuestsEmbedAndComponents(guild, dto)
	_ = s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseChannelMessageWithSource,
		Data: &discordgo.InteractionResponseData{
			Embeds:     []*discordgo.MessageEmbed{embed},
			Components: comps,
			Flags:      discordgo.MessageFlagsEphemeral,
		},
	})
}

// HandleQuestClaimInteraction handles 1-click quest claim button clicks in Discord.
func HandleQuestClaimInteraction(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB, customID string) error {
	if i.Member == nil || i.Member.User == nil {
		return nil
	}
	userID := i.Member.User.ID
	guild, err := guildService.GetGuildInfo(s, db, i.GuildID, i.ChannelID)
	if err != nil {
		return err
	}

	var dto *WeeklyQuestsDTO
	var paid float64
	if customID == "quest_claim_all" {
		dto, paid, _, err = ClaimAllWeeklyQuests(db, guild, userID)
	} else {
		rawID := strings.TrimPrefix(customID, "quest_claim_")
		qid, pErr := strconv.ParseUint(rawID, 10, 64)
		if pErr != nil || qid == 0 {
			return errors.New("invalid quest ID")
		}
		dto, paid, err = ClaimWeeklyQuest(db, guild, userID, uint(qid))
	}
	if err != nil {
		return s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseChannelMessageWithSource,
			Data: &discordgo.InteractionResponseData{
				Content: fmt.Sprintf("⚠️ %v", err),
				Flags:   discordgo.MessageFlagsEphemeral,
			},
		})
	}

	embed, comps := buildQuestsEmbedAndComponents(guild, dto)
	return s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseUpdateMessage,
		Data: &discordgo.InteractionResponseData{
			Content:    fmt.Sprintf("🎉 Claimed **%s**!", common.FormatCurrency(guild, paid)),
			Embeds:     []*discordgo.MessageEmbed{embed},
			Components: comps,
		},
	})
}

// HandleQuestRerollInteraction handles 1-click free weekly quest reroll button clicks in Discord.
func HandleQuestRerollInteraction(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB, customID string) error {
	if i.Member == nil || i.Member.User == nil {
		return nil
	}
	userID := i.Member.User.ID
	guild, err := guildService.GetGuildInfo(s, db, i.GuildID, i.ChannelID)
	if err != nil {
		return err
	}

	rawID := strings.TrimPrefix(customID, "quest_reroll_")
	qid, pErr := strconv.ParseUint(rawID, 10, 64)
	if pErr != nil || qid == 0 {
		return errors.New("invalid quest ID")
	}

	dto, err := RerollWeeklyQuest(db, guild, userID, uint(qid))
	if err != nil {
		return s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseChannelMessageWithSource,
			Data: &discordgo.InteractionResponseData{
				Content: fmt.Sprintf("⚠️ %v", err),
				Flags:   discordgo.MessageFlagsEphemeral,
			},
		})
	}

	embed, comps := buildQuestsEmbedAndComponents(guild, dto)
	return s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseUpdateMessage,
		Data: &discordgo.InteractionResponseData{
			Content:    "🔄 Rerolled quest! Here is your updated slate:",
			Embeds:     []*discordgo.MessageEmbed{embed},
			Components: comps,
		},
	})
}
