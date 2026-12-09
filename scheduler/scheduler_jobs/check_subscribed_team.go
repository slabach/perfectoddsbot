package scheduler_jobs

import (
	"fmt"
	"log"
	"perfectOddsBot/models"
	"perfectOddsBot/models/external"
	"perfectOddsBot/services/betService"
	"perfectOddsBot/services/common"
	"perfectOddsBot/services/extService"
	"runtime/debug"
	"strconv"
	"strings"
	"time"

	"github.com/bwmarrin/discordgo"
	"gorm.io/gorm"
)

func matchesESPNTeam(team external.ESPN_Team, subscribed string) bool {
	want := strings.TrimSpace(subscribed)
	if want == "" {
		return false
	}
	candidates := []string{
		team.ShortDisplayName,
		team.Location,
		team.DisplayName,
		team.Name,
		team.Abbreviation,
	}
	for _, c := range candidates {
		if strings.EqualFold(strings.TrimSpace(c), want) {
			return true
		}
	}
	return false
}

func matchesSportSubscription(comp external.ESPN_Competitor, sub models.GuildSportSubscription) bool {
	if sub.TeamID != "" && comp.ID != "" && strings.EqualFold(strings.TrimSpace(comp.ID), strings.TrimSpace(sub.TeamID)) {
		return true
	}
	if matchesESPNTeam(comp.Team, sub.TeamName) || matchesESPNTeam(comp.Team, sub.TeamID) {
		return true
	}
	if strings.EqualFold(strings.TrimSpace(sub.Sport), "college") {
		wantKey := extService.CanonicalCollegeTeamKey(sub.TeamName)
		if wantKey == "" {
			wantKey = extService.CanonicalCollegeTeamKey(sub.TeamID)
		}
		if wantKey != "" {
			for _, candidate := range []string{comp.Team.ShortDisplayName, comp.Team.Location} {
				if extService.CanonicalCollegeTeamKey(candidate) == wantKey {
					return true
				}
			}
		}
	}
	return false
}

func loadActivePremiumGuilds(db *gorm.DB) (map[string]models.Guild, error) {
	var guilds []models.Guild
	if err := db.Where("premium_enabled = ? OR manual_premium_override = ? OR premium_trial_ends_at > ?",
		true, true, time.Now().UTC()).Find(&guilds).Error; err != nil {
		return nil, err
	}
	out := make(map[string]models.Guild, len(guilds))
	for _, g := range guilds {
		if g.HasPremiumAccess() && strings.TrimSpace(g.BetChannelID) != "" {
			out[g.GuildID] = g
		}
	}
	return out, nil
}

func loadSportSubscriptionsForGuilds(db *gorm.DB, subSport string, guilds map[string]models.Guild) ([]models.GuildSportSubscription, error) {
	if len(guilds) == 0 {
		return nil, nil
	}
	guildIDs := make([]string, 0, len(guilds))
	for gid := range guilds {
		guildIDs = append(guildIDs, gid)
	}

	var subs []models.GuildSportSubscription
	if err := db.Where("sport = ? AND guild_id IN ?", subSport, guildIDs).Find(&subs).Error; err != nil {
		return nil, err
	}

	// Include legacy guild.SubscribedTeam for "college" if not already present in GuildSportSubscription.
	if subSport == "college" {
		seen := make(map[string]bool, len(subs))
		for _, sub := range subs {
			seen[sub.GuildID+":"+strings.ToLower(strings.TrimSpace(sub.TeamName))] = true
		}
		for _, g := range guilds {
			if g.SubscribedTeam == nil {
				continue
			}
			team := strings.TrimSpace(*g.SubscribedTeam)
			if team == "" {
				continue
			}
			key := g.GuildID + ":" + strings.ToLower(team)
			if !seen[key] {
				subs = append(subs, models.GuildSportSubscription{
					GuildID:  g.GuildID,
					Sport:    "college",
					TeamID:   team,
					TeamName: team,
				})
			}
		}
	}

	return subs, nil
}

// CheckSubscribedCFBTeam runs strictly on the paid CFBD Aug–Feb 9 AM cron schedule,
// and short-circuits with 0 CFBD API calls if no premium/trial guilds subscribe to a college team.
func CheckSubscribedCFBTeam(s *discordgo.Session, db *gorm.DB) (err error) {
	defer func() {
		if r := recover(); r != nil {
			log.Println("Recovered in CheckSubscribedCFBTeam", r)
			debug.PrintStack()
			err = fmt.Errorf("panic recovered in CheckSubscribedCFBTeam: %v", r)
		}
	}()

	if !extService.IsCFBInSeason(time.Now().UTC()) {
		return nil
	}

	guilds, err := loadActivePremiumGuilds(db)
	if err != nil {
		return err
	}
	subs, err := loadSportSubscriptionsForGuilds(db, "college", guilds)
	if err != nil || len(subs) == 0 {
		return err
	}

	cfbdList, err := extService.GetCFBGames()
	if err != nil {
		common.SendError(s, nil, err, db)
		return err
	}

	now := time.Now().UTC()
	for _, sub := range subs {
		guild, ok := guilds[sub.GuildID]
		if !ok {
			continue
		}
		target := strings.TrimSpace(sub.TeamName)
		if target == "" {
			continue
		}
		for _, game := range cfbdList {
			if (game.HomeScore != nil && game.AwayScore != nil) || !game.StartDate.After(now) {
				continue
			}
			if strings.EqualFold(strings.TrimSpace(game.HomeTeam), target) || strings.EqualFold(strings.TrimSpace(game.AwayTeam), target) {
				if autoErr := betService.AutoCreateCFBBet(s, db, guild.GuildID, guild.BetChannelID, strconv.Itoa(game.ID)); autoErr != nil {
					log.Printf("CheckSubscribedCFBTeam guild=%s team=%q game=%d error: %v", guild.GuildID, target, game.ID, autoErr)
					continue
				}
			}
		}
	}

	return nil
}

