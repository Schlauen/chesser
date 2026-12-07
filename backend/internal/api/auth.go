package api

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"net/http"
	"net/mail"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"golang.org/x/crypto/bcrypt"
)

const (
	sessionCookie   = "chesser_session"
	sessionLifetime = 30 * 24 * time.Hour
	minPasswordLen  = 8
)

// User is a person, with or without login credentials.
type User struct {
	ID            int64   `json:"id"`
	Email         *string `json:"email"`
	FirstName     string  `json:"firstName"`
	LastName      string  `json:"lastName"`
	Phone         string  `json:"phone"`
	Rating        int     `json:"rating"`
	FideID        string  `json:"fideId"`
	BirthYear     *int    `json:"birthYear"`
	EmailOptIn    bool    `json:"emailOptIn"`
	WhatsAppOptIn bool    `json:"whatsappOptIn"`
	HasAccount    bool    `json:"hasAccount"`
}

const userCols = `u.id, u.email, u.first_name, u.last_name, u.phone, u.rating, u.fide_id, u.birth_year,
	u.email_opt_in, u.whatsapp_opt_in, u.password_hash IS NOT NULL`

func scanUser(row pgx.Row, extra ...any) (*User, error) {
	u := &User{}
	dest := append([]any{&u.ID, &u.Email, &u.FirstName, &u.LastName, &u.Phone, &u.Rating, &u.FideID,
		&u.BirthYear, &u.EmailOptIn, &u.WhatsAppOptIn, &u.HasAccount}, extra...)
	if err := row.Scan(dest...); err != nil {
		return nil, err
	}
	return u, nil
}

// clubCtx is passed to club-scoped handlers.
type clubCtx struct {
	User   *User
	ClubID int64
	Role   string
}

type authedHandler func(w http.ResponseWriter, r *http.Request, u *User) error
type clubHandler func(w http.ResponseWriter, r *http.Request, c clubCtx) error

func (s *Server) authed(fn authedHandler) handlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		u, err := s.currentUser(r)
		if err != nil {
			return err
		}
		if u == nil {
			return errUnauthorized
		}
		return fn(w, r, u)
	}
}

func (s *Server) member(fn clubHandler) handlerFunc { return s.clubRole(false, fn) }
func (s *Server) admin(fn clubHandler) handlerFunc  { return s.clubRole(true, fn) }

func (s *Server) clubRole(adminOnly bool, fn clubHandler) handlerFunc {
	return s.authed(func(w http.ResponseWriter, r *http.Request, u *User) error {
		clubID, err := pathID(r, "clubID")
		if err != nil {
			return err
		}
		var role string
		err = s.db.QueryRow(r.Context(), `SELECT role FROM memberships WHERE club_id=$1 AND user_id=$2`, clubID, u.ID).Scan(&role)
		if errors.Is(err, pgx.ErrNoRows) {
			return errNotFound
		} else if err != nil {
			return err
		}
		if adminOnly && role != "admin" {
			return errForbidden
		}
		return fn(w, r, clubCtx{User: u, ClubID: clubID, Role: role})
	})
}

func (s *Server) currentUser(r *http.Request) (*User, error) {
	c, err := r.Cookie(sessionCookie)
	if err != nil || c.Value == "" {
		return nil, nil
	}
	u, err := scanUser(s.db.QueryRow(r.Context(), `SELECT `+userCols+` FROM sessions s JOIN users u ON u.id = s.user_id
		WHERE s.token_hash=$1 AND s.expires_at > now() AND u.deleted_at IS NULL`, hashToken(c.Value)))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return u, err
}

func newToken() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

func hashToken(t string) string {
	h := sha256.Sum256([]byte(t))
	return hex.EncodeToString(h[:])
}

func (s *Server) startSession(ctx context.Context, q pgx.Tx, w http.ResponseWriter, userID int64) error {
	token := newToken()
	expires := time.Now().Add(sessionLifetime)
	if _, err := q.Exec(ctx, `INSERT INTO sessions(token_hash, user_id, expires_at) VALUES ($1,$2,$3)`, hashToken(token), userID, expires); err != nil {
		return err
	}
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookie, Value: token, Path: "/", Expires: expires,
		HttpOnly: true, Secure: s.cfg.CookieSecure, SameSite: http.SameSiteLaxMode,
	})
	return nil
}

func (s *Server) clearSessionCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookie, Value: "", Path: "/", MaxAge: -1,
		HttpOnly: true, Secure: s.cfg.CookieSecure, SameSite: http.SameSiteLaxMode,
	})
}

func normalizeEmail(e string) (string, error) {
	e = strings.ToLower(trim(e))
	a, err := mail.ParseAddress(e)
	if err != nil || a.Address != e {
		return "", fail(http.StatusBadRequest, "invalid email address")
	}
	return e, nil
}

