// Package api implements the HTTP JSON API and serves the frontend.
package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"chesser/internal/config"
	"chesser/internal/notify"
)

type Server struct {
	db           *pgxpool.Pool
	cfg          config.Config
	mailer       notify.Mailer
	whatsapp     *notify.WhatsApp
	limiter      *rateLimiter    // login attempts per email
	resetLimiter *rateLimiter    // password reset requests per email
	bg           context.Context // lifetime of background jobs (message sending)
}

func New(bg context.Context, db *pgxpool.Pool, cfg config.Config, mailer notify.Mailer, wa *notify.WhatsApp) *Server {
	return &Server{db: db, cfg: cfg, mailer: mailer, whatsapp: wa, limiter: newRateLimiter(10, 10*time.Minute),
		resetLimiter: newRateLimiter(3, time.Hour), bg: bg}
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	h := s.wrap

	mux.HandleFunc("GET /api/health", h(func(w http.ResponseWriter, r *http.Request) error {
		return writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	}))
	mux.HandleFunc("GET /api/config", h(s.handleConfig))

	// Authentication
	mux.HandleFunc("POST /api/auth/register", h(s.handleRegister))
	mux.HandleFunc("POST /api/auth/login", h(s.handleLogin))
	mux.HandleFunc("POST /api/auth/logout", h(s.handleLogout))
	mux.HandleFunc("POST /api/auth/forgot-password", h(s.handleForgotPassword))
	mux.HandleFunc("POST /api/auth/reset-password", h(s.handleResetPassword))

	// Own profile and results
	mux.HandleFunc("GET /api/me", h(s.authed(s.handleMe)))
	mux.HandleFunc("PUT /api/me", h(s.authed(s.handleUpdateMe)))
	mux.HandleFunc("PUT /api/me/password", h(s.authed(s.handleChangePassword)))
	mux.HandleFunc("DELETE /api/me", h(s.authed(s.handleDeleteMe)))
	mux.HandleFunc("GET /api/me/results", h(s.authed(s.handleMyResults)))
	mux.HandleFunc("GET /api/me/results.csv", h(s.authed(s.handleMyResultsCSV)))

	// Invitations (public)
	mux.HandleFunc("GET /api/invites/{token}", h(s.handleInviteInfo))
	mux.HandleFunc("POST /api/invites/{token}/accept", h(s.handleAcceptInvite))

	// Club
	mux.HandleFunc("GET /api/clubs/{clubID}", h(s.member(s.handleGetClub)))
	mux.HandleFunc("PUT /api/clubs/{clubID}", h(s.admin(s.handleUpdateClub)))

	// Members (admin)
	mux.HandleFunc("GET /api/clubs/{clubID}/members", h(s.admin(s.handleListMembers)))
	mux.HandleFunc("POST /api/clubs/{clubID}/members", h(s.admin(s.handleCreateMember)))
	mux.HandleFunc("PUT /api/clubs/{clubID}/members/{userID}", h(s.admin(s.handleUpdateMember)))
	mux.HandleFunc("DELETE /api/clubs/{clubID}/members/{userID}", h(s.admin(s.handleRemoveMember)))
	mux.HandleFunc("POST /api/clubs/{clubID}/members/{userID}/invite", h(s.admin(s.handleInviteMember)))
	mux.HandleFunc("GET /api/clubs/{clubID}/invites", h(s.admin(s.handleListInvites)))
	mux.HandleFunc("POST /api/clubs/{clubID}/invites", h(s.admin(s.handleCreateInvite)))
	mux.HandleFunc("DELETE /api/clubs/{clubID}/invites/{inviteID}", h(s.admin(s.handleRevokeInvite)))

	// Tournaments
	mux.HandleFunc("GET /api/clubs/{clubID}/tournaments", h(s.member(s.handleListTournaments)))
	mux.HandleFunc("POST /api/clubs/{clubID}/tournaments", h(s.admin(s.handleCreateTournament)))
	mux.HandleFunc("GET /api/clubs/{clubID}/tournaments/{tid}", h(s.member(s.handleGetTournament)))
	mux.HandleFunc("GET /api/clubs/{clubID}/tournaments/{tid}/standings.csv", h(s.member(s.handleStandingsCSV)))
	mux.HandleFunc("PUT /api/clubs/{clubID}/tournaments/{tid}", h(s.admin(s.handleUpdateTournament)))
	mux.HandleFunc("DELETE /api/clubs/{clubID}/tournaments/{tid}", h(s.admin(s.handleDeleteTournament)))
	mux.HandleFunc("POST /api/clubs/{clubID}/tournaments/{tid}/players", h(s.admin(s.handleAddPlayers)))
	mux.HandleFunc("DELETE /api/clubs/{clubID}/tournaments/{tid}/players/{userID}", h(s.admin(s.handleRemovePlayer)))
	mux.HandleFunc("POST /api/clubs/{clubID}/tournaments/{tid}/rounds", h(s.admin(s.handlePairNextRound)))
	mux.HandleFunc("DELETE /api/clubs/{clubID}/tournaments/{tid}/rounds/last", h(s.admin(s.handleUndoRound)))
	mux.HandleFunc("PUT /api/clubs/{clubID}/tournaments/{tid}/games/{gameID}", h(s.admin(s.handleSetResult)))
	mux.HandleFunc("POST /api/clubs/{clubID}/tournaments/{tid}/finish", h(s.admin(s.handleFinishTournament)))

	// Messages (admin)
	mux.HandleFunc("GET /api/clubs/{clubID}/messages", h(s.admin(s.handleListMessages)))
	mux.HandleFunc("POST /api/clubs/{clubID}/messages", h(s.admin(s.handleSendMessage)))

	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "not found"})
	})
	if s.cfg.StaticDir != "" {
		mux.Handle("/", spaHandler(s.cfg.StaticDir))
	}
	return securityHeaders(csrfGuard(mux))
}

