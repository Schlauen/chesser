package api

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
)

type Message struct {
	ID         int64     `json:"id"`
	Channel    string    `json:"channel"`
	Subject    string    `json:"subject"`
	Body       string    `json:"body"`
	SentBy     string    `json:"sentBy"`
	Status     string    `json:"status"`
	Recipients int       `json:"recipients"`
	Delivered  int       `json:"delivered"`
	Failed     int       `json:"failed"`
	Skipped    int       `json:"skipped"`
	CreatedAt  time.Time `json:"createdAt"`
}

func (s *Server) handleListMessages(w http.ResponseWriter, r *http.Request, c clubCtx) error {
	rows, err := s.db.Query(r.Context(), `SELECT m.id, m.channel, m.subject, m.body, COALESCE(u.first_name || ' ' || u.last_name, ''),
		m.status, m.recipients, m.delivered, m.failed, m.skipped, m.created_at
		FROM messages m LEFT JOIN users u ON u.id=m.sent_by WHERE m.club_id=$1 ORDER BY m.created_at DESC LIMIT 100`, c.ClubID)
	if err != nil {
		return err
	}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Message, error) {
		var m Message
		return m, row.Scan(&m.ID, &m.Channel, &m.Subject, &m.Body, &m.SentBy, &m.Status, &m.Recipients, &m.Delivered, &m.Failed, &m.Skipped, &m.CreatedAt)
	})
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, list)
}

type recipient struct {
	email   *string
	phone   string
	emailOK bool
	waOK    bool
}

// handleSendMessage sends an email or WhatsApp message to all (or selected)
// club members. Members who opted out or lack an address are skipped.
func (s *Server) handleSendMessage(w http.ResponseWriter, r *http.Request, c clubCtx) error {
	var req struct {
		Channel      string  `json:"channel"`
		Subject      string  `json:"subject"`
		Body         string  `json:"body"`
		RecipientIDs []int64 `json:"recipientIds"` // empty = all members
	}
	if err := decode(r, &req); err != nil {
		return err
	}
	req.Subject, req.Body = trim(req.Subject), trim(req.Body)
	if req.Body == "" {
		return fail(http.StatusBadRequest, "message text is required")
	}
	switch req.Channel {
	case "email":
		if req.Subject == "" {
			return fail(http.StatusBadRequest, "subject is required")
		}
	case "whatsapp":
		if !s.whatsapp.Enabled() {
			return fail(http.StatusBadRequest, "WhatsApp is not configured on this server")
		}
		if len(req.Body) > 1000 {
			return fail(http.StatusBadRequest, "WhatsApp messages are limited to 1000 characters")
		}
	default:
		return fail(http.StatusBadRequest, "channel must be email or whatsapp")
	}

	ctx := r.Context()
	var club string
	if err := s.db.QueryRow(ctx, `SELECT name FROM clubs WHERE id=$1`, c.ClubID).Scan(&club); err != nil {
		return err
	}
	sql := `SELECT u.email, u.phone, u.email_opt_in, u.whatsapp_opt_in FROM memberships m JOIN users u ON u.id=m.user_id
		WHERE m.club_id=$1 AND u.deleted_at IS NULL`
	args := []any{c.ClubID}
	if len(req.RecipientIDs) > 0 {
		sql += ` AND u.id = ANY($2)`
		args = append(args, req.RecipientIDs)
	}
	rows, err := s.db.Query(ctx, sql, args...)
	if err != nil {
		return err
	}
	recipients, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (recipient, error) {
		var rc recipient
		return rc, row.Scan(&rc.email, &rc.phone, &rc.emailOK, &rc.waOK)
	})
	if err != nil {
		return err
	}
	if len(recipients) == 0 {
		return fail(http.StatusBadRequest, "no recipients")
	}
	var id int64
	if err := s.db.QueryRow(ctx, `INSERT INTO messages(club_id, channel, subject, body, sent_by, recipients) VALUES ($1,$2,$3,$4,$5,$6) RETURNING id`,
		c.ClubID, req.Channel, req.Subject, req.Body, c.User.ID, len(recipients)).Scan(&id); err != nil {
		return err
	}
	sender := c.User.FirstName + " " + c.User.LastName
	go s.deliver(id, club, sender, req.Channel, req.Subject, req.Body, recipients)
	return writeJSON(w, http.StatusAccepted, map[string]int64{"id": id})
}

func (s *Server) deliver(id int64, club, sender, channel, subject, body string, recipients []recipient) {
	ctx := s.bg
	var delivered, failed, skipped int
	save := func(status string) {
		dbCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if _, err := s.db.Exec(dbCtx, `UPDATE messages SET delivered=$2, failed=$3, skipped=$4, status=$5 WHERE id=$1`,
			id, delivered, failed, skipped, status); err != nil {
			slog.Error("saving message status failed", "id", id, "err", err)
		}
	}
	emailBody := fmt.Sprintf("%s\n\n-- \n%s, %s\nYou receive this message as a member of %s. You can turn off club emails in your profile.",
		body, sender, club, club)
	for i, rc := range recipients {
		if ctx.Err() != nil {
			break
		}
		var err error
		switch {
		case channel == "email" && rc.email != nil && rc.emailOK:
			err = s.mailer.Send(ctx, *rc.email, "["+club+"] "+subject, emailBody)
		case channel == "whatsapp" && rc.phone != "" && rc.waOK:
			err = s.whatsapp.Send(ctx, rc.phone, club+": "+body)
		default:
			skipped++
			continue
		}
		if err != nil {
			failed++
			slog.Warn("message delivery failed", "message", id, "channel", channel, "err", err)
		} else {
			delivered++
		}
		if i%20 == 19 {
			save("sending")
		}
	}
	save("done")
}
