package economyService

import (
	"errors"
	"math"
	"perfectOddsBot/models"
	"perfectOddsBot/services/common"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var (
	ErrDailyAlreadyClaimed = errors.New("you have already claimed today's daily check-in (resets at 00:00 UTC)")
)

var dailyMultipliers = []float64{1.0, 1.2, 1.4, 1.6, 1.8, 2.0, 3.0}

type DailyStatus struct {
	BaseReward             float64 `json:"baseReward"`
	CurrentStreak          int     `json:"currentStreak"`
	EffectiveStreak        int     `json:"effectiveStreak"`
	NextStreak             int     `json:"nextStreak"`
	NextReward             float64 `json:"nextReward"`
	NextBaseReward         float64 `json:"nextBaseReward"`
	NextMilestone          float64 `json:"nextMilestone"`
	CanClaim               bool    `json:"canClaim"`
	LastClaimDate          string  `json:"lastClaimDate"`
	NextResetAtUTC         string  `json:"nextResetAtUtc"`
	StreakFreezeCount      int     `json:"streakFreezeCount"`
	WillPreserveWithFreeze bool    `json:"willPreserveWithFreeze"`
	AlreadyClaimedToday    bool    `json:"alreadyClaimedToday"`
}

type DailyClaimResult struct {
	Reward         float64 `json:"reward"`
	BasePart       float64 `json:"basePart"`
	MilestoneBonus float64 `json:"milestoneBonus"`
	NewStreak      int     `json:"newStreak"`
	NewBalance     float64 `json:"newBalance"`
	ClaimDate      string  `json:"claimDate"`
	FreezeConsumed bool    `json:"freezeConsumed"`
	StreakReset    bool    `json:"streakReset"`
}

// CalculateDailyReward returns total, base*multiplier part, and milestone bonus for a streak day (>= 1).
func CalculateDailyReward(base float64, streak int) (total float64, basePart float64, milestone float64) {
	if base < 0 {
		base = 0
	}
	if streak < 1 {
		streak = 1
	}
	idx := streak - 1
	if idx >= len(dailyMultipliers) {
		idx = len(dailyMultipliers) - 1
	}
	basePart = math.Round(base * dailyMultipliers[idx])
	switch streak {
	case 14:
		milestone = 100
	case 30:
		milestone = 250
	}
	total = basePart + milestone
	return total, basePart, milestone
}

func utcDateKey(t time.Time) string {
	return t.UTC().Format("2006-01-02")
}

func nextUTCReset(t time.Time) time.Time {
	u := t.UTC()
	return time.Date(u.Year(), u.Month(), u.Day(), 0, 0, 0, 0, time.UTC).Add(24 * time.Hour)
}

type streakEval struct {
	alreadyClaimed         bool
	nextStreak             int
	effectiveStreak        int
	willPreserveWithFreeze bool
	freezeConsumed         bool
	streakReset            bool
}

func evaluateStreakTransition(
	tx *gorm.DB,
	guildID string,
	userDiscordID string,
	lastClaimDate string,
	currentStreak int,
	now time.Time,
	consumeFreeze bool,
) streakEval {
	u := now.UTC()
	today := utcDateKey(u)
	yesterday := utcDateKey(u.Add(-24 * time.Hour))
	twoDaysAgo := utcDateKey(u.Add(-48 * time.Hour))

	if lastClaimDate == today {
		return streakEval{
			alreadyClaimed:  true,
			effectiveStreak: currentStreak,
			nextStreak:      currentStreak + 1,
		}
	}

	if lastClaimDate == yesterday && currentStreak > 0 {
		return streakEval{
			effectiveStreak: currentStreak,
			nextStreak:      currentStreak + 1,
		}
	}

	if lastClaimDate == twoDaysAgo && currentStreak > 0 {
		if consumeFreeze {
			if common.ConsumeUserStoreItem(tx, guildID, userDiscordID, models.UtilityStreakFreeze) {
				return streakEval{
					effectiveStreak: currentStreak,
					nextStreak:      currentStreak + 1,
					freezeConsumed:  true,
				}
			}
		} else {
			if common.CountUserStoreItem(tx, guildID, userDiscordID, models.UtilityStreakFreeze) > 0 {
				return streakEval{
					effectiveStreak:        currentStreak,
					nextStreak:             currentStreak + 1,
					willPreserveWithFreeze: true,
				}
			}
		}
	}

	return streakEval{
		effectiveStreak: 0,
		nextStreak:      1,
		streakReset:     currentStreak > 0 && lastClaimDate != "",
	}
}

func GetDailyStatus(db *gorm.DB, guild *models.Guild, userDiscordID string) (*DailyStatus, error) {
	return GetDailyStatusAt(db, guild, userDiscordID, time.Now().UTC())
}

func GetDailyStatusAt(db *gorm.DB, guild *models.Guild, userDiscordID string, now time.Time) (*DailyStatus, error) {
	if db == nil || guild == nil {
		return nil, errors.New("db and guild are required")
	}
	base := guild.EffectiveDailyBaseReward()
	var user models.User
	err := db.Where("discord_id = ? AND guild_id = ? AND deleted_at IS NULL", userDiscordID, guild.GuildID).First(&user).Error
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}

	eval := evaluateStreakTransition(db, guild.GuildID, userDiscordID, user.LastDailyClaimDate, user.DailyStreak, now, false)
	nextTotal, nextBase, nextMilestone := CalculateDailyReward(base, eval.nextStreak)
	freezeCount := common.CountUserStoreItem(db, guild.GuildID, userDiscordID, models.UtilityStreakFreeze)

	return &DailyStatus{
		BaseReward:             base,
		CurrentStreak:          user.DailyStreak,
		EffectiveStreak:        eval.effectiveStreak,
		NextStreak:             eval.nextStreak,
		NextReward:             nextTotal,
		NextBaseReward:         nextBase,
		NextMilestone:          nextMilestone,
		CanClaim:               !eval.alreadyClaimed,
		LastClaimDate:          user.LastDailyClaimDate,
		NextResetAtUTC:         nextUTCReset(now).Format(time.RFC3339),
		StreakFreezeCount:      freezeCount,
		WillPreserveWithFreeze: eval.willPreserveWithFreeze,
		AlreadyClaimedToday:    eval.alreadyClaimed,
	}, nil
}

