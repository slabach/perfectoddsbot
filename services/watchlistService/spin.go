package watchlistService

import (
	"crypto/rand"
	"errors"
	"fmt"
	"log"
	"math/big"
	"perfectOddsBot/models"
	"perfectOddsBot/services/common"
	"perfectOddsBot/services/extService"
	"strings"
	"time"

	"github.com/bwmarrin/discordgo"
	"gorm.io/gorm"
)

// Hooks for Phase 4 WatchlistSpinPool integration without coupling Phase 2 to bets.
type SpinHook func(s *discordgo.Session, db *gorm.DB, list *models.WatchlistList, winner *models.WatchlistItem)

var (
	beforeSpinLockHook SpinHook
	afterSpinSettleHook SpinHook
)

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

	err = db.Transaction(func(tx *gorm.DB) error {
		var priorWatching []models.WatchlistItem
		if findErr := tx.Where("list_id = ? AND status = ? AND id <> ?",
			list.ID, models.WatchlistStatusWatching, winner.ID).Find(&priorWatching).Error; findErr != nil {
			return findErr
		}
		for _, prev := range priorWatching {
			graduatedTitles = append(graduatedTitles, prev.Title)
		}
		if len(priorWatching) > 0 {
			if updErr := tx.Model(&models.WatchlistItem{}).
				Where("list_id = ? AND status = ? AND id <> ?", list.ID, models.WatchlistStatusWatching, winner.ID).
				Updates(map[string]interface{}{
					"status":     models.WatchlistStatusWatched,
					"watched_at": now,
				}).Error; updErr != nil {
				return updErr
			}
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
			}).Error; updErr != nil {
			return updErr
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

	return &discordgo.MessageEmbed{
		Title: fmt.Sprintf("%s Spinning the Wheel — %s", icon, list.Name),
		Description: fmt.Sprintf(
			"Fair uniform draw across **%d** queued entries (`1 in %d` odds each)...\n\n"+
				"▸ **%s**\n\n%s",
			totalCandidates, totalCandidates, candidateTitle, bar,
		),
		Color: ColorPerfectFallOrange,
	}
}

func BuildSpinWinnerEmbed(list *models.WatchlistList, winner *models.WatchlistItem, totalCandidates int, graduatedTitles []string, isScheduled bool) *discordgo.MessageEmbed {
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
			Name:   "TMDB Score",
			Value:  formatExternalRating(winner.ExternalRating),
			Inline: true,
		},
		{
			Name:   "Fair Draw Odds",
			Value:  fmt.Sprintf("1 in %d (equal odds)", totalCandidates),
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

// ExecuteWheelSpin runs a fair uniform wheel spin on a list, transitions statuses atomically,
// plays an animated Discord reveal in channelID, logs activity, and invokes any spin-pool hooks.
func ExecuteWheelSpin(s *discordgo.Session, db *gorm.DB, list *models.WatchlistList, channelID string, actorID string, actorName string, isScheduled bool) (*models.WatchlistItem, error) {
	if list == nil {
		return nil, errors.New("watchlist is required")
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

	winner, err := SelectUniformCandidate(candidates)
	if err != nil {
		return nil, err
	}

	now := time.Now().UTC()
	graduated, err := ApplySpinSelection(db, list, winner, now)
	if err != nil {
		return nil, err
	}

	if !list.IsPersonal && list.GuildID != "" {
		action := "wheel_spin"
		if isScheduled {
			action = "scheduled_spin"
		}
		LogActivity(db, list.GuildID, &list.ID, actorID, actorName, models.ActivityCategorySpin, action, winner.Title,
			fmt.Sprintf("Selected from %d candidates on %s", len(candidates), list.Name))
	}

	if s != nil && channelID != "" {
		winnerEmbed := BuildSpinWinnerEmbed(list, winner, len(candidates), graduated, isScheduled)
		components := BuildItemActionComponents(list, winner)
		frames := buildSpinAnimationFrames(candidates, winner)

		var msg *discordgo.Message
		if len(frames) > 0 {
			initialEmbed := BuildSpinFrameEmbed(list, len(candidates), frames[0], 0, len(frames))
			var sendErr error
			msg, sendErr = s.ChannelMessageSendEmbed(channelID, initialEmbed)
			if sendErr != nil {
				return winner, fmt.Errorf("selected **%s**, but failed sending spin message: %w", winner.Title, sendErr)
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
			if _, sendErr := s.ChannelMessageSendComplex(channelID, &discordgo.MessageSend{
				Content:    content,
				Embeds:     []*discordgo.MessageEmbed{winnerEmbed},
				Components: components,
			}); sendErr != nil {
				return winner, fmt.Errorf("selected **%s**, but failed posting winner message: %w", winner.Title, sendErr)
			}
		}
	}

	if afterSpinSettleHook != nil && !list.IsPersonal {
		afterSpinSettleHook(s, db, list, winner)
	}

	return winner, nil
}

func handleSpin(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB, guild *models.Guild, opts []*discordgo.ApplicationCommandInteractionDataOption) {
	m := optionMap(opts)
	userID, username := interactionUser(i)

	list, err := ResolveTargetList(db, guild, userID, getStringOpt(m, "list"))
	if err != nil {
		respondEphemeral(s, i, err.Error())
		return
	}

	if list.IsPersonal {
		if list.OwnerDiscordID != userID {
			respondEphemeral(s, i, "You can only spin your own personal watchlist.")
			return
		}
		var candidates []models.WatchlistItem
		db.Preload("Tags").Where("list_id = ? AND status = ?", list.ID, models.WatchlistStatusUnwatched).Order("id ASC").Find(&candidates)
		if len(candidates) == 0 {
			respondEphemeral(s, i, "Your personal watchlist has no unwatched titles to spin.")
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
		respondEphemeral(s, i, "Only server admins can trigger a manual wheel spin on a server list.")
		return
	}

	var count int64
	db.Model(&models.WatchlistItem{}).Where("list_id = ? AND status = ?", list.ID, models.WatchlistStatusUnwatched).Count(&count)
	if count == 0 {
		respondEphemeral(s, i, fmt.Sprintf("There are no unwatched entries on **%s** to spin.", list.Name))
		return
	}

	targetChannelID := i.ChannelID
	if targetChannelID == "" {
		targetChannelID = list.ChannelID
	}
	if targetChannelID == "" {
		targetChannelID = guild.WatchlistChannelID
	}

	respondEphemeral(s, i, fmt.Sprintf("🎡 Starting a fair wheel spin for **%s** (%d queued entries) in <#%s>...", list.Name, count, targetChannelID))

	go func(l models.WatchlistList) {
		if _, spinErr := ExecuteWheelSpin(s, db, &l, targetChannelID, userID, username, false); spinErr != nil {
			log.Printf("Error executing manual wheel spin for list %d: %v", l.ID, spinErr)
			common.SendError(s, nil, spinErr, db)
		}
	}(*list)
}
