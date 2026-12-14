package competitionService

import (
	"errors"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	minCompetitionDuration = time.Minute
	maxCompetitionDuration = 365 * 24 * time.Hour
)

var (
	relDurationTokenRe = regexp.MustCompile(`(?i)(\d+(?:\.\d+)?)\s*(weeks?|wks?|w|days?|d|hours?|hrs?|h|minutes?|mins?|m)`)

	tzLocationMap = map[string]struct {
		iana   string
		offset int
	}{
		"UTC":  {"UTC", 0},
		"GMT":  {"UTC", 0},
		"Z":    {"UTC", 0},
		"ET":   {"America/New_York", -5 * 3600},
		"EST":  {"UTC", -5 * 3600},
		"EDT":  {"UTC", -4 * 3600},
		"CT":   {"America/Chicago", -6 * 3600},
		"CST":  {"UTC", -6 * 3600},
		"CDT":  {"UTC", -5 * 3600},
		"MT":   {"America/Denver", -7 * 3600},
		"MST":  {"UTC", -7 * 3600},
		"MDT":  {"UTC", -6 * 3600},
		"PT":   {"America/Los_Angeles", -8 * 3600},
		"PST":  {"UTC", -8 * 3600},
		"PDT":  {"UTC", -7 * 3600},
		"JST":  {"Asia/Tokyo", 9 * 3600},
		"KST":  {"Asia/Seoul", 9 * 3600},
		"CET":  {"UTC", 1 * 3600},
		"CEST": {"UTC", 2 * 3600},
		"BRT":  {"America/Sao_Paulo", -3 * 3600},
	}
)

// ParseCompetitionEndDate parses relative durations (e.g., "7d", "2w", "48h", "1d 12h")
// or absolute dates/datetimes (defaulting to UTC, with optional trailing TZ abbreviation
// like "2026-12-31", "2026-12-31 20:00 ET", or RFC3339).
func ParseCompetitionEndDate(raw string, now time.Time) (time.Time, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return time.Time{}, errors.New("end date is required (e.g., `7d`, `2w`, `2026-12-31`, or `2026-12-31 20:00 ET`)")
	}
	nowUTC := now.UTC()

	// 1. Try relative duration when the entire input consists of duration tokens.
	if dur, ok := tryParseRelativeDuration(trimmed); ok {
		return validateEndWindow(nowUTC.Add(dur), nowUTC)
	}

	// 2. Try RFC3339 timestamps.
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339} {
		if t, err := time.Parse(layout, trimmed); err == nil {
			return validateEndWindow(t.UTC(), nowUTC)
		}
	}

	// 3. Parse absolute date or date+time with optional trailing timezone abbreviation.
	loc := time.UTC
	datePart := trimmed
	if fields := strings.Fields(trimmed); len(fields) >= 2 {
		last := strings.ToUpper(fields[len(fields)-1])
		if mappedLoc, ok := resolveTZAbbreviation(last); ok {
			loc = mappedLoc
			datePart = strings.Join(fields[:len(fields)-1], " ")
		}
	}

	// Date-only "YYYY-MM-DD" defaults to 23:59:00 in the target timezone.
	if d, err := time.ParseInLocation("2006-01-02", datePart, loc); err == nil {
		end := time.Date(d.Year(), d.Month(), d.Day(), 23, 59, 0, 0, loc).UTC()
		return validateEndWindow(end, nowUTC)
	}

	datetimeLayouts := []string{
		"2006-01-02 15:04:05",
		"2006-01-02 15:04",
		"2006-01-02T15:04:05",
		"2006-01-02T15:04",
		"01/02/2006 15:04",
		"01/02/2006",
	}
	for _, layout := range datetimeLayouts {
		if t, err := time.ParseInLocation(layout, datePart, loc); err == nil {
			if layout == "01/02/2006" {
				t = time.Date(t.Year(), t.Month(), t.Day(), 23, 59, 0, 0, loc)
			}
			return validateEndWindow(t.UTC(), nowUTC)
		}
	}

	return time.Time{}, fmt.Errorf("could not parse end date %q; use `7d`, `2w`, `48h`, `YYYY-MM-DD` (UTC), or `YYYY-MM-DD HH:MM ET`", raw)
}

func validateEndWindow(endUTC time.Time, nowUTC time.Time) (time.Time, error) {
	delta := endUTC.Sub(nowUTC)
	if delta < minCompetitionDuration {
		return time.Time{}, errors.New("end date must be at least 1 minute in the future")
	}
	if delta > maxCompetitionDuration {
		return time.Time{}, errors.New("competition duration cannot exceed 365 days")
	}
	return endUTC, nil
}

func tryParseRelativeDuration(input string) (time.Duration, bool) {
	matches := relDurationTokenRe.FindAllStringSubmatchIndex(input, -1)
	if len(matches) == 0 {
		return 0, false
	}
	var cursor int
	var total time.Duration
	for _, m := range matches {
		gap := strings.TrimSpace(input[cursor:m[0]])
		if gap != "" {
			return 0, false
		}
		numStr := input[m[2]:m[3]]
		unit := strings.ToLower(input[m[4]:m[5]])
		val, err := strconv.ParseFloat(numStr, 64)
		if err != nil || val <= 0 {
			return 0, false
		}
		var mult time.Duration
		switch {
		case strings.HasPrefix(unit, "w"):
			mult = 7 * 24 * time.Hour
		case strings.HasPrefix(unit, "d"):
			mult = 24 * time.Hour
		case strings.HasPrefix(unit, "h"):
			mult = time.Hour
		case strings.HasPrefix(unit, "m"):
			mult = time.Minute
		default:
			return 0, false
		}
		prod := val * float64(mult)
		if math.IsNaN(prod) || math.IsInf(prod, 0) || prod > float64(maxCompetitionDuration)+float64(time.Minute) {
			return 0, false
		}
		step := time.Duration(prod)
		if total > maxCompetitionDuration+time.Minute-step {
			return 0, false
		}
		total += step
		cursor = m[1]
	}
	if strings.TrimSpace(input[cursor:]) != "" {
		return 0, false
	}
	return total, total > 0
}

func resolveTZAbbreviation(abbr string) (*time.Location, bool) {
	entry, ok := tzLocationMap[abbr]
	if !ok {
		return nil, false
	}
	if entry.iana != "" && entry.iana != "UTC" {
		if loc, err := time.LoadLocation(entry.iana); err == nil {
			return loc, true
		}
	}
	if entry.offset == 0 {
		return time.UTC, true
	}
	return time.FixedZone(abbr, entry.offset), true
}
