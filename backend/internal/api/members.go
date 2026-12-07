package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
)

// ---- club ----

func (s *Server) handleGetClub(w http.ResponseWriter, r *http.Request, c clubCtx) error {
	var name string
	if err := s.db.QueryRow(r.Context(), `SELECT name FROM clubs WHERE id=$1`, c.ClubID).Scan(&name); err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, clubRef{ID: c.ClubID, Name: name, Role: c.Role})
}

func (s *Server) handleUpdateClub(w http.ResponseWriter, r *http.Request, c clubCtx) error {
	var req struct {
		Name string `json:"name"`
	}
	if err := decode(r, &req); err != nil {
		return err
	}
	if trim(req.Name) == "" {
		return fail(http.StatusBadRequest, "name is required")
	}
	if _, err := s.db.Exec(r.Context(), `UPDATE clubs SET name=$2 WHERE id=$1`, c.ClubID, trim(req.Name)); err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// ---- members ----

type Member struct {
	*User
	Role     string    `json:"role"`
	JoinedAt time.Time `json:"joinedAt"`
}

func (s *Server) handleListMembers(w http.ResponseWriter, r *http.Request, c clubCtx) error {
	rows, err := s.db.Query(r.Context(), `SELECT `+userCols+`, m.role, m.joined_at FROM memberships m JOIN users u ON u.id=m.user_id
		WHERE m.club_id=$1 ORDER BY u.last_name, u.first_name`, c.ClubID)
	if err != nil {
		return err
	}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Member, error) {
		m := Member{}
		u, err := scanUser(row, &m.Role, &m.JoinedAt)
		m.User = u
		return m, err
	})
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, list)
}

type createMemberReq struct {
	profileReq
	SendInvite bool `json:"sendInvite"`
}

// handleCreateMember creates a member record without login. The member can
// later claim it via an invite (sent now if sendInvite is set).
func (s *Server) handleCreateMember(w http.ResponseWriter, r *http.Request, c clubCtx) error {
	var req createMemberReq
	if err := decode(r, &req); err != nil {
		return err
	}
	if err := req.validate(); err != nil {
		return err
	}
	role, err := validRole(req.Role)
	if err != nil {
		return err
	}
	var email *string
	if req.Email != nil && trim(*req.Email) != "" {
		e, err := normalizeEmail(*req.Email)
		if err != nil {
			return err
		}
		email = &e
	}
	if req.SendInvite && email == nil {
		return fail(http.StatusBadRequest, "an email address is required to send an invitation")
	}
	rating := 0
	if req.Rating != nil {
		rating = *req.Rating
	}
	ctx := r.Context()
	var userID int64
	var link string
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `INSERT INTO users(email, first_name, last_name, phone, rating, fide_id, birth_year, email_opt_in, whatsapp_opt_in)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9) RETURNING id`,
			email, req.FirstName, req.LastName, req.Phone, rating, req.FideID, req.BirthYear, req.EmailOptIn, req.WhatsAppOptIn).Scan(&userID)
		if isUniqueViolation(err) {
			return fail(http.StatusConflict, "a user with this email already exists; send them an invitation link instead")
		} else if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO memberships(club_id, user_id, role) VALUES ($1,$2,$3)`, c.ClubID, userID, role); err != nil {
			return err
		}
		if req.SendInvite {
			link, err = s.createInvite(ctx, tx, c, inviteSpec{email: email, userID: &userID, role: role, maxUses: 1, days: 14})
			return err
		}
		return nil
	})
	if err != nil {
		return err
	}
	if link != "" {
		s.sendInviteEmail(ctx, c.ClubID, *email, link)
	}
	return writeJSON(w, http.StatusCreated, map[string]any{"id": userID, "inviteLink": link})
}

func validRole(r string) (string, error) {
	switch r {
	case "":
		return "member", nil
	case "member", "admin":
		return r, nil
	}
	return "", fail(http.StatusBadRequest, "invalid role")
}

// handleUpdateMember lets admins edit members. Personal data can only be
// edited for members who have not claimed their account yet; for others only
// the role and rating are managed by the club.
func (s *Server) handleUpdateMember(w http.ResponseWriter, r *http.Request, c clubCtx) error {
	userID, err := pathID(r, "userID")
	if err != nil {
		return err
	}
	var req profileReq
	if err := decode(r, &req); err != nil {
		return err
	}
	if err := req.validate(); err != nil {
		return err
	}
	role, err := validRole(req.Role)
	if err != nil {
		return err
	}
	ctx := r.Context()
	return pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var hasAccount bool
		var curRole string
		err := tx.QueryRow(ctx, `SELECT u.password_hash IS NOT NULL, m.role FROM memberships m JOIN users u ON u.id=m.user_id
			WHERE m.club_id=$1 AND m.user_id=$2 FOR UPDATE OF m`, c.ClubID, userID).Scan(&hasAccount, &curRole)
		if err != nil {
			return err
		}
		if curRole == "admin" && role != "admin" {
			if err := ensureOtherAdmin(ctx, tx, c.ClubID, userID); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE memberships SET role=$3 WHERE club_id=$1 AND user_id=$2`, c.ClubID, userID, role); err != nil {
			return err
		}
		if req.Rating != nil {
			if _, err := tx.Exec(ctx, `UPDATE users SET rating=$2 WHERE id=$1`, userID, *req.Rating); err != nil {
				return err
			}
		}
		if !hasAccount {
			var email *string
			if req.Email != nil && trim(*req.Email) != "" {
				e, err := normalizeEmail(*req.Email)
				if err != nil {
					return err
				}
				email = &e
			}
			_, err := tx.Exec(ctx, `UPDATE users SET email=$2, first_name=$3, last_name=$4, phone=$5, fide_id=$6, birth_year=$7,
				email_opt_in=$8, whatsapp_opt_in=$9 WHERE id=$1`,
				userID, email, req.FirstName, req.LastName, req.Phone, req.FideID, req.BirthYear, req.EmailOptIn, req.WhatsAppOptIn)
			if isUniqueViolation(err) {
				return fail(http.StatusConflict, "this email address is already in use")
			} else if err != nil {
				return err
			}
		}
		return writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	})
}

