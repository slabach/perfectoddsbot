package cardService

import (
	"log"
	"perfectOddsBot/models"
	"strings"
	"sync"

	"github.com/bwmarrin/discordgo"
	"gorm.io/gorm"
)

const DefaultCardThreadName = "🎴 Card Draws"

var cardThreadMu sync.Map // map[string]*sync.Mutex

func guildThreadMutex(guildID string) *sync.Mutex {
	mu, _ := cardThreadMu.LoadOrStore(guildID, &sync.Mutex{})
	return mu.(*sync.Mutex)
}

type cardPoster interface {
	Channel(channelID string) (*discordgo.Channel, error)
	ChannelEditComplex(channelID string, data *discordgo.ChannelEdit) (*discordgo.Channel, error)
	GuildThreadsActive(guildID string) (*discordgo.ThreadsList, error)
	ThreadStartComplex(channelID string, data *discordgo.ThreadStart) (*discordgo.Channel, error)
	ChannelMessageSendComplex(channelID string, data *discordgo.MessageSend) (*discordgo.Message, error)
}

type sessionCardPoster struct {
	s *discordgo.Session
}

func (p sessionCardPoster) Channel(channelID string) (*discordgo.Channel, error) {
	return p.s.Channel(channelID)
}

func (p sessionCardPoster) ChannelEditComplex(channelID string, data *discordgo.ChannelEdit) (*discordgo.Channel, error) {
	return p.s.ChannelEditComplex(channelID, data)
}

func (p sessionCardPoster) GuildThreadsActive(guildID string) (*discordgo.ThreadsList, error) {
	return p.s.GuildThreadsActive(guildID)
}

func (p sessionCardPoster) ThreadStartComplex(channelID string, data *discordgo.ThreadStart) (*discordgo.Channel, error) {
	return p.s.ThreadStartComplex(channelID, data)
}

func (p sessionCardPoster) ChannelMessageSendComplex(channelID string, data *discordgo.MessageSend) (*discordgo.Message, error) {
	return p.s.ChannelMessageSendComplex(channelID, data)
}

// PostCardMessage routes card announcements either to the configured CardChannelID or
// to an auto-managed "🎴 Card Draws" public thread inside BetChannelID.
// It NEVER falls back to posting directly into BetChannelID.
func PostCardMessage(s *discordgo.Session, db *gorm.DB, guild *models.Guild, content string, embed *discordgo.MessageEmbed) (bool, string) {
	if s == nil || guild == nil {
		return false, ""
	}
	return postCardMessageWithPoster(sessionCardPoster{s: s}, db, guild, content, embed)
}

func postCardMessageWithPoster(poster cardPoster, db *gorm.DB, guild *models.Guild, content string, embed *discordgo.MessageEmbed) (bool, string) {
	if poster == nil || guild == nil {
		return false, ""
	}

	msg := &discordgo.MessageSend{
		Content: content,
	}
	if embed != nil {
		msg.Embeds = []*discordgo.MessageEmbed{embed}
	}
	if strings.TrimSpace(msg.Content) == "" && len(msg.Embeds) == 0 {
		return false, ""
	}

	if cardCh := strings.TrimSpace(guild.CardChannelID); cardCh != "" {
		if _, err := poster.ChannelMessageSendComplex(cardCh, msg); err != nil {
			log.Printf("card-post: failed sending to configured CardChannelID %s (guild=%s): %v", cardCh, guild.GuildID, err)
			return false, "Could not post card announcement to the configured Card Channel."
		}
		return true, ""
	}

	betCh := strings.TrimSpace(guild.BetChannelID)
	if betCh == "" {
		return false, ""
	}

	mu := guildThreadMutex(guild.GuildID)
	mu.Lock()
	defer mu.Unlock()

	threadID, err := resolveOrCreateCardThread(poster, db, guild, betCh, false)
	if err != nil {
		log.Printf("card-post: unable to resolve/create '%s' thread in BetChannelID %s (guild=%s): %v", DefaultCardThreadName, betCh, guild.GuildID, err)
		return false, "Could not create or access the '🎴 Card Draws' thread in the Betting Channel (check Create Public Threads / Send Messages in Threads permissions, or set a dedicated Card Channel in Settings)."
	}

	if _, err := poster.ChannelMessageSendComplex(threadID, msg); err != nil {
		// Retry once by creating/re-resolving a fresh thread (e.g., if archived/deleted between check and send).
		freshThreadID, freshErr := resolveOrCreateCardThread(poster, db, guild, betCh, true)
		if freshErr != nil {
			log.Printf("card-post: send to thread %s failed (%v) and recreate failed (%v) (guild=%s)", threadID, err, freshErr, guild.GuildID)
			return false, "Could not post to the '🎴 Card Draws' thread in the Betting Channel (check thread permissions, or set a dedicated Card Channel in Settings)."
		}
		if _, retryErr := poster.ChannelMessageSendComplex(freshThreadID, msg); retryErr != nil {
			log.Printf("card-post: retry send to fresh thread %s failed (guild=%s): %v", freshThreadID, guild.GuildID, retryErr)
			return false, "Could not post to the '🎴 Card Draws' thread in the Betting Channel (check thread permissions, or set a dedicated Card Channel in Settings)."
		}
	}

	return true, ""
}

func resolveOrCreateCardThread(poster cardPoster, db *gorm.DB, guild *models.Guild, betCh string, forceNew bool) (string, error) {
	if !forceNew && strings.TrimSpace(guild.CardThreadID) != "" {
		ch, err := poster.Channel(strings.TrimSpace(guild.CardThreadID))
		if err == nil && ch != nil && ch.ParentID == betCh && !(ch.ThreadMetadata != nil && ch.ThreadMetadata.Locked) {
			if ch.ThreadMetadata != nil && ch.ThreadMetadata.Archived {
				archived := false
				if _, unarchErr := poster.ChannelEditComplex(ch.ID, &discordgo.ChannelEdit{Archived: &archived}); unarchErr == nil {
					return ch.ID, nil
				}
			} else {
				return ch.ID, nil
			}
		}
	}

	if !forceNew {
		if activeList, err := poster.GuildThreadsActive(guild.GuildID); err == nil && activeList != nil {
			for _, t := range activeList.Threads {
				if t != nil && t.ParentID == betCh && t.Name == DefaultCardThreadName && !(t.ThreadMetadata != nil && t.ThreadMetadata.Locked) {
					persistCardThreadID(db, guild, t.ID)
					return t.ID, nil
				}
			}
		}
	}

	archiveDurations := []int{10080, 4320, 1440}
	var lastErr error
	for _, dur := range archiveDurations {
		thread, err := poster.ThreadStartComplex(betCh, &discordgo.ThreadStart{
			Name:                DefaultCardThreadName,
			AutoArchiveDuration: dur,
			Type:                discordgo.ChannelTypeGuildPublicThread,
		})
		if err == nil && thread != nil && thread.ID != "" {
			persistCardThreadID(db, guild, thread.ID)
			return thread.ID, nil
		}
		lastErr = err
	}

	return "", lastErr
}

func persistCardThreadID(db *gorm.DB, guild *models.Guild, threadID string) {
	if guild == nil {
		return
	}
	guild.CardThreadID = threadID
	if db != nil && guild.ID > 0 {
		if err := db.Model(&models.Guild{}).Where("id = ?", guild.ID).Update("card_thread_id", threadID).Error; err != nil {
			log.Printf("card-post: failed persisting card_thread_id %s for guild %s: %v", threadID, guild.GuildID, err)
		}
	}
}