func hashPassword(p string) (string, error) {
	if len(p) < minPasswordLen {
		return "", fail(http.StatusBadRequest, "password must have at least %d characters", minPasswordLen)
	}
	if len(p) > 72 {
		return "", fail(http.StatusBadRequest, "password is too long (max 72 bytes)")
	}
	h, err := bcrypt.GenerateFromPassword([]byte(p), 12)
	return string(h), err
}

// ---- handlers ----

type registerReq struct {
	ClubName  string `json:"clubName"`
	FirstName string `json:"firstName"`
	LastName  string `json:"lastName"`
	Email     string `json:"email"`
	Password  string `json:"password"`
}

// handleRegister creates a new club with the registering user as admin.
func (s *Server) handleRegister(w http.ResponseWriter, r *http.Request) error {
	if !s.cfg.AllowRegistration {
		return fail(http.StatusForbidden, "registration of new clubs is disabled")
	}
	var req registerReq
	if err := decode(r, &req); err != nil {
		return err
	}
	if trim(req.ClubName) == "" || trim(req.FirstName) == "" || trim(req.LastName) == "" {
		return fail(http.StatusBadRequest, "club name, first name and last name are required")
	}
	email, err := normalizeEmail(req.Email)
	if err != nil {
		return err
	}
	hash, err := hashPassword(req.Password)
	if err != nil {
		return err
	}
	ctx := r.Context()
	return pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var exists bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM users WHERE email=$1)`, email).Scan(&exists); err != nil {
			return err
		}
		if exists {
			return fail(http.StatusConflict, "an account with this email already exists, please log in")
		}
		var userID, clubID int64
		if err := tx.QueryRow(ctx, `INSERT INTO users(email, password_hash, first_name, last_name) VALUES ($1,$2,$3,$4) RETURNING id`,
			email, hash, trim(req.FirstName), trim(req.LastName)).Scan(&userID); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `INSERT INTO clubs(name) VALUES ($1) RETURNING id`, trim(req.ClubName)).Scan(&clubID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO memberships(club_id, user_id, role) VALUES ($1,$2,'admin')`, clubID, userID); err != nil {
			return err
		}
		if err := s.startSession(ctx, tx, w, userID); err != nil {
			return err
		}
		return writeJSON(w, http.StatusCreated, map[string]int64{"clubId": clubID})
	})
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) error {
	var req struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if err := decode(r, &req); err != nil {
		return err
	}
	email := strings.ToLower(trim(req.Email))
	if !s.limiter.allow(email) {
		return fail(http.StatusTooManyRequests, "too many login attempts, please try again later")
	}
	ctx := r.Context()
	var id int64
	var hash *string
	err := s.db.QueryRow(ctx, `SELECT id, password_hash FROM users WHERE email=$1 AND deleted_at IS NULL`, email).Scan(&id, &hash)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && hash == nil) {
		bcrypt.CompareHashAndPassword(dummyHash, []byte(req.Password)) // constant-ish timing
		return fail(http.StatusUnauthorized, "invalid email or password")
	} else if err != nil {
		return err
	}
	if bcrypt.CompareHashAndPassword([]byte(*hash), []byte(req.Password)) != nil {
		return fail(http.StatusUnauthorized, "invalid email or password")
	}
	s.limiter.reset(email)
	return pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		tx.Exec(ctx, `DELETE FROM sessions WHERE user_id=$1 AND expires_at < now()`, id)
		if err := s.startSession(ctx, tx, w, id); err != nil {
			return err
		}
		return writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	})
}

var dummyHash, _ = bcrypt.GenerateFromPassword([]byte("dummy-password"), 12)

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) error {
	if c, err := r.Cookie(sessionCookie); err == nil {
		if _, err := s.db.Exec(r.Context(), `DELETE FROM sessions WHERE token_hash=$1`, hashToken(c.Value)); err != nil {
			return err
		}
	}
	s.clearSessionCookie(w)
	return writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// ---- rate limiting ----

type rateLimiter struct {
	mu     sync.Mutex
	max    int
	window time.Duration
	hits   map[string][]time.Time
}

func newRateLimiter(max int, window time.Duration) *rateLimiter {
	return &rateLimiter{max: max, window: window, hits: map[string][]time.Time{}}
}

func (l *rateLimiter) allow(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	if len(l.hits) > 10000 { // crude memory bound
		l.hits = map[string][]time.Time{}
	}
	var recent []time.Time
	for _, t := range l.hits[key] {
		if now.Sub(t) < l.window {
			recent = append(recent, t)
		}
	}
	if len(recent) >= l.max {
		l.hits[key] = recent
		return false
	}
	l.hits[key] = append(recent, now)
	return true
}

func (l *rateLimiter) reset(key string) {
	l.mu.Lock()
	delete(l.hits, key)
	l.mu.Unlock()
}
