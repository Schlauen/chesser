package api

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"

	"chesser/internal/swiss"
)

type querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

type Tournament struct {
	ID           int64   `json:"id"`
	ClubID       int64   `json:"clubId"`
	Name         string  `json:"name"`
	Location     string  `json:"location"`
	StartDate    *string `json:"startDate"`
	TimeControl  string  `json:"timeControl"`
	System       string  `json:"system"`
	Rounds       int     `json:"rounds"`
	ByePoints    float64 `json:"byePoints"`
	Status       string  `json:"status"`
	CurrentRound int     `json:"currentRound"`
	PlayerCount  int     `json:"playerCount"`
}

const tournamentCols = `t.id, t.club_id, t.name, t.location, to_char(t.start_date,'YYYY-MM-DD'), t.time_control, t.system,
	t.rounds, t.bye_points, t.status, t.current_round,
	(SELECT count(*) FROM tournament_players p WHERE p.tournament_id=t.id)`

func scanTournament(row pgx.Row) (*Tournament, error) {
	t := &Tournament{}
	var bye int
	if err := row.Scan(&t.ID, &t.ClubID, &t.Name, &t.Location, &t.StartDate, &t.TimeControl, &t.System,
		&t.Rounds, &bye, &t.Status, &t.CurrentRound, &t.PlayerCount); err != nil {
		return nil, err
	}
	t.ByePoints = float64(bye) / 2
	return t, nil
}

// getTournament loads a tournament of the given club; with lock=true the row
// is locked for the rest of the transaction (serialises pairing/results).
func getTournament(ctx context.Context, q querier, clubID int64, r *http.Request, lock bool) (*Tournament, error) {
	tid, err := pathID(r, "tid")
	if err != nil {
		return nil, err
	}
	sql := `SELECT ` + tournamentCols + ` FROM tournaments t WHERE t.id=$1 AND t.club_id=$2`
	if lock {
		sql += ` FOR UPDATE`
	}
	return scanTournament(q.QueryRow(ctx, sql, tid, clubID))
}

type tPlayer struct {
	UserID    int64  `json:"userId"`
	FirstName string `json:"firstName"`
	LastName  string `json:"lastName"`
	Rating    int    `json:"rating"`
	Withdrawn bool   `json:"withdrawn"`
}

type tGame struct {
	ID     int64  `json:"id"`
	Round  int    `json:"round"`
	Board  int    `json:"board"`
	White  int64  `json:"whiteId"`
	Black  int64  `json:"blackId"` // 0 = bye
	Result string `json:"result"`
}

type tournamentData struct {
	players   []tPlayer
	byID      map[int64]tPlayer
	games     []tGame
	standings []swiss.Standing
	byePoints int // half-points
}

func (d *tournamentData) entrants() []swiss.Entrant {
	out := make([]swiss.Entrant, len(d.players))
	for i, p := range d.players {
		out[i] = swiss.Entrant{ID: p.UserID, Rating: p.Rating, Withdrawn: p.Withdrawn}
	}
	return out
}

func (d *tournamentData) swissGames() []swiss.Game {
	out := make([]swiss.Game, len(d.games))
	for i, g := range d.games {
		out[i] = swiss.Game{Round: g.Round, White: g.White, Black: g.Black, Result: g.Result}
	}
	return out
}

func (s *Server) loadTournamentData(ctx context.Context, tid int64) (*tournamentData, error) {
	return loadTournamentData(ctx, s.db, tid)
}

