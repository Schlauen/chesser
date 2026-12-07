package swiss

import "sort"

// Game results as stored in the database.
const (
	ResultPending       = ""
	ResultWhiteWins     = "1-0"
	ResultBlackWins     = "0-1"
	ResultDraw          = "1/2-1/2"
	ResultWhiteForfeit  = "+-" // white wins by forfeit
	ResultBlackForfeit  = "-+" // black wins by forfeit
	ResultDoubleForfeit = "0-0"
	ResultBye           = "bye"
)

// ValidResult reports whether r can be entered for a (non-bye) game.
func ValidResult(r string) bool {
	switch r {
	case ResultPending, ResultWhiteWins, ResultBlackWins, ResultDraw,
		ResultWhiteForfeit, ResultBlackForfeit, ResultDoubleForfeit:
		return true
	}
	return false
}

// Played reports whether the game was actually played over the board
// (relevant for colour history and repeat-pairing rules).
func Played(r string) bool {
	return r == ResultWhiteWins || r == ResultBlackWins || r == ResultDraw
}

// Game is a stored game. Black == 0 means bye.
type Game struct {
	Round  int
	White  int64
	Black  int64
	Result string
}

// Points returns the half-points earned by white and black.
func Points(g Game, byePoints int) (int, int) {
	switch g.Result {
	case ResultWhiteWins, ResultWhiteForfeit:
		return 2, 0
	case ResultBlackWins, ResultBlackForfeit:
		return 0, 2
	case ResultDraw:
		return 1, 1
	case ResultBye:
		return byePoints, 0
	}
	return 0, 0
}

// Entrant is a registered tournament player.
type Entrant struct {
	ID        int64
	Rating    int
	Withdrawn bool
}

// PairingInput builds the pairing state for the next round from the game
// history. Withdrawn players are excluded.
func PairingInput(entrants []Entrant, games []Game, byePoints int) []Player {
	state := map[int64]*Player{}
	for _, e := range entrants {
		state[e.ID] = &Player{ID: e.ID, Rating: e.Rating}
	}
	sorted := append([]Game(nil), games...)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].Round < sorted[j].Round })
	for _, g := range sorted {
		wp, bp := Points(g, byePoints)
		if w := state[g.White]; w != nil {
			w.Score += wp
			if g.Result == ResultBye {
				w.HadBye = true
			}
			if Played(g.Result) {
				w.Opponents = append(w.Opponents, g.Black)
				w.Colors = append(w.Colors, White)
			}
		}
		if b := state[g.Black]; g.Black != 0 && b != nil {
			b.Score += bp
			if Played(g.Result) {
				b.Opponents = append(b.Opponents, g.White)
				b.Colors = append(b.Colors, Black)
			}
		}
	}
	var out []Player
	for _, e := range entrants {
		if !e.Withdrawn {
			out = append(out, *state[e.ID])
		}
	}
	return out
}

// Standing is a line of the standings table. Values are in points.
type Standing struct {
	PlayerID        int64   `json:"playerId"`
	Rank            int     `json:"rank"`
	Score           float64 `json:"score"`
	Buchholz        float64 `json:"buchholz"`
	SonnebornBerger float64 `json:"sonnebornBerger"`
	Wins            int     `json:"wins"`
	Played          int     `json:"played"`
}

// Standings computes the ranking with tie-breaks: score, Buchholz,
// Sonneborn-Berger, number of wins, rating.
func Standings(entrants []Entrant, games []Game, byePoints int) []Standing {
	score := map[int64]int{}
	rating := map[int64]int{}
	for _, e := range entrants {
		score[e.ID] = 0
		rating[e.ID] = e.Rating
	}
	for _, g := range games {
		w, b := Points(g, byePoints)
		score[g.White] += w
		if g.Black != 0 {
			score[g.Black] += b
		}
	}
	type acc struct{ buchholz, sb4, wins, played int } // sb4 in quarter points
	a := map[int64]*acc{}
	for _, e := range entrants {
		a[e.ID] = &acc{}
	}
	for _, g := range games {
		if g.Black == 0 || !Played(g.Result) && g.Result != ResultWhiteForfeit && g.Result != ResultBlackForfeit {
			continue
		}
		wp, bp := Points(g, byePoints)
		w, b := a[g.White], a[g.Black]
		if w == nil || b == nil {
			continue
		}
		if !Played(g.Result) { // forfeits count as wins but give no tie-break credit
			if wp == 2 {
				w.wins++
			} else {
				b.wins++
			}
			continue
		}
		w.played++
		b.played++
		w.buchholz += score[g.Black]
		b.buchholz += score[g.White]
		w.sb4 += wp * score[g.Black]
		b.sb4 += bp * score[g.White]
		if wp == 2 {
			w.wins++
		}
		if bp == 2 {
			b.wins++
		}
	}
	out := make([]Standing, 0, len(entrants))
	for _, e := range entrants {
		x := a[e.ID]
		out = append(out, Standing{
			PlayerID:        e.ID,
			Score:           float64(score[e.ID]) / 2,
			Buchholz:        float64(x.buchholz) / 2,
			SonnebornBerger: float64(x.sb4) / 4,
			Wins:            x.wins,
			Played:          x.played,
		})
	}
	sort.SliceStable(out, func(i, j int) bool {
		x, y := out[i], out[j]
		if x.Score != y.Score {
			return x.Score > y.Score
		}
		if x.Buchholz != y.Buchholz {
			return x.Buchholz > y.Buchholz
		}
		if x.SonnebornBerger != y.SonnebornBerger {
			return x.SonnebornBerger > y.SonnebornBerger
		}
		if x.Wins != y.Wins {
			return x.Wins > y.Wins
		}
		if rating[x.PlayerID] != rating[y.PlayerID] {
			return rating[x.PlayerID] > rating[y.PlayerID]
		}
		return x.PlayerID < y.PlayerID
	})
	for i := range out {
		out[i].Rank = i + 1
		if i > 0 && sameTie(out[i], out[i-1]) {
			out[i].Rank = out[i-1].Rank
		}
	}
	return out
}

func sameTie(a, b Standing) bool {
	return a.Score == b.Score && a.Buchholz == b.Buchholz && a.SonnebornBerger == b.SonnebornBerger && a.Wins == b.Wins
}
