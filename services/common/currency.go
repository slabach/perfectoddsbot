package common

import (
	"fmt"
	"math"
	"perfectOddsBot/models"
	"regexp"
	"strconv"
	"strings"
)

// FormatNumber rounds amount to 1 decimal place, trims trailing ".0" for whole numbers,
// and inserts thousands commas (e.g. 1250 -> "1,250", 1250.5 -> "1,250.5").
func FormatNumber(amount float64) string {
	if math.IsNaN(amount) || math.IsInf(amount, 0) {
		return "0"
	}
	rounded := math.Round(amount*10) / 10
	if rounded == 0 {
		return "0"
	}

	neg := rounded < 0
	absVal := math.Abs(rounded)

	tenths := int64(math.Round(absVal * 10))
	intPart := tenths / 10
	frac := tenths % 10

	intStr := formatIntWithCommas(intPart)
	var numStr string
	if frac == 0 {
		numStr = intStr
	} else {
		numStr = fmt.Sprintf("%s.%d", intStr, frac)
	}
	if neg {
		return "-" + numStr
	}
	return numStr
}

func formatIntWithCommas(n int64) string {
	s := fmt.Sprintf("%d", n)
	if len(s) <= 3 {
		return s
	}
	var out strings.Builder
	rem := len(s) % 3
	if rem > 0 {
		out.WriteString(s[:rem])
		if len(s) > rem {
			out.WriteByte(',')
		}
	}
	for i := rem; i < len(s); i += 3 {
		if i > rem {
			out.WriteByte(',')
		}
		out.WriteString(s[i : i+3])
	}
	return out.String()
}

// FormatCurrency formats a point balance or wager using the server's custom Pro currency
// branding when enabled, falling back to "<num> pts".
func FormatCurrency(guild *models.Guild, amount float64) string {
	numStr := FormatNumber(amount)
	if guild != nil && guild.HasPremiumAccess() {
		emoji := strings.TrimSpace(guild.CurrencyEmoji)
		name := strings.TrimSpace(guild.CurrencyName)
		if emoji != "" || name != "" {
			var parts []string
			if emoji != "" {
				parts = append(parts, emoji)
			}
			parts = append(parts, numStr)
			if name != "" {
				parts = append(parts, name)
			}
			return strings.Join(parts, " ")
		}
	}
	return numStr + " pts"
}

// FormatSignedCurrency formats a point delta with an explicit "+" prefix for positive values.
func FormatSignedCurrency(guild *models.Guild, amount float64) string {
	rounded := math.Round(amount*10) / 10
	formatted := FormatCurrency(guild, amount)
	if rounded > 0 {
		return "+" + formatted
	}
	return formatted
}

// FormatCurrencyLabel returns the guild's custom currency label when configured, or "points".
func FormatCurrencyLabel(guild *models.Guild) string {
	if guild != nil && guild.HasPremiumAccess() {
		name := strings.TrimSpace(guild.CurrencyName)
		if name != "" {
			return name
		}
		emoji := strings.TrimSpace(guild.CurrencyEmoji)
		if emoji != "" {
			return emoji
		}
	}
	return "points"
}

var cardCurrencyAmountRe = regexp.MustCompile(`(?i)([+-]?)(\d[\d,]*(?:\.\d+)?)\s*(?:points?|pts)\b`)

// FormatCardCurrencyText replaces hardcoded "<amount> points" / "<amount> pts" phrases inside
// card prose with the server's Pro custom currency branding, while preserving spread-point offsets
// such as "1.5 points off". For default / non-Pro servers it is a no-op.
func FormatCardCurrencyText(guild *models.Guild, text string) string {
	if text == "" || guild == nil || !guild.HasPremiumAccess() {
		return text
	}
	if strings.TrimSpace(guild.CurrencyName) == "" && strings.TrimSpace(guild.CurrencyEmoji) == "" {
		return text
	}

	matches := cardCurrencyAmountRe.FindAllStringSubmatchIndex(text, -1)
	if len(matches) == 0 {
		return text
	}

	var b strings.Builder
	last := 0
	for _, m := range matches {
		b.WriteString(text[last:m[0]])
		after := strings.ToLower(text[m[1]:])
		if strings.HasPrefix(after, " off") || strings.HasPrefix(after, " of the spread") {
			b.WriteString(text[m[0]:m[1]])
			last = m[1]
			continue
		}

		sign := text[m[2]:m[3]]
		numRaw := strings.ReplaceAll(text[m[4]:m[5]], ",", "")
		val, err := strconv.ParseFloat(numRaw, 64)
		if err != nil {
			b.WriteString(text[m[0]:m[1]])
			last = m[1]
			continue
		}

		switch sign {
		case "+":
			b.WriteString(FormatSignedCurrency(guild, val))
		case "-":
			b.WriteString("-" + FormatCurrency(guild, val))
		default:
			b.WriteString(FormatCurrency(guild, val))
		}
		last = m[1]
	}
	b.WriteString(text[last:])
	return b.String()
}
