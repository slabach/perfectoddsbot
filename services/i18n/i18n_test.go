package i18n

import (
	"encoding/json"
	"os"
	"path/filepath"
	"perfectOddsBot/models"
	"regexp"
	"sort"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/bwmarrin/discordgo"
)

var placeholderRE = regexp.MustCompile(`\{\{([^{}]+)\}\}`)

func extractPlaceholders(s string) string {
	matches := placeholderRE.FindAllStringSubmatch(s, -1)
	if len(matches) == 0 {
		return ""
	}
	seen := make(map[string]struct{}, len(matches))
	keys := make([]string, 0, len(matches))
	for _, m := range matches {
		if _, ok := seen[m[1]]; !ok {
			seen[m[1]] = struct{}{}
			keys = append(keys, m[1])
		}
	}
	sort.Strings(keys)
	return strings.Join(keys, ",")
}

func TestAllLocalesLoadedAndKeyParity(t *testing.T) {
	if len(SupportedLocales) != 8 {
		t.Fatalf("expected 8 supported locales, got %d", len(SupportedLocales))
	}
	base, ok := catalogs[models.DefaultGuildLanguage]
	if !ok || len(base) == 0 {
		t.Fatalf("missing base catalog %s", models.DefaultGuildLanguage)
	}

	for _, loc := range SupportedLocales {
		cat, exists := catalogs[loc.Code]
		if !exists {
			t.Fatalf("missing locale catalog for %s", loc.Code)
		}
		for key, baseVal := range base {
			val, hasKey := cat[key]
			if !hasKey || val == "" {
				t.Errorf("locale %s missing or empty key %q (en-US: %q)", loc.Code, key, baseVal)
				continue
			}
			if gotPH, wantPH := extractPlaceholders(val), extractPlaceholders(baseVal); gotPH != wantPH {
				t.Errorf("locale %s key %q placeholder mismatch: got [%s], want [%s]", loc.Code, key, gotPH, wantPH)
			}
			if strings.HasPrefix(key, "cmd.") && utf8.RuneCountInString(val) > 100 {
				t.Errorf("locale %s key %q exceeds Discord 100-char limit (%d chars): %q", loc.Code, key, utf8.RuneCountInString(val), val)
			}
		}
		for key := range cat {
			if _, hasBase := base[key]; !hasBase {
				t.Errorf("locale %s has extra orphan key %q not in %s", loc.Code, key, models.DefaultGuildLanguage)
			}
		}
	}
}

func TestWebLocaleCatalogParity(t *testing.T) {
	webDir := filepath.Join("..", "..", "web", "src", "i18n", "locales")
	baseBytes, err := os.ReadFile(filepath.Join(webDir, models.DefaultGuildLanguage+".json"))
	if err != nil {
		t.Fatalf("failed reading base web locale: %v", err)
	}
	var base map[string]string
	if err := json.Unmarshal(baseBytes, &base); err != nil {
		t.Fatalf("failed parsing base web locale: %v", err)
	}

	for _, loc := range SupportedLocales {
		raw, err := os.ReadFile(filepath.Join(webDir, loc.Code+".json"))
		if err != nil {
			t.Fatalf("failed reading web locale %s: %v", loc.Code, err)
		}
		var cat map[string]string
		if err := json.Unmarshal(raw, &cat); err != nil {
			t.Fatalf("failed parsing web locale %s: %v", loc.Code, err)
		}
		for key, baseVal := range base {
			val, ok := cat[key]
			if !ok || strings.TrimSpace(val) == "" {
				t.Errorf("web locale %s missing or empty key %q", loc.Code, key)
				continue
			}
			if gotPH, wantPH := extractPlaceholders(val), extractPlaceholders(baseVal); gotPH != wantPH {
				t.Errorf("web locale %s key %q placeholder mismatch: got [%s], want [%s]", loc.Code, key, gotPH, wantPH)
			}
		}
		for key := range cat {
			if _, ok := base[key]; !ok {
				t.Errorf("web locale %s has extra orphan key %q", loc.Code, key)
			}
		}
	}
}

func TestTranslationLookupAndFallbacks(t *testing.T) {
	got := T("ja-JP", "points.balance", map[string]any{"amount": "1,250 pts"})
	if got == "" || got == "points.balance" {
		t.Fatalf("expected Japanese balance string, got %q", got)
	}

	// Unknown locale falls back to en-US
	if fb := T("tlh", "leaderboard.title"); fb != catalogs["en-US"]["leaderboard.title"] {
		t.Errorf("unknown locale fallback = %q, want %q", fb, catalogs["en-US"]["leaderboard.title"])
	}

	// Missing key falls back to key name
	if miss := T("ja", "nonexistent.key"); miss != "nonexistent.key" {
		t.Errorf("missing key = %q, want %q", miss, "nonexistent.key")
	}
}

func TestTMDBLanguageAndInteractionLocale(t *testing.T) {
	if got := TMDBLanguage("ja"); got != "ja-JP" {
		t.Errorf("TMDBLanguage(ja) = %q, want ja-JP", got)
	}
	if got := TMDBLanguage("pt_PT"); got != "pt-BR" {
		t.Errorf("TMDBLanguage(pt_PT) = %q, want pt-BR", got)
	}

	guild := &models.Guild{Language: "ja"}
	if got := GuildLocale(guild); got != "ja" {
		t.Errorf("GuildLocale = %q, want ja", got)
	}

	ix := &discordgo.InteractionCreate{
		Interaction: &discordgo.Interaction{Locale: discordgo.Korean},
	}
	if got := InteractionLocale(ix, guild); got != "ko" {
		t.Errorf("InteractionLocale(ko) = %q, want ko", got)
	}

	ixNil := &discordgo.InteractionCreate{
		Interaction: &discordgo.Interaction{Locale: ""},
	}
	if got := InteractionLocale(ixNil, guild); got != "ja" {
		t.Errorf("InteractionLocale(empty) = %q, want guild ja", got)
	}
}
