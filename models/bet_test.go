package models

import "testing"

func TestBetOptionHelpers_BinaryAndMultiOption(t *testing.T) {
	binary := Bet{
		ID:          1,
		Option1:     "Chiefs",
		Option2:     "Bills",
		Odds1:       -130,
		Odds2:       110,
		BetsOption1: 3,
		BetsOption2: 2,
	}
	if binary.IsMultiOption() {
		t.Fatal("expected binary.IsMultiOption() == false")
	}
	if binary.OptionCount() != 2 {
		t.Fatalf("binary OptionCount = %d, want 2", binary.OptionCount())
	}
	if binary.OptionLabel(1) != "Chiefs" || binary.OptionLabel(2) != "Bills" || binary.OptionLabel(3) != "" {
		t.Fatalf("unexpected binary labels: %q, %q, %q", binary.OptionLabel(1), binary.OptionLabel(2), binary.OptionLabel(3))
	}
	if binary.OptionOdds(1) != -130 || binary.OptionOdds(2) != 110 {
		t.Fatalf("unexpected binary odds: %d, %d", binary.OptionOdds(1), binary.OptionOdds(2))
	}
	if !binary.HasOption(1) || !binary.HasOption(2) || binary.HasOption(3) || binary.HasOption(0) {
		t.Fatal("unexpected HasOption result on binary bet")
	}
	if len(binary.NormalizedOptions()) != 2 {
		t.Fatalf("expected 2 synthesized normalized options, got %d", len(binary.NormalizedOptions()))
	}

	multi := Bet{
		ID:      2,
		Option1: "Alpha",
		Option2: "Beta",
		Odds1:   185,
		Odds2:   280,
		Options: []BetOption{
			{OptionNumber: 3, Label: "Gamma", Odds: 375, BetCount: 1},
			{OptionNumber: 1, Label: "Alpha", Odds: 185, BetCount: 4},
			{OptionNumber: 2, Label: "Beta", Odds: 280, BetCount: 2},
			{OptionNumber: 4, Label: "Delta", Odds: 500, BetCount: 0},
		},
	}
	if !multi.IsMultiOption() {
		t.Fatal("expected multi.IsMultiOption() == true")
	}
	if multi.OptionCount() != 4 {
		t.Fatalf("multi OptionCount = %d, want 4", multi.OptionCount())
	}
	norm := multi.NormalizedOptions()
	for idx, wantNum := range []int{1, 2, 3, 4} {
		if norm[idx].OptionNumber != wantNum {
			t.Fatalf("NormalizedOptions[%d].OptionNumber = %d, want %d", idx, norm[idx].OptionNumber, wantNum)
		}
	}
	if multi.OptionLabel(4) != "Delta" || multi.OptionOdds(4) != 500 {
		t.Fatalf("unexpected option 4 label/odds: %q / %d", multi.OptionLabel(4), multi.OptionOdds(4))
	}
	if !multi.HasOption(4) || multi.HasOption(5) {
		t.Fatal("unexpected HasOption result on 4-option bet")
	}
}
