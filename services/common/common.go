package common

import (
	"errors"
	"fmt"
	"log"
	"math"
	"net/http"
	"net/url"
	"os"
	"perfectOddsBot/models"
	"perfectOddsBot/models/external"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/bwmarrin/discordgo"
	"gorm.io/gorm"
)

const espnDefaultUserAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"

var (
	externalHTTPClient     = &http.Client{Timeout: 12 * time.Second}
	cfbdHTTPClient         = &http.Client{Timeout: 30 * time.Second}
	cfbdHTTPClientOverride *http.Client
	cfbdRetryDelay         = 2 * time.Second
	espnHTTPClientOnce     sync.Once
	espnHTTPClient         *http.Client
	espnHTTPClientOverride *http.Client
)

func getCFBDHTTPClient() *http.Client {
	if cfbdHTTPClientOverride != nil {
		return cfbdHTTPClientOverride
	}
	return cfbdHTTPClient
}

func getESPNHTTPClient() *http.Client {
	if espnHTTPClientOverride != nil {
		return espnHTTPClientOverride
	}
	espnHTTPClientOnce.Do(func() {
		transport := http.DefaultTransport.(*http.Transport).Clone()
		if rawProxy := strings.TrimSpace(os.Getenv("ESPN_PROXY_URL")); rawProxy != "" {
			if proxyURL, err := url.Parse(rawProxy); err == nil && proxyURL.Scheme != "" && proxyURL.Host != "" {
				transport.Proxy = http.ProxyURL(proxyURL)
			} else {
				log.Printf("Invalid ESPN_PROXY_URL ignored: %v", err)
			}
		}
		espnHTTPClient = &http.Client{
			Timeout:   12 * time.Second,
			Transport: transport,
		}
	})
	return espnHTTPClient
}

func IsAdmin(s *discordgo.Session, i *discordgo.InteractionCreate) bool {
	if i.Member == nil {
		return false
	}

	for _, roleID := range i.Member.Roles {
		role, err := s.State.Role(i.GuildID, roleID)
		if err != nil || role == nil {
			roles, err := s.GuildRoles(i.GuildID)
			if err != nil {
				log.Printf("Error fetching roles from API: %v", err)
				continue
			}

			for _, r := range roles {
				if r.ID == roleID {
					role = r
					break
				}
			}

			if role == nil {
				log.Printf("Role %s not found in guild %s", roleID, i.GuildID)
				continue
			}
		}

		if role.Permissions&discordgo.PermissionAdministrator != 0 {
			return true
		}
	}

	return false
}

func SendError(s *discordgo.Session, i *discordgo.InteractionCreate, err error, db *gorm.DB) {
	fmt.Println(err)

	guildId := ""
	if i != nil {
		guildId = i.GuildID
		localErr := s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseChannelMessageWithSource,
			Data: &discordgo.InteractionResponseData{
				Content: fmt.Sprintf("An error occured: %v", err),
				Flags:   discordgo.MessageFlagsEphemeral,
			},
		})
		if localErr != nil {
			errStr := localErr.Error()
			if strings.Contains(errStr, "expired") || strings.Contains(errStr, "invalid character") {
				_, followUpErr := s.FollowupMessageCreate(i.Interaction, true, &discordgo.WebhookParams{
					Content: fmt.Sprintf("An error occured: %v", err),
					Flags:   discordgo.MessageFlagsEphemeral,
				})
				if followUpErr != nil {
					log.Printf("Error sending interaction (expired): %v", localErr)
				}
			} else {
				log.Printf("Error sending interaction: %v", localErr)
			}
		}
	}
	errLog := models.ErrorLog{
		GuildID: guildId,
		Message: fmt.Sprintf("%v", err),
	}
	db.Create(&errLog)
}

func FormatOdds(odds float64) string {
	response := ""

	if odds == float64(int(odds)) {
		response = strconv.Itoa(int(odds))
	} else {
		response = fmt.Sprintf("%.1f", odds)
	}

	if odds > 0 {
		return fmt.Sprintf("+%s", response)
	}
	return response
}

