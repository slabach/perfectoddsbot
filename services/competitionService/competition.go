package competitionService

import (
	"errors"
	"fmt"
	"math"
	"perfectOddsBot/models"
	"perfectOddsBot/services/cardService"
	"perfectOddsBot/services/common"
	"perfectOddsBot/services/guildService"
	"perfectOddsBot/services/watchlistService"
	"sort"
	"strings"
	"time"

	"github.com/bwmarrin/discordgo"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	defaultStartingPoints = 1000.0
	maxStandingsSnapshot  = 50
)

var (
	ErrActiveCompetitionExists = errors.New("an active competition is already running in this server")
	ErrCompetitionNotActive    = errors.New("competition is not active or has already been completed")
	ErrCompetitionNotFound     = errors.New("competition not found")
	ErrNotLegacyCompetition    = errors.New("only legacy past-winner entries can be edited or deleted")
)

type StartParams struct {
	GuildID                  string
	Name                     string
	ChannelID                string
	StartedByDiscordID       string
	StartedByName            string
	EndsAt                   time.Time
	TiebreakMode             string
	ResetOnStart             bool
	ResetOnEnd               bool
	WinnerRoleID             string
	RemoveRoleFromPrevWinner bool
}

type LegacyWinnerParams struct {
	GuildID            string
	ActorDiscordID     string
	ActorName          string
	Name               string
	PeriodLabel        string
	CompletedAt        *time.Time
	WinnerDiscordID    string
	WinnerNameFallback string
	WinnerPoints       float64
	Notes              string
}

type HallOfFameEntry struct {
	Key        string  `json:"key"`
	DiscordID  string  `json:"discordId,omitempty"`
	Username   string  `json:"username"`
	Wins       int     `json:"wins"`
	LegacyWins int     `json:"legacyWins"`
	BestPoints float64 `json:"bestPoints"`
}

func resolveGuildResetAmount(guild *models.Guild) float64 {
	if guild != nil && guild.StartingPoints > 0 {
		return guild.StartingPoints
	}
	return defaultStartingPoints
}

func CountOpenBets(db *gorm.DB, guildID string) int64 {
	if db == nil || strings.TrimSpace(guildID) == "" {
		return 0
	}
	var cnt int64
	db.Model(&models.Bet{}).
		Where("guild_id = ? AND paid = ? AND deleted_at IS NULL", guildID, false).
		Count(&cnt)
	return cnt
}

