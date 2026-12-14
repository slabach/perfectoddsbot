package watchlistService

import (
	"crypto/rand"
	"errors"
	"fmt"
	"math/big"
	"perfectOddsBot/models"
	"perfectOddsBot/services/common"
	"perfectOddsBot/services/economyService"
	"strconv"
	"strings"
	"time"

	"github.com/bwmarrin/discordgo"
	"gorm.io/gorm"
)

type PollResolution struct {
	WinnerOption *models.WatchlistPollOption
	WinnerVotes  int
	WasTie       bool
	TiedLabels   []string
	TotalVotes   int
}

type VoteToggleResult struct {
	Added         bool
	Switched      bool
	PointsAwarded float64
}

// SampleUniformWithoutReplacement picks up to count items uniformly without replacement using crypto/rand.
func SampleUniformWithoutReplacement(items []models.WatchlistItem, count int) []models.WatchlistItem {
	if len(items) == 0 || count <= 0 {
		return nil
	}
	copied := make([]models.WatchlistItem, len(items))
	copy(copied, items)

	// Fisher-Yates shuffle with crypto/rand
	for i := len(copied) - 1; i > 0; i-- {
		nBig, err := rand.Int(rand.Reader, big.NewInt(int64(i+1)))
		if err != nil {
			continue
		}
		j := int(nBig.Int64())
		copied[i], copied[j] = copied[j], copied[i]
	}

	if count > len(copied) {
		count = len(copied)
	}
	return copied[:count]
}

// ResolvePollWinner determines the winning option from vote counts, breaking ties fairly via crypto/rand.
func ResolvePollWinner(options []models.WatchlistPollOption, voteCounts map[uint]int) PollResolution {
	res := PollResolution{}
	if len(options) == 0 {
		return res
	}

	maxVotes := 0
	for _, opt := range options {
		c := voteCounts[opt.ID]
		res.TotalVotes += c
		if c > maxVotes {
			maxVotes = c
		}
	}
	if maxVotes == 0 {
		return res
	}

	var leaders []models.WatchlistPollOption
	for _, opt := range options {
		if voteCounts[opt.ID] == maxVotes {
			leaders = append(leaders, opt)
			res.TiedLabels = append(res.TiedLabels, opt.Label)
		}
	}

	res.WinnerVotes = maxVotes
	if len(leaders) == 1 {
		winner := leaders[0]
		res.WinnerOption = &winner
		res.TiedLabels = nil
		return res
	}

	res.WasTie = true
	idx := 0
	if nBig, err := rand.Int(rand.Reader, big.NewInt(int64(len(leaders)))); err == nil {
		idx = int(nBig.Int64())
	}
	winner := leaders[idx]
	res.WinnerOption = &winner
	return res
}

func AwardPollVotePoints(db *gorm.DB, guild *models.Guild, pollID uint, listID uint, userID string, username string) float64 {
	if db == nil || guild == nil || guild.WatchlistRewardVote <= 0 {
		return 0
	}

	marker := fmt.Sprintf("poll:%d", pollID)
	var prior int64
	db.Model(&models.WatchlistActivity{}).
		Where("guild_id = ? AND actor_discord_id = ? AND category = ? AND action = ? AND details = ?",
			guild.GuildID, userID, models.ActivityCategoryPoll, "vote_reward", marker).
		Count(&prior)
	if prior > 0 {
		return 0
	}

	var user models.User
	result := db.FirstOrCreate(&user, models.User{DiscordID: userID, GuildID: guild.GuildID})
	if result.Error != nil {
		return 0
	}
	if result.RowsAffected == 1 {
		user.Points = guild.StartingPoints
	}
	if username != "" {
		user.Username = &username
	}
	user.Points += guild.WatchlistRewardVote
	if err := db.Save(&user).Error; err != nil {
		return 0
	}

	LogActivity(db, guild.GuildID, &listID, userID, username, models.ActivityCategoryPoll, "vote_reward", "", marker)
	return guild.WatchlistRewardVote
}