// EqualOddsForOptionCount returns house-vigged (~5% edge) American odds for an N-option equal-odds market.
// 2 options -> -110; 3..10 options -> +185, +280, +375, +470, +565, +660, +755, +850.
func EqualOddsForOptionCount(n int) int {
	if n <= 2 {
		return -110
	}
	raw := ((float64(n) / 1.05) - 1.0) * 100.0
	rounded := int(math.Floor(raw/5.0)) * 5
	if rounded < 100 {
		return 100
	}
	return rounded
}

// OptionNumberEmoji returns the Discord number keycap emoji for 1..10 (or "#N" fallback).
func OptionNumberEmoji(option int) string {
	emojis := []string{"1️⃣", "2️⃣", "3️⃣", "4️⃣", "5️⃣", "6️⃣", "7️⃣", "8️⃣", "9️⃣", "🔟"}
	if option >= 1 && option <= len(emojis) {
		return emojis[option-1]
	}
	return fmt.Sprintf("#%d", option)
}

func CalculatePayout(amount int, option int, bet models.Bet) float64 {
	return CalculatePayoutWithOdds(amount, bet.OptionOdds(option))
}

func CalculatePayoutWithOdds(amount int, odds int) float64 {
	if odds == 0 {
		odds = -110
	}
	if odds > 0 {
		return float64(amount + (amount*odds)/100)
	}

	return float64(amount + (amount*100)/-odds)
}

func CalculateEntryPayout(entry models.BetEntry, bet models.Bet) float64 {
	if entry.Odds != nil && *entry.Odds != 0 {
		return CalculatePayoutWithOdds(entry.Amount, *entry.Odds)
	}
	return CalculatePayout(entry.Amount, entry.Option, bet)
}

// PremiumSKUID returns the configured Discord Server Subscription SKU ID for Premium sports, if set.
func PremiumSKUID() string {
	return strings.Trim(strings.TrimSpace(os.Getenv("DISCORD_PREMIUM_SKU_ID")), `"'`)
}

// SendPremiumRequired responds ephemerally to a Discord interaction explaining Premium Sports
// and attaching a 1-click Discord PremiumButton (when DISCORD_PREMIUM_SKU_ID is configured)
// plus a 1-click "Start 14-Day Free Trial" button for eligible admins.
func SendPremiumRequired(s *discordgo.Session, i *discordgo.InteractionCreate, db *gorm.DB, guild *models.Guild) {
	if s == nil || i == nil {
		return
	}

	skuID := PremiumSKUID()
	isAdmin := IsAdmin(s, i)
	canTrial := guild != nil && guild.CanStartPremiumTrial()

	desc := "Live odds, auto-closing, and auto-resolving bets across **NFL, NBA, MLB, NHL, EPL, UFC, CFB & CBB** — plus automatic team & UFC Main Event subscriptions — require a **Premium Server Subscription** ($4.99/mo, unlocks for every member in the server)."
	if canTrial {
		if isAdmin {
			desc += "\n\n🎁 **This server is eligible for a free 14-day trial** — click below to activate it immediately with no credit card required!"
		} else {
			desc += "\n\n🎁 Ask a server admin to activate this server's **free 14-day trial** in Discord or via `/config`."
		}
	}

	embed := &discordgo.MessageEmbed{
		Title:       "★ Premium All-Sports Subscription Required",
		Description: desc,
		Color:       0xf59e0b,
		Footer: &discordgo.MessageEmbedFooter{
			Text: "Server Points • Manage anytime in /config",
		},
	}

	var buttons []discordgo.MessageComponent
	if skuID != "" {
		buttons = append(buttons, discordgo.Button{
			Style: discordgo.PremiumButton,
			SKUID: skuID,
		})
	} else {
		buttons = append(buttons, discordgo.Button{
			Label: "Subscribe on Discord Store",
			Style: discordgo.LinkButton,
			URL:   "https://discord.com/discovery/applications/1277792972418711632/store",
		})
	}
	if canTrial && isAdmin {
		buttons = append(buttons, discordgo.Button{
			Label:    "Start 14-Day Free Trial",
			Style:    discordgo.SuccessButton,
			CustomID: "premium_start_trial",
		})
	}

	data := &discordgo.InteractionResponseData{
		Embeds: []*discordgo.MessageEmbed{embed},
		Flags:  discordgo.MessageFlagsEphemeral,
	}
	if len(buttons) > 0 {
		data.Components = []discordgo.MessageComponent{
			discordgo.ActionsRow{Components: buttons},
		}
	}

	if err := s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseChannelMessageWithSource,
		Data: data,
	}); err != nil {
		_, _ = s.FollowupMessageCreate(i.Interaction, true, &discordgo.WebhookParams{
			Embeds:     data.Embeds,
			Components: data.Components,
			Flags:      discordgo.MessageFlagsEphemeral,
		})
	}
}

