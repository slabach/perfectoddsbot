package watchlistService

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math/big"
	"perfectOddsBot/models"
	"perfectOddsBot/services/common"
	"perfectOddsBot/services/extService"
	"perfectOddsBot/services/i18n"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/bwmarrin/discordgo"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Hooks for Phase 4 WatchlistSpinPool integration without coupling Phase 2 to bets.
type SpinHook func(s *discordgo.Session, db *gorm.DB, list *models.WatchlistList, winner *models.WatchlistItem)

var (
	beforeSpinLockHook  SpinHook
	afterSpinSettleHook SpinHook
	listSpinLocks       sync.Map // map[uint]*sync.Mutex
)

func lockListSpin(listID uint) func() {
	raw, _ := listSpinLocks.LoadOrStore(listID, &sync.Mutex{})
	mu := raw.(*sync.Mutex)
	mu.Lock()
	return mu.Unlock
}

func SetSpinHooks(beforeLock SpinHook, afterSettle SpinHook) {
	beforeSpinLockHook = beforeLock
	afterSpinSettleHook = afterSettle
}

// SelectUniformCandidate picks an item uniformly at random using crypto/rand (exact 1/N odds).
func SelectUniformCandidate(items []models.WatchlistItem) (*models.WatchlistItem, error) {
	if len(items) == 0 {
		return nil, errors.New("no unwatched candidates available to spin")
	}
	if len(items) == 1 {
		return &items[0], nil
	}
	nBig, err := rand.Int(rand.Reader, big.NewInt(int64(len(items))))
	if err != nil {
		return nil, fmt.Errorf("failed generating random selection: %w", err)
	}
	idx := int(nBig.Int64())
	return &items[idx], nil
}