// TogglePollVote handles single-vote switching/unvoting and multi-vote toggling, awarding fair first-vote points once per poll.
func TogglePollVote(db *gorm.DB, guild *models.Guild, poll *models.WatchlistPoll, optionID uint, userID string, username string) (*VoteToggleResult, error) {
	if poll == nil {
		return nil, errors.New("poll is required")
	}
	if poll.Closed {
		return nil, errors.New("this poll is already closed")
	}
	if poll.ExpiresAt != nil && time.Now().UTC().After(*poll.ExpiresAt) {
		return nil, errors.New("this poll has expired")
	}

	// Confirm option belongs to poll
	var opt models.WatchlistPollOption
	if err := db.Where("id = ? AND poll_id = ?", optionID, poll.ID).First(&opt).Error; err != nil {
		return nil, errors.New("invalid poll option")
	}

	res := &VoteToggleResult{}

	var existingSame models.WatchlistPollVote
	err := db.Where("poll_id = ? AND option_id = ? AND user_discord_id = ?", poll.ID, optionID, userID).First(&existingSame).Error
	if err == nil {
		// Unvote same option
		if delErr := db.Unscoped().Delete(&existingSame).Error; delErr != nil {
			return nil, delErr
		}
		res.Added = false
		return res, nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}

	if !poll.MultiVote {
		delRes := db.Unscoped().Where("poll_id = ? AND user_discord_id = ?", poll.ID, userID).Delete(&models.WatchlistPollVote{})
		if delRes.Error != nil {
			return nil, delRes.Error
		}
		if delRes.RowsAffected > 0 {
			res.Switched = true
		}
	}

	vote := models.WatchlistPollVote{
		PollID:        poll.ID,
		OptionID:      optionID,
		UserDiscordID: userID,
	}
	if err := db.Create(&vote).Error; err != nil {
		return nil, err
	}
	res.Added = true
	res.PointsAwarded = AwardPollVotePoints(db, guild, poll.ID, poll.ListID, userID, username)
	if !res.Switched && guild != nil {
		economyService.RecordQuestEvent(db, guild.GuildID, userID, models.QuestEventWatchlistPollVoted, 1)
	}
	return res, nil
}

func getPollVoteCounts(db *gorm.DB, pollID uint) (map[uint]int, int) {
	var votes []models.WatchlistPollVote
	db.Where("poll_id = ?", pollID).Find(&votes)

	counts := make(map[uint]int)
	uniqueVoters := make(map[string]bool)
	for _, v := range votes {
		counts[v.OptionID]++
		uniqueVoters[v.UserDiscordID] = true
	}
	return counts, len(uniqueVoters)
}

func renderProgressBar(votes int, totalVotes int) string {
	const width = 10
	if totalVotes <= 0 || votes <= 0 {
		return strings.Repeat("░", width) + " 0%"
	}
	pct := (votes * 100) / totalVotes
	filled := (votes * width) / totalVotes
	if filled == 0 && votes > 0 {
		filled = 1
	}
	if filled > width {
		filled = width
	}
	return strings.Repeat("█", filled) + strings.Repeat("░", width-filled) + fmt.Sprintf(" %d%%", pct)
}

func numberEmoji(idx int) string {
	emojis := []string{"1️⃣", "2️⃣", "3️⃣", "4️⃣", "5️⃣", "6️⃣", "7️⃣", "8️⃣", "9️⃣", "🔟"}
	if idx >= 0 && idx < len(emojis) {
		return emojis[idx]
	}
	return "•"
}

func BuildPollEmbed(poll *models.WatchlistPoll, listName string, counts map[uint]int, uniqueVoters int, resolution *PollResolution) *discordgo.MessageEmbed {
	totalVotes := 0
	for _, c := range counts {
		totalVotes += c
	}

	var lines []string
	for idx, opt := range poll.Options {
		c := counts[opt.ID]
		prefix := numberEmoji(idx)
		if poll.IsQuickCheck {
			if idx == 0 {
				prefix = "👍"
			} else {
				prefix = "👎"
			}
		}
		winnerMark := ""
		if resolution != nil && resolution.WinnerOption != nil && resolution.WinnerOption.ID == opt.ID {
			winnerMark = " 🏆"
		}
		lines = append(lines, fmt.Sprintf("%s **%s**%s\n`%s` (**%d**)", prefix, opt.Label, winnerMark, renderProgressBar(c, totalVotes), c))
	}

	metaParts := []string{listName}
	if poll.MultiVote {
		metaParts = append(metaParts, "Multi-vote enabled")
	} else {
		metaParts = append(metaParts, "Single vote")
	}
	metaParts = append(metaParts, fmt.Sprintf("%d voter(s) • %d vote(s)", uniqueVoters, totalVotes))

	color := ColorPerfectFallOrange
	titlePrefix := "📊 Poll: "
	if poll.IsQuickCheck {
		titlePrefix = "⚡ Quick Check: "
	}
	if poll.Closed {
		color = ColorPerfectFallWin
		titlePrefix = "🔒 Closed Poll: "
	}

	fields := []*discordgo.MessageEmbedField{}
	if !poll.Closed && poll.ExpiresAt != nil {
		fields = append(fields, &discordgo.MessageEmbedField{
			Name:   "Closes",
			Value:  fmt.Sprintf("<t:%d:R> (<t:%d:f>)", poll.ExpiresAt.Unix(), poll.ExpiresAt.Unix()),
			Inline: false,
		})
	}
	if resolution != nil {
		if resolution.WinnerOption == nil {
			fields = append(fields, &discordgo.MessageEmbedField{
				Name:   "Result",
				Value:  "No votes were cast.",
				Inline: false,
			})
		} else {
			resultText := fmt.Sprintf("🏆 **%s** (%d vote(s))", resolution.WinnerOption.Label, resolution.WinnerVotes)
			if resolution.WasTie {
				resultText += fmt.Sprintf("\n⚖️ *Fair tie-breaker spin between: %s*", strings.Join(resolution.TiedLabels, ", "))
			}
			fields = append(fields, &discordgo.MessageEmbedField{
				Name:   "Winner",
				Value:  resultText,
				Inline: false,
			})
		}
	}

	return &discordgo.MessageEmbed{
		Title:       titlePrefix + poll.Title,
		Description: strings.Join(lines, "\n\n"),
		Color:       color,
		Fields:      fields,
		Footer: &discordgo.MessageEmbedFooter{
			Text: strings.Join(metaParts, " • "),
		},
	}
}

