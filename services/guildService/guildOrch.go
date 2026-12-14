package guildService

import (
	"errors"
	"perfectOddsBot/models"
	"perfectOddsBot/services/common"
	"strings"
	"sync"
	"time"

	"github.com/bwmarrin/discordgo"
	mysqldriver "github.com/go-sql-driver/mysql"
	"gorm.io/gorm"
)

const guildNameSyncTTL = time.Hour

var (
	guildNameSyncCache sync.Map // map[string]time.Time
	nowFunc            = time.Now
	fetchDiscordGuild  = func(s *discordgo.Session, guildID string) (*discordgo.Guild, error) {
		if s == nil {
			return nil, errors.New("discord session is nil")
		}
		return s.Guild(guildID)
	}
)

func isDuplicateKeyError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, gorm.ErrDuplicatedKey) {
		return true
	}
	var mysqlErr *mysqldriver.MySQLError
	return errors.As(err, &mysqlErr) && mysqlErr.Number == 1062
}

func shouldSyncGuildName(guildID string, now time.Time) bool {
	if last, ok := guildNameSyncCache.Load(guildID); ok {
		if lastSynced, valid := last.(time.Time); valid && now.Sub(lastSynced) < guildNameSyncTTL {
			return false
		}
	}
	return true
}

func GetGuildInfo(s *discordgo.Session, db *gorm.DB, guildID string, channelId string) (*models.Guild, error) {
	return GetGuildInfoWithPreferredLocale(s, db, guildID, channelId, "")
}

func GetGuildInfoWithPreferredLocale(s *discordgo.Session, db *gorm.DB, guildID string, channelId string, preferredLocale string) (*models.Guild, error) {
	if strings.TrimSpace(guildID) == "" {
		return nil, errors.New("missing guild ID")
	}

	var guild models.Guild
	guildResult := db.Where("guild_id = ?", guildID).First(&guild)

	if guildResult.Error != nil {
		if !errors.Is(guildResult.Error, gorm.ErrRecordNotFound) {
			return nil, guildResult.Error
		}

		guildInfo, err := fetchDiscordGuild(s, guildID)
		if err != nil {
			return nil, err
		}
		rawLocale := strings.TrimSpace(preferredLocale)
		if rawLocale == "" && guildInfo != nil {
			rawLocale = strings.TrimSpace(guildInfo.PreferredLocale)
		}
		newGuild := &models.Guild{
			GuildID:                       guildID,
			BetChannelID:                  channelId,
			GuildName:                     guildInfo.Name,
			Language:                      models.NormalizeGuildLanguage(rawLocale),
			PointsPerMessage:              0.5,
			StartingPoints:                1000,
			Pool:                          0,
			CardDrawCost:                  10,
			CardDrawCooldownMinutes:       60,
			CardDrawingEnabled:            true,
			RestrictedDrawEnabled:         false,
			RestrictedDrawUserIDs:         "[]",
			RestrictedDrawCardIDs:         "[]",
			WatchlistExpansion:            true,
			WatchlistRegion:               "US",
			WatchlistRewardAdd:            5,
			WatchlistRewardVote:           2,
			WatchlistRewardRate:           10,
			WatchlistRewardEpisode:        5,
			BroadcastAnnouncementsEnabled: true,
			CustomBetsMode:                models.CustomBetsModeAdmins,
			CustomBetRoleIDs:              "[]",
			DailyBaseReward:               25,
			CardStorePriceMultiplier:      1,
			ChatDropsEnabled:              false,
			ChatDropChannelIDs:            "[]",
			ChatDropMode:                  models.ChatDropModeQuickClaim,
			ChatDropCooldownMinutes:       60,
			ChatDropMessageThreshold:      15,
			ChatDropRewardMin:             15,
			ChatDropRewardMax:             50,
			ChatDropMaxClaims:             1,
			WeeklyQuestsEnabled:           true,
			WeeklyQuestRewardMultiplier:   1,
		}
		if createErr := db.Create(newGuild).Error; createErr != nil {
			if isDuplicateKeyError(createErr) {
				if reloadErr := db.Where("guild_id = ?", guildID).First(&guild).Error; reloadErr != nil {
					return nil, reloadErr
				}
				guildNameSyncCache.Store(guildID, nowFunc())
				return &guild, nil
			}
			return nil, createErr
		}
		guildNameSyncCache.Store(guildID, nowFunc())
		return newGuild, nil
	}

	if s != nil && shouldSyncGuildName(guildID, nowFunc()) {
		checkGuild, err := fetchDiscordGuild(s, guildID)
		if err != nil {
			common.SendError(s, nil, err, db)
		} else {
			guildNameSyncCache.Store(guildID, nowFunc())
			if guild.GuildName != checkGuild.Name {
				guild.GuildName = checkGuild.Name
				if updateErr := db.Model(&models.Guild{}).Where("id = ?", guild.ID).Update("guild_name", checkGuild.Name).Error; updateErr != nil {
					common.SendError(s, nil, updateErr, db)
				}
			}
		}
	}

	return &guild, nil
}
