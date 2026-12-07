package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

const resetLifetime = time.Hour

// handleForgotPassword sends a password reset link. It always answers with
// success so that it cannot be used to find out which emails are registered.
// Members created by an admin who never set a password can use it as well,
// since receiving the email proves they own the address.
func (s *Server) handleForgotPassword(w http.ResponseWriter, r *http.Request) error {
	var req struct {
		Email string `json:"email"`
	}
	if err := decode(r, &req); err != nil {
		return err
	}
	email := strings.ToLower(trim(req.Email))
	if email == "" {
		return fail(http.StatusBadRequest, "email is required")
	}
	if !s.resetLimiter.allow(email) {
		return fail(http.StatusTooManyRequests, "too many requests, please try again later")
	}
	// Look up and send in the background: response time does not reveal
	// whether the account exists.
	go s.sendResetLink(email)
	return writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) sendResetLink(email string) {
	ctx, cancel := context.WithTimeout(s.bg, time.Minute)
	defer cancel()
	var userID int64
	var firstName string
	err := s.db.QueryRow(ctx, `SELECT id, first_name FROM users WHERE email=$1 AND deleted_at IS NULL`, email).Scan(&userID, &firstName)
	if errors.Is(err, pgx.ErrNoRows) {
		return
	} else if err != nil {
		slog.Error("password reset lookup failed", "err", err)
		return
	}
	token := newToken()
	if _, err := s.db.Exec(ctx, `INSERT INTO password_resets(token_hash, user_id, expires_at) VALUES ($1,$2,$3)`,
		hashToken(token), userID, time.Now().Add(resetLifetime)); err != nil {
		slog.Error("creating password reset failed", "err", err)
		return
	}
	link := s.cfg.BaseURL + "/reset-password/" + token
	body := fmt.Sprintf("Hello %s,\n\nsomeone (hopefully you) asked to reset your Chesser password.\n\n"+
		"Open this link to choose a new password:\n%s\n\nThe link is valid for one hour and can be used once.\n"+
		"If you did not request this, you can ignore this email; your password stays unchanged.\n", firstName, link)
	if err := s.mailer.Send(ctx, email, "Reset your Chesser password", body); err != nil {
		slog.Error("sending password reset email failed", "err", err)
	}
}

// handleResetPassword sets a new password using a reset token, logs out all
// other sessions and logs the user in.
func (s *Server) handleResetPassword(w http.ResponseWriter, r *http.Request) error {
	var req struct {
		Token    string `json:"token"`
		Password string `json:"password"`
	}
	if err := decode(r, &req); err != nil {
		return err
	}
	hash, err := hashPassword(req.Password)
	if err != nil {
		return err
	}
	ctx := r.Context()
	return pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var userID int64
		err := tx.QueryRow(ctx, `UPDATE password_resets pr SET used_at=now() FROM users u
			WHERE pr.token_hash=$1 AND pr.used_at IS NULL AND pr.expires_at > now()
			  AND u.id=pr.user_id AND u.deleted_at IS NULL
			RETURNING pr.user_id`, hashToken(req.Token)).Scan(&userID)
		if errors.Is(err, pgx.ErrNoRows) {
			return fail(http.StatusBadRequest, "this reset link is invalid or has expired; please request a new one")
		} else if err != nil {
			return err
		}
		var email *string
		if err := tx.QueryRow(ctx, `UPDATE users SET password_hash=$2 WHERE id=$1 RETURNING email`, userID, hash).Scan(&email); err != nil {
			return err
		}
		// Log out everywhere and invalidate other outstanding reset links.
		if _, err := tx.Exec(ctx, `DELETE FROM sessions WHERE user_id=$1`, userID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM password_resets WHERE user_id=$1 AND used_at IS NULL`, userID); err != nil {
			return err
		}
		if email != nil {
			s.limiter.reset(*email) // lift a login lockout caused by the forgotten password
		}
		if err := s.startSession(ctx, tx, w, userID); err != nil {
			return err
		}
		return writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	})
}
