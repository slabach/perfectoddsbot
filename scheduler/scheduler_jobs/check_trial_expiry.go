package scheduler_jobs

import (
	"fmt"
	"log"
	"perfectOddsBot/models"
	"perfectOddsBot/services/common"
	"runtime/debug"
	"strings"
	"time"

	"github.com/bwmarrin/discordgo"
	"gorm.io/gorm"
)

// CheckExpiredTrials posts a single polite heads-up embed (with a 1-click Discord Subscribe button)
// to servers whose 14-day self-serve Premium trial has just expired. Open bets continue resolving
// normally, and saved team/UFC subscriptions remain preserved in case the server upgrades.
func CheckExpiredTrials(s *discordgo.Session, db *gorm.DB) (err error) {
	defer func() {
		if r := recover(); r != nil {
			log.Println("Recovered in CheckExpiredTrials", r)
			debug.PrintStack()
			err = fmt.Errorf("panic recovered in CheckExpiredTrials: %v", r)
		}
	}()

	if s == nil || db == nil {
		return nil
	}

	now := time.Now().UTC()
	var guilds []models.Guild
	if err := db.Where(
		"premium_trial_ends_at IS NOT NULL AND premium_trial_ends_at <= ? AND premium_trial_notified_at IS NULL AND premium_enabled = ? AND manual_premium_override = ?",
		now, false, false,
	).Find(&guilds).Error; err != nil {
		return err
	}

	skuID := common.PremiumSKUID()

	for _, guild := range guilds {
		notifiedAt := now
		// Claim notification atomically so duplicate runs never double-post.
		res := db.Model(&models.Guild{}).
			Where("id = ? AND premium_trial_notified_at IS NULL", guild.ID).
			Update("premium_trial_notified_at", &notifiedAt)
		if res.Error != nil || res.RowsAffected == 0 {
			continue
		}

		channelID := strings.TrimSpace(guild.BetChannelID)
		if channelID == "" {
			channelID = strings.TrimSpace(guild.WatchlistChannelID)
		}
		if channelID == "" {
			continue
		}

		embed := &discordgo.MessageEmbed{
			Title: "⏳ Your 14-Day All-Sports Premium Trial Has Ended",
			Description: "Thanks for trying **PerfectOddsBot All-Sports Premium**!\n\n" +
				"• Any open sports bets from your trial will still finish auto-closing and auto-resolving.\n" +
				"• Your saved team & UFC subscriptions are paused (not deleted) and will resume immediately if you upgrade.\n\n" +
				"Unlock year-round automated betting across **NFL, NBA, MLB, NHL, UFC, CFB & CBB** for the entire server for **$4.99/mo**:",
			Color: 0xf59e0b,
			Footer: &discordgo.MessageEmbedFooter{
				Text: "100% imaginary points • Manage anytime in /config",
			},
		}

		var components []discordgo.MessageComponent
		if skuID != "" {
			components = []discordgo.MessageComponent{
				discordgo.ActionsRow{
					Components: []discordgo.MessageComponent{
						discordgo.Button{
							Style: discordgo.PremiumButton,
							SKUID: skuID,
						},
					},
				},
			}
		} else {
			components = []discordgo.MessageComponent{
				discordgo.ActionsRow{
					Components: []discordgo.MessageComponent{
						discordgo.Button{
							Label: "Subscribe on Discord App Directory",
							Style: discordgo.LinkButton,
							URL:   "https://discord.com/discovery/applications/1277792972418711632/store",
						},
					},
				},
			}
		}

		if _, sendErr := s.ChannelMessageSendComplex(channelID, &discordgo.MessageSend{
			Embeds:     []*discordgo.MessageEmbed{embed},
			Components: components,
		}); sendErr != nil {
			log.Printf("CheckExpiredTrials failed sending notice to guild=%s channel=%s: %v", guild.GuildID, channelID, sendErr)
		}
	}

	return nil
}