func ensureOtherAdmin(ctx context.Context, tx pgx.Tx, clubID, userID int64) error {
	var others int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM memberships WHERE club_id=$1 AND role='admin' AND user_id<>$2`, clubID, userID).Scan(&others); err != nil {
		return err
	}
	if others == 0 {
		return fail(http.StatusConflict, "the club needs at least one admin")
	}
	return nil
}

func (s *Server) handleRemoveMember(w http.ResponseWriter, r *http.Request, c clubCtx) error {
	userID, err := pathID(r, "userID")
	if err != nil {
		return err
	}
	ctx := r.Context()
	return pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var role string
		var hasAccount bool
		err := tx.QueryRow(ctx, `SELECT m.role, u.password_hash IS NOT NULL FROM memberships m JOIN users u ON u.id=m.user_id
			WHERE m.club_id=$1 AND m.user_id=$2`, c.ClubID, userID).Scan(&role, &hasAccount)
		if err != nil {
			return err
		}
		if role == "admin" {
			if err := ensureOtherAdmin(ctx, tx, c.ClubID, userID); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `DELETE FROM memberships WHERE club_id=$1 AND user_id=$2`, c.ClubID, userID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM invites WHERE club_id=$1 AND user_id=$2`, c.ClubID, userID); err != nil {
			return err
		}
		// Members without an account who belong to no other club are removed entirely.
		if !hasAccount {
			var otherClubs bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM memberships WHERE user_id=$1)`, userID).Scan(&otherClubs); err != nil {
				return err
			}
			if !otherClubs {
				if err := deleteOrAnonymize(ctx, tx, userID); err != nil {
					return err
				}
			}
		}
		return writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	})
}

// ---- invites ----

type inviteSpec struct {
	email   *string
	userID  *int64
	role    string
	maxUses int
	days    int
}

func (s *Server) createInvite(ctx context.Context, tx pgx.Tx, c clubCtx, spec inviteSpec) (string, error) {
	token := newToken()
	_, err := tx.Exec(ctx, `INSERT INTO invites(token_hash, club_id, email, user_id, role, max_uses, expires_at, created_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`, hashToken(token), c.ClubID, spec.email, spec.userID, spec.role, spec.maxUses,
		time.Now().AddDate(0, 0, spec.days), c.User.ID)
	return s.cfg.BaseURL + "/invite/" + token, err
}

func (s *Server) sendInviteEmail(ctx context.Context, clubID int64, to, link string) {
	var club string
	s.db.QueryRow(ctx, `SELECT name FROM clubs WHERE id=$1`, clubID).Scan(&club)
	body := fmt.Sprintf("Hello,\n\nyou have been invited to join %s on Chesser, where the club organises its tournaments.\n\n"+
		"Open this link to accept the invitation and set your password:\n%s\n\nThe link is valid for 14 days.\n", club, link)
	if err := s.mailer.Send(ctx, to, "Invitation to "+club, body); err != nil {
		slog.Error("sending invite email failed", "err", err)
	}
}

func (s *Server) handleInviteMember(w http.ResponseWriter, r *http.Request, c clubCtx) error {
	userID, err := pathID(r, "userID")
	if err != nil {
		return err
	}
	ctx := r.Context()
	var email *string
	var link string
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var hasAccount bool
		err := tx.QueryRow(ctx, `SELECT u.email, u.password_hash IS NOT NULL FROM memberships m JOIN users u ON u.id=m.user_id
			WHERE m.club_id=$1 AND m.user_id=$2`, c.ClubID, userID).Scan(&email, &hasAccount)
		if err != nil {
			return err
		}
		if hasAccount {
			return fail(http.StatusConflict, "this member already has an account")
		}
		if email == nil {
			return fail(http.StatusBadRequest, "this member has no email address")
		}
		// Replace previous open invites for this member.
		if _, err := tx.Exec(ctx, `UPDATE invites SET revoked_at=now() WHERE club_id=$1 AND user_id=$2 AND revoked_at IS NULL`, c.ClubID, userID); err != nil {
			return err
		}
		link, err = s.createInvite(ctx, tx, c, inviteSpec{email: email, userID: &userID, role: "member", maxUses: 1, days: 14})
		return err
	})
	if err != nil {
		return err
	}
	s.sendInviteEmail(ctx, c.ClubID, *email, link)
	return writeJSON(w, http.StatusOK, map[string]string{"inviteLink": link})
}

type Invite struct {
	ID        int64     `json:"id"`
	Email     *string   `json:"email"`
	MemberID  *int64    `json:"memberId"`
	Role      string    `json:"role"`
	MaxUses   int       `json:"maxUses"`
	Uses      int       `json:"uses"`
	ExpiresAt time.Time `json:"expiresAt"`
	CreatedAt time.Time `json:"createdAt"`
}

func (s *Server) handleListInvites(w http.ResponseWriter, r *http.Request, c clubCtx) error {
	rows, err := s.db.Query(r.Context(), `SELECT id, email, user_id, role, max_uses, uses, expires_at, created_at FROM invites
		WHERE club_id=$1 AND revoked_at IS NULL AND expires_at > now() AND (max_uses=0 OR uses < max_uses)
		ORDER BY created_at DESC`, c.ClubID)
	if err != nil {
		return err
	}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Invite, error) {
		var i Invite
		return i, row.Scan(&i.ID, &i.Email, &i.MemberID, &i.Role, &i.MaxUses, &i.Uses, &i.ExpiresAt, &i.CreatedAt)
	})
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, list)
}

// handleCreateInvite creates either an email invitation (single use, sent by
// email) or a shareable link (multi-use) when no email is given.
func (s *Server) handleCreateInvite(w http.ResponseWriter, r *http.Request, c clubCtx) error {
	var req struct {
		Email   string `json:"email"`
		Role    string `json:"role"`
		MaxUses int    `json:"maxUses"`
		Days    int    `json:"expiresInDays"`
	}
	if err := decode(r, &req); err != nil {
		return err
	}
	role, err := validRole(req.Role)
	if err != nil {
		return err
	}
	if req.Days <= 0 || req.Days > 90 {
		req.Days = 14
	}
	spec := inviteSpec{role: role, maxUses: req.MaxUses, days: req.Days}
	if trim(req.Email) != "" {
		e, err := normalizeEmail(req.Email)
		if err != nil {
			return err
		}
		spec.email, spec.maxUses = &e, 1
	} else if spec.maxUses < 0 {
		spec.maxUses = 0
	}
	ctx := r.Context()
	var link string
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		link, err = s.createInvite(ctx, tx, c, spec)
		return err
	})
	if err != nil {
		return err
	}
	if spec.email != nil {
		s.sendInviteEmail(ctx, c.ClubID, *spec.email, link)
	}
	return writeJSON(w, http.StatusCreated, map[string]string{"inviteLink": link})
}

func (s *Server) handleRevokeInvite(w http.ResponseWriter, r *http.Request, c clubCtx) error {
	id, err := pathID(r, "inviteID")
	if err != nil {
		return err
	}
	tag, err := s.db.Exec(r.Context(), `UPDATE invites SET revoked_at=now() WHERE id=$1 AND club_id=$2`, id, c.ClubID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return errNotFound
	}
	return writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

type inviteRow struct {
	ID       int64
	ClubID   int64
	ClubName string
	Email    *string
	UserID   *int64
	Role     string
}

func loadInvite(ctx context.Context, q querier, token string, lock bool) (*inviteRow, error) {
	sql := `SELECT i.id, i.club_id, c.name, i.email, i.user_id, i.role FROM invites i JOIN clubs c ON c.id=i.club_id
		WHERE i.token_hash=$1 AND i.revoked_at IS NULL AND i.expires_at > now() AND (i.max_uses=0 OR i.uses < i.max_uses)`
	if lock {
		sql += ` FOR UPDATE OF i`
	}
	var i inviteRow
	err := q.QueryRow(ctx, sql, hashToken(token)).Scan(&i.ID, &i.ClubID, &i.ClubName, &i.Email, &i.UserID, &i.Role)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, fail(http.StatusNotFound, "this invitation is invalid or has expired")
	}
	return &i, err
}

func (s *Server) handleInviteInfo(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	inv, err := loadInvite(ctx, s.db, r.PathValue("token"), false)
	if err != nil {
		return err
	}
	resp := map[string]any{"clubName": inv.ClubName, "email": inv.Email, "role": inv.Role}
	if inv.UserID != nil {
		var first, last string
		if err := s.db.QueryRow(ctx, `SELECT first_name, last_name FROM users WHERE id=$1`, *inv.UserID).Scan(&first, &last); err == nil {
			resp["firstName"], resp["lastName"] = first, last
		}
	}
	return writeJSON(w, http.StatusOK, resp)
}

// handleAcceptInvite joins the club. Logged-in users simply join; otherwise an
// account is created (or an admin-created member record is claimed).
func (s *Server) handleAcceptInvite(w http.ResponseWriter, r *http.Request) error {
	var req struct {
		FirstName string `json:"firstName"`
		LastName  string `json:"lastName"`
		Email     string `json:"email"`
		Password  string `json:"password"`
	}
	if err := decode(r, &req); err != nil {
		return err
	}
	ctx := r.Context()
	cur, err := s.currentUser(r)
	if err != nil {
		return err
	}
	var clubID int64
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		inv, err := loadInvite(ctx, tx, r.PathValue("token"), true)
		if err != nil {
			return err
		}
		clubID = inv.ClubID
		if cur != nil {
			err = s.acceptAsUser(ctx, tx, inv, cur.ID)
		} else {
			err = s.acceptWithNewAccount(ctx, tx, w, inv, req.FirstName, req.LastName, req.Email, req.Password)
		}
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE invites SET uses=uses+1 WHERE id=$1`, inv.ID)
		return err
	})
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, map[string]int64{"clubId": clubID})
}

