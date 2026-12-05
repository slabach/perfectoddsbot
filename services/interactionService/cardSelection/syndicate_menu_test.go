package cardSelection

import "testing"

func TestSportsSpread(t *testing.T) {
	spread := -3.5
	cfbd := "401"
	espn := "999"

	cases := []struct {
		name string
		row  entryChoice
		want bool
	}{
		{
			name: "nba spread bet via sport column",
			row:  entryChoice{Sport: "nba", BetSpread: &spread},
			want: true,
		},
		{
			name: "nfl spread bet via sport column",
			row:  entryChoice{Sport: "nfl", BetSpread: &spread},
			want: true,
		},
		{
			name: "legacy cfbd spread bet",
			row:  entryChoice{CfbdID: &cfbd, BetSpread: &spread},
			want: true,
		},
		{
			name: "legacy espn spread bet",
			row:  entryChoice{EspnID: &espn, BetSpread: &spread},
			want: true,
		},
		{
			name: "moneyline sports bet without spread",
			row:  entryChoice{Sport: "nba", BetSpread: nil},
			want: false,
		},
		{
			name: "custom non-sports bet even with spread",
			row:  entryChoice{Sport: "", BetSpread: &spread},
			want: false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := sportsSpread(tc.row); got != tc.want {
				t.Fatalf("sportsSpread(%+v) = %v, want %v", tc.row, got, tc.want)
			}
		})
	}
}