func CalculateSimplePayout(amount float64) float64 {
	return amount * 2.0
}

func CalculateParlayOddsMultiplier(oddsList []int) float64 {
	if len(oddsList) == 0 {
		return 1.0
	}

	multiplier := 1.0
	for _, odds := range oddsList {
		if odds > 0 {
			multiplier *= (float64(odds) / 100.0) + 1.0
		} else {
			multiplier *= (100.0 / float64(-odds)) + 1.0
		}
	}

	return multiplier
}

func CalculateParlayPayout(amount int, oddsMultiplier float64) float64 {
	return float64(amount) * oddsMultiplier
}

func ParlayMultiplierToAmerican(multiplier float64) int {
	if multiplier <= 1.0 {
		return 0
	}
	if multiplier >= 2.0 {
		return int(math.Round((multiplier - 1.0) * 100.0))
	}
	return -int(math.Round(100.0 / (multiplier - 1.0)))
}

func FormatParlayOdds(multiplier float64) string {
	american := ParlayMultiplierToAmerican(multiplier)
	if american > 0 {
		return fmt.Sprintf("+%d (%.2fx)", american, multiplier)
	}
	if american < 0 {
		return fmt.Sprintf("%d (%.2fx)", american, multiplier)
	}
	return fmt.Sprintf("%.2fx", multiplier)
}

const (
	LaunchActivityCustomID            = "launch_activity"
	InteractionResponseLaunchActivity = discordgo.InteractionResponseType(12)
)

func ResolveWebPortalURL() string {
	raw := strings.TrimRight(strings.Trim(strings.TrimSpace(os.Getenv("WEB_BASE_URL")), `"'`), "/")
	if raw == "" {
		return "https://bot.perfectfall.com"
	}
	return raw
}

// PortalLaunchButtons returns an ActionsRow containing a Launch Discord App
// (LAUNCH_ACTIVITY) button alongside an Open Web Portal link button.
func PortalLaunchButtons(portalURL string) []discordgo.MessageComponent {
	return PortalLaunchButtonsLocalized(portalURL, "Launch Discord App", "Open Web Portal")
}

// PortalLaunchButtonsLocalized returns an ActionsRow containing localized
// Launch Discord App and Open Web Portal buttons, falling back to English when blank.
func PortalLaunchButtonsLocalized(portalURL, launchLabel, portalLabel string) []discordgo.MessageComponent {
	launch := strings.TrimSpace(launchLabel)
	if launch == "" || launch == "portal.launch_app" {
		launch = "Launch Discord App"
	}
	portal := strings.TrimSpace(portalLabel)
	if portal == "" || portal == "portal.open_web" {
		portal = "Open Web Portal"
	}
	return []discordgo.MessageComponent{
		discordgo.ActionsRow{
			Components: []discordgo.MessageComponent{
				discordgo.Button{
					Label:    launch,
					Style:    discordgo.PrimaryButton,
					CustomID: LaunchActivityCustomID,
					Emoji:    &discordgo.ComponentEmoji{Name: "🚀"},
				},
				discordgo.Button{
					Label: portal,
					Style: discordgo.LinkButton,
					URL:   portalURL,
					Emoji: &discordgo.ComponentEmoji{Name: "🌐"},
				},
			},
		},
	}
}

func GetOddsFromBet(bet models.Bet, option int) int {
	return bet.OptionOdds(option)
}

// ResolveBetOptionLabel returns the label for option (1..10), querying bet_options only when option > 2.
func ResolveBetOptionLabel(db *gorm.DB, betID uint, option int, opt1, opt2 string) string {
	if option == 1 {
		return opt1
	}
	if option == 2 {
		return opt2
	}
	if db != nil && betID > 0 {
		var row models.BetOption
		if err := db.Where("bet_id = ? AND option_number = ?", betID, option).First(&row).Error; err == nil && row.Label != "" {
			return row.Label
		}
	}
	return fmt.Sprintf("Option %d", option)
}