func StartCompetition(
	s *discordgo.Session,
	db *gorm.DB,
	params StartParams,
) (*models.PointsCompetition, int64, error) {
	if db == nil {
		return nil, 0, errors.New("database is required")
	}
	guildID := strings.TrimSpace(params.GuildID)
	if guildID == "" {
		return nil, 0, errors.New("guildId is required")
	}
	if _, err := validateEndWindow(params.EndsAt.UTC(), time.Now().UTC()); err != nil {
		return nil, 0, err
	}

	var roleIDPtr *string
	var roleName string
	roleID := strings.TrimSpace(params.WinnerRoleID)
	if roleID != "" {
		rName, rErr := ValidateWinnerRole(s, guildID, roleID)
		if rErr != nil {
			return nil, 0, rErr
		}
		roleIDPtr = &roleID
		roleName = rName
	}

	if s != nil {
		if _, err := guildService.GetGuildInfo(s, db, guildID, params.ChannelID); err != nil {
			var g models.Guild
			if qErr := db.Where("guild_id = ?", guildID).First(&g).Error; qErr != nil {
				return nil, 0, err
			}
		}
	}

	var guild *models.Guild
	var openBetsCount int64
	var comp models.PointsCompetition
	var channelID string
	txErr := db.Transaction(func(tx *gorm.DB) error {
		var lockedGuild models.Guild
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("guild_id = ?", guildID).
			First(&lockedGuild).Error; err != nil {
			return err
		}
		guild = &lockedGuild

		var existingCount int64
		if err := tx.Model(&models.PointsCompetition{}).
			Where("guild_id = ? AND status IN ?", guildID, []string{models.CompetitionStatusActive, models.CompetitionStatusCompleting}).
			Count(&existingCount).Error; err != nil {
			return err
		}
		if existingCount > 0 {
			return ErrActiveCompetitionExists
		}

		name := strings.TrimSpace(params.Name)
		if name == "" {
			var totalCount int64
			if err := tx.Model(&models.PointsCompetition{}).
				Where("guild_id = ? AND is_legacy = ?", guildID, false).
				Count(&totalCount).Error; err != nil {
				return err
			}
			name = fmt.Sprintf("Points Competition #%d", totalCount+1)
		}
		if len([]rune(name)) > 120 {
			name = string([]rune(name)[:120])
		}

		channelID = strings.TrimSpace(params.ChannelID)
		if channelID == "" {
			channelID = strings.TrimSpace(guild.BetChannelID)
		}

		openBetsCount = CountOpenBets(tx, guildID)

		if params.ResetOnStart {
			resetAmt := resolveGuildResetAmount(guild)
			if err := tx.Model(&models.User{}).Where("guild_id = ?", guildID).Update("points", resetAmt).Error; err != nil {
				return err
			}
			if err := cardService.ClearActiveCardEffectsOnSeasonReset(tx, guildID); err != nil {
				return err
			}
		}

		now := time.Now().UTC()
		comp = models.PointsCompetition{
			GuildID:                  guildID,
			Name:                     name,
			ChannelID:                channelID,
			StartedByDiscordID:       strings.TrimSpace(params.StartedByDiscordID),
			StartsAt:                 now,
			EndsAt:                   params.EndsAt.UTC(),
			TiebreakMode:             models.NormalizeCompetitionTiebreakMode(params.TiebreakMode),
			ResetOnStart:             params.ResetOnStart,
			ResetOnEnd:               params.ResetOnEnd,
			WinnerRoleID:             roleIDPtr,
			WinnerRoleName:           roleName,
			RemoveRoleFromPrevWinner: params.RemoveRoleFromPrevWinner,
			Status:                   models.CompetitionStatusActive,
			IsLegacy:                 false,
			WinnerDiscordIDsJSON:     "[]",
			FinalStandingsJSON:       "[]",
			AwardsJSON:               "[]",
		}
		return tx.Create(&comp).Error
	})
	if txErr != nil {
		return nil, 0, txErr
	}

	if s != nil && channelID != "" {
		msgPayload := BuildCompetitionStartedMessage(guild, &comp)
		if msg, mErr := s.ChannelMessageSendComplex(channelID, msgPayload); mErr == nil && msg != nil {
			msgID := msg.ID
			comp.StartMessageID = &msgID
			_ = db.Model(&models.PointsCompetition{}).Where("id = ?", comp.ID).Update("start_message_id", msgID).Error
		}
	}

	watchlistService.LogActivity(db, guildID, nil, params.StartedByDiscordID, params.StartedByName,
		models.ActivityCategoryConsole, "start_competition", comp.Name,
		fmt.Sprintf("Ends %s (tiebreak=%s, resetStart=%t, resetEnd=%t)",
			comp.EndsAt.Format(time.RFC3339), comp.TiebreakMode, comp.ResetOnStart, comp.ResetOnEnd))

	return &comp, openBetsCount, nil
}

// SelectCompetitionWinners picks the rank-1 winner(s) from users ordered by points DESC.
// Under TiebreakMode == bets_won, a #1 points tie is broken by compWinsByDiscordID
// (settled bets won inside the competition window), falling back to Co-Winners if still tied.
func SelectCompetitionWinners(
	users []models.User,
	tiebreakMode string,
	compWinsByDiscordID map[string]int,
) (winnerIDs []string, topPoints float64) {
	if len(users) == 0 {
		return []string{}, 0
	}
	topPoints = users[0].Points
	for _, u := range users {
		if u.Points > topPoints {
			topPoints = u.Points
		}
	}

	var tied []models.User
	for _, u := range users {
		if math.Abs(u.Points-topPoints) < 1e-6 {
			tied = append(tied, u)
		}
	}
	if len(tied) <= 1 || models.NormalizeCompetitionTiebreakMode(tiebreakMode) != models.CompetitionTiebreakBetsWon {
		out := make([]string, 0, len(tied))
		for _, u := range tied {
			out = append(out, u.DiscordID)
		}
		return out, topPoints
	}

	maxWins := -1
	for _, u := range tied {
		w := compWinsByDiscordID[u.DiscordID]
		if w > maxWins {
			maxWins = w
		}
	}
	out := make([]string, 0, len(tied))
	for _, u := range tied {
		if compWinsByDiscordID[u.DiscordID] == maxWins {
			out = append(out, u.DiscordID)
		}
	}
	return out, topPoints
}

