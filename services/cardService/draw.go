package cardService

import (
	"errors"
	"fmt"
	"perfectOddsBot/services/common"
	"perfectOddsBot/services/guildService"

	"github.com/bwmarrin/discordgo"
	"gorm.io/gorm"
)

func DrawCard(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB) {
	userID := i.Member.User.ID
	guildID := i.GuildID

	guild, err := guildService.GetGuildInfo(s, db, guildID, i.ChannelID)
	if err != nil {
		common.SendError(s, i, fmt.Errorf("error getting guild info: %v", err), db)
		return
	}

	username := common.GetUsernameFromUser(i.Member.User)
	outcome, err := ExecuteCardDraw(s, db, guild, userID, username)
	if err != nil {
		var timeoutErr *DrawTimedOutError
		var ptsErr *InsufficientPointsError
		switch {
		case errors.Is(err, ErrCardDrawingDisabled):
			respondEphemeralError(s, i, db, "Card drawing is currently disabled for this server.")
		case errors.As(err, &timeoutErr):
			respondEphemeralError(s, i, db, timeoutErr.Error())
		case errors.As(err, &ptsErr):
			respondEphemeralError(s, i, db, ptsErr.Error())
		default:
			common.SendError(s, i, err, db)
		}
		return
	}

	if outcome.PendingKind != "" {
		switch outcome.PendingKind {
		case "user_transfer_portal":
			ShowTransferPortalUserSelectMenu(s, i, outcome.Card.ID, outcome.Card.Name, outcome.Card.Description, userID, guildID, db)
		case "user_range":
			ShowPointRangeUserSelectMenu(s, i, outcome.Card.ID, outcome.Card.Name, outcome.Card.Description, userID, guildID, db, 500.0)
		case "user":
			ShowUserSelectMenu(s, i, outcome.Card.ID, outcome.Card.Name, outcome.Card.Description, userID, guildID, db)
		case "bet":
			ShowBetSelectMenu(s, i, outcome.Card.ID, outcome.Card.Name, outcome.Card.Description, userID, guildID, db)
		case "option":
			ShowCardOptionsMenu(s, i, outcome.Card.ID, outcome.Card.Name, outcome.Card.Description, userID, guildID, db, outcome.Card.Options)
		}
		return
	}

	err = s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseChannelMessageWithSource,
		Data: &discordgo.InteractionResponseData{
			Content: outcome.RickRollURL,
			Embeds:  []*discordgo.MessageEmbed{outcome.Embed},
		},
	})
	if err != nil {
		common.SendError(s, i, err, db)
		return
	}

	if outcome.SpyKidsInfo != nil {
		sendSpyKidsFollowup(s, i, outcome.SpyKidsInfo)
	}
}

func respondEphemeralError(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB, msg string) {
	err := s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseChannelMessageWithSource,
		Data: &discordgo.InteractionResponseData{
			Content: msg,
			Flags:   discordgo.MessageFlagsEphemeral,
		},
	})
	if err != nil {
		common.SendError(s, i, err, db)
	}
}

func sendSpyKidsFollowup(s *discordgo.Session, i *discordgo.InteractionCreate, info *SpyKidsPityInfo) {
	if info == nil {
		return
	}
	infoEmbed := &discordgo.MessageEmbed{
		Title:       "🎴 Guaranteed Card Information",
		Description: "Here's when the next guaranteed cards will be drawn:",
		Fields: []*discordgo.MessageEmbedField{
			{
				Name:   "Next Guaranteed Epic",
				Value:  info.EpicText,
				Inline: true,
			},
			{
				Name:   "Next Guaranteed Mythic",
				Value:  info.MythicText,
				Inline: true,
			},
		},
		Color: 0x95A5A6,
	}

	_, err := s.FollowupMessageCreate(i.Interaction, true, &discordgo.WebhookParams{
		Embeds: []*discordgo.MessageEmbed{infoEmbed},
		Flags:  discordgo.MessageFlagsEphemeral,
	})
	if err != nil {
		fmt.Printf("Error sending Spy Kids 3D follow-up message: %v\n", err)
	}
}