// CountUserStoreItem returns the user's current quantity of a Store 2.0 consumable in a guild.
func CountUserStoreItem(db *gorm.DB, guildID, discordID, refKey string) int {
	if db == nil || strings.TrimSpace(guildID) == "" || strings.TrimSpace(discordID) == "" || strings.TrimSpace(refKey) == "" {
		return 0
	}
	var item models.UserStoreItem
	if err := db.Where("guild_id = ? AND user_discord_id = ? AND ref_key = ? AND deleted_at IS NULL",
		guildID, discordID, refKey).First(&item).Error; err != nil {
		return 0
	}
	if item.Quantity < 0 {
		return 0
	}
	return item.Quantity
}

// ConsumeUserStoreItem atomically decrements 1 unit of a Store 2.0 consumable if available.
func ConsumeUserStoreItem(db *gorm.DB, guildID, discordID, refKey string) bool {
	if db == nil || strings.TrimSpace(guildID) == "" || strings.TrimSpace(discordID) == "" || strings.TrimSpace(refKey) == "" {
		return false
	}
	res := db.Model(&models.UserStoreItem{}).
		Where("guild_id = ? AND user_discord_id = ? AND ref_key = ? AND quantity > 0 AND deleted_at IS NULL",
			guildID, discordID, refKey).
		Update("quantity", gorm.Expr("quantity - 1"))
	return res.Error == nil && res.RowsAffected > 0
}

func GetUsernameFromUser(user *discordgo.User) string {
	if user == nil {
		return "Unknown User"
	}
	username := user.GlobalName
	if username == "" {
		username = user.Username
	}
	if username == "" {
		return "Unknown User"
	}
	return username
}

func UpdateUserUsername(db *gorm.DB, user *models.User, username string) {
	if user.Username == nil || *user.Username != username {
		user.Username = &username
		db.Save(user)
	}
}

func GetUsername(s *discordgo.Session, guildId string, userId string) string {
	if guild, err := s.State.Guild(guildId); err == nil && guild != nil {
		for _, member := range guild.Members {
			if member.User != nil && member.User.ID == userId {
				return GetUsernameFromUser(member.User)
			}
		}
	}
	return "Unknown User"
}

func GetUsernameWithDB(db *gorm.DB, s *discordgo.Session, guildId string, userId string) string {
	var user models.User
	if err := db.Where("discord_id = ? AND guild_id = ?", userId, guildId).First(&user).Error; err == nil {
		if user.Username != nil && *user.Username != "" {
			return *user.Username
		}
	}

	if s != nil && s.State != nil {
		if guild, err := s.State.Guild(guildId); err == nil && guild != nil {
			for _, member := range guild.Members {
				if member.User != nil && member.User.ID == userId {
					return GetUsernameFromUser(member.User)
				}
			}
		}
	}

	return "Unknown User"
}

func CFBDWrapper(requestUrl string) (*http.Response, error) {
	var cfbdKey string
	getEnv, ok := os.LookupEnv("ENV")
	if ok == false {
		return nil, fmt.Errorf("ENV not found")
	}

	if getEnv == "production" {
		cfbdKey, ok = os.LookupEnv("CFBD_TOKEN")
		if ok == false {
			return nil, fmt.Errorf("CFBD_TOKEN not set in environment variables")
		}
	} else {
		cfbdKey = os.Getenv("CFBD_TOKEN")
		if cfbdKey == "" {
			return nil, fmt.Errorf("CFBD_TOKEN not set in environment variables")
		}
	}

	client := getCFBDHTTPClient()
	const maxAttempts = 2
	var lastErr error

	for attempt := 1; attempt <= maxAttempts; attempt++ {
		req, err := http.NewRequest("GET", requestUrl, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Add("Authorization", fmt.Sprintf("Bearer %s", cfbdKey))

		resp, err := client.Do(req)
		if err != nil {
			lastErr = err
			if attempt < maxAttempts {
				log.Printf("CFBD request to %s failed (%v); retrying (%d/%d)...", requestUrl, err, attempt+1, maxAttempts)
				if cfbdRetryDelay > 0 {
					time.Sleep(cfbdRetryDelay)
				}
				continue
			}
			return nil, lastErr
		}

		if resp.StatusCode == http.StatusOK {
			return resp, nil
		}

		statusCode := resp.StatusCode
		resp.Body.Close()
		lastErr = fmt.Errorf("CFBD request failed with HTTP %d", statusCode)

		if statusCode >= 500 && attempt < maxAttempts {
			log.Printf("CFBD request to %s failed with HTTP %d; retrying (%d/%d)...", requestUrl, statusCode, attempt+1, maxAttempts)
			if cfbdRetryDelay > 0 {
				time.Sleep(cfbdRetryDelay)
			}
			continue
		}

		return nil, lastErr
	}

	return nil, lastErr
}

func normalizeESPNURL(rawURL string) string {
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return rawURL
	}
	if strings.EqualFold(parsed.Scheme, "http") && strings.EqualFold(parsed.Host, "site.api.espn.com") {
		parsed.Scheme = "https"
		return parsed.String()
	}
	return rawURL
}