func loadTournamentData(ctx context.Context, q querier, tid int64) (*tournamentData, error) {
	d := &tournamentData{byID: map[int64]tPlayer{}}
	if err := q.QueryRow(ctx, `SELECT bye_points FROM tournaments WHERE id=$1`, tid).Scan(&d.byePoints); err != nil {
		return nil, err
	}
	rows, err := q.Query(ctx, `SELECT u.id, u.first_name, u.last_name, tp.start_rating, tp.withdrawn
		FROM tournament_players tp JOIN users u ON u.id=tp.user_id WHERE tp.tournament_id=$1
		ORDER BY tp.start_rating DESC, u.last_name, u.first_name`, tid)
	if err != nil {
		return nil, err
	}
	d.players, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (tPlayer, error) {
		var p tPlayer
		return p, row.Scan(&p.UserID, &p.FirstName, &p.LastName, &p.Rating, &p.Withdrawn)
	})
	if err != nil {
		return nil, err
	}
	for _, p := range d.players {
		d.byID[p.UserID] = p
	}
	rows, err = q.Query(ctx, `SELECT id, round, board, white_id, COALESCE(black_id, 0), result FROM games
		WHERE tournament_id=$1 ORDER BY round, board`, tid)
	if err != nil {
		return nil, err
	}
	d.games, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (tGame, error) {
		var g tGame
		return g, row.Scan(&g.ID, &g.Round, &g.Board, &g.White, &g.Black, &g.Result)
	})
	if err != nil {
		return nil, err
	}
	d.standings = swiss.Standings(d.entrants(), d.swissGames(), d.byePoints)
	return d, nil
}

// ---- handlers ----

func (s *Server) handleListTournaments(w http.ResponseWriter, r *http.Request, c clubCtx) error {
	rows, err := s.db.Query(r.Context(), `SELECT `+tournamentCols+` FROM tournaments t WHERE t.club_id=$1
		ORDER BY t.start_date DESC NULLS FIRST, t.id DESC`, c.ClubID)
	if err != nil {
		return err
	}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (*Tournament, error) { return scanTournament(row) })
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, list)
}

type tournamentReq struct {
	Name        string  `json:"name"`
	Location    string  `json:"location"`
	StartDate   *string `json:"startDate"`
	TimeControl string  `json:"timeControl"`
	Rounds      int     `json:"rounds"`
	ByePoints   float64 `json:"byePoints"`
}

func (t *tournamentReq) validate() (byeHalf int, err error) {
	t.Name, t.Location, t.TimeControl = trim(t.Name), trim(t.Location), trim(t.TimeControl)
	if t.Name == "" {
		return 0, fail(http.StatusBadRequest, "name is required")
	}
	if t.Rounds < 1 || t.Rounds > 30 {
		return 0, fail(http.StatusBadRequest, "rounds must be between 1 and 30")
	}
	if t.StartDate != nil && trim(*t.StartDate) == "" {
		t.StartDate = nil
	}
	switch t.ByePoints {
	case 0, 0.5, 1:
		return int(t.ByePoints * 2), nil
	}
	return 0, fail(http.StatusBadRequest, "bye points must be 0, 0.5 or 1")
}

func (s *Server) handleCreateTournament(w http.ResponseWriter, r *http.Request, c clubCtx) error {
	var req tournamentReq
	if err := decode(r, &req); err != nil {
		return err
	}
	bye, err := req.validate()
	if err != nil {
		return err
	}
	var id int64
	err = s.db.QueryRow(r.Context(), `INSERT INTO tournaments(club_id, name, location, start_date, time_control, rounds, bye_points)
		VALUES ($1,$2,$3,$4::date,$5,$6,$7) RETURNING id`, c.ClubID, req.Name, req.Location, req.StartDate, req.TimeControl, req.Rounds, bye).Scan(&id)
	if err != nil {
		return badDate(err)
	}
	return writeJSON(w, http.StatusCreated, map[string]int64{"id": id})
}

func badDate(err error) error {
	if err != nil && strings.Contains(err.Error(), "date") {
		return fail(http.StatusBadRequest, "invalid date")
	}
	return err
}

