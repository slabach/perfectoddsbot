package cardService

import (
	"errors"
	"perfectOddsBot/models"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/bwmarrin/discordgo"
)

type sentCardMsg struct {
	ChannelID string
	Content   string
	Embeds    []*discordgo.MessageEmbed
}

type mockCardPoster struct {
	channels           map[string]*discordgo.Channel
	channelErrs        map[string]error
	unarchiveErr       error
	activeThreads      []*discordgo.Channel
	activeThreadsErr   error
	createdThread      *discordgo.Channel
	createThreadErr    error
	createThreadCalls  int
	sendErrByChannel   map[string]error
	sent               []sentCardMsg
	sendAttempts       []string
}

func (m *mockCardPoster) Channel(channelID string) (*discordgo.Channel, error) {
	if err, ok := m.channelErrs[channelID]; ok {
		return nil, err
	}
	if ch, ok := m.channels[channelID]; ok {
		return ch, nil
	}
	return nil, errors.New("not found")
}

func (m *mockCardPoster) ChannelEditComplex(channelID string, data *discordgo.ChannelEdit) (*discordgo.Channel, error) {
	if m.unarchiveErr != nil {
		return nil, m.unarchiveErr
	}
	ch := m.channels[channelID]
	if ch != nil && ch.ThreadMetadata != nil && data.Archived != nil {
		ch.ThreadMetadata.Archived = *data.Archived
	}
	return ch, nil
}

func (m *mockCardPoster) GuildThreadsActive(guildID string) (*discordgo.ThreadsList, error) {
	if m.activeThreadsErr != nil {
		return nil, m.activeThreadsErr
	}
	return &discordgo.ThreadsList{Threads: m.activeThreads}, nil
}

func (m *mockCardPoster) ThreadStartComplex(channelID string, data *discordgo.ThreadStart) (*discordgo.Channel, error) {
	m.createThreadCalls++
	if m.createThreadErr != nil {
		return nil, m.createThreadErr
	}
	return m.createdThread, nil
}

func (m *mockCardPoster) ChannelMessageSendComplex(channelID string, data *discordgo.MessageSend) (*discordgo.Message, error) {
	m.sendAttempts = append(m.sendAttempts, channelID)
	if err, ok := m.sendErrByChannel[channelID]; ok && err != nil {
		return nil, err
	}
	m.sent = append(m.sent, sentCardMsg{
		ChannelID: channelID,
		Content:   data.Content,
		Embeds:    data.Embeds,
	})
	return &discordgo.Message{ID: "msg-1"}, nil
}

