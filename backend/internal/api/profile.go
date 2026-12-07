package api

import (
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"net/http"
	"strconv"

	"github.com/jackc/pgx/v5"
	"golang.org/x/crypto/bcrypt"

	"chesser/internal/swiss"
)

type clubRef struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	Role string `json:"role"`
}

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request, u *User) error {
	rows, err := s.db.Query(r.Context(), `SELECT c.id, c.name, m.role FROM memberships m JOIN clubs c ON c.id=m.club_id
		WHERE m.user_id=$1 ORDER BY c.name`, u.ID)
	if err != nil {
		return err
	}
	clubs, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (clubRef, error) {
		var c clubRef
		return c, row.Scan(&c.ID, &c.Name, &c.Role)
	})
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, map[string]any{"user": u, "clubs": clubs})
}

type profileReq struct {
	Email         *string `json:"email"`
	FirstName     string  `json:"firstName"`
	LastName      string  `json:"lastName"`
	Phone         string  `json:"phone"`
	FideID        string  `json:"fideId"`
	BirthYear     *int    `json:"birthYear"`
	EmailOptIn    bool    `json:"emailOptIn"`
	WhatsAppOptIn bool    `json:"whatsappOptIn"`
	Rating        *int    `json:"rating"` // admin only
	Role          string  `json:"role"`   // admin only
}

func (p *profileReq) validate() error {
	p.FirstName, p.LastName, p.Phone, p.FideID = trim(p.FirstName), trim(p.LastName), trim(p.Phone), trim(p.FideID)
	if p.FirstName == "" || p.LastName == "" {
		return fail(http.StatusBadRequest, "first and last name are required")
	}
	if p.BirthYear != nil && (*p.BirthYear < 1900 || *p.BirthYear > 2100) {
		return fail(http.StatusBadRequest, "invalid birth year")
	}
	if p.Rating != nil && (*p.Rating < 0 || *p.Rating > 3500) {
		return fail(http.StatusBadRequest, "invalid rating")
	}
	return nil
}

