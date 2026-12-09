package extService

import (
	"encoding/json"
	"fmt"
	"log"
	"perfectOddsBot/models/external"
	"perfectOddsBot/services/common"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	collegeTeamsCacheTTL     = 24 * time.Hour
	collegeTeamsRetryTTL     = 2 * time.Minute
	CollegeCBBOnlyConference = "CBB Only"
	perfectFallSchoolListURL = "https://api.perfectfall.com/school-list"
)

type collegeTeamsCacheEntry struct {
	teams      []SportTeamOption
	expiresAt  time.Time
	isComplete bool
}

var (
	collegeTeamsCacheMu sync.RWMutex
	collegeTeamsCache   collegeTeamsCacheEntry
	collegeTeamsFetchMu sync.Mutex

	// Package-level hooks for deterministic unit testing.
	fetchPerfectFallTeamsFunc = fetchPerfectFallTeams
	fetchESPNCBBTeamsFunc     = func() ([]SportTeamOption, error) { return GetESPNTeams("cbb") }
	collegeTeamsNowFunc       = time.Now

	espnNCAALogoIDRe = regexp.MustCompile(`(?i)teamlogos/ncaa/[^/]+/(\d+)\.png`)
)

var collegeTeamAliases = map[string]string{
	"connecticut":           "uconn",
	"uconn":                 "uconn",
	"appalachian state":     "app state",
	"app state":             "app state",
	"louisiana monroe":      "ul monroe",
	"ul monroe":             "ul monroe",
	"ulm":                   "ul monroe",
	"louisiana lafayette":   "louisiana",
	"louisiana":             "louisiana",
	"southern mississippi":  "southern miss",
	"southern miss":         "southern miss",
	"massachusetts":         "umass",
	"umass":                 "umass",
	"mississippi":           "ole miss",
	"ole miss":              "ole miss",
	"pittsburgh":            "pitt",
	"pitt":                  "pitt",
	"central florida":       "ucf",
	"ucf":                   "ucf",
	"southern methodist":    "smu",
	"smu":                   "smu",
	"texas christian":       "tcu",
	"tcu":                   "tcu",
	"louisiana state":       "lsu",
	"lsu":                   "lsu",
	"southern california":   "usc",
	"usc":                   "usc",
	"florida international": "fiu",
	"fiu":                   "fiu",
	"florida atlantic":      "fau",
	"fau":                   "fau",
	"brigham young":         "byu",
	"byu":                   "byu",
	"sam houston state":     "sam houston",
	"sam houston":           "sam houston",
	"north carolina state":  "nc state",
	"nc state":              "nc state",
	"miami fl":              "miami",
	"miami":                 "miami",
	"miami ohio":            "miami oh",
	"miami oh":              "miami oh",
	"army west point":       "army",
	"army":                  "army",
	"ut san antonio":        "utsa",
	"texas san antonio":     "utsa",
	"utsa":                  "utsa",
	"alabama birmingham":    "uab",
	"uab":                   "uab",
	"texas el paso":         "utep",
	"utep":                  "utep",
	"nevada las vegas":      "unlv",
	"unlv":                  "unlv",
	"middle tennessee state": "middle tennessee",
	"middle tennessee":      "middle tennessee",
	"san jose state":        "san jose state",
	"hawaii":                "hawaii",
	"texas a m":             "texas a m",
	"central michigan":      "central michigan",
	"florida state":         "florida state",
	"mississippi state":     "mississippi state",
}

func fetchPerfectFallTeams() (external.TeamList, error) {
	resp, err := common.PFWrapper(perfectFallSchoolListURL)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	var raw external.TeamList
	if err := json.NewDecoder(resp.Body).Decode(&raw); err != nil {
		return nil, err
	}
	return raw, nil
}

// GetSubscriptionTeams returns the normalized, cached team list for any supported
// team subscription sport ("college", "nfl", "nba", "mlb", "nhl", "epl").
func GetSubscriptionTeams(sport string) ([]SportTeamOption, error) {
	s := strings.ToLower(strings.TrimSpace(sport))
	if s == "" || s == "college" || s == "cfb" || s == "cbb" {
		return GetCollegeTeams()
	}
	return GetESPNTeams(s)
}