func CompleteCompetition(
	s *discordgo.Session,
	db *gorm.DB,
	competitionID uint,
	endedEarlyByDiscordID string,
) (*models.PointsCompetition, error) {
	if db == nil {
		return nil, errors.New("database is required")
	}

	claim := db.Model(&models.PointsCompetition{}).
		Where("id = ? AND status = ? AND is_legacy = ?", competitionID, models.CompetitionStatusActive, false).
		Update("status", models.CompetitionStatusCompleting)
	if claim.Error != nil {
		return nil, claim.Error
	}
	if claim.RowsAffected == 0 {
		return nil, ErrCompetitionNotActive
	}
	committed := false
	defer func() {
		if !committed {
			_ = db.Model(&models.PointsCompetition{}).
				Where("id = ? AND status = ?", competitionID, models.CompetitionStatusCompleting).
				Update("status", models.CompetitionStatusActive).Error
		}
	}()

	var comp models.PointsCompetition
	if err := db.First(&comp, "id = ?", competitionID).Error; err != nil {
		return nil, err
	}

	var guild models.Guild
	_ = db.Where("guild_id = ?", comp.GuildID).First(&guild).Error
	if guild.GuildID == "" {
		guild.GuildID = comp.GuildID
	}

	completedAt := time.Now().UTC()

	var users []models.User
	if err := db.Where("guild_id = ? AND deleted_at IS NULL", comp.GuildID).
		Order("points DESC, id ASC").
		Find(&users).Error; err != nil {
		return nil, err
	}

	// Count settled bets won during [comp.StartsAt, completedAt] per user for tiebreak & standings snapshot.
	compWinsByDiscordID := make(map[string]int)
	var winCounts []struct {
		DiscordID string
		Cnt       int
	}
	db.Table("bet_entries").
		Select("users.discord_id AS discord_id, COUNT(*) AS cnt").
		Joins("JOIN bets ON bets.id = bet_entries.bet_id").
		Joins("JOIN users ON users.id = bet_entries.user_id").
		Where("bets.guild_id = ? AND bet_entries.deleted_at IS NULL AND bets.deleted_at IS NULL AND bets.resolved_at BETWEEN ? AND ? AND bet_entries.won = ?",
			comp.GuildID, comp.StartsAt, completedAt, true).
		Group("users.discord_id").
		Scan(&winCounts)
	for _, wc := range winCounts {
		if wc.DiscordID != "" {
			compWinsByDiscordID[wc.DiscordID] = wc.Cnt
		}
	}

	if models.NormalizeCompetitionTiebreakMode(comp.TiebreakMode) == models.CompetitionTiebreakBetsWon {
		sort.Slice(users, func(i, j int) bool {
			if users[i].Points != users[j].Points {
				return users[i].Points > users[j].Points
			}
			wi := compWinsByDiscordID[users[i].DiscordID]
			wj := compWinsByDiscordID[users[j].DiscordID]
			if wi != wj {
				return wi > wj
			}
			return users[i].ID < users[j].ID
		})
	}

	winnerIDs, topPoints := SelectCompetitionWinners(users, comp.TiebreakMode, compWinsByDiscordID)
	winnerSet := make(map[string]bool, len(winnerIDs))
	for _, id := range winnerIDs {
		winnerSet[id] = true
	}

	limit := len(users)
	if limit > maxStandingsSnapshot {
		limit = maxStandingsSnapshot
	}
	standings := make([]models.CompetitionStanding, 0, limit)
	for idx := 0; idx < limit; idx++ {
		u := users[idx]
		name := u.DiscordID
		if u.Username != nil && strings.TrimSpace(*u.Username) != "" {
			name = strings.TrimSpace(*u.Username)
		} else if s != nil {
			if resolved := common.GetUsernameWithDB(db, s, comp.GuildID, u.DiscordID); resolved != "" {
				name = resolved
			}
		}
		standings = append(standings, models.CompetitionStanding{
			Rank:               idx + 1,
			DiscordID:          u.DiscordID,
			Username:           name,
			Points:             u.Points,
			CompetitionBetsWon: compWinsByDiscordID[u.DiscordID],
			IsWinner:           winnerSet[u.DiscordID],
		})
	}

	awards := ComputeSuperlatives(db, s, &guild, comp.StartsAt, completedAt)

	comp.SetWinnerDiscordIDs(winnerIDs)
	comp.WinnerPoints = topPoints
	comp.SetFinalStandings(standings)
	comp.SetAwards(awards)
	comp.CompletedAt = &completedAt
	comp.Status = models.CompetitionStatusCompleted

	if err := db.Transaction(func(tx *gorm.DB) error {
		if comp.ResetOnEnd {
			resetAmt := resolveGuildResetAmount(&guild)
			if err := tx.Model(&models.User{}).Where("guild_id = ?", comp.GuildID).Update("points", resetAmt).Error; err != nil {
				return err
			}
			if err := cardService.ClearActiveCardEffectsOnSeasonReset(tx, comp.GuildID); err != nil {
				return err
			}
		}
		return tx.Save(&comp).Error
	}); err != nil {
		return nil, err
	}
	committed = true

	roleAssigned, roleNote := ApplyWinnerRole(s, db, &guild, &comp, winnerIDs)

	channelID := strings.TrimSpace(comp.ChannelID)
	if channelID == "" {
		channelID = strings.TrimSpace(guild.BetChannelID)
	}
	if s != nil && channelID != "" {
		msgPayload := BuildCompetitionEndedMessage(&guild, &comp, standings, awards, roleAssigned, roleNote)
		_, _ = s.ChannelMessageSendComplex(channelID, msgPayload)
	}

	actorID := "scheduler"
	actorName := "Auto-Complete"
	if strings.TrimSpace(endedEarlyByDiscordID) != "" {
		actorID = endedEarlyByDiscordID
		actorName = common.GetUsernameWithDB(db, s, comp.GuildID, actorID)
	}
	watchlistService.LogActivity(db, comp.GuildID, nil, actorID, actorName,
		models.ActivityCategoryConsole, "complete_competition", comp.Name,
		fmt.Sprintf("Winners: %s (%.1f pts)", strings.Join(winnerIDs, ", "), topPoints))

	return &comp, nil
}

