package messageService

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestBuildBetResolutionEmbed_ClampsAndDefaults(t *testing.T) {
	// Empty winners/losers default cleanly
	emptyEmbed := BuildBetResolutionEmbed("Purdue @ Indiana", "Winner: **Purdue**", 150.5, "", "")
	if emptyEmbed.Fields[1].Value != "_No winners_" {
		t.Errorf("expected _No winners_, got %q", emptyEmbed.Fields[1].Value)
	}
	if emptyEmbed.Fields[2].Value != "_No losers_" {
		t.Errorf("expected _No losers_, got %q", emptyEmbed.Fields[2].Value)
	}

	// Oversized UTF-8 strings must be clamped to Discord's 256-rune title and 1024-rune field limits with valid UTF-8
	longDesc := strings.Repeat("🏀Purdue—", 60)
	longWinners := strings.Repeat("🎬 Winner User — Won $100.0\n", 80)
	longLosers := strings.Repeat("💀 Loser User — Lost $50.0\n", 80)

	embed := BuildBetResolutionEmbed(longDesc, "Subtitle", 500, longWinners, longLosers)
	if !utf8.ValidString(embed.Title) || len([]rune(embed.Title)) > 256 {
		t.Errorf("invalid/oversized title: validUTF8=%v runes=%d", utf8.ValidString(embed.Title), len([]rune(embed.Title)))
	}
	if !utf8.ValidString(embed.Fields[1].Value) || len([]rune(embed.Fields[1].Value)) > 1024 {
		t.Errorf("invalid/oversized winners field: validUTF8=%v runes=%d", utf8.ValidString(embed.Fields[1].Value), len([]rune(embed.Fields[1].Value)))
	}
	if !utf8.ValidString(embed.Fields[2].Value) || len([]rune(embed.Fields[2].Value)) > 1024 {
		t.Errorf("invalid/oversized losers field: validUTF8=%v runes=%d", utf8.ValidString(embed.Fields[2].Value), len([]rune(embed.Fields[2].Value)))
	}
}

func TestGetBetOnlyButtonsList(t *testing.T) {
	btns := GetBetOnlyButtonsList("Purdue -3.5", "Indiana +3.5", 42)
	if len(btns) != 2 {
		t.Fatalf("expected 2 wager buttons, got %d", len(btns))
	}
}