// ApplySpinSelection atomically graduates any currently-watching items on the list to watched,
// promotes the winner to watching (immediately freeing 1 active slot for its submitter),
// and advances list.LastSpunAt / list.NextSpinAt.
func ApplySpinSelection(db *gorm.DB, list *models.WatchlistList, winner *models.WatchlistItem, now time.Time) ([]string, error) {
	if db == nil || list == nil || winner == nil {
		return nil, errors.New("db, list, and winner are required")
	}

	nextSpin, err := ComputeNextSpinAt(list.ScheduleType, list.ScheduleDay, list.ScheduleHour, list.ScheduleTimezone, now)
	if err != nil {
		return nil, err
	}

	var graduatedTitles []string

	nextSpinCount := list.SpinCount + 1

	err = db.Transaction(func(tx *gorm.DB) error {
		var lockedList models.WatchlistList
		if lockErr := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("id = ? AND deleted_at IS NULL", list.ID).
			First(&lockedList).Error; lockErr != nil {
			return lockErr
		}
		nextSpinCount = lockedList.SpinCount + 1

		var priorWatching []models.WatchlistItem
		findQ := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("list_id = ? AND status = ? AND id <> ?",
				list.ID, models.WatchlistStatusWatching, winner.ID)
		if mType := strings.TrimSpace(winner.MediaType); mType != "" {
			findQ = findQ.Where("media_type = ?", mType)
		}
		if findErr := findQ.Find(&priorWatching).Error; findErr != nil {
			return findErr
		}
		for _, prev := range priorWatching {
			graduatedTitles = append(graduatedTitles, prev.Title)
		}
		if len(priorWatching) > 0 {
			gradQ := tx.Model(&models.WatchlistItem{}).
				Where("list_id = ? AND status = ? AND id <> ?", list.ID, models.WatchlistStatusWatching, winner.ID)
			if mType := strings.TrimSpace(winner.MediaType); mType != "" {
				gradQ = gradQ.Where("media_type = ?", mType)
			}
			if updErr := gradQ.Updates(map[string]interface{}{
				"status":     models.WatchlistStatusWatched,
				"watched_at": now,
			}).Error; updErr != nil {
				return updErr
			}
		}

		var lockedWinner models.WatchlistItem
		if lockErr := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("id = ? AND list_id = ?", winner.ID, list.ID).
			First(&lockedWinner).Error; lockErr != nil {
			return lockErr
		}
		if updErr := tx.Model(&models.WatchlistItem{}).
			Where("id = ?", winner.ID).
			Updates(map[string]interface{}{
				"status":      models.WatchlistStatusWatching,
				"selected_at": now,
			}).Error; updErr != nil {
			return updErr
		}

		if updErr := tx.Model(&models.WatchlistList{}).
			Where("id = ?", list.ID).
			Updates(map[string]interface{}{
				"last_spun_at": now,
				"next_spin_at": nextSpin,
				"spin_count":   nextSpinCount,
			}).Error; updErr != nil {
			return updErr
		}

		// Decision A2: consume all unconsumed boosts on the list each spin cycle for fresh odds next spin.
		if !lockedList.IsPersonal {
			if updErr := tx.Model(&models.WatchlistSpinBoost{}).
				Where("list_id = ? AND consumed_at IS NULL", list.ID).
				Update("consumed_at", now).Error; updErr != nil {
				return updErr
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	winner.Status = models.WatchlistStatusWatching
	winner.SelectedAt = &now
	list.LastSpunAt = &now
	list.NextSpinAt = nextSpin
	list.SpinCount = nextSpinCount

	return graduatedTitles, nil
}

// buildSpinAnimationFrames generates up to 4 candidate titles for the dramatic wheel-spin reveal.
func buildSpinAnimationFrames(items []models.WatchlistItem, winner *models.WatchlistItem) []string {
	if len(items) <= 1 {
		return nil
	}
	frameCount := 4
	if len(items) == 2 {
		frameCount = 3
	}

	frames := make([]string, 0, frameCount)
	lastIdx := -1
	for i := 0; i < frameCount; i++ {
		idx := i % len(items)
		if nBig, err := rand.Int(rand.Reader, big.NewInt(int64(len(items)))); err == nil {
			cand := int(nBig.Int64())
			if cand == lastIdx && len(items) > 1 {
				cand = (cand + 1) % len(items)
			}
			idx = cand
		}
		lastIdx = idx
		title := items[idx].Title
		if items[idx].ReleaseYear > 0 {
			title = fmt.Sprintf("%s (%d)", title, items[idx].ReleaseYear)
		}
		frames = append(frames, title)
	}
	return frames
}

func BuildSpinFrameEmbed(list *models.WatchlistList, totalCandidates int, candidateTitle string, step int, totalSteps int) *discordgo.MessageEmbed {
	spinners := []string{"🎡", "🎰", "🌀", "✨"}
	icon := spinners[step%len(spinners)]
	bar := strings.Repeat("🟧", step+1) + strings.Repeat("⬛", totalSteps-step-1)
	oddsLine := fmt.Sprintf("Draw across **%d** queued entries (`1 in %d` odds each)...", totalCandidates, totalCandidates)
	if list != nil && list.SpinRiggingEnabled {
		oddsLine = fmt.Sprintf("Weighted draw across **%d** queued entries (Wheel Boosts active)...", totalCandidates)
	}

	return &discordgo.MessageEmbed{
		Title: fmt.Sprintf("%s Spinning the Wheel — %s", icon, list.Name),
		Description: fmt.Sprintf(
			"%s\n\n"+
				"▸ **%s**\n\n%s",
			oddsLine, candidateTitle, bar,
		),
		Color: ColorPerfectFallOrange,
	}
}

func BuildSpinWinnerEmbed(list *models.WatchlistList, winner *models.WatchlistItem, totalCandidates int, graduatedTitles []string, isScheduled bool) *discordgo.MessageEmbed {
	return BuildSpinWinnerEmbedWithOdds(list, winner, totalCandidates, graduatedTitles, isScheduled, nil, false)
}

func BuildSpinWinnerEmbedWithOdds(list *models.WatchlistList, winner *models.WatchlistItem, totalCandidates int, graduatedTitles []string, isScheduled bool, winnerOdds *ItemSpinOdds, anyBoosted bool) *discordgo.MessageEmbed {
	title := winner.Title
	if winner.ReleaseYear > 0 {
		title = fmt.Sprintf("%s (%d)", winner.Title, winner.ReleaseYear)
	}

	heading := fmt.Sprintf("🎉 Wheel Spin Winner: %s", title)
	if isScheduled {
		heading = fmt.Sprintf("🗓️ Scheduled Spin Winner: %s", title)
	}

	fields := []*discordgo.MessageEmbedField{
		{
			Name:   "Type & Runtime",
			Value:  fmt.Sprintf("%s • %s", extService.FormatMediaTypeLabel(winner.MediaType), formatRuntime(winner.RuntimeMinutes, winner.MediaType)),
			Inline: true,
		},
		{
			Name:   fmt.Sprintf("%s Rating", winner.ExternalRatingLabel()),
			Value:  formatExternalRating(winner.ExternalRating),
			Inline: true,
		},
		{
			Name:   "Draw Odds",
			Value:  formatSpinOddsLabel(totalCandidates, winnerOdds, anyBoosted),
			Inline: true,
		},
	}

	if !list.IsPersonal && winner.AddedByDiscordID != "" {
		submitterText := fmt.Sprintf("<@%s>", winner.AddedByDiscordID)
		if list.MaxItemsPerUser > 0 {
			submitterText += "\n*(+1 open slot freed up!)*"
		}
		fields = append(fields, &discordgo.MessageEmbedField{
			Name:   "Submitted By",
			Value:  submitterText,
			Inline: true,
		})
	}

	if genres := winner.GenresSlice(); len(genres) > 0 {
		fields = append(fields, &discordgo.MessageEmbedField{
			Name:   "Genres",
			Value:  strings.Join(genres, ", "),
			Inline: true,
		})
	}

	if prov := formatProvidersField(winner.ProvidersMap(), ""); prov != "" {
		fields = append(fields, &discordgo.MessageEmbedField{
			Name:   "Where to Watch",
			Value:  truncate(prov, 512),
			Inline: false,
		})
	}

	var links []string
	if winner.TrailerURL != "" {
		links = append(links, fmt.Sprintf("[Watch Trailer](%s)", winner.TrailerURL))
	}
	if winner.IMDbID != "" {
		links = append(links, fmt.Sprintf("[IMDb](https://www.imdb.com/title/%s/)", winner.IMDbID))
	}
	if len(links) > 0 {
		fields = append(fields, &discordgo.MessageEmbedField{
			Name:   "Links",
			Value:  strings.Join(links, " • "),
			Inline: false,
		})
	}

	if len(graduatedTitles) > 0 {
		fields = append(fields, &discordgo.MessageEmbedField{
			Name:   "Previous Pick Moved to Watched",
			Value:  strings.Join(graduatedTitles, ", "),
			Inline: false,
		})
	}

	if !list.IsPersonal && list.NextSpinAt != nil {
		fields = append(fields, &discordgo.MessageEmbedField{
			Name:   "Next Scheduled Spin",
			Value:  fmt.Sprintf("<t:%d:F> (<t:%d:R>)", list.NextSpinAt.Unix(), list.NextSpinAt.Unix()),
			Inline: false,
		})
	}

	embed := &discordgo.MessageEmbed{
		Title:       heading,
		Description: truncate(winner.Overview, 500),
		Color:       ColorPerfectFallWin,
		Fields:      fields,
		Footer: &discordgo.MessageEmbedFooter{
			Text: fmt.Sprintf("%s • Status: Now Watching • All unpicked entries remain queued", list.Name),
		},
	}
	if winner.PosterURL != "" {
		embed.Image = &discordgo.MessageEmbedImage{URL: winner.PosterURL}
	}
	return embed
}

const discordFlagSpoilerChannel = 1 << 21 // IS_SPOILER_CHANNEL (2097152)

// FormatSpinThreadName renders the configured thread name template and clamps it to Discord's 100-char limit.
func FormatSpinThreadName(list *models.WatchlistList, winner *models.WatchlistItem, spinNum int) string {
	tmpl := ""
	listName := "Movie Club"
	if list != nil {
		tmpl = strings.TrimSpace(list.ThreadNameTemplate)
		if strings.TrimSpace(list.Name) != "" {
			listName = strings.TrimSpace(list.Name)
		}
	}
	if tmpl == "" {
		tmpl = "{list} #{num} -- {title}"
	}
	title := ""
	year := ""
	if winner != nil {
		title = strings.TrimSpace(winner.Title)
		if winner.ReleaseYear > 0 {
			year = strconv.Itoa(winner.ReleaseYear)
		}
	}
	if spinNum < 1 {
		spinNum = 1
	}

	r := strings.NewReplacer(
		"{list}", listName,
		"{num}", strconv.Itoa(spinNum),
		"{title}", title,
		"{year}", year,
	)
	name := strings.TrimSpace(r.Replace(tmpl))
	if name == "" {
		name = fmt.Sprintf("%s #%d -- %s", listName, spinNum, title)
	}
	return truncate(name, 100)
}

type SpinExecutionResult struct {
	Winner        *models.WatchlistItem
	ThreadID      string
	ThreadName    string
	ThreadWarning string
	WinnerWeight  float64
	WinnerOddsPct float64
}

func formatSpinOddsLabel(totalCandidates int, odds *ItemSpinOdds, anyBoosted bool) string {
	if odds != nil && anyBoosted {
		if odds.BoostCount > 0 {
			return fmt.Sprintf("%.1f%% (%.2fx boosted)", odds.OddsPct, odds.Weight)
		}
		return fmt.Sprintf("UPSET! %.1f%% (unboosted)", odds.OddsPct)
	}
	return fmt.Sprintf("1 in %d", totalCandidates)
}

func startMessageThreadClean(s *discordgo.Session, channelID, messageID, name string, autoArchiveDuration int) (*discordgo.Channel, error) {
	endpoint := discordgo.EndpointChannelMessageThread(channelID, messageID)
	payload := map[string]interface{}{
		"name":                  name,
		"auto_archive_duration": autoArchiveDuration,
	}
	body, err := s.RequestWithBucketID("POST", endpoint, payload, endpoint)
	if err != nil {
		return nil, err
	}
	var ch discordgo.Channel
	if err := json.Unmarshal(body, &ch); err != nil {
		return nil, err
	}
	return &ch, nil
}

func createDiscussionThreadWithSpoiler(
	s *discordgo.Session,
	channelID string,
	msgID string,
	threadName string,
	spoiler bool,
	starterLines []string,
) (string, string, string) {
	if s == nil || channelID == "" {
		return "", "", ""
	}
	archiveDurations := []int{10080, 4320, 1440} // 1 week -> 3 days -> 1 day fallback based on server boost tier

	var thread *discordgo.Channel
	var lastErr error
	for _, dur := range archiveDurations {
		if msgID != "" {
			thread, lastErr = startMessageThreadClean(s, channelID, msgID, threadName, dur)
		} else {
			thread, lastErr = s.ThreadStartComplex(channelID, &discordgo.ThreadStart{
				Name:                threadName,
				AutoArchiveDuration: dur,
				Type:                discordgo.ChannelTypeGuildPublicThread,
			})
		}
		if lastErr == nil && thread != nil {
			break
		}
	}
	// If attaching to the message failed for any reason, fall back to a standalone public thread in the channel.
	if (lastErr != nil || thread == nil) && msgID != "" {
		for _, dur := range archiveDurations {
			thread, lastErr = s.ThreadStartComplex(channelID, &discordgo.ThreadStart{
				Name:                threadName,
				AutoArchiveDuration: dur,
				Type:                discordgo.ChannelTypeGuildPublicThread,
			})
			if lastErr == nil && thread != nil {
				break
			}
		}
	}
	if lastErr != nil || thread == nil {
		warn := fmt.Sprintf("Failed creating discussion thread: %v", lastErr)
		log.Printf("Warning: %s (name=%q channel=%s msg=%s)", warn, threadName, channelID, msgID)
		return "", "", warn
	}

	log.Printf("Created discussion thread %s (%q) in channel %s", thread.ID, thread.Name, channelID)

	warning := ""
	if spoiler {
		newFlags := int(thread.Flags) | discordFlagSpoilerChannel
		endpoint := discordgo.EndpointChannel(thread.ID)
		if _, flagErr := s.RequestWithBucketID("PATCH", endpoint, map[string]interface{}{"flags": newFlags}, endpoint); flagErr != nil {
			warning = fmt.Sprintf("Thread created, but could not enable Spoiler Channel flag: %v", flagErr)
			log.Printf("Warning: %s (thread=%s)", warning, thread.ID)
		}
	}

	if len(starterLines) > 0 {
		if _, msgErr := s.ChannelMessageSend(thread.ID, strings.Join(starterLines, "\n")); msgErr != nil {
			log.Printf("Warning: failed posting starter message in thread %s: %v", thread.ID, msgErr)
		}
	}

	return thread.ID, thread.Name, warning
}

func createSpinDiscussionThread(s *discordgo.Session, list *models.WatchlistList, winner *models.WatchlistItem, channelID string, winnerMsgID string) (string, string, string) {
	if s == nil || list == nil || winner == nil || channelID == "" || list.IsPersonal || !list.AutoCreateThread {
		return "", "", ""
	}

	threadName := FormatSpinThreadName(list, winner, list.SpinCount)
	titleLabel := winner.Title
	if winner.ReleaseYear > 0 {
		titleLabel = fmt.Sprintf("%s (%d)", winner.Title, winner.ReleaseYear)
	}
	var lines []string
	if list.ThreadSpoiler {
		lines = append(lines, fmt.Sprintf("🍿 **Spoiler Discussion Thread: %s**", titleLabel))
		lines = append(lines, "Spoilers are fair game in here! Once you've watched it, click **⭐ Rate** on the winner card above or run `/watchlist rate`.")
	} else {
		lines = append(lines, fmt.Sprintf("🍿 **Discussion Thread: %s**", titleLabel))
		lines = append(lines, "Chat about the pick here! Once you've watched it, click **⭐ Rate** on the winner card above or run `/watchlist rate`.")
	}
	if prov := formatProvidersField(winner.ProvidersMap(), ""); prov != "" {
		lines = append(lines, "\n**Where to Watch**\n"+truncate(prov, 400))
	}
	return createDiscussionThreadWithSpoiler(s, channelID, winnerMsgID, threadName, list.ThreadSpoiler, lines)
}

// ExecuteWheelSpin runs a fair uniform wheel spin on a list, transitions statuses atomically,
// plays an animated Discord reveal in channelID, logs activity, creates an optional spoiler thread,
// and invokes any spin-pool hooks.
func ExecuteWheelSpin(s *discordgo.Session, db *gorm.DB, list *models.WatchlistList, channelID string, actorID string, actorName string, isScheduled bool) (*models.WatchlistItem, error) {
	res, err := ExecuteWheelSpinDetailed(s, db, list, channelID, actorID, actorName, isScheduled)
	if res == nil {
		return nil, err
	}
	return res.Winner, err
}

func ExecuteWheelSpinDetailed(s *discordgo.Session, db *gorm.DB, list *models.WatchlistList, channelID string, actorID string, actorName string, isScheduled bool) (*SpinExecutionResult, error) {
	if list == nil {
		return nil, errors.New("watchlist is required")
	}

	unlock := lockListSpin(list.ID)
	defer unlock()

	// Refresh list metadata under the lock so spin_count / thread settings are always fresh.
	var freshList models.WatchlistList
	if err := db.First(&freshList, list.ID).Error; err == nil {
		*list = freshList
	}

	var candidates []models.WatchlistItem
	if err := db.Preload("Tags").
		Where("list_id = ? AND status = ?", list.ID, models.WatchlistStatusUnwatched).
		Order("id ASC").
		Find(&candidates).Error; err != nil {
		return nil, err
	}

	if len(candidates) == 0 {
		return nil, fmt.Errorf("there are no unwatched entries on **%s** to spin", list.Name)
	}

	if beforeSpinLockHook != nil && !list.IsPersonal {
		beforeSpinLockHook(s, db, list, nil)
	}

	oddsMap, _, oddsErr := ComputeListSpinOdds(db, list, candidates, "")
	anyBoosted := false
	weightMap := make(map[uint]float64, len(candidates))
	if oddsErr == nil {
		for id, o := range oddsMap {
			weightMap[id] = o.Weight
			if o.BoostCount > 0 {
				anyBoosted = true
			}
		}
	}

	var winner *models.WatchlistItem
	var err error
	if list.SpinRiggingEnabled && len(weightMap) > 0 {
		winner, err = SelectWeightedCandidate(candidates, weightMap)
	} else {
		winner, err = SelectUniformCandidate(candidates)
	}
	if err != nil {
		return nil, err
	}
	var winnerOddsPtr *ItemSpinOdds
	if o, ok := oddsMap[winner.ID]; ok {
		winnerOddsPtr = &o
	}

	now := time.Now().UTC()
	graduated, err := ApplySpinSelection(db, list, winner, now)
	if err != nil {
		return nil, err
	}

	// Always run post-spin settlement (spin pools + pending Rating O/U auto-resolve) once ApplySpinSelection commits,
	// even if posting the Discord winner embed fails.
	settled := false
	runAfterSettle := func() {
		if settled {
			return
		}
		settled = true
		if afterSpinSettleHook != nil && !list.IsPersonal {
			afterSpinSettleHook(s, db, list, winner)
		}
	}
	defer runAfterSettle()

	if !list.IsPersonal && list.GuildID != "" {
		action := "wheel_spin"
		if isScheduled {
			action = "scheduled_spin"
		}
		LogActivity(db, list.GuildID, &list.ID, actorID, actorName, models.ActivityCategorySpin, action, winner.Title,
			fmt.Sprintf("Selected from %d candidates on %s", len(candidates), list.Name))
	}

	if s != nil && channelID != "" {
		winnerEmbed := BuildSpinWinnerEmbedWithOdds(list, winner, len(candidates), graduated, isScheduled, winnerOddsPtr, anyBoosted)
		components := BuildItemActionComponents(list, winner)
		frames := buildSpinAnimationFrames(candidates, winner)

		var msg *discordgo.Message
		if len(frames) > 0 {
			initialEmbed := BuildSpinFrameEmbed(list, len(candidates), frames[0], 0, len(frames))
			var sendErr error
			msg, sendErr = s.ChannelMessageSendEmbed(channelID, initialEmbed)
			if sendErr != nil {
				return &SpinExecutionResult{Winner: winner}, fmt.Errorf("selected **%s**, but failed sending spin message: %w", winner.Title, sendErr)
			}

			for idx := 1; idx < len(frames); idx++ {
				time.Sleep(850 * time.Millisecond)
				frameEmbed := BuildSpinFrameEmbed(list, len(candidates), frames[idx], idx, len(frames))
				if _, editErr := s.ChannelMessageEditEmbed(channelID, msg.ID, frameEmbed); editErr != nil {
					log.Printf("Warning: failed editing spin animation frame %d: %v", idx, editErr)
					break
				}
			}
			time.Sleep(900 * time.Millisecond)

			content := ""
			if !list.IsPersonal && winner.AddedByDiscordID != "" {
				content = fmt.Sprintf("🍿 <@%s>'s pick won the **%s** wheel spin!", winner.AddedByDiscordID, list.Name)
			}
			if _, editErr := s.ChannelMessageEditComplex(&discordgo.MessageEdit{
				ID:         msg.ID,
				Channel:    channelID,
				Content:    &content,
				Embeds:     &[]*discordgo.MessageEmbed{winnerEmbed},
				Components: &components,
			}); editErr != nil {
				log.Printf("Warning: failed editing final spin winner embed: %v", editErr)
			}
		} else {
			content := ""
			if !list.IsPersonal && winner.AddedByDiscordID != "" {
				content = fmt.Sprintf("🍿 <@%s>'s pick won the **%s** wheel spin!", winner.AddedByDiscordID, list.Name)
			}
			var sendErr error
			msg, sendErr = s.ChannelMessageSendComplex(channelID, &discordgo.MessageSend{
				Content:    content,
				Embeds:     []*discordgo.MessageEmbed{winnerEmbed},
				Components: components,
			})
			if sendErr != nil {
				return &SpinExecutionResult{Winner: winner}, fmt.Errorf("selected **%s**, but failed posting winner message: %w", winner.Title, sendErr)
			}
		}

		winnerMsgID := ""
		if msg != nil {
			winnerMsgID = msg.ID
		}
		log.Printf("Wheel spin posted: list=%d (%q) autoCreateThread=%v spoiler=%v channel=%s msg=%s",
			list.ID, list.Name, list.AutoCreateThread, list.ThreadSpoiler, channelID, winnerMsgID)
		threadID, threadName, threadWarn := createSpinDiscussionThread(s, list, winner, channelID, winnerMsgID)
		runAfterSettle()
		winW := 1.0
		winPct := 100.0 / float64(len(candidates))
		if winnerOddsPtr != nil {
			winW = winnerOddsPtr.Weight
			winPct = winnerOddsPtr.OddsPct
		}
		return &SpinExecutionResult{
			Winner:        winner,
			ThreadID:      threadID,
			ThreadName:    threadName,
			ThreadWarning: threadWarn,
			WinnerWeight:  winW,
			WinnerOddsPct: winPct,
		}, nil
	}

	runAfterSettle()
	winW := 1.0
	winPct := 100.0 / float64(len(candidates))
	if winnerOddsPtr != nil {
		winW = winnerOddsPtr.Weight
		winPct = winnerOddsPtr.OddsPct
	}
	return &SpinExecutionResult{
		Winner:        winner,
		WinnerWeight:  winW,
		WinnerOddsPct: winPct,
	}, nil
}

func handleSpin(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB, guild *models.Guild, opts []*discordgo.ApplicationCommandInteractionDataOption) {
	m := optionMap(opts)
	userID, username := interactionUser(i)
	loc := i18n.InteractionLocale(i, guild)

	list, err := ResolveTargetList(db, guild, userID, getStringOpt(m, "list"))
	if err != nil {
		respondEphemeral(s, i, err.Error())
		return
	}

	if list.IsPersonal {
		if list.OwnerDiscordID != userID {
			respondEphemeral(s, i, i18n.T(loc, "watchlist.spin_personal_only"))
			return
		}
		var candidates []models.WatchlistItem
		db.Preload("Tags").Where("list_id = ? AND status = ?", list.ID, models.WatchlistStatusUnwatched).Order("id ASC").Find(&candidates)
		if len(candidates) == 0 {
			respondEphemeral(s, i, i18n.T(loc, "watchlist.spin_personal_empty"))
			return
		}
		winner, selErr := SelectUniformCandidate(candidates)
		if selErr != nil {
			respondEphemeral(s, i, selErr.Error())
			return
		}
		graduated, appErr := ApplySpinSelection(db, list, winner, time.Now().UTC())
		if appErr != nil {
			common.SendError(s, i, appErr, db)
			return
		}
		embed := BuildSpinWinnerEmbed(list, winner, len(candidates), graduated, false)
		components := BuildItemActionComponents(list, winner)
		_ = respondWithEmbed(s, i, embed, components, true)
		return
	}

	if !common.IsAdmin(s, i) {
		respondEphemeral(s, i, i18n.T(loc, "watchlist.spin_admin_only"))
		return
	}

	var count int64
	db.Model(&models.WatchlistItem{}).Where("list_id = ? AND status = ?", list.ID, models.WatchlistStatusUnwatched).Count(&count)
	if count == 0 {
		respondEphemeral(s, i, i18n.T(loc, "watchlist.spin_empty", map[string]any{"list": list.Name}))
		return
	}

	targetChannelID := i.ChannelID
	if targetChannelID == "" {
		targetChannelID = list.ChannelID
	}
	if targetChannelID == "" {
		targetChannelID = guild.WatchlistChannelID
	}

	respondEphemeral(s, i, i18n.T(loc, "watchlist.spin_starting", map[string]any{
		"list":    list.Name,
		"count":   count,
		"channel": targetChannelID,
	}))

	go func(l models.WatchlistList) {
		defer func() {
			if r := recover(); r != nil {
				log.Printf("Recovered panic in manual wheel spin for list %d: %v", l.ID, r)
			}
		}()
		if _, spinErr := ExecuteWheelSpin(s, db, &l, targetChannelID, userID, username, false); spinErr != nil {
			log.Printf("Error executing manual wheel spin for list %d: %v", l.ID, spinErr)
			common.SendError(s, nil, spinErr, db)
		}
	}(*list)
}