func (s *Server) handleUpdateTournament(w http.ResponseWriter, r *http.Request, c clubCtx) error {
	var req tournamentReq
	if err := decode(r, &req); err != nil {
		return err
	}
	bye, err := req.validate()
	if err != nil {
		return err
	}
	ctx := r.Context()
	return pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		t, err := getTournament(ctx, tx, c.ClubID, r, true)
		if err != nil {
			return err
		}
		if req.Rounds < t.CurrentRound {
			return fail(http.StatusBadRequest, "already %d rounds played", t.CurrentRound)
		}
		if t.Status != "draft" && float64(bye)/2 != t.ByePoints {
			return fail(http.StatusBadRequest, "bye points cannot be changed after the tournament has started")
		}
		_, err = tx.Exec(ctx, `UPDATE tournaments SET name=$2, location=$3, start_date=$4::date, time_control=$5, rounds=$6, bye_points=$7
			WHERE id=$1`, t.ID, req.Name, req.Location, req.StartDate, req.TimeControl, req.Rounds, bye)
		if err != nil {
			return badDate(err)
		}
		return writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	})
}

func (s *Server) handleDeleteTournament(w http.ResponseWriter, r *http.Request, c clubCtx) error {
	tid, err := pathID(r, "tid")
	if err != nil {
		return err
	}
	tag, err := s.db.Exec(r.Context(), `DELETE FROM tournaments WHERE id=$1 AND club_id=$2`, tid, c.ClubID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return errNotFound
	}
	return writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleGetTournament(w http.ResponseWriter, r *http.Request, c clubCtx) error {
	ctx := r.Context()
	t, err := getTournament(ctx, s.db, c.ClubID, r, false)
	if err != nil {
		return err
	}
	d, err := s.loadTournamentData(ctx, t.ID)
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, map[string]any{
		"tournament": t, "players": d.players, "games": d.games, "standings": d.standings,
	})
}

func (s *Server) handleAddPlayers(w http.ResponseWriter, r *http.Request, c clubCtx) error {
	var req struct {
		UserIDs []int64 `json:"userIds"`
	}
	if err := decode(r, &req); err != nil {
		return err
	}
	ctx := r.Context()
	return pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		t, err := getTournament(ctx, tx, c.ClubID, r, true)
		if err != nil {
			return err
		}
		if t.Status == "finished" {
			return fail(http.StatusConflict, "tournament is finished")
		}
		// Only members of the club can be added; rating is frozen at entry.
		tag, err := tx.Exec(ctx, `INSERT INTO tournament_players(tournament_id, user_id, start_rating)
			SELECT $1, u.id, u.rating FROM users u JOIN memberships m ON m.user_id=u.id AND m.club_id=$2
			WHERE u.id = ANY($3)
			ON CONFLICT (tournament_id, user_id) DO UPDATE SET withdrawn=FALSE`, t.ID, c.ClubID, req.UserIDs)
		if err != nil {
			return err
		}
		return writeJSON(w, http.StatusOK, map[string]int64{"added": tag.RowsAffected()})
	})
}

