package guildService

import (
	"errors"
	"fmt"
	"perfectOddsBot/models"
	"perfectOddsBot/services/common"
	"strconv"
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
		newGuild := &models.Guild{
			GuildID:                 guildID,
			BetChannelID:            channelId,
			GuildName:               guildInfo.Name,
			PointsPerMessage:        0.5,
			StartingPoints:          1000,
			Pool:                    0,
			CardDrawCost:            10,
			CardDrawCooldownMinutes: 60,
			CardDrawingEnabled:      true,
			RestrictedDrawEnabled:   false,
			RestrictedDrawUserIDs:   "[]",
			RestrictedDrawCardIDs:   "[]",
			WatchlistExpansion:      true,
			WatchlistRegion:         "US",
			WatchlistRewardAdd:            5,
			WatchlistRewardVote:           2,
			WatchlistRewardRate:           10,
			BroadcastAnnouncementsEnabled: true,
			CustomBetsMode:                models.CustomBetsModeAdmins,
			CustomBetRoleIDs:              "[]",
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

func SetPointsPerMessage(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB) {
	if !common.IsAdmin(s, i) {
		err := s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseChannelMessageWithSource,
			Data: &discordgo.InteractionResponseData{
				Content: "You are not authorized to use this command.",
				Flags:   discordgo.MessageFlagsEphemeral,
			},
		})
		if err != nil {
			common.SendError(s, i, err, db)
			return
		}
		return
	}

	options := i.ApplicationCommandData().Options
	points, err := strconv.ParseFloat(options[0].StringValue(), 64)
	if err != nil {
		common.SendError(s, i, err, db)
		return
	}

	guild, err := GetGuildInfo(s, db, i.GuildID, i.ChannelID)
	if err != nil {
		common.SendError(s, i, err, db)
		return
	}

	guild.PointsPerMessage = points
	db.Save(&guild)

	err = s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseChannelMessageWithSource,
		Data: &discordgo.InteractionResponseData{
			Content: "Points per Message set successfully",
			Flags:   discordgo.MessageFlagsEphemeral,
		},
	})
	if err != nil {
		common.SendError(s, i, err, db)
		return
	}
}

func SetStartingPoints(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB) {
	if !common.IsAdmin(s, i) {
		err := s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseChannelMessageWithSource,
			Data: &discordgo.InteractionResponseData{
				Content: "You are not authorized to use this command.",
				Flags:   discordgo.MessageFlagsEphemeral,
			},
		})
		if err != nil {
			common.SendError(s, i, err, db)
			return
		}
		return
	}

	options := i.ApplicationCommandData().Options
	points, err := strconv.ParseFloat(options[0].StringValue(), 64)
	if err != nil {
		common.SendError(s, i, err, db)
		return
	}

	guild, err := GetGuildInfo(s, db, i.GuildID, i.ChannelID)
	if err != nil {
		common.SendError(s, i, err, db)
		return
	}

	guild.StartingPoints = points
	db.Save(&guild)

	err = s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseChannelMessageWithSource,
		Data: &discordgo.InteractionResponseData{
			Content: "Starting points set successfully",
			Flags:   discordgo.MessageFlagsEphemeral,
		},
	})
	if err != nil {
		common.SendError(s, i, err, db)
		return
	}
}

func SetBettingChannel(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB) {
	if !common.IsAdmin(s, i) {
		err := s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseChannelMessageWithSource,
			Data: &discordgo.InteractionResponseData{
				Content: "You are not authorized to use this command.",
				Flags:   discordgo.MessageFlagsEphemeral,
			},
		})
		if err != nil {
			common.SendError(s, i, err, db)
			return
		}
		return
	}

	guild, err := GetGuildInfo(s, db, i.GuildID, i.ChannelID)
	if err != nil {
		common.SendError(s, i, err, db)
	} else {
		if guild.BetChannelID != i.ChannelID {
			guild.CardThreadID = ""
		}
		guild.BetChannelID = i.ChannelID
		db.Save(guild)
	}

	err = s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseChannelMessageWithSource,
		Data: &discordgo.InteractionResponseData{
			Content: "Channel set successfully",
			Flags:   discordgo.MessageFlagsEphemeral,
		},
	})
	if err != nil {
		common.SendError(s, i, err, db)
		return
	}
}

func SubscribeToTeam(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB) {
	if !common.IsAdmin(s, i) {
		err := s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseChannelMessageWithSource,
			Data: &discordgo.InteractionResponseData{
				Content: "You are not authorized to use this command.",
				Flags:   discordgo.MessageFlagsEphemeral,
			},
		})
		if err != nil {
			common.SendError(s, i, err, db)
			return
		}
	}
}

func ToggleCardDrawing(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB) {
	if !common.IsAdmin(s, i) {
		err := s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseChannelMessageWithSource,
			Data: &discordgo.InteractionResponseData{
				Content: "You are not authorized to use this command.",
				Flags:   discordgo.MessageFlagsEphemeral,
			},
		})
		if err != nil {
			common.SendError(s, i, err, db)
			return
		}
		return
	}

	guild, err := GetGuildInfo(s, db, i.GuildID, i.ChannelID)
	if err != nil {
		common.SendError(s, i, err, db)
		return
	}

	guild.CardDrawingEnabled = !guild.CardDrawingEnabled
	db.Save(&guild)

	status := "enabled"
	if !guild.CardDrawingEnabled {
		status = "disabled"
	}

	err = s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseChannelMessageWithSource,
		Data: &discordgo.InteractionResponseData{
			Content: fmt.Sprintf("Card drawing has been %s for this server.", status),
			Flags:   discordgo.MessageFlagsEphemeral,
		},
	})
	if err != nil {
		common.SendError(s, i, err, db)
		return
	}
}
