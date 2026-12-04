package messageService

import (
	"testing"

	"github.com/bwmarrin/discordgo"
)

func TestIsActivityLaunchMessage(t *testing.T) {
	const botID = "bot-123"

	tests := []struct {
		name string
		msg  *discordgo.Message
		want bool
	}{
		{
			name: "bot activity invite card",
			msg: &discordgo.Message{
				Author:   &discordgo.User{ID: botID, Bot: true},
				Activity: &discordgo.MessageActivity{Type: 3, PartyID: "p-1"},
			},
			want: true,
		},
		{
			name: "bot launch interaction card",
			msg: &discordgo.Message{
				Author:      &discordgo.User{ID: botID, Bot: true},
				Interaction: &discordgo.MessageInteraction{Name: "launch"},
			},
			want: true,
		},
		{
			name: "bot v10 application interaction metadata card",
			msg: &discordgo.Message{
				Author:              &discordgo.User{ID: botID, Bot: true},
				Application:         &discordgo.MessageApplication{ID: botID},
				InteractionMetadata: &discordgo.MessageInteractionMetadata{ID: "int-1"},
			},
			want: true,
		},
		{
			name: "temporary deferred thinking placeholder is never deleted",
			msg: &discordgo.Message{
				Author:              &discordgo.User{ID: botID, Bot: true},
				Application:         &discordgo.MessageApplication{ID: botID},
				InteractionMetadata: &discordgo.MessageInteractionMetadata{ID: "int-2"},
				Flags:               discordgo.MessageFlagsLoading,
			},
			want: false,
		},
		{
			name: "normal bot embed message is never deleted",
			msg: &discordgo.Message{
				Author:      &discordgo.User{ID: botID, Bot: true},
				Interaction: &discordgo.MessageInteraction{Name: "launch"},
				Embeds:      []*discordgo.MessageEmbed{{Title: "Active Bet"}},
			},
			want: false,
		},
		{
			name: "other bot activity card is ignored",
			msg: &discordgo.Message{
				Author:   &discordgo.User{ID: "other-bot", Bot: true},
				Activity: &discordgo.MessageActivity{Type: 3},
			},
			want: false,
		},
		{
			name: "human message is ignored",
			msg: &discordgo.Message{
				Author:  &discordgo.User{ID: "user-1"},
				Content: "hello",
			},
			want: false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := IsActivityLaunchMessage(botID, tc.msg); got != tc.want {
				t.Fatalf("IsActivityLaunchMessage() = %v, want %v", got, tc.want)
			}
		})
	}
}
