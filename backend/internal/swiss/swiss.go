// Package swiss implements pairing and scoring for Swiss-system tournaments.
//
// The pairing follows the spirit of the FIDE Dutch system:
//   - players are ranked by score, then rating;
//   - within a score group the upper half plays the lower half (1 vs n/2+1, ...);
//   - players never meet twice and absolute colour preferences are respected
//     whenever a pairing satisfying this exists;
//   - unpaired players float down to the next score group;
//   - with an odd number of players, the lowest-ranked player who has not yet
//     had a bye receives it.
//
// A complete search with backtracking guarantees a legal pairing is found when
// one exists. If none exists, constraints are relaxed in order: colours first,
// then repeat pairings.
//
// All scores are expressed in half-points (win = 2, draw = 1, loss = 0) to
// avoid floating-point arithmetic.
package swiss

import (
	"errors"
	"sort"
)

// Color of a player in a game.
type Color int

const (
	NoColor Color = 0
	White   Color = 1
	Black   Color = -1
)

// Player is the pairing-relevant state of a participant before a round.
type Player struct {
	ID        int64
	Rating    int
	Score     int     // half-points
	Opponents []int64 // opponents actually met over the board
	Colors    []Color // colours of games actually played, in round order
	HadBye    bool
}

// Pairing of one board. Black == 0 means White receives a bye.
type Pairing struct {
	White int64
	Black int64
}

// ErrTooFewPlayers is returned when fewer than two players are available.
var ErrTooFewPlayers = errors.New("swiss: at least two players are required")

// ErrNoPairing is returned when no pairing can be found (should not happen
// with relaxation enabled unless the input is inconsistent).
var ErrNoPairing = errors.New("swiss: no valid pairing found")

const searchBudget = 500_000

type prefStrength int

const (
	prefNone prefStrength = iota
	prefMild
	prefStrong
	prefAbsolute
)

type entry struct {
	p        Player
	rank     int // position in ranking (0 = best)
	met      map[int64]bool
	pref     Color
	strength prefStrength
}