func (s *Server) handleRemovePlayer(w http.ResponseWriter, r *http.Request, c clubCtx) error {
	userID, err := pathID(r, "userID")
	if err != nil {
		return err
	}
	ctx := r.Context()
	return pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		t, err := getTournament(ctx, tx, c.ClubID, r, true)
		if err != nil {
			return err
		}
		var hasGames bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM games WHERE tournament_id=$1 AND (white_id=$2 OR black_id=$2))`,
			t.ID, userID).Scan(&hasGames); err != nil {
			return err
		}
		sql := `DELETE FROM tournament_players WHERE tournament_id=$1 AND user_id=$2`
		if hasGames {
			sql = `UPDATE tournament_players SET withdrawn=TRUE WHERE tournament_id=$1 AND user_id=$2`
		}
		if _, err := tx.Exec(ctx, sql, t.ID, userID); err != nil {
			return err
		}
		return writeJSON(w, http.StatusOK, map[string]bool{"withdrawn": hasGames})
	})
}

func pendingGames(ctx context.Context, tx pgx.Tx, tid int64, round int) (int, error) {
	var n int
	err := tx.QueryRow(ctx, `SELECT count(*) FROM games WHERE tournament_id=$1 AND round=$2 AND result=''`, tid, round).Scan(&n)
	return n, err
}

// handlePairNextRound runs the Swiss pairing and stores the next round.
func (s *Server) handlePairNextRound(w http.ResponseWriter, r *http.Request, c clubCtx) error {
	ctx := r.Context()
	return pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		t, err := getTournament(ctx, tx, c.ClubID, r, true)
		if err != nil {
			return err
		}
		if t.Status == "finished" {
			return fail(http.StatusConflict, "tournament is finished")
		}
		if t.CurrentRound >= t.Rounds {
			return fail(http.StatusConflict, "all %d rounds have been paired", t.Rounds)
		}
		if n, err := pendingGames(ctx, tx, t.ID, t.CurrentRound); err != nil {
			return err
		} else if n > 0 {
			return fail(http.StatusConflict, "%d result(s) of round %d are still missing", n, t.CurrentRound)
		}
		d, err := loadTournamentData(ctx, tx, t.ID)
		if err != nil {
			return err
		}
		pairs, err := swiss.Pair(swiss.PairingInput(d.entrants(), d.swissGames(), d.byePoints))
		if errors.Is(err, swiss.ErrTooFewPlayers) {
			return fail(http.StatusConflict, "at least two active players are needed")
		} else if err != nil {
			return err
		}
		round := t.CurrentRound + 1
		for i, p := range pairs {
			var black *int64
			result := ""
			if p.Black != 0 {
				black = &p.Black
			} else {
				result = swiss.ResultBye
			}
			if _, err := tx.Exec(ctx, `INSERT INTO games(tournament_id, round, board, white_id, black_id, result) VALUES ($1,$2,$3,$4,$5,$6)`,
				t.ID, round, i+1, p.White, black, result); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE tournaments SET current_round=$2, status='running' WHERE id=$1`, t.ID, round); err != nil {
			return err
		}
		return writeJSON(w, http.StatusOK, map[string]int{"round": round})
	})
}

func (s *Server) handleUndoRound(w http.ResponseWriter, r *http.Request, c clubCtx) error {
	ctx := r.Context()
	return pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		t, err := getTournament(ctx, tx, c.ClubID, r, true)
		if err != nil {
			return err
		}
		if t.Status != "running" || t.CurrentRound == 0 {
			return fail(http.StatusConflict, "there is no round to undo")
		}
		var withResults int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM games WHERE tournament_id=$1 AND round=$2 AND result NOT IN ('', 'bye')`,
			t.ID, t.CurrentRound).Scan(&withResults); err != nil {
			return err
		}
		if withResults > 0 {
			return fail(http.StatusConflict, "results have already been entered for round %d; clear them first", t.CurrentRound)
		}
		if _, err := tx.Exec(ctx, `DELETE FROM games WHERE tournament_id=$1 AND round=$2`, t.ID, t.CurrentRound); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE tournaments SET current_round=current_round-1,
			status=CASE WHEN current_round-1=0 THEN 'draft' ELSE 'running' END WHERE id=$1`, t.ID); err != nil {
			return err
		}
		return writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	})
}

func (s *Server) handleSetResult(w http.ResponseWriter, r *http.Request, c clubCtx) error {
	gameID, err := pathID(r, "gameID")
	if err != nil {
		return err
	}
	var req struct {
		Result string `json:"result"`
	}
	if err := decode(r, &req); err != nil {
		return err
	}
	if !swiss.ValidResult(req.Result) {
		return fail(http.StatusBadRequest, "invalid result")
	}
	ctx := r.Context()
	return pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		t, err := getTournament(ctx, tx, c.ClubID, r, true)
		if err != nil {
			return err
		}
		if t.Status == "draft" {
			return fail(http.StatusConflict, "tournament has not started")
		}
		tag, err := tx.Exec(ctx, `UPDATE games SET result=$3 WHERE id=$1 AND tournament_id=$2 AND black_id IS NOT NULL`,
			gameID, t.ID, req.Result)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return errNotFound
		}
		return writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	})
}

