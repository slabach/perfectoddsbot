package economyService

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"math"
	"math/big"
	"perfectOddsBot/models"
	"perfectOddsBot/services/common"
	"perfectOddsBot/services/guildService"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/bwmarrin/discordgo"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	chatDropWindowDuration = 10 * time.Minute
	chatDropTTL            = 2 * time.Minute
	chatDropMinSpeakers    = 2
)

type chatWindowMsg struct {
	UserID string
	At     time.Time
}

type activeChatDrop struct {
	ID          string
	GuildID     string
	ChannelID   string
	MessageID   string
	Mode        string // quick_claim | flash_challenge
	Reward      float64
	RewardLabel string
	MaxClaims   int
	Claimers    []string
	ClaimedMap  map[string]bool
	GuessedMap  map[string]bool
	Prompt      string
	Options     []int
	CorrectIdx  int
	ExpiresAt   time.Time
}

var (
	chatDropMu        sync.Mutex
	chatWindows       = make(map[string][]chatWindowMsg) // channelID -> recent msgs
	chatLastDropAt    = make(map[string]time.Time)       // channelID -> last spawn time
	activeChatDrops   = make(map[string]*activeChatDrop) // dropID -> drop
	activeDropByChan  = make(map[string]string)          // channelID -> active dropID
)

func cryptoRandInt(max int) int {
	if max <= 1 {
		return 0
	}
	n, err := rand.Int(rand.Reader, big.NewInt(int64(max)))
	if err != nil {
		return 0
	}
	return int(n.Int64())
}

func newDropID() string {
	var b [6]byte
	if _, err := rand.Read(b[:]); err == nil {
		return hex.EncodeToString(b[:])
	}
	return strconv.FormatInt(time.Now().UnixNano(), 36)
}

func isChannelOptedIn(guild *models.Guild, channelID string) bool {
	if guild == nil || channelID == "" {
		return false
	}
	for _, id := range guild.ChatDropChannelIDsSlice() {
		if id == channelID {
			return true
		}
	}
	return false
}

// recordChatActivityAndShouldSpawn updates the sliding 10-minute message window for channelID
// and reports whether an active chat drop should spawn right now.
func recordChatActivityAndShouldSpawn(guild *models.Guild, channelID, userDiscordID string, now time.Time) bool {
	if guild == nil || !guild.ChatDropsEnabled || channelID == "" || userDiscordID == "" {
		return false
	}
	if !isChannelOptedIn(guild, channelID) {
		return false
	}

	chatDropMu.Lock()
	defer chatDropMu.Unlock()

	// Do not overlap an active drop in the same channel.
	if dropID, exists := activeDropByChan[channelID]; exists {
		if d, ok := activeChatDrops[dropID]; ok && now.Before(d.ExpiresAt) {
			return false
		}
		delete(activeDropByChan, channelID)
	}

	cutoff := now.Add(-chatDropWindowDuration)
	existing := chatWindows[channelID]
	pruned := make([]chatWindowMsg, 0, len(existing)+1)
	for _, msg := range existing {
		if !msg.At.Before(cutoff) {
			pruned = append(pruned, msg)
		}
	}
	pruned = append(pruned, chatWindowMsg{UserID: userDiscordID, At: now})
	chatWindows[channelID] = pruned

	if lastAt, ok := chatLastDropAt[channelID]; ok && now.Sub(lastAt) < guild.EffectiveChatDropCooldown() {
		return false
	}

	if len(pruned) < guild.EffectiveChatDropThreshold() {
		return false
	}

	speakers := make(map[string]bool, 4)
	for _, msg := range pruned {
		speakers[msg.UserID] = true
	}
	if len(speakers) < chatDropMinSpeakers {
		return false
	}

	// Reset window and stamp cooldown before spawning.
	delete(chatWindows, channelID)
	chatLastDropAt[channelID] = now
	return true
}