func TestPostCardMessage_RoutingAndStrictNoBetChannelFallback(t *testing.T) {
	embed := &discordgo.MessageEmbed{Title: "🎴 Card Drawn"}

	t.Run("Uses configured CardChannelID directly without touching BetChannelID", func(t *testing.T) {
		poster := &mockCardPoster{}
		guild := &models.Guild{
			GuildID:       "g1",
			BetChannelID:  "bet-ch",
			CardChannelID: "card-ch",
		}
		posted, warn := postCardMessageWithPoster(poster, nil, guild, "", embed)
		if !posted || warn != "" {
			t.Fatalf("expected posted=true, warn='', got posted=%v warn=%q", posted, warn)
		}
		if len(poster.sent) != 1 || poster.sent[0].ChannelID != "card-ch" {
			t.Fatalf("expected post to card-ch, got %+v", poster.sent)
		}
		if poster.createThreadCalls != 0 {
			t.Fatalf("expected 0 thread creations when CardChannelID is set")
		}
	})

	t.Run("Creates public thread off BetChannelID and persists CardThreadID", func(t *testing.T) {
		db, mock, err := newMockDB()
		if err != nil {
			t.Fatalf("newMockDB: %v", err)
		}
		defer func() {
			sqlDB, _ := db.DB()
			_ = sqlDB.Close()
		}()

		mock.ExpectBegin()
		mock.ExpectExec("UPDATE `guilds` SET `card_thread_id`=\\?").
			WithArgs("thread-new", sqlmock.AnyArg(), uint(42)).
			WillReturnResult(sqlmock.NewResult(0, 1))
		mock.ExpectCommit()

		poster := &mockCardPoster{
			createdThread: &discordgo.Channel{
				ID:       "thread-new",
				Name:     DefaultCardThreadName,
				ParentID: "bet-ch",
			},
		}
		guild := &models.Guild{
			ID:           42,
			GuildID:      "g2",
			BetChannelID: "bet-ch",
		}

		posted, warn := postCardMessageWithPoster(poster, db, guild, "", embed)
		if !posted || warn != "" {
			t.Fatalf("expected posted=true, warn='', got posted=%v warn=%q", posted, warn)
		}
		if guild.CardThreadID != "thread-new" {
			t.Fatalf("expected guild.CardThreadID='thread-new', got %q", guild.CardThreadID)
		}
		if len(poster.sent) != 1 || poster.sent[0].ChannelID != "thread-new" {
			t.Fatalf("expected message sent to thread-new, got %+v", poster.sent)
		}
		for _, ch := range poster.sendAttempts {
			if ch == "bet-ch" {
				t.Fatalf("forbidden fallback post directly to BetChannelID")
			}
		}
	})

	t.Run("Reuses and unarchives existing CardThreadID", func(t *testing.T) {
		poster := &mockCardPoster{
			channels: map[string]*discordgo.Channel{
				"thread-existing": {
					ID:       "thread-existing",
					Name:     DefaultCardThreadName,
					ParentID: "bet-ch",
					ThreadMetadata: &discordgo.ThreadMetadata{
						Archived: true,
					},
				},
			},
		}
		guild := &models.Guild{
			GuildID:      "g3",
			BetChannelID: "bet-ch",
			CardThreadID: "thread-existing",
		}
		posted, warn := postCardMessageWithPoster(poster, nil, guild, "", embed)
		if !posted || warn != "" {
			t.Fatalf("expected posted=true, warn='', got posted=%v warn=%q", posted, warn)
		}
		if poster.channels["thread-existing"].ThreadMetadata.Archived {
			t.Fatalf("expected thread to be unarchived")
		}
		if len(poster.sent) != 1 || poster.sent[0].ChannelID != "thread-existing" {
			t.Fatalf("expected reuse of thread-existing, got %+v", poster.sent)
		}
	})

	t.Run("Discovers active thread when CardThreadID is empty or from old BetChannel", func(t *testing.T) {
		poster := &mockCardPoster{
			channels: map[string]*discordgo.Channel{
				"old-thread": {
					ID:       "old-thread",
					Name:     DefaultCardThreadName,
					ParentID: "old-bet-ch",
				},
			},
			activeThreads: []*discordgo.Channel{
				{
					ID:       "found-thread",
					Name:     DefaultCardThreadName,
					ParentID: "new-bet-ch",
				},
			},
		}
		guild := &models.Guild{
			GuildID:      "g4",
			BetChannelID: "new-bet-ch",
			CardThreadID: "old-thread",
		}
		posted, warn := postCardMessageWithPoster(poster, nil, guild, "", embed)
		if !posted || warn != "" {
			t.Fatalf("expected posted=true, warn='', got posted=%v warn=%q", posted, warn)
		}
		if guild.CardThreadID != "found-thread" {
			t.Fatalf("expected CardThreadID updated to found-thread, got %q", guild.CardThreadID)
		}
		if len(poster.sent) != 1 || poster.sent[0].ChannelID != "found-thread" {
			t.Fatalf("expected post to found-thread, got %+v", poster.sent)
		}
	})

	t.Run("NEVER falls back to BetChannelID when thread creation fails", func(t *testing.T) {
		poster := &mockCardPoster{
			createThreadErr: errors.New("missing Create Public Threads permission"),
		}
		guild := &models.Guild{
			GuildID:      "g5",
			BetChannelID: "bet-ch",
		}
		posted, warn := postCardMessageWithPoster(poster, nil, guild, "", embed)
		if posted {
			t.Fatalf("expected posted=false when thread creation fails")
		}
		if warn == "" {
			t.Fatalf("expected non-empty warning when thread creation fails")
		}
		if len(poster.sent) != 0 || len(poster.sendAttempts) != 0 {
			t.Fatalf("must NEVER post to BetChannelID when thread creation fails; attempts=%+v", poster.sendAttempts)
		}
	})

	t.Run("Skips quietly when neither CardChannelID nor BetChannelID is set", func(t *testing.T) {
		poster := &mockCardPoster{}
		guild := &models.Guild{GuildID: "g6"}
		posted, warn := postCardMessageWithPoster(poster, nil, guild, "", embed)
		if posted || warn != "" || len(poster.sent) != 0 {
			t.Fatalf("expected silent skip with no sends, got posted=%v warn=%q sent=%d", posted, warn, len(poster.sent))
		}
	})
}