func ClaimDaily(db *gorm.DB, guild *models.Guild, userDiscordID, username string) (*DailyClaimResult, error) {
	return ClaimDailyAt(db, guild, userDiscordID, username, time.Now().UTC())
}

func ClaimDailyAt(db *gorm.DB, guild *models.Guild, userDiscordID, username string, now time.Time) (*DailyClaimResult, error) {
	if db == nil || guild == nil || strings.TrimSpace(userDiscordID) == "" {
		return nil, errors.New("db, guild, and userDiscordID are required")
	}
	base := guild.EffectiveDailyBaseReward()
	today := utcDateKey(now)
	var out DailyClaimResult

	err := db.Transaction(func(tx *gorm.DB) error {
		var user models.User
		res := tx.FirstOrCreate(&user, models.User{DiscordID: userDiscordID, GuildID: guild.GuildID})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 1 {
			user.Points = guild.StartingPoints
			if err := tx.Save(&user).Error; err != nil {
				return err
			}
		}
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&user, user.ID).Error; err != nil {
			return err
		}

		eval := evaluateStreakTransition(tx, guild.GuildID, userDiscordID, user.LastDailyClaimDate, user.DailyStreak, now, true)
		if eval.alreadyClaimed {
			return ErrDailyAlreadyClaimed
		}

		total, basePart, milestone := CalculateDailyReward(base, eval.nextStreak)
		user.Points += total
		user.DailyStreak = eval.nextStreak
		user.LastDailyClaimDate = today
		if username != "" {
			user.Username = &username
		}

		if err := tx.Save(&user).Error; err != nil {
			return err
		}

		out = DailyClaimResult{
			Reward:         total,
			BasePart:       basePart,
			MilestoneBonus: milestone,
			NewStreak:      eval.nextStreak,
			NewBalance:     user.Points,
			ClaimDate:      today,
			FreezeConsumed: eval.freezeConsumed,
			StreakReset:    eval.streakReset,
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	RecordQuestEvent(db, guild.GuildID, userDiscordID, models.QuestEventDailyClaim, 1)
	return &out, nil
}