func espnFallbackURL(rawURL string) (string, bool) {
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return "", false
	}
	if strings.EqualFold(parsed.Host, "site.api.espn.com") {
		parsed.Scheme = "https"
		parsed.Host = "site.web.api.espn.com"
		return parsed.String(), true
	}
	return "", false
}

func doESPNRequest(client *http.Client, targetURL string) (*http.Response, error) {
	req, err := http.NewRequest("GET", targetURL, nil)
	if err != nil {
		return nil, err
	}

	ua := strings.TrimSpace(os.Getenv("ESPN_USER_AGENT"))
	if ua == "" {
		ua = espnDefaultUserAgent
	}
	req.Header.Set("User-Agent", ua)
	req.Header.Set("Accept", "application/json, text/plain, */*")
	req.Header.Set("Accept-Language", "en-US,en;q=0.9")
	req.Header.Set("Referer", "https://www.espn.com/")
	req.Header.Set("Origin", "https://www.espn.com")

	return client.Do(req)
}

func ESPNWrapper(requestUrl string) (*http.Response, error) {
	client := getESPNHTTPClient()
	targetURL := normalizeESPNURL(requestUrl)

	resp, err := doESPNRequest(client, targetURL)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode == http.StatusOK {
		return resp, nil
	}

	statusCode := resp.StatusCode
	resp.Body.Close()

	if statusCode == http.StatusForbidden || statusCode == http.StatusTooManyRequests {
		if fallbackURL, ok := espnFallbackURL(targetURL); ok {
			log.Printf("ESPN request to %s failed with HTTP %d; retrying via %s", targetURL, statusCode, fallbackURL)
			retryResp, retryErr := doESPNRequest(client, fallbackURL)
			if retryErr == nil {
				if retryResp.StatusCode == http.StatusOK {
					return retryResp, nil
				}
				statusCode = retryResp.StatusCode
				retryResp.Body.Close()
				log.Printf("ESPN fallback request to %s failed with HTTP %d", fallbackURL, statusCode)
			} else {
				log.Printf("ESPN fallback request to %s failed: %v", fallbackURL, retryErr)
			}
		} else {
			log.Printf("ESPN request to %s failed with HTTP %d", targetURL, statusCode)
		}
	} else {
		log.Printf("ESPN request to %s failed with HTTP %d", targetURL, statusCode)
	}

	return nil, fmt.Errorf("ESPN request failed with HTTP %d", statusCode)
}

func PFWrapper(requestUrl string) (*http.Response, error) {
	var pfKey string
	getEnv, ok := os.LookupEnv("ENV")
	if ok == false {
		return nil, fmt.Errorf("ENV not found")
	}

	if getEnv == "production" {
		pfKey, ok = os.LookupEnv("PF_Token")
		if ok == false {
			return nil, fmt.Errorf("PF_Token not set in environment variables")
		}
	} else {
		pfKey = os.Getenv("PF_Token")
		if pfKey == "" {
			return nil, fmt.Errorf("PF_Token not set in environment variables")
		}
	}

	req, err := http.NewRequest("GET", requestUrl, nil)
	if err != nil {
		return nil, err
	}

	req.Header.Add("X-Api-Key", fmt.Sprintf("%s", pfKey))
	resp, err := externalHTTPClient.Do(req)
	if err != nil {
		return nil, err
	}

	if resp.StatusCode != 200 {
		resp.Body.Close()
		return nil, fmt.Errorf("PerfectFall API request failed with HTTP %d", resp.StatusCode)
	}
	return resp, nil
}