func BuildPollComponents(poll *models.WatchlistPoll, resolution *PollResolution) []discordgo.MessageComponent {
	if poll.Closed {
		if resolution != nil && resolution.WinnerOption != nil && resolution.WinnerOption.WatchlistItemID != nil && !poll.IsQuickCheck {
			itemID := *resolution.WinnerOption.WatchlistItemID
			return []discordgo.MessageComponent{
				discordgo.ActionsRow{
					Components: []discordgo.MessageComponent{
						discordgo.Button{
							Label:    "Set Winner as Now Watching (Admin)",
							Style:    discordgo.SuccessButton,
							CustomID: fmt.Sprintf("wl_poll_select_%d_%d", poll.ID, itemID),
							Emoji:    &discordgo.ComponentEmoji{Name: "🍿"},
						},
						discordgo.Button{
							Label:    "Rate Winner",
							Style:    discordgo.PrimaryButton,
							CustomID: fmt.Sprintf("wl_rate_btn_%d", itemID),
							Emoji:    &discordgo.ComponentEmoji{Name: "⭐"},
						},
					},
				},
			}
		}
		return []discordgo.MessageComponent{}
	}

	var rows []discordgo.MessageComponent
	var currentRow []discordgo.MessageComponent

	for idx, opt := range poll.Options {
		label := truncate(opt.Label, 70)
		style := discordgo.SecondaryButton
		var emoji *discordgo.ComponentEmoji

		if poll.IsQuickCheck {
			if idx == 0 {
				style = discordgo.SuccessButton
				emoji = &discordgo.ComponentEmoji{Name: "👍"}
			} else {
				style = discordgo.DangerButton
				emoji = &discordgo.ComponentEmoji{Name: "👎"}
			}
		} else {
			label = fmt.Sprintf("%d. %s", idx+1, truncate(opt.Label, 65))
		}

		currentRow = append(currentRow, discordgo.Button{
			Label:    label,
			Style:    style,
			CustomID: fmt.Sprintf("wl_poll_vote_%d_%d", poll.ID, opt.ID),
			Emoji:    emoji,
		})
		if len(currentRow) == 5 {
			rows = append(rows, discordgo.ActionsRow{Components: currentRow})
			currentRow = nil
		}
	}
	if len(currentRow) > 0 {
		rows = append(rows, discordgo.ActionsRow{Components: currentRow})
	}

	rows = append(rows, discordgo.ActionsRow{
		Components: []discordgo.MessageComponent{
			discordgo.Button{
				Label:    "Close Poll (Admin)",
				Style:    discordgo.DangerButton,
				CustomID: fmt.Sprintf("wl_poll_close_%d", poll.ID),
				Emoji:    &discordgo.ComponentEmoji{Name: "🔒"},
			},
		},
	})

	return rows
}