func generateFlashChallenge() (prompt string, options []int, correctIdx int) {
	op := cryptoRandInt(3)
	var a, b, answer int
	switch op {
	case 0: // addition
		a = 12 + cryptoRandInt(38)
		b = 11 + cryptoRandInt(39)
		answer = a + b
		prompt = fmt.Sprintf("%d + %d = ?", a, b)
	case 1: // subtraction
		a = 25 + cryptoRandInt(45)
		b = 6 + cryptoRandInt(20)
		answer = a - b
		prompt = fmt.Sprintf("%d - %d = ?", a, b)
	default: // multiplication
		a = 4 + cryptoRandInt(9)
		b = 3 + cryptoRandInt(9)
		answer = a * b
		prompt = fmt.Sprintf("%d × %d = ?", a, b)
	}

	seen := map[int]bool{answer: true}
	vals := []int{answer}
	deltas := []int{-10, -4, -3, -2, -1, 1, 2, 3, 4, 10, 12}
	for len(vals) < 4 {
		cand := answer + deltas[cryptoRandInt(len(deltas))]
		if cand < 1 || seen[cand] {
			cand = answer + len(vals) + 1
		}
		if !seen[cand] {
			seen[cand] = true
			vals = append(vals, cand)
		}
	}

	// Fisher-Yates shuffle with cryptoRandInt
	for idx := len(vals) - 1; idx > 0; idx-- {
		j := cryptoRandInt(idx + 1)
		vals[idx], vals[j] = vals[j], vals[idx]
	}
	for idx, v := range vals {
		if v == answer {
			correctIdx = idx
			break
		}
	}
	return prompt, vals, correctIdx
}

func rollChatDropReward(guild *models.Guild) float64 {
	minR, maxR := guild.EffectiveChatDropRewardRange()
	minInt := int(math.Round(minR))
	maxInt := int(math.Round(maxR))
	if maxInt <= minInt {
		return float64(minInt)
	}
	return float64(minInt + cryptoRandInt(maxInt-minInt+1))
}

func resolveSpawnMode(guild *models.Guild) string {
	mode := guild.EffectiveChatDropMode()
	if mode == models.ChatDropModeMixed {
		if cryptoRandInt(2) == 0 {
			return models.ChatDropModeQuickClaim
		}
		return models.ChatDropModeFlashChallenge
	}
	return mode
}

// ObserveChatMessage tracks channel activity and triggers Opt-In Active Chat Drops when thresholds are met.
func ObserveChatMessage(s *discordgo.Session, db *gorm.DB, guild *models.Guild, channelID, userDiscordID string) {
	if s == nil || db == nil || guild == nil {
		return
	}
	now := time.Now().UTC()
	if !recordChatActivityAndShouldSpawn(guild, channelID, userDiscordID, now) {
		return
	}
	if err := spawnChatDrop(s, guild, channelID, now); err != nil {
		log.Printf("economyService: chat drop spawn warning (guild=%s ch=%s): %v", guild.GuildID, channelID, err)
	}
}

// SpawnTestChatDrop lets admins send an immediate test drop to verify channel permissions & look.
func SpawnTestChatDrop(s *discordgo.Session, guild *models.Guild, channelID string) error {
	if s == nil {
		return errors.New("Discord session unavailable")
	}
	if guild == nil || strings.TrimSpace(channelID) == "" {
		return errors.New("valid channelId is required")
	}
	return spawnChatDrop(s, guild, strings.TrimSpace(channelID), time.Now().UTC())
}