func Contains[T comparable](s []T, e T) bool {
	for _, v := range s {
		if v == e {
			return true
		}
	}
	return false
}

func PickLine(lines []external.CFBD_Line) (*external.CFBD_Line, error) {
	preferredProviders := []string{"ESPN Bet", "Draft Kings", "DraftKings", "Bovada"}

	for _, provider := range preferredProviders {
		for _, line := range lines {
			if line.Provider == provider && line.Spread != nil && line.HomeMoneyline != nil && line.AwayMoneyline != nil {
				return &line, nil
			}
		}
	}

	for _, provider := range preferredProviders {
		for _, line := range lines {
			if line.Provider == provider && line.Spread != nil {
				return &line, nil
			}
		}
	}

	return nil, errors.New("no line selected")
}

func hasValidESPNOdds(line *external.ESPN_Line) bool {
	if line == nil {
		return false
	}
	hasSpread := line.Spread != 0 ||
		strings.EqualFold(strings.TrimSpace(line.Details), "EVEN") ||
		line.HomeTeamOdds.SpreadOdds != 0 ||
		line.AwayTeamOdds.SpreadOdds != 0
	hasML := line.HomeTeamOdds.MoneyLine != 0 && line.AwayTeamOdds.MoneyLine != 0
	return hasSpread || hasML
}

func PickESPNLine(lines external.ESPN_Lines) (*external.ESPN_Line, error) {
	preferredProviders := []string{
		"ESPN BET",
		"Draft Kings",
		"DraftKings",
		"DraftKings Sportsbook",
		"Bovada",
		"FanDuel",
		"BetMGM",
		"Caesars",
	}

	for _, provider := range preferredProviders {
		for idx := range lines.Items {
			line := &lines.Items[idx]
			if strings.EqualFold(strings.TrimSpace(line.Provider.Name), provider) && line.HomeTeamOdds.MoneyLine != 0 && line.AwayTeamOdds.MoneyLine != 0 {
				return line, nil
			}
		}
	}

	for _, provider := range preferredProviders {
		for idx := range lines.Items {
			line := &lines.Items[idx]
			if strings.EqualFold(strings.TrimSpace(line.Provider.Name), provider) && hasValidESPNOdds(line) {
				return line, nil
			}
		}
	}

	// Fallback if ESPN renames or swaps sportsbook providers
	for idx := range lines.Items {
		line := &lines.Items[idx]
		if line.HomeTeamOdds.MoneyLine != 0 && line.AwayTeamOdds.MoneyLine != 0 {
			return line, nil
		}
	}
	for idx := range lines.Items {
		line := &lines.Items[idx]
		if hasValidESPNOdds(line) {
			return line, nil
		}
	}

	return nil, errors.New("no line selected")
}

func GetSchoolName(s string) string {
	parts := strings.Fields(s)
	if len(parts) > 1 {
		last := parts[len(parts)-1]
		if strings.HasPrefix(last, "+") || strings.HasPrefix(last, "-") {
			_, err := strconv.ParseFloat(last, 64)
			if err == nil {
				return strings.TrimSuffix(s, " "+last)
			}
		}
	}
	return s
}

// CalculateBetEntryWin determines if a bet entry wins based on the option, score difference, and spread.
// Parameters:
//   - option: 1 for home team + spread, 2 for away team - spread
//   - scoreDiff: homeScore - awayScore
//   - spread: spread value stored from home team's perspective
//   - If away team is favored by 3.5, spread = +3.5
//   - If home team is favored by 3.5, spread = -3.5
//
// Returns true if the bet entry wins, false otherwise.
func CalculateBetEntryWin(option int, scoreDiff int, spread float64) bool {
	if option == 1 {
		return float64(scoreDiff) > -spread
	} else {
		return float64(-scoreDiff) > spread
	}
}