func (s *Server) handleFinishTournament(w http.ResponseWriter, r *http.Request, c clubCtx) error {
	ctx := r.Context()
	return pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		t, err := getTournament(ctx, tx, c.ClubID, r, true)
		if err != nil {
			return err
		}
		if t.Status != "running" {
			return fail(http.StatusConflict, "tournament is not running")
		}
		if n, err := pendingGames(ctx, tx, t.ID, t.CurrentRound); err != nil {
			return err
		} else if n > 0 {
			return fail(http.StatusConflict, "%d result(s) are still missing", n)
		}
		if _, err := tx.Exec(ctx, `UPDATE tournaments SET status='finished' WHERE id=$1`, t.ID); err != nil {
			return err
		}
		return writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	})
}

func (s *Server) handleStandingsCSV(w http.ResponseWriter, r *http.Request, c clubCtx) error {
	ctx := r.Context()
	t, err := getTournament(ctx, s.db, c.ClubID, r, false)
	if err != nil {
		return err
	}
	d, err := s.loadTournamentData(ctx, t.ID)
	if err != nil {
		return err
	}
	// Results per round from each player's perspective, e.g. "+12w" (won with white vs. rank 12).
	rankOf := map[int64]int{}
	for _, st := range d.standings {
		rankOf[st.PlayerID] = st.Rank
	}
	cells := map[int64][]string{}
	for _, p := range d.players {
		cells[p.UserID] = make([]string, t.CurrentRound)
	}
	for _, g := range d.games {
		if g.Round < 1 || g.Round > t.CurrentRound {
			continue
		}
		wp, bp := swiss.Points(swiss.Game{White: g.White, Black: g.Black, Result: g.Result}, d.byePoints)
		if g.Black == 0 {
			if row := cells[g.White]; row != nil {
				row[g.Round-1] = "bye"
			}
			continue
		}
		if row := cells[g.White]; row != nil {
			row[g.Round-1] = crossCell(wp, g.Result, rankOf[g.Black], "w")
		}
		if row := cells[g.Black]; row != nil {
			row[g.Round-1] = crossCell(bp, g.Result, rankOf[g.White], "b")
		}
	}

	cw := startCSV(w, slug(t.Name)+"-standings.csv")
	header := []string{"Rank", "Name", "Rating", "Points", "Buchholz", "Sonneborn-Berger", "Wins"}
	for i := 1; i <= t.CurrentRound; i++ {
		header = append(header, "R"+strconv.Itoa(i))
	}
	cw.Write(header)
	for _, st := range d.standings {
		p := d.byID[st.PlayerID]
		name := p.FirstName + " " + p.LastName
		if p.Withdrawn {
			name += " (withdrawn)"
		}
		row := []string{strconv.Itoa(st.Rank), name, strconv.Itoa(p.Rating), fmtPts(st.Score),
			fmtPts(st.Buchholz), fmtPts(st.SonnebornBerger), strconv.Itoa(st.Wins)}
		cw.Write(append(row, cells[st.PlayerID]...))
	}
	cw.Flush()
	return cw.Error()
}

func crossCell(pts int, result string, oppRank int, color string) string {
	if result == "" {
		return "?" + strconv.Itoa(oppRank) + color
	}
	sym := map[int]string{2: "+", 1: "=", 0: "-"}[pts]
	if !swiss.Played(result) {
		sym = map[int]string{2: "+F", 0: "-F"}[pts]
	}
	return sym + strconv.Itoa(oppRank) + color
}

func slug(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
		case b.Len() > 0 && !strings.HasSuffix(b.String(), "-"):
			b.WriteByte('-')
		}
	}
	out := strings.Trim(b.String(), "-")
	if out == "" {
		return "tournament"
	}
	return out
}