func buildChatDropMessage(guild *models.Guild, drop *activeChatDrop, expired bool) (*discordgo.MessageEmbed, []discordgo.MessageComponent) {
	rewardStr := drop.RewardLabel
	if rewardStr == "" {
		rewardStr = common.FormatCurrency(guild, drop.Reward)
	}
	if drop.Mode == models.ChatDropModeFlashChallenge {
		title := "⚡ Flash Chat Drop!"
		desc := fmt.Sprintf("First person to answer correctly wins **%s**!\n\n> **%s**\n\n⏱️ Expires <t:%d:R> _(1 guess per player)_", rewardStr, drop.Prompt, drop.ExpiresAt.Unix())
		color := 0xf59e0b
		comps := []discordgo.MessageComponent{}

		if len(drop.Claimers) > 0 {
			title = "⚡ Flash Chat Drop — Claimed!"
			desc = fmt.Sprintf("🎉 <@%s> answered **%d** and won **%s**!", drop.Claimers[0], drop.Options[drop.CorrectIdx], rewardStr)
			color = 0x10b981
		} else if expired {
			title = "⚡ Flash Chat Drop — Expired"
			desc = fmt.Sprintf("⏱️ Nobody solved **%s** in time.", drop.Prompt)
			color = 0x64748b
		} else {
			btns := make([]discordgo.MessageComponent, 0, len(drop.Options))
			for idx, val := range drop.Options {
				btns = append(btns, discordgo.Button{
					Label:    strconv.Itoa(val),
					Style:    discordgo.PrimaryButton,
					CustomID: fmt.Sprintf("chatdrop_ans_%s_%d", drop.ID, idx),
				})
			}
			comps = []discordgo.MessageComponent{discordgo.ActionsRow{Components: btns}}
		}
		return &discordgo.MessageEmbed{Title: title, Description: desc, Color: color}, comps
	}

	// Quick-Claim mode
	title := "🎁 Active Chat Drop!"
	color := 0xff7346
	var desc string
	comps := []discordgo.MessageComponent{}

	if len(drop.Claimers) >= drop.MaxClaims {
		mentions := make([]string, 0, len(drop.Claimers))
		for _, uid := range drop.Claimers {
			mentions = append(mentions, fmt.Sprintf("<@%s>", uid))
		}
		title = "🎁 Active Chat Drop — Claimed!"
		desc = fmt.Sprintf("🎉 %s claimed **%s**!", strings.Join(mentions, ", "), rewardStr)
		color = 0x10b981
	} else if expired {
		title = "🎁 Active Chat Drop — Expired"
		if len(drop.Claimers) > 0 {
			mentions := make([]string, 0, len(drop.Claimers))
			for _, uid := range drop.Claimers {
				mentions = append(mentions, fmt.Sprintf("<@%s>", uid))
			}
			desc = fmt.Sprintf("⏱️ Drop ended! Claimed by %s (**%s** each).", strings.Join(mentions, ", "), rewardStr)
		} else {
			desc = "⏱️ This chat drop expired unclaimed."
		}
		color = 0x64748b
	} else {
		slotText := fmt.Sprintf("**%d / %d** claimed", len(drop.Claimers), drop.MaxClaims)
		desc = fmt.Sprintf("First **%d** active member%s to click below wins **%s**!\n%s · Expires <t:%d:R>",
			drop.MaxClaims, func() string {
				if drop.MaxClaims == 1 {
					return ""
				}
				return "s"
			}(), rewardStr, slotText, drop.ExpiresAt.Unix())
		comps = []discordgo.MessageComponent{
			discordgo.ActionsRow{
				Components: []discordgo.MessageComponent{
					discordgo.Button{
						Label:    fmt.Sprintf("Claim %s", rewardStr),
						Style:    discordgo.SuccessButton,
						CustomID: fmt.Sprintf("chatdrop_claim_%s", drop.ID),
						Emoji:    &discordgo.ComponentEmoji{Name: "🎁"},
					},
				},
			},
		}
	}
	return &discordgo.MessageEmbed{Title: title, Description: desc, Color: color}, comps
}

func spawnChatDrop(s *discordgo.Session, guild *models.Guild, channelID string, now time.Time) error {
	mode := resolveSpawnMode(guild)
	reward := rollChatDropReward(guild)
	drop := &activeChatDrop{
		ID:          newDropID(),
		GuildID:     guild.GuildID,
		ChannelID:   channelID,
		Mode:        mode,
		Reward:      reward,
		RewardLabel: common.FormatCurrency(guild, reward),
		MaxClaims:   guild.EffectiveChatDropMaxClaims(),
		ClaimedMap:  make(map[string]bool),
		GuessedMap:  make(map[string]bool),
		ExpiresAt:   now.Add(chatDropTTL),
	}
	if mode == models.ChatDropModeFlashChallenge {
		drop.MaxClaims = 1
		drop.Prompt, drop.Options, drop.CorrectIdx = generateFlashChallenge()
	}

	embed, comps := buildChatDropMessage(guild, drop, false)
	msg, err := s.ChannelMessageSendComplex(channelID, &discordgo.MessageSend{
		Embeds:     []*discordgo.MessageEmbed{embed},
		Components: comps,
	})
	if err != nil {
		return err
	}
	if msg != nil {
		drop.MessageID = msg.ID
	}

	chatDropMu.Lock()
	activeChatDrops[drop.ID] = drop
	activeDropByChan[channelID] = drop.ID
	chatDropMu.Unlock()
	return nil
}

func creditChatDropWinner(db *gorm.DB, guild *models.Guild, userID, username string, reward float64, isFlash bool) error {
	err := db.Transaction(func(tx *gorm.DB) error {
		var u models.User
		res := tx.Where(models.User{DiscordID: userID, GuildID: guild.GuildID}).
			Attrs(models.User{Points: guild.StartingPoints}).
			FirstOrCreate(&u)
		if res.Error != nil {
			return res.Error
		}
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&u, u.ID).Error; err != nil {
			return err
		}
		if username != "" {
			u.Username = &username
		}
		u.Points += reward
		return tx.Save(&u).Error
	})
	if err == nil {
		RecordQuestEvent(db, guild.GuildID, userID, models.QuestEventChatDropClaimed, 1)
		if isFlash {
			RecordQuestEvent(db, guild.GuildID, userID, models.QuestEventChatDropFlashWon, 1)
		}
	}
	return err
}

