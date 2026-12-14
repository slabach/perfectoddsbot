package common

import (
	"perfectOddsBot/models"
	"testing"
)

func TestFormatNumber(t *testing.T) {
	cases := []struct {
		in   float64
		want string
	}{
		{0, "0"},
		{-0.001, "0"},
		{42, "42"},
		{42.04, "42"},
		{42.5, "42.5"},
		{1250, "1,250"},
		{1250.5, "1,250.5"},
		{1000000, "1,000,000"},
		{-1250, "-1,250"},
		{-1250.46, "-1,250.5"},
	}
	for _, tc := range cases {
		if got := FormatNumber(tc.in); got != tc.want {
			t.Errorf("FormatNumber(%v) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestFormatCurrency(t *testing.T) {
	freeGuild := &models.Guild{CurrencyName: "Popcorn", CurrencyEmoji: "🍿", PremiumEnabled: false}
	if got := FormatCurrency(freeGuild, 1250); got != "1,250 pts" {
		t.Errorf("free guild should fall back to pts, got %q", got)
	}
	if got := FormatCurrency(nil, 1250.5); got != "1,250.5 pts" {
		t.Errorf("nil guild FormatCurrency = %q, want 1,250.5 pts", got)
	}

	proFull := &models.Guild{CurrencyName: "Popcorn", CurrencyEmoji: "🍿", PremiumEnabled: true}
	if got := FormatCurrency(proFull, 1250); got != "🍿 1,250 Popcorn" {
		t.Errorf("proFull = %q, want %q", got, "🍿 1,250 Popcorn")
	}
	if got := FormatCurrency(proFull, -250); got != "🍿 -250 Popcorn" {
		t.Errorf("proFull negative = %q, want %q", got, "🍿 -250 Popcorn")
	}

	proEmojiOnly := &models.Guild{CurrencyEmoji: "🪙", PremiumEnabled: true}
	if got := FormatCurrency(proEmojiOnly, 500); got != "🪙 500" {
		t.Errorf("proEmojiOnly = %q, want %q", got, "🪙 500")
	}

	proNameOnly := &models.Guild{CurrencyName: "Tickets", PremiumEnabled: true}
	if got := FormatCurrency(proNameOnly, 500); got != "500 Tickets" {
		t.Errorf("proNameOnly = %q, want %q", got, "500 Tickets")
	}

	if got := FormatSignedCurrency(nil, 250); got != "+250 pts" {
		t.Errorf("FormatSignedCurrency(+250) = %q, want +250 pts", got)
	}
	if got := FormatSignedCurrency(nil, -250); got != "-250 pts" {
		t.Errorf("FormatSignedCurrency(-250) = %q, want -250 pts", got)
	}
}


func TestFormatCardCurrencyText(t *testing.T) {
	proGuild := &models.Guild{
		GuildID:        "g-pro",
		PremiumEnabled: true,
		CurrencyEmoji:  "🪙",
		CurrencyName:   "Bux",
	}
	freeGuild := &models.Guild{
		GuildID:        "g-free",
		PremiumEnabled: false,
		CurrencyEmoji:  "🪙",
		CurrencyName:   "Bux",
	}

	// Default / non-Pro servers must remain untouched.
	if got := FormatCardCurrencyText(nil, "You gain +500 points!"); got != "You gain +500 points!" {
		t.Errorf("nil guild mutated string: %q", got)
	}
	if got := FormatCardCurrencyText(freeGuild, "Cost: -150 points"); got != "Cost: -150 points" {
		t.Errorf("non-Pro guild mutated string: %q", got)
	}

	// Pro server rewrites amounts cleanly.
	cases := []struct {
		in   string
		want string
	}{
		{"You took a loan! +500 points.", "You took a loan! +🪙 500 Bux."},
		{"Cost: -150 points", "Cost: -🪙 150 Bux"},
		{"Wager 50 pts for 1,000 points", "Wager 🪙 50 Bux for 🪙 1,000 Bux"},
		// Spread-point offsets must never be rewritten as currency.
		{"Shaved 1.5 points off **Team A** (-150 points penalty)", "Shaved 1.5 points off **Team A** (-🪙 150 Bux penalty)"},
	}
	for _, tc := range cases {
		if got := FormatCardCurrencyText(proGuild, tc.in); got != tc.want {
			t.Errorf("FormatCardCurrencyText(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}