func CancelCompetition(db *gorm.DB, guildID string, competitionID uint) (*models.PointsCompetition, error) {
	if db == nil {
		return nil, errors.New("database is required")
	}
	var comp models.PointsCompetition
	if err := db.Where("id = ? AND guild_id = ?", competitionID, guildID).First(&comp).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrCompetitionNotFound
		}
		return nil, err
	}
	if comp.IsLegacy || comp.Status != models.CompetitionStatusActive {
		return nil, ErrCompetitionNotActive
	}
	res := db.Model(&models.PointsCompetition{}).
		Where("id = ? AND guild_id = ? AND status = ?", competitionID, guildID, models.CompetitionStatusActive).
		Update("status", models.CompetitionStatusCancelled)
	if res.Error != nil {
		return nil, res.Error
	}
	if res.RowsAffected == 0 {
		return nil, ErrCompetitionNotActive
	}
	comp.Status = models.CompetitionStatusCancelled
	return &comp, nil
}

func CheckExpiredCompetitions(s *discordgo.Session, db *gorm.DB) error {
	if db == nil {
		return nil
	}
	now := time.Now().UTC()
	staleBefore := now.Add(-5 * time.Minute)
	if err := db.Model(&models.PointsCompetition{}).
		Where("status = ? AND is_legacy = ? AND updated_at <= ?",
			models.CompetitionStatusCompleting, false, staleBefore).
		Update("status", models.CompetitionStatusActive).Error; err != nil {
		return err
	}
	var due []models.PointsCompetition
	if err := db.Where("status = ? AND is_legacy = ? AND ends_at <= ?",
		models.CompetitionStatusActive, false, now).Find(&due).Error; err != nil {
		return err
	}
	for _, c := range due {
		if _, err := CompleteCompetition(s, db, c.ID, ""); err != nil && !errors.Is(err, ErrCompetitionNotActive) {
			fmt.Printf("Error completing competition %d (guild %s): %v\n", c.ID, c.GuildID, err)
		}
	}
	return nil
}

