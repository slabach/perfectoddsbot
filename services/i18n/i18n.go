package i18n

import (
	"embed"
	"encoding/json"
	"fmt"
	"path/filepath"
	"perfectOddsBot/models"
	"strings"

	"github.com/bwmarrin/discordgo"
)

//go:embed locales/*.json
var localeFS embed.FS

type LocaleInfo struct {
	Code         string `json:"code"`
	NativeLabel  string `json:"nativeLabel"`
	TMDBLanguage string `json:"tmdbLanguage"`
}

var SupportedLocales = []LocaleInfo{
	{Code: "en-US", NativeLabel: "English", TMDBLanguage: "en-US"},
	{Code: "ja", NativeLabel: "日本語", TMDBLanguage: "ja-JP"},
	{Code: "ko", NativeLabel: "한국어", TMDBLanguage: "ko-KR"},
	{Code: "es", NativeLabel: "Español", TMDBLanguage: "es-ES"},
	{Code: "pt-BR", NativeLabel: "Português (BR)", TMDBLanguage: "pt-BR"},
	{Code: "de", NativeLabel: "Deutsch", TMDBLanguage: "de-DE"},
	{Code: "fr", NativeLabel: "Français", TMDBLanguage: "fr-FR"},
	{Code: "zh-TW", NativeLabel: "繁體中文", TMDBLanguage: "zh-TW"},
}

var catalogs = map[string]map[string]string{}

func init() {
	entries, err := localeFS.ReadDir("locales")
	if err != nil {
		return
	}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		code := strings.TrimSuffix(entry.Name(), ".json")
		raw, rErr := localeFS.ReadFile(filepath.Join("locales", entry.Name()))
		if rErr != nil {
			continue
		}
		var m map[string]string
		if uErr := json.Unmarshal(raw, &m); uErr != nil {
			continue
		}
		catalogs[code] = m
	}
}

// NormalizeLocale maps raw Discord/browser/stored locale strings to a supported code.
func NormalizeLocale(raw string) string {
	return models.NormalizeGuildLanguage(raw)
}

// TMDBLanguage returns the TMDB API `language` query parameter for a supported locale.
func TMDBLanguage(locale string) string {
	norm := NormalizeLocale(locale)
	for _, info := range SupportedLocales {
		if info.Code == norm {
			return info.TMDBLanguage
		}
	}
	return "en-US"
}

// GuildLocale returns the configured server language (defaulting to "en-US").
func GuildLocale(g *models.Guild) string {
	if g == nil {
		return models.DefaultGuildLanguage
	}
	return NormalizeLocale(g.Language)
}

// InteractionLocale picks the user's Discord client locale when supported, otherwise
// falling back to the server's configured Guild.Language.
func InteractionLocale(i *discordgo.InteractionCreate, g *models.Guild) string {
	if i != nil && i.Locale != "" {
		raw := string(i.Locale)
		norm := NormalizeLocale(raw)
		// Only override GuildLocale when Discord's locale actually matched a supported language
		// (e.g., don't accidentally downgrade a non-English server if Discord sends an unmapped locale
		// unless Discord explicitly sent an English locale).
		lower := strings.ToLower(strings.TrimSpace(raw))
		if norm != models.DefaultGuildLanguage || strings.HasPrefix(lower, "en") {
			return norm
		}
	}
	return GuildLocale(g)
}

// T looks up a translation key in locale (falling back to en-US, then the raw key)
// and interpolates {{placeholder}} variables.
func T(locale string, key string, vars ...map[string]any) string {
	norm := NormalizeLocale(locale)
	tmpl := ""
	if cat, ok := catalogs[norm]; ok {
		tmpl = cat[key]
	}
	if tmpl == "" {
		if fallback, ok := catalogs[models.DefaultGuildLanguage]; ok {
			tmpl = fallback[key]
		}
	}
	if tmpl == "" {
		tmpl = key
	}

	if len(vars) > 0 && vars[0] != nil {
		repls := make([]string, 0, len(vars[0])*2)
		for k, v := range vars[0] {
			repls = append(repls, "{{"+k+"}}", fmt.Sprint(v))
		}
		tmpl = strings.NewReplacer(repls...).Replace(tmpl)
	}
	return tmpl
}

var discordLocaleMap = []struct {
	catalogCode    string
	discordLocales []discordgo.Locale
}{
	{catalogCode: "en-US", discordLocales: []discordgo.Locale{discordgo.EnglishUS, discordgo.EnglishGB}},
	{catalogCode: "ja", discordLocales: []discordgo.Locale{discordgo.Japanese}},
	{catalogCode: "ko", discordLocales: []discordgo.Locale{discordgo.Korean}},
	{catalogCode: "es", discordLocales: []discordgo.Locale{discordgo.SpanishES, discordgo.SpanishLATAM}},
	{catalogCode: "pt-BR", discordLocales: []discordgo.Locale{discordgo.PortugueseBR}},
	{catalogCode: "de", discordLocales: []discordgo.Locale{discordgo.German}},
	{catalogCode: "fr", discordLocales: []discordgo.Locale{discordgo.French}},
	{catalogCode: "zh-TW", discordLocales: []discordgo.Locale{discordgo.ChineseTW}},
}

// OptionDescriptionLocalizations returns localized descriptions keyed by discordgo.Locale
// for ApplicationCommandOption.DescriptionLocalizations, omitting empty or missing-key fallbacks.
func OptionDescriptionLocalizations(key string) map[discordgo.Locale]string {
	out := make(map[discordgo.Locale]string, 10)
	for _, entry := range discordLocaleMap {
		val := strings.TrimSpace(T(entry.catalogCode, key))
		if val == "" || val == key {
			continue
		}
		for _, dl := range entry.discordLocales {
			out[dl] = val
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// CommandDescriptionLocalizations returns a pointer to the localized description map
// for ApplicationCommand.DescriptionLocalizations.
func CommandDescriptionLocalizations(key string) *map[discordgo.Locale]string {
	m := OptionDescriptionLocalizations(key)
	if len(m) == 0 {
		return nil
	}
	return &m
}
