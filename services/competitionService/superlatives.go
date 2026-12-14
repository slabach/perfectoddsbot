package competitionService

import (
	"fmt"
	"math"
	"perfectOddsBot/models"
	"perfectOddsBot/services/common"
	"perfectOddsBot/services/i18n"
	"strings"
	"time"

	"github.com/bwmarrin/discordgo"
	"gorm.io/gorm"
)

const sharpshooterMinSettledBets = 3

// ComputeSuperlatives computes automated end-of-competition superlatives from guild activity
// strictly within [startsAt, endsAt]. Categories with zero qualifying activity are omitted.
func ComputeSuperlatives(
	db *gorm.DB,
	s *discordgo.Session,
	guild *models.Guild,
	startsAt time.Time,
	endsAt time.Time,
) []models.CompetitionAward {
	if db == nil || guild == nil || strings.TrimSpace(guild.GuildID) == "" {
		return []models.CompetitionAward{}
	}
	guildID := guild.GuildID
	locale := i18n.GuildLocale(guild)
	awards := make([]models.CompetitionAward, 0, 6)

	resolveName := func(discordID string) string {
		name := common.GetUsernameWithDB(db, s, guildID, discordID)
		if strings.TrimSpace(name) == "" {
			return discordID
		}
		return name
	}

	// 1. Biggest Degenerate: highest total amount wagered across bets & parlays created in window.
	type wagerAgg struct {
		DiscordID string
		Total     float64
		Count     int
	}
	wagerByUser := make(map[string]*wagerAgg)
	var straightWagers []struct {
		DiscordID string
		Total     float64
		Cnt       int
	}
	db.Table("bet_entries").
		Select("users.discord_id AS discord_id, COALESCE(SUM(bet_entries.amount), 0) AS total, COUNT(*) AS cnt").
		Joins("JOIN bets ON bets.id = bet_entries.bet_id").
		Joins("JOIN users ON users.id = bet_entries.user_id").
		Where("bets.guild_id = ? AND bet_entries.deleted_at IS NULL AND bets.deleted_at IS NULL AND bet_entries.created_at BETWEEN ? AND ?",
			guildID, startsAt, endsAt).
		Group("users.discord_id").
		Scan(&straightWagers)
	for _, r := range straightWagers {
		if r.DiscordID == "" || r.Total <= 0 {
			continue
		}
		wagerByUser[r.DiscordID] = &wagerAgg{DiscordID: r.DiscordID, Total: r.Total, Count: r.Cnt}
	}

	var parlayWagers []struct {
		DiscordID string
		Total     float64
		Cnt       int
	}
	db.Table("parlays").
		Select("users.discord_id AS discord_id, COALESCE(SUM(parlays.amount), 0) AS total, COUNT(*) AS cnt").
		Joins("JOIN users ON users.id = parlays.user_id").
		Where("parlays.guild_id = ? AND parlays.deleted_at IS NULL AND parlays.created_at BETWEEN ? AND ?",
			guildID, startsAt, endsAt).
		Group("users.discord_id").
		Scan(&parlayWagers)
	for _, r := range parlayWagers {
		if r.DiscordID == "" || r.Total <= 0 {
			continue
		}
		agg, ok := wagerByUser[r.DiscordID]
		if !ok {
			agg = &wagerAgg{DiscordID: r.DiscordID}
			wagerByUser[r.DiscordID] = agg
		}
		agg.Total += r.Total
		agg.Count += r.Cnt
	}

	var topDegen *wagerAgg
	for _, agg := range wagerByUser {
		if topDegen == nil || agg.Total > topDegen.Total || (agg.Total == topDegen.Total && agg.Count > topDegen.Count) {
			topDegen = agg
		}
	}
	if topDegen != nil && topDegen.Total > 0 {
		awards = append(awards, models.CompetitionAward{
			Key:             "biggest_degenerate",
			Emoji:           "🎲",
			Title:           i18n.T(locale, "competition.award.biggest_degenerate", nil),
			WinnerDiscordID: topDegen.DiscordID,
			WinnerName:      resolveName(topDegen.DiscordID),
			Detail: i18n.T(locale, "competition.award.biggest_degenerate_detail", map[string]any{
				"amount": common.FormatCurrency(guild, topDegen.Total),
				"bets":   topDegen.Count,
			}),
		})
	}

	// 2. Worst Bad Beat: largest single settled loss across bets (resolved_at) & lost parlays.
	var badBeatDiscordID string
	var badBeatLoss float64
	var badBeatDesc string

	var lostEntries []struct {
		DiscordID   string
		Amount      int
		FinalPayout *float64
		Description string
	}
	db.Table("bet_entries").
		Select("users.discord_id AS discord_id, bet_entries.amount AS amount, bet_entries.final_payout AS final_payout, bets.description AS description").
		Joins("JOIN bets ON bets.id = bet_entries.bet_id").
		Joins("JOIN users ON users.id = bet_entries.user_id").
		Where("bets.guild_id = ? AND bet_entries.deleted_at IS NULL AND bets.deleted_at IS NULL AND bets.resolved_at BETWEEN ? AND ? AND bet_entries.won = ?",
			guildID, startsAt, endsAt, false).
		Scan(&lostEntries)
	for _, e := range lostEntries {
		refund := 0.0
		if e.FinalPayout != nil && *e.FinalPayout > 0 {
			refund = *e.FinalPayout
		}
		netLoss := float64(e.Amount) - refund
		if netLoss > badBeatLoss {
			badBeatLoss = netLoss
			badBeatDiscordID = e.DiscordID
			badBeatDesc = truncateAwardText(e.Description, 60)
		}
	}

	var lostParlays []struct {
		DiscordID string
		Amount    int
	}
	db.Table("parlays").
		Select("users.discord_id AS discord_id, parlays.amount AS amount").
		Joins("JOIN users ON users.id = parlays.user_id").
		Where("parlays.guild_id = ? AND parlays.deleted_at IS NULL AND parlays.status = ? AND parlays.updated_at BETWEEN ? AND ?",
			guildID, "lost", startsAt, endsAt).
		Scan(&lostParlays)
	for _, p := range lostParlays {
		if float64(p.Amount) > badBeatLoss {
			badBeatLoss = float64(p.Amount)
			badBeatDiscordID = p.DiscordID
			badBeatDesc = "Parlay"
		}
	}

	if badBeatDiscordID != "" && badBeatLoss > 0 {
		awards = append(awards, models.CompetitionAward{
			Key:             "worst_bad_beat",
			Emoji:           "💀",
			Title:           i18n.T(locale, "competition.award.worst_bad_beat", nil),
			WinnerDiscordID: badBeatDiscordID,
			WinnerName:      resolveName(badBeatDiscordID),
			Detail: i18n.T(locale, "competition.award.worst_bad_beat_detail", map[string]any{
				"amount": common.FormatCurrency(guild, badBeatLoss),
				"desc":   badBeatDesc,
			}),
		})
	}

	// 3. Sharpshooter: highest win % with at least 3 settled bets in [startsAt, endsAt].
	var sharpRows []struct {
		DiscordID string
		Won       bool
	}
	db.Table("bet_entries").
		Select("users.discord_id AS discord_id, bet_entries.won AS won").
		Joins("JOIN bets ON bets.id = bet_entries.bet_id").
		Joins("JOIN users ON users.id = bet_entries.user_id").
		Where("bets.guild_id = ? AND bet_entries.deleted_at IS NULL AND bets.deleted_at IS NULL AND bets.resolved_at BETWEEN ? AND ? AND bet_entries.won IS NOT NULL",
			guildID, startsAt, endsAt).
		Scan(&sharpRows)

	type recordAgg struct {
		DiscordID string
		Wins      int
		Losses    int
	}
	recMap := make(map[string]*recordAgg)
	for _, r := range sharpRows {
		if r.DiscordID == "" {
			continue
		}
		rec, ok := recMap[r.DiscordID]
		if !ok {
			rec = &recordAgg{DiscordID: r.DiscordID}
			recMap[r.DiscordID] = rec
		}
		if r.Won {
			rec.Wins++
		} else {
			rec.Losses++
		}
	}
	var bestSharp *recordAgg
	bestPct := -1.0
	for _, rec := range recMap {
		total := rec.Wins + rec.Losses
		if total < sharpshooterMinSettledBets {
			continue
		}
		pct := float64(rec.Wins) / float64(total) * 100.0
		if pct > bestPct || (pct == bestPct && bestSharp != nil && rec.Wins > bestSharp.Wins) {
			bestPct = pct
			bestSharp = rec
		}
	}
	if bestSharp != nil && bestSharp.Wins > 0 {
		awards = append(awards, models.CompetitionAward{
			Key:             "sharpshooter",
			Emoji:           "🎯",
			Title:           i18n.T(locale, "competition.award.sharpshooter", nil),
			WinnerDiscordID: bestSharp.DiscordID,
			WinnerName:      resolveName(bestSharp.DiscordID),
			Detail: i18n.T(locale, "competition.award.sharpshooter_detail", map[string]any{
				"pct":    int(math.Round(bestPct)),
				"wins":   bestSharp.Wins,
				"losses": bestSharp.Losses,
			}),
		})
	}

	// 4. Biggest Underdog Hit: highest positive American odds (>= 100) won in window.
	var winEntries []struct {
		DiscordID   string
		Option      int
		EntryOdds   *int
		Odds1       int
		Odds2       int
		Description string
	}
	db.Table("bet_entries").
		Select("users.discord_id AS discord_id, bet_entries.option AS option, bet_entries.odds AS entry_odds, bets.odds1 AS odds1, bets.odds2 AS odds2, bets.description AS description").
		Joins("JOIN bets ON bets.id = bet_entries.bet_id").
		Joins("JOIN users ON users.id = bet_entries.user_id").
		Where("bets.guild_id = ? AND bet_entries.deleted_at IS NULL AND bets.deleted_at IS NULL AND bets.resolved_at BETWEEN ? AND ? AND bet_entries.won = ?",
			guildID, startsAt, endsAt, true).
		Scan(&winEntries)

	var dogWinnerID string
	var dogBestOdds int
	var dogDesc string
	for _, e := range winEntries {
		effOdds := 0
		if e.EntryOdds != nil {
			effOdds = *e.EntryOdds
		} else if e.Option == 1 {
			effOdds = e.Odds1
		} else if e.Option == 2 {
			effOdds = e.Odds2
		}
		if effOdds >= 100 && effOdds > dogBestOdds {
			dogBestOdds = effOdds
			dogWinnerID = e.DiscordID
			dogDesc = truncateAwardText(e.Description, 60)
		}
	}
	if dogWinnerID != "" && dogBestOdds >= 100 {
		awards = append(awards, models.CompetitionAward{
			Key:             "biggest_underdog",
			Emoji:           "🚀",
			Title:           i18n.T(locale, "competition.award.biggest_underdog", nil),
			WinnerDiscordID: dogWinnerID,
			WinnerName:      resolveName(dogWinnerID),
			Detail: i18n.T(locale, "competition.award.biggest_underdog_detail", map[string]any{
				"odds": fmt.Sprintf("+%d", dogBestOdds),
				"desc": dogDesc,
			}),
		})
	}

	// 5. Chaos Agent: most cards drawn from CardDrawHistory (never purged CardPlayHistory).
	var chaosTop struct {
		UserDiscordID string
		Cnt           int
	}
	db.Table("card_draw_histories").
		Select("user_discord_id, COUNT(*) AS cnt").
		Where("guild_id = ? AND deleted_at IS NULL AND created_at BETWEEN ? AND ?",
			guildID, startsAt, endsAt).
		Group("user_discord_id").
		Order("cnt DESC").
		Limit(1).
		Scan(&chaosTop)
	if chaosTop.UserDiscordID != "" && chaosTop.Cnt > 0 {
		awards = append(awards, models.CompetitionAward{
			Key:             "chaos_agent",
			Emoji:           "🃏",
			Title:           i18n.T(locale, "competition.award.chaos_agent", nil),
			WinnerDiscordID: chaosTop.UserDiscordID,
			WinnerName:      resolveName(chaosTop.UserDiscordID),
			Detail: i18n.T(locale, "competition.award.chaos_agent_detail", map[string]any{
				"count": chaosTop.Cnt,
			}),
		})
	}

	// 6. Top Critic: most watchlist ratings submitted in window.
	var criticTop struct {
		UserDiscordID string
		Cnt           int
	}
	db.Table("watchlist_ratings").
		Select("user_discord_id, COUNT(*) AS cnt").
		Where("guild_id = ? AND deleted_at IS NULL AND created_at BETWEEN ? AND ?",
			guildID, startsAt, endsAt).
		Group("user_discord_id").
		Order("cnt DESC").
		Limit(1).
		Scan(&criticTop)
	if criticTop.UserDiscordID != "" && criticTop.Cnt > 0 {
		awards = append(awards, models.CompetitionAward{
			Key:             "top_critic",
			Emoji:           "🎬",
			Title:           i18n.T(locale, "competition.award.top_critic", nil),
			WinnerDiscordID: criticTop.UserDiscordID,
			WinnerName:      resolveName(criticTop.UserDiscordID),
			Detail: i18n.T(locale, "competition.award.top_critic_detail", map[string]any{
				"count": criticTop.Cnt,
			}),
		})
	}

	return awards
}

func truncateAwardText(s string, max int) string {
	s = strings.TrimSpace(s)
	runes := []rune(s)
	if len(runes) <= max {
		return s
	}
	return string(runes[:max-1]) + "…"
}