// ParseLegacyEndDate parses a YYYY-MM-DD date (normalized to noon UTC to avoid
// local-timezone calendar shifts) or RFC3339 timestamp for legacy competitions.
func ParseLegacyEndDate(raw string) (*time.Time, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, nil
	}
	if d, err := time.Parse(time.DateOnly, trimmed); err == nil {
		noonUTC := time.Date(d.Year(), d.Month(), d.Day(), 12, 0, 0, 0, time.UTC)
		return &noonUTC, nil
	}
	if ts, err := time.Parse(time.RFC3339, trimmed); err == nil {
		utc := ts.UTC()
		return &utc, nil
	}
	return nil, errors.New("invalid end date; expected YYYY-MM-DD")
}

func AddLegacyWinner(db *gorm.DB, s *discordgo.Session, params LegacyWinnerParams) (*models.PointsCompetition, error) {
	if db == nil {
		return nil, errors.New("database is required")
	}
	name := strings.TrimSpace(params.Name)
	if name == "" {
		return nil, errors.New("competition name is required")
	}
	winnerID := strings.TrimSpace(params.WinnerDiscordID)
	fallback := strings.TrimSpace(params.WinnerNameFallback)
	if winnerID == "" && fallback == "" {
		return nil, errors.New("either a Discord member or winner name is required")
	}
	if winnerID != "" && fallback == "" {
		fallback = common.GetUsernameWithDB(db, s, params.GuildID, winnerID)
	}

	now := time.Now().UTC()
	endTime := now
	if params.CompletedAt != nil {
		endTime = params.CompletedAt.UTC()
	}
	comp := models.PointsCompetition{
		GuildID:            strings.TrimSpace(params.GuildID),
		Name:               truncateAwardText(name, 120),
		StartedByDiscordID: strings.TrimSpace(params.ActorDiscordID),
		StartsAt:           endTime,
		EndsAt:             endTime,
		TiebreakMode:       models.CompetitionTiebreakCoWinners,
		Status:             models.CompetitionStatusCompleted,
		IsLegacy:           true,
		PeriodLabel:        truncateAwardText(strings.TrimSpace(params.PeriodLabel), 80),
		WinnerNameFallback: truncateAwardText(fallback, 120),
		WinnerPoints:       params.WinnerPoints,
		Notes:              truncateAwardText(strings.TrimSpace(params.Notes), 500),
		CompletedAt:        &endTime,
	}
	if winnerID != "" {
		comp.SetWinnerDiscordIDs([]string{winnerID})
	} else {
		comp.SetWinnerDiscordIDs(nil)
	}

	if err := db.Create(&comp).Error; err != nil {
		return nil, err
	}
	watchlistService.LogActivity(db, params.GuildID, nil, params.ActorDiscordID, params.ActorName,
		models.ActivityCategoryConsole, "add_legacy_winner", comp.Name, fallback)
	return &comp, nil
}

