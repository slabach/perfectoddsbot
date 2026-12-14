package bracketService

import (
	"crypto/rand"
	"math"
	"math/big"
	"perfectOddsBot/models"
	"perfectOddsBot/services/common"
	"sort"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// NextPowerOfTwo returns the smallest bracket size in {4, 8, 16, 32, 64} >= n.
func NextPowerOfTwo(n int) int {
	switch {
	case n <= 4:
		return 4
	case n <= 8:
		return 8
	case n <= 16:
		return 16
	case n <= 32:
		return 32
	default:
		return 64
	}
}

// TotalRoundsForSize returns log2(size) for bracket sizes 4, 8, 16, 32, 64.
func TotalRoundsForSize(size int) int {
	switch size {
	case 4:
		return 2
	case 8:
		return 3
	case 16:
		return 4
	case 32:
		return 5
	case 64:
		return 6
	default:
		return 3
	}
}

// StandardSeedOrder returns the classic tournament seed placement order for size (4, 8, 16, 32)
// so adjacent pairs form Round 1 matchups and top seeds receive Round 1 byes when entrants < size.
func StandardSeedOrder(size int) []int {
	if size <= 2 {
		return []int{1, 2}
	}
	half := StandardSeedOrder(size / 2)
	out := make([]int, 0, size)
	for _, s := range half {
		out = append(out, s, size+1-s)
	}
	return out
}

// BuildInitialMatches creates all bracketSize-1 matches across rounds 1..TotalRounds,
// populating Round 1 entrants by standard seeding, marking empty slots as Byes,
// and advancing Bye winners into Round 2 automatically.
func BuildInitialMatches(
	bracketID uint,
	entrants []models.BracketEntrant,
	bracketSize int,
	startActive bool,
) []models.BracketMatch {
	totalRounds := TotalRoundsForSize(bracketSize)
	seedToEntrantID := make(map[int]uint, len(entrants))
	for _, e := range entrants {
		seedToEntrantID[e.Seed] = e.ID
	}

	// Build empty match grid indexed by [round][matchNum] (1-based).
	grid := make([][]models.BracketMatch, totalRounds+1)
	for r := 1; r <= totalRounds; r++ {
		count := bracketSize / (1 << r)
		grid[r] = make([]models.BracketMatch, count+1)
		for m := 1; m <= count; m++ {
			grid[r][m] = models.BracketMatch{
				BracketID:   bracketID,
				Round:       r,
				MatchNumber: m,
				Status:      models.BracketMatchStatusPending,
			}
		}
	}

	seedOrder := StandardSeedOrder(bracketSize)
	r1Count := bracketSize / 2
	for m := 1; m <= r1Count; m++ {
		s1 := seedOrder[(m-1)*2]
		s2 := seedOrder[(m-1)*2+1]

		var id1Ptr, id2Ptr *uint
		if id1, ok := seedToEntrantID[s1]; ok && id1 > 0 {
			v := id1
			id1Ptr = &v
		}
		if id2, ok := seedToEntrantID[s2]; ok && id2 > 0 {
			v := id2
			id2Ptr = &v
		}

		grid[1][m].Entrant1ID = id1Ptr
		grid[1][m].Entrant2ID = id2Ptr

		switch {
		case id1Ptr != nil && id2Ptr != nil:
			if startActive {
				grid[1][m].Status = models.BracketMatchStatusOpen
			} else {
				grid[1][m].Status = models.BracketMatchStatusPending
			}
		case id1Ptr != nil || id2Ptr != nil:
			winner := id1Ptr
			if winner == nil {
				winner = id2Ptr
			}
			grid[1][m].Status = models.BracketMatchStatusBye
			grid[1][m].WinnerID = winner
			if totalRounds >= 2 {
				nextM := (m + 1) / 2
				if m%2 == 1 {
					grid[2][nextM].Entrant1ID = winner
				} else {
					grid[2][nextM].Entrant2ID = winner
				}
			}
		default:
			grid[1][m].Status = models.BracketMatchStatusBye
		}
	}

	// Flatten in round, match_number order.
	if startActive && totalRounds >= 2 {
		for m := 1; m < len(grid[2]); m++ {
			if grid[2][m].Entrant1ID != nil && grid[2][m].Entrant2ID != nil && grid[2][m].Status == models.BracketMatchStatusPending {
				grid[2][m].Status = models.BracketMatchStatusOpen
			}
		}
	}
	out := make([]models.BracketMatch, 0, bracketSize-1)
	for r := 1; r <= totalRounds; r++ {
		for m := 1; m < len(grid[r]); m++ {
			out = append(out, grid[r][m])
		}
	}
	return out
}

func cryptoShuffleEntrantInputs(items []CreateBracketEntrantInput) error {
	for i := len(items) - 1; i > 0; i-- {
		nBig, err := rand.Int(rand.Reader, big.NewInt(int64(i+1)))
		if err != nil {
			return err
		}
		j := int(nBig.Int64())
		items[i], items[j] = items[j], items[i]
	}
	return nil
}

func roundOddsNearest5(raw int) int {
	if raw == 0 {
		return -110
	}
	sign := 1
	abs := raw
	if abs < 0 {
		sign = -1
		abs = -abs
	}
	rounded := int(math.Round(float64(abs)/5.0)) * 5
	if rounded < 105 && sign < 0 {
		rounded = 105
	}
	if rounded < 100 && sign > 0 {
		rounded = 100
	}
	return sign * rounded
}

func probToAmericanOdds(prob float64) int {
	if prob <= 0.02 {
		prob = 0.02
	}
	if prob >= 0.95 {
		prob = 0.95
	}
	if prob >= 0.5 {
		raw := -int(math.Round((prob / (1.0 - prob)) * 100.0))
		return roundOddsNearest5(raw)
	}
	raw := int(math.Round(((1.0 - prob) / prob) * 100.0))
	return roundOddsNearest5(raw)
}

// SuggestedMatchupOdds computes house-vigged fixed American odds for a 2-entrant matchup.
// Supported presets: "equal" (default -110 / -110) and "seed_weighted".
func SuggestedMatchupOdds(seed1, seed2 int, preset string) (int, int) {
	if (preset != "seed_weighted" && preset != "seed") || seed1 <= 0 || seed2 <= 0 || seed1 == seed2 {
		return -110, -110
	}
	diff := seed1 - seed2
	if diff < 0 {
		diff = -diff
	}
	favTrue := 0.50 + math.Min(0.32, float64(diff)*0.04)
	dogTrue := 1.0 - favTrue
	// Apply ~5% house vig (total implied prob = 1.05).
	favImp := favTrue * 1.05
	dogImp := dogTrue * 1.05

	favOdds := probToAmericanOdds(favImp)
	dogOdds := probToAmericanOdds(dogImp)
	if seed1 < seed2 {
		return favOdds, dogOdds
	}
	return dogOdds, favOdds
}

// SuggestedFuturesOdds computes house-vigged fixed American odds per entrant ID.
// Supported presets: "equal" (EqualOddsForOptionCount) and "seed_weighted".
func SuggestedFuturesOdds(entrants []models.BracketEntrant, preset string) map[uint]int {
	out := make(map[uint]int, len(entrants))
	n := len(entrants)
	if n == 0 {
		return out
	}
	if preset != "seed_weighted" || n < 2 {
		eq := common.EqualOddsForOptionCount(n)
		for _, e := range entrants {
			out[e.ID] = eq
		}
		return out
	}

	sorted := make([]models.BracketEntrant, len(entrants))
	copy(sorted, entrants)
	effSeed := func(e models.BracketEntrant) int {
		if e.ConferenceSeed > 0 {
			return e.ConferenceSeed
		}
		return e.Seed
	}
	sort.Slice(sorted, func(i, j int) bool {
		si, sj := effSeed(sorted[i]), effSeed(sorted[j])
		if si != sj {
			return si < sj
		}
		return sorted[i].Seed < sorted[j].Seed
	})

	weights := make([]float64, n)
	totalW := 0.0
	for i := range sorted {
		w := 1.0 / (float64(i+1) + 1.5)
		weights[i] = w
		totalW += w
	}

	const houseOverround = 1.08
	for i, e := range sorted {
		imp := (weights[i] / totalW) * houseOverround
		odds := probToAmericanOdds(imp)
		if odds > -100 && odds < 100 {
			odds = 100
		}
		out[e.ID] = odds
	}
	return out
}

// ScoreChallengePicks calculates current score, correct pick count, and maximum possible score
// using classic escalating round scoring (1 / 2 / 4 / 8 / 16 / 32 points per round).
func ScoreChallengePicks(
	picks map[string]uint,
	matches []models.BracketMatch,
	entrants []models.BracketEntrant,
	totalRounds int,
) (score int, correct int, maxPossible int) {
	return ScoreChallengePicksForBracket(picks, matches, entrants, totalRounds, false)
}

// ScoreChallengePicksForBracket scores picks either by exact match slot (standard single-elim)
// or by advancing team per round when reseedDivisional is enabled (NFL Divisional Round re-seeding).
func ScoreChallengePicksForBracket(
	picks map[string]uint,
	matches []models.BracketMatch,
	entrants []models.BracketEntrant,
	totalRounds int,
	reseedDivisional bool,
) (score int, correct int, maxPossible int) {
	eliminated := make(map[uint]bool, len(entrants))
	for _, e := range entrants {
		if e.EliminatedRound != nil {
			eliminated[e.ID] = true
		}
	}

	if !reseedDivisional {
		for _, m := range matches {
			if m.Status == models.BracketMatchStatusBye {
				continue
			}
			pts := 1 << (m.Round - 1)
			key := models.MatchKey(m.Round, m.MatchNumber)
			pickID := picks[key]
			if pickID == 0 {
				continue
			}
			if m.Status == models.BracketMatchStatusCompleted && m.WinnerID != nil {
				if pickID == *m.WinnerID {
					score += pts
					correct++
					maxPossible += pts
				}
				continue
			}
			if !eliminated[pickID] {
				maxPossible += pts
			}
		}
		return score, correct, maxPossible
	}

	// Re-seeded bracket scoring: award points when the user's predicted advancing team in round r
	// actually wins in round r, regardless of which divisional pairing slot they landed in.
	roundWinners := make(map[int]map[uint]bool)
	roundCompleted := make(map[int]bool)
	roundHasOpen := make(map[int]bool)
	for _, m := range matches {
		if m.Status == models.BracketMatchStatusBye {
			continue
		}
		if m.Status == models.BracketMatchStatusCompleted && m.WinnerID != nil {
			if roundWinners[m.Round] == nil {
				roundWinners[m.Round] = make(map[uint]bool)
			}
			roundWinners[m.Round][*m.WinnerID] = true
		} else {
			roundHasOpen[m.Round] = true
		}
	}
	for r := 1; r <= totalRounds; r++ {
		if !roundHasOpen[r] && len(roundWinners[r]) > 0 {
			roundCompleted[r] = true
		}
	}

	seenRoundPicks := make(map[int]map[uint]bool)
	for _, m := range matches {
		if m.Status == models.BracketMatchStatusBye {
			continue
		}
		pts := 1 << (m.Round - 1)
		pickID := picks[models.MatchKey(m.Round, m.MatchNumber)]
		if pickID == 0 {
			continue
		}
		if seenRoundPicks[m.Round] == nil {
			seenRoundPicks[m.Round] = make(map[uint]bool)
		}
		if seenRoundPicks[m.Round][pickID] {
			continue
		}
		seenRoundPicks[m.Round][pickID] = true
		if roundWinners[m.Round] != nil && roundWinners[m.Round][pickID] {
			score += pts
			correct++
			maxPossible += pts
			continue
		}
		if roundCompleted[m.Round] {
			continue
		}
		if !eliminated[pickID] {
			maxPossible += pts
		}
	}
	return score, correct, maxPossible
}

// ApplyNFLDivisionalReseed dynamically re-pairs NFL Round 2 (Divisional) matchups inside each
// 4-match conference half (AFC: R1 M1-M4 -> R2 M1-M2, NFC: R1 M5-M8 -> R2 M3-M4) so the #1 seed
// faces the lowest remaining conference seed whenever all Round 1 games in that conference finish.
func ApplyNFLDivisionalReseed(tx *gorm.DB, bracketID uint) error {
	var entrants []models.BracketEntrant
	if err := tx.Where("bracket_id = ?", bracketID).Find(&entrants).Error; err != nil {
		return err
	}
	entrantByID := make(map[uint]models.BracketEntrant, len(entrants))
	for _, e := range entrants {
		entrantByID[e.ID] = e
	}

	var matches []models.BracketMatch
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("bracket_id = ? AND round IN ?", bracketID, []int{1, 2}).
		Order("round ASC, match_number ASC").
		Find(&matches).Error; err != nil {
		return err
	}

	r1 := make(map[int]models.BracketMatch)
	r2 := make(map[int]*models.BracketMatch)
	for idx := range matches {
		if matches[idx].Round == 1 {
			r1[matches[idx].MatchNumber] = matches[idx]
		} else if matches[idx].Round == 2 {
			r2[matches[idx].MatchNumber] = &matches[idx]
		}
	}

	effConfSeed := func(id uint) int {
		e := entrantByID[id]
		if e.ConferenceSeed > 0 {
			return e.ConferenceSeed
		}
		return e.Seed
	}

	for confIdx := 0; confIdx < 2; confIdx++ {
		r1Start := confIdx*4 + 1
		r2Start := confIdx*2 + 1
		mA, okA := r2[r2Start]
		mB, okB := r2[r2Start+1]
		if !okA || !okB {
			continue
		}
		if mA.Status == models.BracketMatchStatusCompleted || mB.Status == models.BracketMatchStatusCompleted {
			continue
		}

		allDone := true
		survivors := make([]uint, 0, 4)
		for mNum := r1Start; mNum < r1Start+4; mNum++ {
			rm, ok := r1[mNum]
			if !ok || (rm.Status != models.BracketMatchStatusCompleted && rm.Status != models.BracketMatchStatusBye) || rm.WinnerID == nil {
				allDone = false
				break
			}
			survivors = append(survivors, *rm.WinnerID)
		}
		if !allDone || len(survivors) != 4 {
			continue
		}

		sort.Slice(survivors, func(i, j int) bool {
			si, sj := effConfSeed(survivors[i]), effConfSeed(survivors[j])
			if si != sj {
				return si < sj
			}
			return entrantsSeed(entrantByID[survivors[i]]) < entrantsSeed(entrantByID[survivors[j]])
		})

		s0, s1, s2, s3 := survivors[0], survivors[1], survivors[2], survivors[3]
		oldA1, oldA2 := mA.Entrant1ID, mA.Entrant2ID
		oldB1, oldB2 := mB.Entrant1ID, mB.Entrant2ID
		mA.Entrant1ID = &s0
		mA.Entrant2ID = &s3
		if (oldA1 != nil && *oldA1 != s0) || (oldA2 != nil && *oldA2 != s3) {
			mA.ExternalGameID = ""
		}
		mB.Entrant1ID = &s1
		mB.Entrant2ID = &s2
		if (oldB1 != nil && *oldB1 != s1) || (oldB2 != nil && *oldB2 != s2) {
			mB.ExternalGameID = ""
		}
		if mA.Status == models.BracketMatchStatusPending {
			mA.Status = models.BracketMatchStatusOpen
		}
		if mB.Status == models.BracketMatchStatusPending {
			mB.Status = models.BracketMatchStatusOpen
		}
		if err := tx.Save(mA).Error; err != nil {
			return err
		}
		if err := tx.Save(mB).Error; err != nil {
			return err
		}
	}
	return nil
}

func entrantsSeed(e models.BracketEntrant) int {
	return e.Seed
}