func (s *Server) acceptAsUser(ctx context.Context, tx pgx.Tx, inv *inviteRow, userID int64) error {
	if inv.UserID != nil && *inv.UserID != userID {
		// The invite was for a member record created by an admin: merge that
		// record (incl. tournament history) into the logged-in account.
		if err := mergeUsers(ctx, tx, *inv.UserID, userID); err != nil {
			return err
		}
	}
	_, err := tx.Exec(ctx, `INSERT INTO memberships(club_id, user_id, role) VALUES ($1,$2,$3)
		ON CONFLICT (club_id, user_id) DO UPDATE SET role = CASE WHEN EXCLUDED.role='admin' THEN 'admin' ELSE memberships.role END`,
		inv.ClubID, userID, inv.Role)
	return err
}

func mergeUsers(ctx context.Context, tx pgx.Tx, from, into int64) error {
	var claimed bool
	if err := tx.QueryRow(ctx, `SELECT password_hash IS NOT NULL FROM users WHERE id=$1`, from).Scan(&claimed); err != nil {
		return err
	}
	if claimed {
		return fail(http.StatusConflict, "this invitation has already been used by another account")
	}
	var clash bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM tournament_players a JOIN tournament_players b
		ON a.tournament_id=b.tournament_id WHERE a.user_id=$1 AND b.user_id=$2)`, from, into).Scan(&clash); err != nil {
		return err
	}
	if clash {
		return fail(http.StatusConflict, "both records played in the same tournament; please contact the club admin")
	}
	for _, q := range []string{
		`UPDATE tournament_players SET user_id=$2 WHERE user_id=$1`,
		`UPDATE games SET white_id=$2 WHERE white_id=$1`,
		`UPDATE games SET black_id=$2 WHERE black_id=$1`,
		`INSERT INTO memberships(club_id, user_id, role) SELECT club_id, $2, role FROM memberships WHERE user_id=$1
			ON CONFLICT (club_id, user_id) DO NOTHING`,
		`UPDATE users SET rating=GREATEST(rating, (SELECT rating FROM users WHERE id=$1)) WHERE id=$2`,
		`DELETE FROM users WHERE id=$1`,
	} {
		if _, err := tx.Exec(ctx, q, from, into); err != nil {
			return err
		}
	}
	return nil
}

func (s *Server) acceptWithNewAccount(ctx context.Context, tx pgx.Tx, w http.ResponseWriter, inv *inviteRow, first, last, email, password string) error {
	hash, err := hashPassword(password)
	if err != nil {
		return err
	}
	if inv.Email != nil {
		email = *inv.Email // email invitations are bound to the address they were sent to
	}
	email, err = normalizeEmail(email)
	if err != nil {
		return err
	}
	var existing *int64
	if err := tx.QueryRow(ctx, `SELECT id FROM users WHERE email=$1`, email).Scan(&existing); err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	if existing != nil && (inv.UserID == nil || *existing != *inv.UserID) {
		return fail(http.StatusConflict, "an account with this email already exists; please log in first and open the link again")
	}

	var userID int64
	if inv.UserID != nil {
		// Claim the member record created by the admin.
		userID = *inv.UserID
		var claimed bool
		if err := tx.QueryRow(ctx, `SELECT password_hash IS NOT NULL FROM users WHERE id=$1 FOR UPDATE`, userID).Scan(&claimed); err != nil {
			return err
		}
		if claimed {
			return fail(http.StatusConflict, "this invitation has already been used; please log in")
		}
		if _, err := tx.Exec(ctx, `UPDATE users SET email=$2, password_hash=$3,
			first_name=COALESCE(NULLIF($4,''), first_name), last_name=COALESCE(NULLIF($5,''), last_name) WHERE id=$1`,
			userID, email, hash, trim(first), trim(last)); err != nil {
			return err
		}
	} else {
		if trim(first) == "" || trim(last) == "" {
			return fail(http.StatusBadRequest, "first and last name are required")
		}
		if err := tx.QueryRow(ctx, `INSERT INTO users(email, password_hash, first_name, last_name) VALUES ($1,$2,$3,$4) RETURNING id`,
			email, hash, trim(first), trim(last)).Scan(&userID); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(ctx, `INSERT INTO memberships(club_id, user_id, role) VALUES ($1,$2,$3)
		ON CONFLICT (club_id, user_id) DO UPDATE SET role = CASE WHEN EXCLUDED.role='admin' THEN 'admin' ELSE memberships.role END`,
		inv.ClubID, userID, inv.Role); err != nil {
		return err
	}
	return s.startSession(ctx, tx, w, userID)
}