// HandleChatDropInteraction processes Claim & Flash-Challenge clicks on active chat drops.
func HandleChatDropInteraction(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB, customID string) error {
	if i.Member == nil || i.Member.User == nil {
		return nil
	}
	userID := i.Member.User.ID
	username := common.GetUsernameFromUser(i.Member.User)

	guild, err := guildService.GetGuildInfo(s, db, i.GuildID, i.ChannelID)
	if err != nil {
		return err
	}

	now := time.Now().UTC()

	var dropID string
	isFlash := false
	choiceIdx := -1
	if strings.HasPrefix(customID, "chatdrop_claim_") {
		dropID = strings.TrimPrefix(customID, "chatdrop_claim_")
	} else if strings.HasPrefix(customID, "chatdrop_ans_") {
		isFlash = true
		rest := strings.TrimPrefix(customID, "chatdrop_ans_")
		parts := strings.Split(rest, "_")
		if len(parts) != 2 {
			return nil
		}
		dropID = parts[0]
		idx, convErr := strconv.Atoi(parts[1])
		if convErr != nil {
			return nil
		}
		choiceIdx = idx
	} else {
		return nil
	}

	respondEphemeral := func(msg string) error {
		return s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseChannelMessageWithSource,
			Data: &discordgo.InteractionResponseData{
				Content: msg,
				Flags:   discordgo.MessageFlagsEphemeral,
			},
		})
	}

	chatDropMu.Lock()
	drop, ok := activeChatDrops[dropID]
	if !ok || now.After(drop.ExpiresAt) || len(drop.Claimers) >= drop.MaxClaims {
		chatDropMu.Unlock()
		return respondEphemeral("⏱️ This chat drop has already ended!")
	}
	if drop.ClaimedMap[userID] {
		chatDropMu.Unlock()
		return respondEphemeral("You already claimed this drop!")
	}
	if isFlash {
		if drop.GuessedMap[userID] {
			chatDropMu.Unlock()
			return respondEphemeral("You already used your guess on this flash drop!")
		}
		drop.GuessedMap[userID] = true
		if choiceIdx != drop.CorrectIdx {
			chatDropMu.Unlock()
			return respondEphemeral("❌ Wrong answer! Someone else can still steal it.")
		}
	}

	drop.ClaimedMap[userID] = true
	drop.Claimers = append(drop.Claimers, userID)
	reward := drop.Reward
	completed := len(drop.Claimers) >= drop.MaxClaims
	channelID := drop.ChannelID
	messageID := drop.MessageID
	embed, comps := buildChatDropMessage(guild, drop, false)
	dropIsFlash := isFlash || drop.Mode == models.ChatDropModeFlashChallenge
	if completed {
		delete(activeChatDrops, drop.ID)
		if cur, has := activeDropByChan[channelID]; has && cur == drop.ID {
			delete(activeDropByChan, channelID)
		}
	}
	chatDropMu.Unlock()

	if err := creditChatDropWinner(db, guild, userID, username, reward, dropIsFlash); err != nil {
		return err
	}

	if err := respondEphemeral(fmt.Sprintf("🎉 You claimed **%s** from the chat drop!", common.FormatCurrency(guild, reward))); err != nil {
		return err
	}

	if s != nil && channelID != "" && messageID != "" {
		if comps == nil {
			comps = []discordgo.MessageComponent{}
		}
		_, _ = s.ChannelMessageEditComplex(&discordgo.MessageEdit{
			ID:         messageID,
			Channel:    channelID,
			Embeds:     &[]*discordgo.MessageEmbed{embed},
			Components: &comps,
		})
	}
	return nil
}

// ExpireStaleChatDrops cleans up unclaimed/expired chat drops and disables their buttons.
func ExpireStaleChatDrops(s *discordgo.Session) {
	now := time.Now().UTC()
	var expiredList []*activeChatDrop

	chatDropMu.Lock()
	for id, d := range activeChatDrops {
		if !now.Before(d.ExpiresAt) {
			expiredList = append(expiredList, d)
			delete(activeChatDrops, id)
			if cur, has := activeDropByChan[d.ChannelID]; has && cur == id {
				delete(activeDropByChan, d.ChannelID)
			}
		}
	}
	chatDropMu.Unlock()

	if s == nil {
		return
	}
	for _, d := range expiredList {
		if d.ChannelID != "" && d.MessageID != "" {
			embed, _ := buildChatDropMessage(nil, d, true)
			emptyComps := []discordgo.MessageComponent{}
			_, _ = s.ChannelMessageEditComplex(&discordgo.MessageEdit{
				ID:         d.MessageID,
				Channel:    d.ChannelID,
				Embeds:     &[]*discordgo.MessageEmbed{embed},
				Components: &emptyComps,
			})
		}
	}
}