// CheckSubscribedESPNTeamSport checks upcoming games for any ESPN-backed team sport
// ("cbb", "nfl", "nba", "mlb", "nhl") and auto-posts Spread bets for subscribed guilds.
func CheckSubscribedESPNTeamSport(s *discordgo.Session, db *gorm.DB, sportKey string) (err error) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("Recovered in CheckSubscribedESPNTeamSport(%s): %v", sportKey, r)
			debug.PrintStack()
			err = fmt.Errorf("panic recovered in CheckSubscribedESPNTeamSport(%s): %v", sportKey, r)
		}
	}()

	cfg, ok := extService.GetSportConfig(sportKey)
	if !ok || cfg.Provider != "espn" || cfg.IsCombat {
		return nil
	}

	guilds, err := loadActivePremiumGuilds(db)
	if err != nil {
		return err
	}
	subs, err := loadSportSubscriptionsForGuilds(db, cfg.SubscriptionSport, guilds)
	if err != nil || len(subs) == 0 {
		return err
	}

	espnList, err := extService.GetESPNGames(cfg.Key)
	if err != nil || len(espnList) == 0 {
		return err
	}

	now := time.Now().UTC()
	// For daily sports (NBA/MLB/NHL/CBB), post within 24h of start so we don't flood channels days early.
	maxHorizon := 24 * time.Hour
	if cfg.WeeklyLineRefresh {
		maxHorizon = 7 * 24 * time.Hour
	}

	for _, sub := range subs {
		guild, ok := guilds[sub.GuildID]
		if !ok {
			continue
		}
		for _, game := range espnList {
			if game.Status.Type.Name == "STATUS_FINAL" || game.Status.Type.Completed || len(game.Competitions) == 0 {
				continue
			}
			if startTime, pErr := parseESPNDate(game.Date); pErr == nil {
				if !startTime.After(now) || startTime.Sub(now) > maxHorizon {
					continue
				}
			}
			for _, comp := range game.Competitions[0].Competitors {
				if matchesSportSubscription(comp, sub) {
					if autoErr := betService.AutoCreateSportsBet(s, db, &guild, cfg.Key, game.ID, ""); autoErr != nil {
						log.Printf("CheckSubscribedESPNTeamSport(%s) guild=%s team=%q game=%s error: %v",
							cfg.Key, guild.GuildID, sub.TeamName, game.ID, autoErr)
					}
					break
				}
			}
		}
	}

	return nil
}

// CheckSubscribedCBBTeam kept as a backwards-compatible wrapper.
func CheckSubscribedCBBTeam(s *discordgo.Session, db *gorm.DB) error {
	return CheckSubscribedESPNTeamSport(s, db, "cbb")
}

// CheckSubscribedUFC checks upcoming UFC events within 72 hours and auto-posts the Main Event
// Moneyline bet for every Premium/trial server subscribed to UFC Main Events.
func CheckSubscribedUFC(s *discordgo.Session, db *gorm.DB) (err error) {
	defer func() {
		if r := recover(); r != nil {
			log.Println("Recovered in CheckSubscribedUFC", r)
			debug.PrintStack()
			err = fmt.Errorf("panic recovered in CheckSubscribedUFC: %v", r)
		}
	}()

	guilds, err := loadActivePremiumGuilds(db)
	if err != nil {
		return err
	}
	subs, err := loadSportSubscriptionsForGuilds(db, "mma", guilds)
	if err != nil || len(subs) == 0 {
		return err
	}

	events, err := extService.GetESPNGames("mma")
	if err != nil || len(events) == 0 {
		return err
	}

	now := time.Now().UTC()
	const ufcHorizon = 72 * time.Hour

	for _, ev := range events {
		mainComp, ok := extService.PickUFCMainEventComp(ev)
		if !ok || mainComp.Status.Type.Completed || mainComp.Status.Type.Name == "STATUS_FINAL" {
			continue
		}
		dateStr := mainComp.Date
		if strings.TrimSpace(dateStr) == "" {
			dateStr = mainComp.StartDate
		}
		if strings.TrimSpace(dateStr) == "" {
			dateStr = ev.Date
		}
		if startTime, pErr := parseESPNDate(dateStr); pErr == nil {
			if !startTime.After(now) || startTime.Sub(now) > ufcHorizon {
				continue
			}
		}

		for _, sub := range subs {
			guild, ok := guilds[sub.GuildID]
			if !ok {
				continue
			}
			if autoErr := betService.AutoCreateSportsBet(s, db, &guild, "mma", ev.ID, mainComp.ID); autoErr != nil {
				log.Printf("CheckSubscribedUFC guild=%s event=%s comp=%s error: %v", guild.GuildID, ev.ID, mainComp.ID, autoErr)
			}
		}
	}

	return nil
}

func parseESPNDate(raw string) (time.Time, error) {
	for _, layout := range []string{time.RFC3339, "2006-01-02T15:04Z"} {
		if t, err := time.Parse(layout, raw); err == nil {
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("unable to parse ESPN date %q", raw)
}