// ---- errors and helpers ----

type apiError struct {
	Status int
	Msg    string
}

func (e *apiError) Error() string { return e.Msg }

func fail(status int, format string, args ...any) error {
	return &apiError{Status: status, Msg: fmt.Sprintf(format, args...)}
}

var (
	errUnauthorized = fail(http.StatusUnauthorized, "not logged in")
	errForbidden    = fail(http.StatusForbidden, "forbidden")
	errNotFound     = fail(http.StatusNotFound, "not found")
)

type handlerFunc func(w http.ResponseWriter, r *http.Request) error

func (s *Server) wrap(fn handlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		err := fn(w, r)
		if err == nil {
			return
		}
		var ae *apiError
		switch {
		case errors.As(err, &ae):
			writeJSON(w, ae.Status, map[string]string{"error": ae.Msg})
		case errors.Is(err, pgx.ErrNoRows):
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "not found"})
		default:
			slog.Error("request failed", "method", r.Method, "path", r.URL.Path, "err", err)
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal server error"})
		}
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) error {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	return json.NewEncoder(w).Encode(v)
}

func decode(r *http.Request, v any) error {
	dec := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 1<<20))
	if err := dec.Decode(v); err != nil {
		return fail(http.StatusBadRequest, "invalid request body: %v", err)
	}
	return nil
}

func pathID(r *http.Request, name string) (int64, error) {
	id, err := strconv.ParseInt(r.PathValue(name), 10, 64)
	if err != nil || id <= 0 {
		return 0, errNotFound
	}
	return id, nil
}

func trim(s string) string { return strings.TrimSpace(s) }

// csrfGuard requires a custom header on state-changing API requests. Browsers
// cannot send it cross-origin without a CORS preflight, which we never allow.
// Together with SameSite=Lax cookies this protects against CSRF.
func csrfGuard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") {
			switch r.Method {
			case http.MethodGet, http.MethodHead:
			default:
				if r.Header.Get("X-Requested-With") != "chesser" {
					writeJSON(w, http.StatusForbidden, map[string]string{"error": "missing X-Requested-With header"})
					return
				}
			}
		}
		next.ServeHTTP(w, r)
	})
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "same-origin")
		next.ServeHTTP(w, r)
	})
}

func (s *Server) handleConfig(w http.ResponseWriter, r *http.Request) error {
	return writeJSON(w, http.StatusOK, map[string]bool{
		"emailEnabled":      s.mailer.Enabled(),
		"whatsappEnabled":   s.whatsapp.Enabled(),
		"allowRegistration": s.cfg.AllowRegistration,
	})
}