// GetCollegeTeams returns the deduplicated, alphabetically sorted union of PerfectFall FBS
// schools and NCAA Division I Men's Basketball teams from ESPN, with graceful stale/partial fallback.
func GetCollegeTeams() ([]SportTeamOption, error) {
	now := collegeTeamsNowFunc()

	collegeTeamsCacheMu.RLock()
	if len(collegeTeamsCache.teams) > 0 && now.Before(collegeTeamsCache.expiresAt) {
		out := make([]SportTeamOption, len(collegeTeamsCache.teams))
		copy(out, collegeTeamsCache.teams)
		collegeTeamsCacheMu.RUnlock()
		return out, nil
	}
	collegeTeamsCacheMu.RUnlock()

	collegeTeamsFetchMu.Lock()
	defer collegeTeamsFetchMu.Unlock()

	now = collegeTeamsNowFunc()
	collegeTeamsCacheMu.RLock()
	if len(collegeTeamsCache.teams) > 0 && now.Before(collegeTeamsCache.expiresAt) {
		out := make([]SportTeamOption, len(collegeTeamsCache.teams))
		copy(out, collegeTeamsCache.teams)
		collegeTeamsCacheMu.RUnlock()
		return out, nil
	}
	collegeTeamsCacheMu.RUnlock()

	var (
		pfTeams   external.TeamList
		pfErr     error
		espnTeams []SportTeamOption
		espnErr   error
		wg        sync.WaitGroup
	)
	wg.Add(2)
	go func() {
		defer wg.Done()
		pfTeams, pfErr = fetchPerfectFallTeamsFunc()
	}()
	go func() {
		defer wg.Done()
		espnTeams, espnErr = fetchESPNCBBTeamsFunc()
	}()
	wg.Wait()

	collegeTeamsCacheMu.Lock()
	defer collegeTeamsCacheMu.Unlock()

	if pfErr == nil && espnErr == nil {
		merged := mergeCollegeTeams(pfTeams, espnTeams)
		copied := make([]SportTeamOption, len(merged))
		copy(copied, merged)
		collegeTeamsCache = collegeTeamsCacheEntry{
			teams:      copied,
			expiresAt:  now.Add(collegeTeamsCacheTTL),
			isComplete: true,
		}
		return merged, nil
	}

	if len(collegeTeamsCache.teams) > 0 && collegeTeamsCache.isComplete {
		log.Printf("GetCollegeTeams refresh partial/failed (pfErr=%v, espnErr=%v); serving cached complete list", pfErr, espnErr)
		collegeTeamsCache.expiresAt = now.Add(collegeTeamsRetryTTL)
		out := make([]SportTeamOption, len(collegeTeamsCache.teams))
		copy(out, collegeTeamsCache.teams)
		return out, nil
	}

	if pfErr != nil && espnErr != nil {
		return nil, fmt.Errorf("failed to load college teams (perfectfall: %v; espn: %v)", pfErr, espnErr)
	}

	if pfErr != nil {
		log.Printf("GetCollegeTeams: PerfectFall fetch failed (%v); serving ESPN CBB list only", pfErr)
		pfTeams = nil
	}
	if espnErr != nil {
		log.Printf("GetCollegeTeams: ESPN CBB fetch failed (%v); serving PerfectFall FBS list only", espnErr)
		espnTeams = nil
	}

	partial := mergeCollegeTeams(pfTeams, espnTeams)
	copied := make([]SportTeamOption, len(partial))
	copy(copied, partial)
	collegeTeamsCache = collegeTeamsCacheEntry{
		teams:      copied,
		expiresAt:  now.Add(collegeTeamsRetryTTL),
		isComplete: false,
	}
	return partial, nil
}

func extractESPNIDFromLogoURL(logoURL string) string {
	matches := espnNCAALogoIDRe.FindStringSubmatch(strings.TrimSpace(logoURL))
	if len(matches) == 2 {
		return matches[1]
	}
	return ""
}