func ClosePoll(s *discordgo.Session, db *gorm.DB, poll *models.WatchlistPoll, actorID string, actorName string, autoClosed bool) (*PollResolution, error) {
	if poll == nil {
		return nil, errors.New("poll is required")
	}
	if err := db.Preload("Options").First(poll, poll.ID).Error; err != nil {
		return nil, err
	}
	if poll.Closed {
		return nil, errors.New("poll is already closed")
	}

	counts, uniqueVoters := getPollVoteCounts(db, poll.ID)
	res := ResolvePollWinner(poll.Options, counts)

	updates := map[string]interface{}{
		"closed": true,
	}
	if res.WinnerOption != nil && res.WinnerOption.WatchlistItemID != nil {
		updates["winner_item_id"] = *res.WinnerOption.WatchlistItemID
		poll.WinnerItemID = res.WinnerOption.WatchlistItemID
	}
	claim := db.Model(&models.WatchlistPoll{}).
		Where("id = ? AND closed = ?", poll.ID, false).
		Updates(updates)
	if claim.Error != nil {
		return nil, claim.Error
	}
	if claim.RowsAffected == 0 {
		return nil, errors.New("poll is already closed")
	}
	poll.Closed = true

	listName := "Watchlist"
	var list models.WatchlistList
	if err := db.First(&list, poll.ListID).Error; err == nil {
		listName = list.Name
	}

	winnerLabel := "No votes"
	if res.WinnerOption != nil {
		winnerLabel = res.WinnerOption.Label
	}
	action := "close_poll"
	if autoClosed {
		action = "auto_close_poll"
	}
	LogActivity(db, poll.GuildID, &poll.ListID, actorID, actorName, models.ActivityCategoryPoll, action, winnerLabel,
		fmt.Sprintf("Poll '%s' closed (%d votes, tie=%v)", poll.Title, res.TotalVotes, res.WasTie))

	if s != nil && poll.ChannelID != "" && poll.MessageID != "" {
		embed := BuildPollEmbed(poll, listName, counts, uniqueVoters, &res)
		components := BuildPollComponents(poll, &res)
		_, _ = s.ChannelMessageEditComplex(&discordgo.MessageEdit{
			ID:         poll.MessageID,
			Channel:    poll.ChannelID,
			Embeds:     &[]*discordgo.MessageEmbed{embed},
			Components: &components,
		})
	}

	return &res, nil
}

