package swiss

import (
	"math/rand"
	"testing"
)

func TestRoundOneDutch(t *testing.T) {
	var players []Player
	for i := 1; i <= 8; i++ {
		players = append(players, Player{ID: int64(i), Rating: 2000 - i*10})
	}
	pairs, err := Pair(players)
	if err != nil {
		t.Fatal(err)
	}
	want := []Pairing{{1, 5}, {6, 2}, {3, 7}, {8, 4}}
	if len(pairs) != len(want) {
		t.Fatalf("got %v", pairs)
	}
	for i := range want {
		if pairs[i] != want[i] {
			t.Errorf("board %d: got %v want %v", i+1, pairs[i], want[i])
		}
	}
}

func TestOddGivesByeToLowest(t *testing.T) {
	var players []Player
	for i := 1; i <= 5; i++ {
		players = append(players, Player{ID: int64(i), Rating: 2000 - i*10})
	}
	pairs, err := Pair(players)
	if err != nil {
		t.Fatal(err)
	}
	last := pairs[len(pairs)-1]
	if last.Black != 0 || last.White != 5 {
		t.Fatalf("expected bye for player 5, got %v", pairs)
	}
}

func TestColorPreference(t *testing.T) {
	cases := []struct {
		in   []Color
		want Color
		str  prefStrength
	}{
		{nil, NoColor, prefNone},
		{[]Color{White}, Black, prefStrong},
		{[]Color{White, Black}, White, prefMild},
		{[]Color{White, White}, Black, prefAbsolute},
		{[]Color{Black, White, White}, Black, prefAbsolute},
	}
	for _, c := range cases {
		got, s := colorPreference(c.in)
		if got != c.want || s != c.str {
			t.Errorf("%v: got %v/%v want %v/%v", c.in, got, s, c.want, c.str)
		}
	}
}

// simulate runs full tournaments with random results and checks invariants.
func TestSimulatedTournaments(t *testing.T) {
	rng := rand.New(rand.NewSource(42))
	for _, n := range []int{4, 5, 7, 10, 16, 21, 33, 60} {
		for trial := 0; trial < 20; trial++ {
			rounds := 5
			if n <= 5 {
				rounds = n - 1
			}
			simulate(t, rng, n, rounds)
		}
	}
}

func simulate(t *testing.T, rng *rand.Rand, n, rounds int) {
	t.Helper()
	var entrants []Entrant
	for i := 1; i <= n; i++ {
		entrants = append(entrants, Entrant{ID: int64(i), Rating: 1000 + rng.Intn(1200)})
	}
	var games []Game
	for r := 1; r <= rounds; r++ {
		players := PairingInput(entrants, games, 2)
		pairs, err := Pair(players)
		if err != nil {
			t.Fatalf("n=%d round %d: %v", n, r, err)
		}
		seen := map[int64]bool{}
		for _, p := range pairs {
			for _, id := range []int64{p.White, p.Black} {
				if id == 0 {
					continue
				}
				if seen[id] {
					t.Fatalf("n=%d round %d: player %d paired twice", n, r, id)
				}
				seen[id] = true
			}
			g := Game{Round: r, White: p.White, Black: p.Black}
			if p.Black == 0 {
				g.Result = ResultBye
			} else {
				g.Result = []string{ResultWhiteWins, ResultBlackWins, ResultDraw}[rng.Intn(3)]
			}
			games = append(games, g)
		}
		if len(seen) != n {
			t.Fatalf("n=%d round %d: only %d players paired", n, r, len(seen))
		}
	}
	// Invariants after the tournament.
	met := map[[2]int64]int{}
	byes := map[int64]int{}
	colorDiff := map[int64]int{}
	for _, g := range games {
		if g.Black == 0 {
			byes[g.White]++
			continue
		}
		a, b := min(g.White, g.Black), max(g.White, g.Black)
		met[[2]int64{a, b}]++
		colorDiff[g.White]++
		colorDiff[g.Black]--
	}
	if n >= rounds+2 { // enough players: no rematches, no repeat byes
		for k, v := range met {
			if v > 1 {
				t.Errorf("n=%d: %v met %d times", n, k, v)
			}
		}
		for id, v := range byes {
			if v > 1 {
				t.Errorf("n=%d: player %d got %d byes", n, id, v)
			}
		}
	}
	for id, d := range colorDiff {
		if d > 3 || d < -3 {
			t.Errorf("n=%d: player %d colour difference %d", n, id, d)
		}
	}
	st := Standings(entrants, games, 2)
	if len(st) != n || st[0].Rank != 1 {
		t.Fatalf("bad standings %v", st)
	}
	total := 0.0
	for _, s := range st {
		total += s.Score
	}
	nGames := 0
	for _, g := range games {
		if g.Black != 0 {
			nGames++
		}
	}
	if want := float64(nGames + countByes(games)); total != want {
		t.Errorf("n=%d: total score %.1f, want %.1f", n, total, want)
	}
}

func countByes(games []Game) int {
	c := 0
	for _, g := range games {
		if g.Black == 0 {
			c++
		}
	}
	return c
}

func TestStandingsTieBreaks(t *testing.T) {
	entrants := []Entrant{{ID: 1, Rating: 1500}, {ID: 2, Rating: 1500}, {ID: 3, Rating: 1500}, {ID: 4, Rating: 1500}}
	games := []Game{
		{1, 1, 3, ResultWhiteWins},
		{1, 2, 4, ResultWhiteWins},
		{2, 1, 2, ResultDraw},
		{2, 3, 4, ResultWhiteWins},
	}
	st := Standings(entrants, games, 2)
	// 1 and 2 both 1.5; Buchholz: 1 -> 1(p3)+1.5(p2)=2.5 ; 2 -> 0(p4)+1.5(p1)=1.5
	if st[0].PlayerID != 1 || st[0].Score != 1.5 || st[0].Buchholz != 2.5 {
		t.Fatalf("unexpected standings %+v", st)
	}
}