func (s *Server) handleUpdateMe(w http.ResponseWriter, r *http.Request, u *User) error {
	var req profileReq
	if err := decode(r, &req); err != nil {
		return err
	}
	if err := req.validate(); err != nil {
		return err
	}
	email := u.Email
	if req.Email != nil {
		e, err := normalizeEmail(*req.Email)
		if err != nil {
			return err
		}
		email = &e
	}
	_, err := s.db.Exec(r.Context(), `UPDATE users SET email=$2, first_name=$3, last_name=$4, phone=$5, fide_id=$6,
		birth_year=$7, email_opt_in=$8, whatsapp_opt_in=$9 WHERE id=$1`,
		u.ID, email, req.FirstName, req.LastName, req.Phone, req.FideID, req.BirthYear, req.EmailOptIn, req.WhatsAppOptIn)
	if isUniqueViolation(err) {
		return fail(http.StatusConflict, "this email address is already in use")
	}
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleChangePassword(w http.ResponseWriter, r *http.Request, u *User) error {
	var req struct {
		Current string `json:"currentPassword"`
		New     string `json:"newPassword"`
	}
	if err := decode(r, &req); err != nil {
		return err
	}
	var hash string
	if err := s.db.QueryRow(r.Context(), `SELECT password_hash FROM users WHERE id=$1`, u.ID).Scan(&hash); err != nil {
		return err
	}
	if bcrypt.CompareHashAndPassword([]byte(hash), []byte(req.Current)) != nil {
		return fail(http.StatusBadRequest, "current password is wrong")
	}
	newHash, err := hashPassword(req.New)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(r.Context(), `UPDATE users SET password_hash=$2 WHERE id=$1`, u.ID, newHash)
	if err != nil {
		return err
	}
	if _, err := s.db.Exec(r.Context(), `DELETE FROM password_resets WHERE user_id=$1 AND used_at IS NULL`, u.ID); err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// handleDeleteMe deletes the account. Personal data is removed; if the user
// played in tournaments, the record is anonymised so results stay consistent.
func (s *Server) handleDeleteMe(w http.ResponseWriter, r *http.Request, u *User) error {
	ctx := r.Context()
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		// Refuse if the user is the only admin of a club with other members.
		var blocking string
		err := tx.QueryRow(ctx, `SELECT c.name FROM memberships m JOIN clubs c ON c.id=m.club_id
			WHERE m.user_id=$1 AND m.role='admin'
			  AND NOT EXISTS (SELECT 1 FROM memberships o WHERE o.club_id=m.club_id AND o.user_id<>$1 AND o.role='admin')
			  AND EXISTS (SELECT 1 FROM memberships o WHERE o.club_id=m.club_id AND o.user_id<>$1)
			LIMIT 1`, u.ID).Scan(&blocking)
		if err == nil {
			return fail(http.StatusConflict, "you are the only admin of %q, please make another member admin first", blocking)
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		// Clubs where the user is the only member are deleted with the account.
		if _, err := tx.Exec(ctx, `DELETE FROM clubs c WHERE EXISTS (SELECT 1 FROM memberships m WHERE m.club_id=c.id AND m.user_id=$1)
			AND NOT EXISTS (SELECT 1 FROM memberships m WHERE m.club_id=c.id AND m.user_id<>$1)`, u.ID); err != nil {
			return err
		}
		return deleteOrAnonymize(ctx, tx, u.ID)
	})
	if err != nil {
		return err
	}
	s.clearSessionCookie(w)
	return writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func deleteOrAnonymize(ctx context.Context, tx pgx.Tx, userID int64) error {
	var played bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM tournament_players WHERE user_id=$1)`, userID).Scan(&played); err != nil {
		return err
	}
	if !played {
		_, err := tx.Exec(ctx, `DELETE FROM users WHERE id=$1`, userID)
		return err
	}
	for _, q := range []string{
		`DELETE FROM memberships WHERE user_id=$1`,
		`DELETE FROM sessions WHERE user_id=$1`,
		`DELETE FROM invites WHERE user_id=$1`,
		`UPDATE users SET email=NULL, password_hash=NULL, first_name='Deleted', last_name='member', phone='',
			fide_id='', birth_year=NULL, email_opt_in=FALSE, whatsapp_opt_in=FALSE, deleted_at=now() WHERE id=$1`,
	} {
		if _, err := tx.Exec(ctx, q, userID); err != nil {
			return err
		}
	}
	return nil
}

// ---- results ----

type myGame struct {
	Round          int     `json:"round"`
	Color          string  `json:"color"` // "white", "black" or "" for bye
	OpponentID     int64   `json:"opponentId,omitempty"`
	OpponentName   string  `json:"opponentName"`
	OpponentRating int     `json:"opponentRating"`
	Result         string  `json:"result"` // raw result
	Points         float64 `json:"points"`
}

type myTournament struct {
	ID          int64    `json:"id"`
	ClubID      int64    `json:"clubId"`
	ClubName    string   `json:"clubName"`
	Name        string   `json:"name"`
	StartDate   *string  `json:"startDate"`
	Status      string   `json:"status"`
	Rounds      int      `json:"rounds"`
	Rank        int      `json:"rank"`
	PlayerCount int      `json:"playerCount"`
	Score       float64  `json:"score"`
	Games       []myGame `json:"games"`
}

func (s *Server) myResults(r *http.Request, u *User) ([]myTournament, error) {
	ctx := r.Context()
	rows, err := s.db.Query(ctx, `SELECT t.id, t.club_id, c.name, t.name, to_char(t.start_date,'YYYY-MM-DD'), t.status, t.rounds
		FROM tournament_players tp JOIN tournaments t ON t.id=tp.tournament_id JOIN clubs c ON c.id=t.club_id
		WHERE tp.user_id=$1 AND t.status <> 'draft' ORDER BY t.start_date DESC NULLS LAST, t.id DESC`, u.ID)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (myTournament, error) {
		var t myTournament
		return t, row.Scan(&t.ID, &t.ClubID, &t.ClubName, &t.Name, &t.StartDate, &t.Status, &t.Rounds)
	})
	if err != nil {
		return nil, err
	}
	for i := range list {
		t := &list[i]
		data, err := s.loadTournamentData(ctx, t.ID)
		if err != nil {
			return nil, err
		}
		t.PlayerCount = len(data.players)
		for _, st := range data.standings {
			if st.PlayerID == u.ID {
				t.Rank, t.Score = st.Rank, st.Score
			}
		}
		t.Games = []myGame{}
		for _, g := range data.games {
			var opp int64
			var color string
			switch u.ID {
			case g.White:
				opp, color = g.Black, "white"
			case g.Black:
				opp, color = g.White, "black"
			default:
				continue
			}
			wp, bp := swiss.Points(swiss.Game{White: g.White, Black: g.Black, Result: g.Result}, data.byePoints)
			pts := wp
			if color == "black" {
				pts = bp
			}
			mg := myGame{Round: g.Round, Color: color, Result: g.Result, Points: float64(pts) / 2}
			if g.Black == 0 {
				mg.Color = ""
				mg.OpponentName = "bye"
			} else if p, ok := data.byID[opp]; ok {
				mg.OpponentID, mg.OpponentName, mg.OpponentRating = opp, p.FirstName+" "+p.LastName, p.Rating
			}
			t.Games = append(t.Games, mg)
		}
	}
	return list, nil
}

func (s *Server) handleMyResults(w http.ResponseWriter, r *http.Request, u *User) error {
	list, err := s.myResults(r, u)
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, list)
}

func (s *Server) handleMyResultsCSV(w http.ResponseWriter, r *http.Request, u *User) error {
	list, err := s.myResults(r, u)
	if err != nil {
		return err
	}
	cw := startCSV(w, "my-results.csv")
	cw.Write([]string{"Club", "Tournament", "Date", "Final rank", "Players", "Total points", "Round", "Colour", "Opponent", "Opponent rating", "Result", "Points"})
	for _, t := range list {
		date := ""
		if t.StartDate != nil {
			date = *t.StartDate
		}
		for _, g := range t.Games {
			cw.Write([]string{t.ClubName, t.Name, date, strconv.Itoa(t.Rank), strconv.Itoa(t.PlayerCount), fmtPts(t.Score),
				strconv.Itoa(g.Round), g.Color, g.OpponentName, strconv.Itoa(g.OpponentRating), g.Result, fmtPts(g.Points)})
		}
	}
	cw.Flush()
	return cw.Error()
}

func startCSV(w http.ResponseWriter, filename string) *csv.Writer {
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename=%q`, filename))
	w.Write([]byte("\xEF\xBB\xBF")) // UTF-8 BOM so Excel detects the encoding
	return csv.NewWriter(w)
}

func fmtPts(p float64) string { return strconv.FormatFloat(p, 'f', -1, 64) }
