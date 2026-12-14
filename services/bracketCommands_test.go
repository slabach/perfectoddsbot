package services

import (
	"testing"

	"github.com/bwmarrin/discordgo"
)

func TestBuildBracketApplicationCommandFlattened(t *testing.T) {
	cmd := buildBracketApplicationCommand()
	if cmd == nil || cmd.Name != "bracket" {
		t.Fatalf("expected bracket command, got %+v", cmd)
	}
	if len(cmd.Options) != 1 {
		t.Fatalf("expected exactly 1 top-level option on /bracket, got %d", len(cmd.Options))
	}
	opt := cmd.Options[0]
	if opt.Name != "bracket" || opt.Type != discordgo.ApplicationCommandOptionString || !opt.Autocomplete || opt.Required {
		t.Fatalf("unexpected /bracket option: %+v", opt)
	}
}