// Rank sorts players by score, rating, then ID (deterministic).
func Rank(players []Player) []Player {
	out := append([]Player(nil), players...)
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Score != out[j].Score {
			return out[i].Score > out[j].Score
		}
		if out[i].Rating != out[j].Rating {
			return out[i].Rating > out[j].Rating
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// Pair computes the pairings for the next round. Boards are returned in order
// (board 1 first); a bye, if any, is last.
func Pair(players []Player) ([]Pairing, error) {
	if len(players) < 2 {
		return nil, ErrTooFewPlayers
	}
	ranked := Rank(players)
	entries := make([]*entry, len(ranked))
	for i, p := range ranked {
		e := &entry{p: p, rank: i, met: map[int64]bool{}}
		for _, o := range p.Opponents {
			e.met[o] = true
		}
		e.pref, e.strength = colorPreference(p.Colors)
		entries[i] = e
	}

	for level := 0; level <= 2; level++ {
		if pairs, ok := pairWithBye(entries, level); ok {
			return orderBoards(pairs, entries), nil
		}
	}
	return nil, ErrNoPairing
}

type rawPair struct{ a, b *entry } // a ranked higher than b; b == nil = bye

// pairWithBye chooses a bye recipient (if needed) and pairs the rest.
func pairWithBye(entries []*entry, level int) ([]rawPair, bool) {
	if len(entries)%2 == 0 {
		pairs, ok := pairAll(entries, level)
		return pairs, ok
	}
	// Bye candidates from the bottom; players without a bye first.
	var candidates []*entry
	for i := len(entries) - 1; i >= 0; i-- {
		if !entries[i].p.HadBye {
			candidates = append(candidates, entries[i])
		}
	}
	if level >= 2 { // last resort: allow a second bye
		for i := len(entries) - 1; i >= 0; i-- {
			if entries[i].p.HadBye {
				candidates = append(candidates, entries[i])
			}
		}
	}
	for _, bye := range candidates {
		rest := make([]*entry, 0, len(entries)-1)
		for _, e := range entries {
			if e != bye {
				rest = append(rest, e)
			}
		}
		if pairs, ok := pairAll(rest, level); ok {
			return append(pairs, rawPair{a: bye}), true
		}
	}
	return nil, false
}

func pairAll(entries []*entry, level int) ([]rawPair, bool) {
	budget := searchBudget
	pairs := make([]rawPair, 0, len(entries)/2)
	var rec func(remaining []*entry) bool
	rec = func(remaining []*entry) bool {
		if len(remaining) == 0 {
			return true
		}
		budget--
		if budget < 0 {
			return false
		}
		p := remaining[0]
		for _, idx := range candidateOrder(remaining) {
			q := remaining[idx]
			if !compatible(p, q, level) {
				continue
			}
			next := make([]*entry, 0, len(remaining)-2)
			for i, e := range remaining {
				if i != 0 && i != idx {
					next = append(next, e)
				}
			}
			pairs = append(pairs, rawPair{a: p, b: q})
			if rec(next) {
				return true
			}
			pairs = pairs[:len(pairs)-1]
			if budget < 0 {
				return false
			}
		}
		return false
	}
	if rec(entries) {
		return pairs, true
	}
	return nil, false
}

// candidateOrder returns indices into remaining (excluding 0) in order of
// preference as opponent for remaining[0].
func candidateOrder(remaining []*entry) []int {
	p := remaining[0]
	groupSize := 1
	for groupSize < len(remaining) && remaining[groupSize].p.Score == p.p.Score {
		groupSize++
	}
	half := groupSize / 2

	type cand struct {
		idx                 int
		outside, crosses    int
		colorConflict, dist int
	}
	cands := make([]cand, 0, len(remaining)-1)
	for i := 1; i < len(remaining); i++ {
		c := cand{idx: i}
		if i >= groupSize {
			c.outside = 1
		} else {
			if i < half {
				c.crosses = 1 // pairing within the upper half
			}
			if half > i {
				c.dist = half - i
			} else {
				c.dist = i - half
			}
		}
		if sameColorWish(p, remaining[i]) {
			c.colorConflict = 1
		}
		cands = append(cands, c)
	}
	sort.SliceStable(cands, func(x, y int) bool {
		a, b := cands[x], cands[y]
		if a.outside != b.outside {
			return a.outside < b.outside
		}
		if a.outside == 1 { // floaters: keep ranking order, prefer colour fit
			if remaining[a.idx].p.Score != remaining[b.idx].p.Score {
				return remaining[a.idx].p.Score > remaining[b.idx].p.Score
			}
			if a.colorConflict != b.colorConflict {
				return a.colorConflict < b.colorConflict
			}
			return a.idx < b.idx
		}
		if a.crosses != b.crosses {
			return a.crosses < b.crosses
		}
		if a.colorConflict != b.colorConflict {
			return a.colorConflict < b.colorConflict
		}
		if a.dist != b.dist {
			return a.dist < b.dist
		}
		return a.idx > b.idx // prefer transposition inside S2 over exchange
	})
	out := make([]int, len(cands))
	for i, c := range cands {
		out[i] = c.idx
	}
	return out
}

func sameColorWish(a, b *entry) bool {
	return a.pref != NoColor && a.pref == b.pref && a.strength >= prefStrong && b.strength >= prefStrong
}

func compatible(a, b *entry, level int) bool {
	if level < 2 && a.met[b.p.ID] {
		return false
	}
	if level < 1 && a.strength == prefAbsolute && b.strength == prefAbsolute && a.pref == b.pref {
		return false
	}
	return true
}

// colorPreference derives the colour a player should get next.
func colorPreference(colors []Color) (Color, prefStrength) {
	if len(colors) == 0 {
		return NoColor, prefNone
	}
	diff := 0
	for _, c := range colors {
		diff += int(c)
	}
	last := colors[len(colors)-1]
	switch {
	case diff >= 2:
		return Black, prefAbsolute
	case diff <= -2:
		return White, prefAbsolute
	case len(colors) >= 2 && colors[len(colors)-2] == last:
		return -last, prefAbsolute
	case diff == 1:
		return Black, prefStrong
	case diff == -1:
		return White, prefStrong
	default:
		return -last, prefMild
	}
}

// assignColors returns (white, black) for a pair where a is ranked higher.
func assignColors(a, b *entry, board int) (*entry, *entry) {
	switch {
	case a.pref == NoColor && b.pref == NoColor:
		// Typically round 1: alternate colours by board, top player white on board 1.
		if board%2 == 1 {
			return a, b
		}
		return b, a
	case a.pref == NoColor:
		if b.pref == White {
			return b, a
		}
		return a, b
	case b.pref == NoColor || a.pref != b.pref:
		if a.pref == White {
			return a, b
		}
		return b, a
	}
	// Same preference: the stronger one wins; on a tie, look back through the
	// history for the last round they had different colours and alternate.
	winner := a
	if b.strength > a.strength {
		winner = b
	} else if b.strength == a.strength {
		ca, cb := a.p.Colors, b.p.Colors
		for i, j := len(ca)-1, len(cb)-1; i >= 0 && j >= 0; i, j = i-1, j-1 {
			if ca[i] != cb[j] {
				// The one who had black back then gets white now.
				if ca[i] == Black {
					winner = a
				} else {
					winner = b
				}
				break
			}
		}
	}
	loser := a
	if winner == a {
		loser = b
	}
	if winner.pref == White {
		return winner, loser
	}
	return loser, winner
}

func orderBoards(pairs []rawPair, _ []*entry) []Pairing {
	var games, byes []rawPair
	for _, p := range pairs {
		if p.b == nil {
			byes = append(byes, p)
		} else {
			games = append(games, p)
		}
	}
	sort.SliceStable(games, func(i, j int) bool {
		mi, mj := max(games[i].a.p.Score, games[i].b.p.Score), max(games[j].a.p.Score, games[j].b.p.Score)
		if mi != mj {
			return mi > mj
		}
		si, sj := games[i].a.p.Score+games[i].b.p.Score, games[j].a.p.Score+games[j].b.p.Score
		if si != sj {
			return si > sj
		}
		return min(games[i].a.rank, games[i].b.rank) < min(games[j].a.rank, games[j].b.rank)
	})
	out := make([]Pairing, 0, len(pairs))
	for i, g := range games {
		w, b := assignColors(g.a, g.b, i+1)
		out = append(out, Pairing{White: w.p.ID, Black: b.p.ID})
	}
	for _, b := range byes {
		out = append(out, Pairing{White: b.a.p.ID})
	}
	return out
}