func handlePoll(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB, guild *models.Guild, opts []*discordgo.ApplicationCommandInteractionDataOption) {
	if !common.IsAdmin(s, i) {
		respondEphemeral(s, i, "Only server admins can create watchlist polls.")
		return
	}

	m := optionMap(opts)
	userID, username := interactionUser(i)

	list, err := ResolveTargetList(db, guild, userID, getStringOpt(m, "list"))
	if err != nil {
		respondEphemeral(s, i, err.Error())
		return
	}
	if list.IsPersonal {
		respondEphemeral(s, i, "Polls can only be created on server watchlists.")
		return
	}

	multiVote := false
	if v, ok := getBoolOpt(m, "multi-vote"); ok {
		multiVote = v
	}

	var expiresAt *time.Time
	if mins, ok := getIntOpt(m, "duration-minutes"); ok && mins > 0 {
		t := time.Now().UTC().Add(time.Duration(mins) * time.Minute)
		expiresAt = &t
	}

	itemArg := getStringOpt(m, "item")
	customTitle := getStringOpt(m, "title")

	var poll models.WatchlistPoll
	if itemArg != "" {
		// Quick ✓/❌ interest check on a single title
		item, findErr := lookupListItem(db, list.ID, itemArg)
		if findErr != nil {
			respondEphemeral(s, i, findErr.Error())
			return
		}
		pollTitle := item.Title
		if item.ReleaseYear > 0 {
			pollTitle = fmt.Sprintf("%s (%d)", item.Title, item.ReleaseYear)
		}
		if customTitle != "" {
			pollTitle = customTitle
		}
		itemID := item.ID
		poll = models.WatchlistPoll{
			ListID:           list.ID,
			GuildID:          guild.GuildID,
			ChannelID:        i.ChannelID,
			Title:            pollTitle,
			CreatedByDiscord: userID,
			IsQuickCheck:     true,
			MultiVote:        false,
			ExpiresAt:        expiresAt,
			Options: []models.WatchlistPollOption{
				{WatchlistItemID: &itemID, Label: "Watch It"},
				{WatchlistItemID: nil, Label: "Skip"},
			},
		}
	} else {
		count := 5
		if v, ok := getIntOpt(m, "count"); ok {
			if v < 2 {
				v = 2
			}
			if v > 10 {
				v = 10
			}
			count = v
		}

		var candidates []models.WatchlistItem
		db.Where("list_id = ? AND status = ?", list.ID, models.WatchlistStatusUnwatched).Order("id ASC").Find(&candidates)
		if len(candidates) < 2 {
			respondEphemeral(s, i, fmt.Sprintf("**%s** needs at least 2 unwatched entries to start a multi-option poll (or pass `item:` for a quick ✓/❌ check).", list.Name))
			return
		}

		picked := SampleUniformWithoutReplacement(candidates, count)
		pollOptions := make([]models.WatchlistPollOption, 0, len(picked))
		for idx := range picked {
			it := picked[idx]
			idCopy := it.ID
			label := it.Title
			if it.ReleaseYear > 0 {
				label = fmt.Sprintf("%s (%d)", it.Title, it.ReleaseYear)
			}
			pollOptions = append(pollOptions, models.WatchlistPollOption{
				WatchlistItemID: &idCopy,
				Label:           truncate(label, 120),
			})
		}

		pollTitle := fmt.Sprintf("What should we watch from %s?", list.Name)
		if customTitle != "" {
			pollTitle = customTitle
		}

		poll = models.WatchlistPoll{
			ListID:           list.ID,
			GuildID:          guild.GuildID,
			ChannelID:        i.ChannelID,
			Title:            pollTitle,
			CreatedByDiscord: userID,
			IsQuickCheck:     false,
			MultiVote:        multiVote,
			ExpiresAt:        expiresAt,
			Options:          pollOptions,
		}
	}

	if err := db.Create(&poll).Error; err != nil {
		common.SendError(s, i, err, db)
		return
	}

	counts := make(map[uint]int)
	embed := BuildPollEmbed(&poll, list.Name, counts, 0, nil)
	components := BuildPollComponents(&poll, nil)

	if err := respondWithEmbed(s, i, embed, components, false); err != nil {
		common.SendError(s, i, err, db)
		return
	}

	if msg, err := s.InteractionResponse(i.Interaction); err == nil && msg != nil {
		poll.MessageID = msg.ID
		poll.ChannelID = msg.ChannelID
		db.Model(&poll).Updates(map[string]interface{}{"message_id": msg.ID, "channel_id": msg.ChannelID})
	}

	LogActivity(db, guild.GuildID, &list.ID, userID, username, models.ActivityCategoryPoll, "create_poll", poll.Title,
		fmt.Sprintf("%d options (quick=%v multi=%v)", len(poll.Options), poll.IsQuickCheck, poll.MultiVote))
}

func handlePollVoteButton(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB, customID string) error {
	// Format: wl_poll_vote_<pollID>_<optionID>
	parts := strings.Split(strings.TrimPrefix(customID, "wl_poll_vote_"), "_")
	if len(parts) != 2 {
		return nil
	}
	pollID, err := strconv.ParseUint(parts[0], 10, 64)
	if err != nil {
		return nil
	}
	optionID, err := strconv.ParseUint(parts[1], 10, 64)
	if err != nil {
		return nil
	}

	var poll models.WatchlistPoll
	if err := db.Preload("Options").First(&poll, pollID).Error; err != nil {
		respondEphemeral(s, i, "Poll not found.")
		return nil
	}

	var guild models.Guild
	db.Where("guild_id = ?", poll.GuildID).First(&guild)

	userID, username := interactionUser(i)
	voteRes, err := TogglePollVote(db, &guild, &poll, uint(optionID), userID, username)
	if err != nil {
		respondEphemeral(s, i, err.Error())
		return nil
	}

	listName := "Watchlist"
	var list models.WatchlistList
	if err := db.First(&list, poll.ListID).Error; err == nil {
		listName = list.Name
	}

	counts, uniqueVoters := getPollVoteCounts(db, poll.ID)
	embed := BuildPollEmbed(&poll, listName, counts, uniqueVoters, nil)
	components := BuildPollComponents(&poll, nil)

	if err := updateComponentWithEmbed(s, i, embed, components, ""); err != nil {
		return err
	}

	if voteRes.PointsAwarded > 0 {
		_, _ = s.FollowupMessageCreate(i.Interaction, true, &discordgo.WebhookParams{
			Content: fmt.Sprintf("🗳️ Vote recorded! You earned **+%.0f** participation points.", voteRes.PointsAwarded),
			Flags:   discordgo.MessageFlagsEphemeral,
		})
	}
	return nil
}