func UpdateLegacyWinner(db *gorm.DB, s *discordgo.Session, guildID string, compID uint, params LegacyWinnerParams) (*models.PointsCompetition, error) {
	if db == nil {
		return nil, errors.New("database is required")
	}
	var comp models.PointsCompetition
	if err := db.Where("id = ? AND guild_id = ?", compID, guildID).First(&comp).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrCompetitionNotFound
		}
		return nil, err
	}
	if !comp.IsLegacy {
		return nil, ErrNotLegacyCompetition
	}

	name := strings.TrimSpace(params.Name)
	if name == "" {
		return nil, errors.New("competition name is required")
	}
	winnerID := strings.TrimSpace(params.WinnerDiscordID)
	fallback := strings.TrimSpace(params.WinnerNameFallback)
	if winnerID == "" && fallback == "" {
		return nil, errors.New("either a Discord member or winner name is required")
	}
	if winnerID != "" && fallback == "" {
		fallback = common.GetUsernameWithDB(db, s, guildID, winnerID)
	}

	comp.Name = truncateAwardText(name, 120)
	comp.PeriodLabel = truncateAwardText(strings.TrimSpace(params.PeriodLabel), 80)
	comp.WinnerNameFallback = truncateAwardText(fallback, 120)
	comp.WinnerPoints = params.WinnerPoints
	comp.Notes = truncateAwardText(strings.TrimSpace(params.Notes), 500)
	if params.CompletedAt != nil {
		endTime := params.CompletedAt.UTC()
		comp.StartsAt = endTime
		comp.EndsAt = endTime
		comp.CompletedAt = &endTime
	}
	if winnerID != "" {
		comp.SetWinnerDiscordIDs([]string{winnerID})
	} else {
		comp.SetWinnerDiscordIDs(nil)
	}

	if err := db.Save(&comp).Error; err != nil {
		return nil, err
	}
	return &comp, nil
}

func DeleteLegacyWinner(db *gorm.DB, guildID string, compID uint) error {
	if db == nil {
		return errors.New("database is required")
	}
	var comp models.PointsCompetition
	if err := db.Where("id = ? AND guild_id = ?", compID, guildID).First(&comp).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrCompetitionNotFound
		}
		return err
	}
	if !comp.IsLegacy {
		return ErrNotLegacyCompetition
	}
	return db.Delete(&comp).Error
}

func BuildHallOfFame(
	db *gorm.DB,
	s *discordgo.Session,
	guildID string,
	history []models.PointsCompetition,
) []HallOfFameEntry {
	byKey := make(map[string]*HallOfFameEntry)
	for _, comp := range history {
		if comp.Status != models.CompetitionStatusCompleted {
			continue
		}
		ids := comp.WinnerDiscordIDsSlice()
		if len(ids) > 0 {
			for _, id := range ids {
				key := "id:" + id
				entry, ok := byKey[key]
				if !ok {
					name := comp.WinnerNameFallback
					if name == "" && db != nil {
						name = common.GetUsernameWithDB(db, s, guildID, id)
					}
					if name == "" {
						name = id
					}
					entry = &HallOfFameEntry{
						Key:       key,
						DiscordID: id,
						Username:  name,
					}
					byKey[key] = entry
				}
				entry.Wins++
				if comp.IsLegacy {
					entry.LegacyWins++
				}
				if comp.WinnerPoints > entry.BestPoints {
					entry.BestPoints = comp.WinnerPoints
				}
			}
			continue
		}
		if fallback := strings.TrimSpace(comp.WinnerNameFallback); fallback != "" {
			key := "name:" + strings.ToLower(fallback)
			entry, ok := byKey[key]
			if !ok {
				entry = &HallOfFameEntry{
					Key:      key,
					Username: fallback,
				}
				byKey[key] = entry
			}
			entry.Wins++
			if comp.IsLegacy {
				entry.LegacyWins++
			}
			if comp.WinnerPoints > entry.BestPoints {
				entry.BestPoints = comp.WinnerPoints
			}
		}
	}

	out := make([]HallOfFameEntry, 0, len(byKey))
	for _, entry := range byKey {
		out = append(out, *entry)
	}
	// Sort by Wins DESC, BestPoints DESC, Username ASC
	for i := 0; i < len(out); i++ {
		for j := i + 1; j < len(out); j++ {
			if out[j].Wins > out[i].Wins ||
				(out[j].Wins == out[i].Wins && out[j].BestPoints > out[i].BestPoints) ||
				(out[j].Wins == out[i].Wins && out[j].BestPoints == out[i].BestPoints && strings.ToLower(out[j].Username) < strings.ToLower(out[i].Username)) {
				out[i], out[j] = out[j], out[i]
			}
		}
	}
	return out
}
