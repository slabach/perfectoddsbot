package interactionService

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/bwmarrin/discordgo"
)

func TestBuildHelpMessage_AllCategoriesAndLocales(t *testing.T) {
	categories := []string{"overview", "betting", "economy", "cards", "watchlist", "sports", "setup"}
	locales := []string{"en-US", "ja", "es", "de"}

	for _, loc := range locales {
		for _, cat := range categories {
			embed, components := BuildHelpMessage(loc, cat, "https://bot.perfectfall.com")
			if embed == nil {
				t.Fatalf("nil embed for locale=%s cat=%s", loc, cat)
			}
			if embed.Title == "" || strings.HasPrefix(embed.Title, "help.") {
				t.Errorf("untranslated title for locale=%s cat=%s: %q", loc, cat, embed.Title)
			}
			if len(embed.Fields) == 0 || len(embed.Fields) > 25 {
				t.Errorf("invalid field count %d (Discord cap 25) for locale=%s cat=%s", len(embed.Fields), loc, cat)
			}
			if len(components) != 2 {
				t.Fatalf("expected 2 component rows (SelectMenu + Launch Buttons), got %d", len(components))
			}

			row1, ok := components[0].(discordgo.ActionsRow)
			if !ok || len(row1.Components) != 1 {
				t.Fatalf("expected row 1 SelectMenu ActionsRow, got %+v", components[0])
			}
			menu, ok := row1.Components[0].(discordgo.SelectMenu)
			if !ok {
				t.Fatalf("expected SelectMenu, got %T", row1.Components[0])
			}
			if menu.CustomID != HelpCategorySelectCustomID {
				t.Errorf("unexpected CustomID %q", menu.CustomID)
			}
			if len(menu.Options) != len(categories) {
				t.Errorf("expected %d options, got %d", len(categories), len(menu.Options))
			}

			defaultCount := 0
			for _, opt := range menu.Options {
				if utf8.RuneCountInString(opt.Label) > 100 {
					t.Errorf("option label too long (%d chars) for locale=%s: %q", utf8.RuneCountInString(opt.Label), loc, opt.Label)
				}
				if utf8.RuneCountInString(opt.Description) > 100 {
					t.Errorf("option description too long (%d chars) for locale=%s: %q", utf8.RuneCountInString(opt.Description), loc, opt.Description)
				}
				if opt.Default {
					defaultCount++
					if opt.Value != cat {
						t.Errorf("expected default option %q, got %q", cat, opt.Value)
					}
				}
			}
			if defaultCount != 1 {
				t.Errorf("expected exactly 1 default option, got %d", defaultCount)
			}

			row2, ok := components[1].(discordgo.ActionsRow)
			if !ok || len(row2.Components) != 2 {
				t.Fatalf("expected row 2 with 2 launch buttons, got %+v", components[1])
			}
		}
	}

	// Unknown category safely falls back to overview
	embed, _ := BuildHelpMessage("en-US", "nonexistent", "https://bot.perfectfall.com")
	if !strings.Contains(embed.Title, "Overview") {
		t.Errorf("expected fallback to Overview, got %q", embed.Title)
	}

	// Ensure consolidated/removed commands are never advertised in /help
	removed := []string{
		"/my-points",
		"/my-parlays",
		"/subscribe-to-team",
		"/list-cfb-games",
		"/list-cbb-games",
		"/create-cfb-bet",
		"/create-cbb-bet",
		"/bracket list",
		"/bracket view",
	}
	for _, cat := range categories {
		em, _ := BuildHelpMessage("en-US", cat, "https://bot.perfectfall.com")
		for _, f := range em.Fields {
			for _, bad := range removed {
				if strings.Contains(f.Name, bad) || strings.Contains(f.Value, bad) {
					t.Errorf("help category %q still advertises removed command %q in field (%q: %q)", cat, bad, f.Name, f.Value)
				}
			}
		}
	}
}