func handlePollCloseButton(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB, customID string) error {
	if !common.IsAdmin(s, i) {
		respondEphemeral(s, i, "Only server admins can close polls.")
		return nil
	}

	pollID, err := strconv.ParseUint(strings.TrimPrefix(customID, "wl_poll_close_"), 10, 64)
	if err != nil {
		return nil
	}

	var poll models.WatchlistPoll
	if err := db.Preload("Options").First(&poll, pollID).Error; err != nil {
		respondEphemeral(s, i, "Poll not found.")
		return nil
	}

	userID, username := interactionUser(i)
	// Pass nil session to ClosePoll so we update the interaction message directly in one response.
	res, err := ClosePoll(nil, db, &poll, userID, username, false)
	if err != nil {
		respondEphemeral(s, i, err.Error())
		return nil
	}

	listName := "Watchlist"
	var list models.WatchlistList
	if err := db.First(&list, poll.ListID).Error; err == nil {
		listName = list.Name
	}

	counts, uniqueVoters := getPollVoteCounts(db, poll.ID)
	embed := BuildPollEmbed(&poll, listName, counts, uniqueVoters, res)
	components := BuildPollComponents(&poll, res)
	return updateComponentWithEmbed(s, i, embed, components, "")
}

func handlePollSelectWinnerButton(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB, customID string) error {
	if !common.IsAdmin(s, i) {
		respondEphemeral(s, i, "Only server admins can set the poll winner as Now Watching.")
		return nil
	}

	parts := strings.Split(strings.TrimPrefix(customID, "wl_poll_select_"), "_")
	if len(parts) != 2 {
		return nil
	}
	itemID, err := strconv.ParseUint(parts[1], 10, 64)
	if err != nil {
		return nil
	}

	var item models.WatchlistItem
	if err := db.Preload("List").Where("id = ? AND guild_id = ?", itemID, i.GuildID).First(&item).Error; err != nil {
		respondEphemeral(s, i, "Winning title no longer exists.")
		return nil
	}
	if item.Status == models.WatchlistStatusWatching {
		respondEphemeral(s, i, fmt.Sprintf("🍿 **%s** is already set as **Now Watching**!", item.Title))
		return nil
	}

	now := time.Now().UTC()
	var graduated []string
	err = db.Transaction(func(tx *gorm.DB) error {
		var priorWatching []models.WatchlistItem
		if findErr := tx.Where("list_id = ? AND status = ? AND id <> ?",
			item.ListID, models.WatchlistStatusWatching, item.ID).Find(&priorWatching).Error; findErr != nil {
			return findErr
		}
		for _, prev := range priorWatching {
			graduated = append(graduated, prev.Title)
		}
		if len(priorWatching) > 0 {
			if updErr := tx.Model(&models.WatchlistItem{}).
				Where("list_id = ? AND status = ? AND id <> ?", item.ListID, models.WatchlistStatusWatching, item.ID).
				Updates(map[string]interface{}{
					"status":     models.WatchlistStatusWatched,
					"watched_at": now,
				}).Error; updErr != nil {
				return updErr
			}
		}
		return tx.Model(&models.WatchlistItem{}).
			Where("id = ?", item.ID).
			Updates(map[string]interface{}{
				"status":      models.WatchlistStatusWatching,
				"selected_at": now,
			}).Error
	})
	if err != nil {
		respondEphemeral(s, i, fmt.Sprintf("Failed updating winner status: %v", err))
		return nil
	}

	userID, username := interactionUser(i)
	LogActivity(db, item.GuildID, &item.ListID, userID, username, models.ActivityCategoryPoll, "select_winner", item.Title,
		fmt.Sprintf("Set poll winner as Now Watching on %s", item.List.Name))

	msg := fmt.Sprintf("🍿 **%s** is now **Watching** on **%s**!", item.Title, item.List.Name)
	if item.List.MaxItemsPerUser > 0 && item.AddedByDiscordID != "" {
		msg += fmt.Sprintf(" (<@%s> regained 1 open pick slot!)", item.AddedByDiscordID)
	}
	if len(graduated) > 0 {
		msg += fmt.Sprintf("\nPrevious pick moved to Watched: %s.", strings.Join(graduated, ", "))
	}

	// Remove the Select Winner button from the closed poll message to prevent duplicate clicks.
	_ = s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseUpdateMessage,
		Data: &discordgo.InteractionResponseData{
			Components: []discordgo.MessageComponent{},
		},
	})
	if s != nil && i.ChannelID != "" {
		_, _ = s.ChannelMessageSend(i.ChannelID, msg)
	}
	return nil
}