func foldLatinRune(r rune) rune {
	switch r {
	case 'á', 'à', 'â', 'ä', 'ã', 'å', 'Á', 'À', 'Â', 'Ä', 'Ã', 'Å':
		return 'a'
	case 'é', 'è', 'ê', 'ë', 'É', 'È', 'Ê', 'Ë':
		return 'e'
	case 'í', 'ì', 'î', 'ï', 'Í', 'Ì', 'Î', 'Ï':
		return 'i'
	case 'ó', 'ò', 'ô', 'ö', 'õ', 'ø', 'Ó', 'Ò', 'Ô', 'Ö', 'Õ', 'Ø':
		return 'o'
	case 'ú', 'ù', 'û', 'ü', 'Ú', 'Ù', 'Û', 'Ü':
		return 'u'
	case 'ñ', 'Ñ':
		return 'n'
	case 'ç', 'Ç':
		return 'c'
	default:
		return r
	}
}

func normalizeCollegeName(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	if s == "" {
		return ""
	}
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		r = foldLatinRune(r)
		// Strip apostrophes cleanly so Hawai'i -> hawaii, St. John's -> st johns.
		if r == '\'' || r == '’' || r == '`' {
			continue
		}
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == ' ' {
			b.WriteRune(r)
		} else {
			b.WriteByte(' ')
		}
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

// CanonicalCollegeTeamKey maps known CFBD/PerfectFall and ESPN college team naming variants
// (e.g., "Connecticut" <-> "UConn", "Appalachian State" <-> "App State") to a shared key.
func CanonicalCollegeTeamKey(raw string) string {
	k := normalizeCollegeName(raw)
	if k == "" {
		return ""
	}
	if mapped, ok := collegeTeamAliases[k]; ok {
		return mapped
	}
	return k
}

type mergeDiagnostics struct {
	unmatchedPF []string
}

func mergeCollegeTeams(pfTeams external.TeamList, espnCBB []SportTeamOption) []SportTeamOption {
	merged, _ := mergeCollegeTeamsWithDiagnostics(pfTeams, espnCBB)
	return merged
}

func mergeCollegeTeamsWithDiagnostics(pfTeams external.TeamList, espnCBB []SportTeamOption) ([]SportTeamOption, mergeDiagnostics) {
	byID := make(map[string]int, len(espnCBB))
	byDisplay := make(map[string]int, len(espnCBB))
	byShort := make(map[string][]int, len(espnCBB))
	byAlias := make(map[string][]int, len(espnCBB))

	for idx, espn := range espnCBB {
		if id := strings.TrimSpace(espn.ID); id != "" {
			if _, exists := byID[id]; !exists {
				byID[id] = idx
			}
		}
		if disp := normalizeCollegeName(espn.Name); disp != "" {
			if _, exists := byDisplay[disp]; !exists {
				byDisplay[disp] = idx
			}
		}
		shortRaw := strings.TrimSpace(espn.ShortName)
		if shortRaw == "" {
			shortRaw = strings.TrimSpace(espn.Name)
		}
		if shortNorm := normalizeCollegeName(shortRaw); shortNorm != "" {
			byShort[shortNorm] = append(byShort[shortNorm], idx)
		}
		if aliasKey := CanonicalCollegeTeamKey(shortRaw); aliasKey != "" {
			byAlias[aliasKey] = append(byAlias[aliasKey], idx)
		}
	}

	matchedESPN := make([]bool, len(espnCBB))
	seenPF := make(map[string]bool, len(pfTeams))
	out := make([]SportTeamOption, 0, len(pfTeams)+len(espnCBB))
	var diag mergeDiagnostics

	findESPNMatch := func(pfName, pfMascot, pfAbbrev, pfLogoURL string, pfAPIID int) int {
		// Tier 1: Canonical ESPN ID from PerfectFall LogoURL (or confirmed ApiId).
		if logoID := extractESPNIDFromLogoURL(pfLogoURL); logoID != "" {
			if idx, ok := byID[logoID]; ok && !matchedESPN[idx] {
				return idx
			}
		}
		if pfAPIID > 0 {
			if idx, ok := byID[strconv.Itoa(pfAPIID)]; ok && !matchedESPN[idx] {
				espn := espnCBB[idx]
				mascotMatches := pfMascot != "" && normalizeCollegeName(pfMascot) == normalizeCollegeName(espn.Mascot)
				nameMatches := CanonicalCollegeTeamKey(pfName) == CanonicalCollegeTeamKey(espn.ShortName)
				abbrevMatches := pfAbbrev != "" && strings.EqualFold(pfAbbrev, strings.TrimSpace(espn.Abbreviation))
				if mascotMatches || nameMatches || abbrevMatches {
					return idx
				}
			}
		}

		// Tier 2: Normalized Name + Mascot vs ESPN DisplayName.
		if pfMascot != "" {
			if fullNorm := normalizeCollegeName(pfName + " " + pfMascot); fullNorm != "" {
				if idx, ok := byDisplay[fullNorm]; ok && !matchedESPN[idx] {
					return idx
				}
			}
		}

		// Tier 3: Exact normalized school name against unique ESPN ShortName.
		if shortNorm := normalizeCollegeName(pfName); shortNorm != "" {
			if idxs := byShort[shortNorm]; len(idxs) == 1 && !matchedESPN[idxs[0]] {
				return idxs[0]
			}
		}

		// Tier 4: Explicit FBS<->ESPN alias table against unique canonical key.
		if aliasKey := CanonicalCollegeTeamKey(pfName); aliasKey != "" {
			if idxs := byAlias[aliasKey]; len(idxs) == 1 && !matchedESPN[idxs[0]] {
				return idxs[0]
			}
		}

		return -1
	}

	for _, pf := range pfTeams {
		name := strings.TrimSpace(pf.Name)
		if name == "" {
			continue
		}
		normName := normalizeCollegeName(name)
		if seenPF[normName] {
			continue
		}
		seenPF[normName] = true

		mascot := strings.TrimSpace(pf.Mascot)
		abbrev := strings.TrimSpace(pf.Abbreviation)
		logoURL := strings.TrimSpace(pf.LogoURL)

		matchIdx := findESPNMatch(name, mascot, abbrev, logoURL, pf.ApiId)
		if matchIdx >= 0 {
			matchedESPN[matchIdx] = true
			if logoURL == "" {
				logoURL = strings.TrimSpace(espnCBB[matchIdx].LogoURL)
			}
		} else if len(espnCBB) > 0 {
			diag.unmatchedPF = append(diag.unmatchedPF, name)
		}

		out = append(out, SportTeamOption{
			ID:           name,
			Name:         name,
			ShortName:    name,
			Mascot:       mascot,
			Conference:   strings.TrimSpace(pf.Conference),
			Abbreviation: abbrev,
			LogoURL:      logoURL,
			Sport:        "college",
		})
	}

	seenESPNID := make(map[string]bool, len(espnCBB))
	for idx, espn := range espnCBB {
		if matchedESPN[idx] {
			continue
		}
		schoolName := strings.TrimSpace(espn.ShortName)
		if schoolName == "" {
			schoolName = strings.TrimSpace(espn.Name)
		}
		if schoolName == "" {
			continue
		}
		id := strings.TrimSpace(espn.ID)
		if id == "" {
			id = schoolName
		}
		if seenESPNID[id] {
			continue
		}
		seenESPNID[id] = true

		mascot := strings.TrimSpace(espn.Mascot)
		if strings.EqualFold(mascot, schoolName) {
			mascot = ""
		}

		out = append(out, SportTeamOption{
			ID:           id,
			Name:         schoolName,
			ShortName:    schoolName,
			Mascot:       mascot,
			Conference:   CollegeCBBOnlyConference,
			Abbreviation: strings.TrimSpace(espn.Abbreviation),
			LogoURL:      strings.TrimSpace(espn.LogoURL),
			Sport:        "college",
		})
	}

	sort.Slice(out, func(i, j int) bool {
		li := strings.ToLower(out[i].Name)
		lj := strings.ToLower(out[j].Name)
		if li != lj {
			return li < lj
		}
		mi := strings.ToLower(out[i].Mascot)
		mj := strings.ToLower(out[j].Mascot)
		if mi != mj {
			return mi < mj
		}
		return out[i].ID < out[j].ID
	})

	return out, diag
}
