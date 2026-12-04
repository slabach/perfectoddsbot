package messageService

import (
	"log"
	"strings"
	"sync"

	"github.com/bwmarrin/discordgo"
)

const activityCleanupScanLimit = 15

var (
	activityLaunchMu      sync.Mutex
	lastActivityLaunchMsg = make(map[string]string)
)

func isEmptyRegularMessage(m *discordgo.Message) bool {
	if m == nil {
		return false
	}
	return strings.TrimSpace(m.Content) == "" &&
		len(m.Embeds) == 0 &&
		len(m.Components) == 0 &&
		len(m.Attachments) == 0 &&
		len(m.StickerItems) == 0
}

// IsActivityLaunchMessage returns true when m is a Discord-generated Activity
// "Game Invitation / Launch" card authored by our own bot (never a normal bet,
// watchlist, leaderboard, or temporary "thinking..." response).
func IsActivityLaunchMessage(botUserID string, m *discordgo.Message) bool {
	if botUserID == "" || m == nil || m.Author == nil || m.Author.ID != botUserID {
		return false
	}
	// Never touch temporary deferred "thinking..." interaction placeholders.
	if m.Flags&discordgo.MessageFlagsLoading != 0 {
		return false
	}
	if m.Activity != nil {
		return true
	}
	if !isEmptyRegularMessage(m) {
		return false
	}
	if m.Interaction != nil && strings.EqualFold(strings.TrimSpace(m.Interaction.Name), "launch") {
		return true
	}
	// Discord v10 Activity launch messages can omit legacy Interaction and carry
	// Application + InteractionMetadata with no text/embed/component payload.
	if m.InteractionMetadata != nil && m.Application != nil {
		return true
	}
	return false
}

// HandleActivityLaunchCleanup deletes previous ended Activity launch cards in the
// same channel whenever a fresh Activity session is launched, keeping at most one
// card in chat without requiring privileged Message Content intents.
func HandleActivityLaunchCleanup(s *discordgo.Session, m *discordgo.Message) {
	if s == nil || s.State == nil || s.State.User == nil || m == nil || m.ChannelID == "" || m.ID == "" {
		return
	}
	botUserID := s.State.User.ID
	if !IsActivityLaunchMessage(botUserID, m) {
		return
	}

	activityLaunchMu.Lock()
	prevID := lastActivityLaunchMsg[m.ChannelID]
	lastActivityLaunchMsg[m.ChannelID] = m.ID
	activityLaunchMu.Unlock()

	go func(channelID, currentID, previousID, selfID string) {
		deleted := make(map[string]bool)
		if previousID != "" && previousID != currentID {
			if err := s.ChannelMessageDelete(channelID, previousID); err == nil {
				deleted[previousID] = true
			} else {
				log.Printf("activity-cleanup: failed deleting previous launch card %s in %s: %v", previousID, channelID, err)
			}
			return
		}

		// First launch seen in this channel since startup: best-effort cleanup of
		// any older ended launch cards still sitting in recent channel history.
		recent, err := s.ChannelMessages(channelID, activityCleanupScanLimit, currentID, "", "")
		if err != nil {
			return
		}
		for _, oldMsg := range recent {
			if oldMsg == nil || oldMsg.ID == "" || oldMsg.ID == currentID || deleted[oldMsg.ID] {
				continue
			}
			if IsActivityLaunchMessage(selfID, oldMsg) {
				if delErr := s.ChannelMessageDelete(channelID, oldMsg.ID); delErr == nil {
					deleted[oldMsg.ID] = true
				}
			}
		}
	}(m.ChannelID, m.ID, prevID, botUserID)
}
