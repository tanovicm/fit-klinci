package notify

import (
	"context"
	"database/sql"
	"log/slog"
	"time"
)

// MaxAttempts is how many times a message is tried before it is marked "failed".
const MaxAttempts = 3

// Dispatcher sends queued messages.
type Dispatcher struct {
	DB    *sql.DB
	Email Sender // nil: emails are logged and skipped
	SMS   Sender // nil: SMS messages are logged and skipped
	Now   func() time.Time
}

type queued struct {
	id                         int64
	channel, to, subject, body string
	attempts                   int
}

// RunOnce sends up to 50 queued messages, oldest first, and records the result.
// It returns how many were sent.
func (d *Dispatcher) RunOnce(ctx context.Context) (int, error) {
	now := time.Now
	if d.Now != nil {
		now = d.Now
	}
	rows, err := d.DB.QueryContext(ctx,
		`SELECT id, channel, to_addr, subject, body, attempts FROM notifications
		 WHERE status = 'queued' ORDER BY id LIMIT 50`)
	if err != nil {
		return 0, err
	}
	var list []queued
	for rows.Next() {
		var q queued
		if err := rows.Scan(&q.id, &q.channel, &q.to, &q.subject, &q.body, &q.attempts); err != nil {
			rows.Close()
			return 0, err
		}
		list = append(list, q)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}

	sent := 0
	for _, q := range list {
		var s Sender
		if q.channel == ChannelEmail {
			s = d.Email
		} else {
			s = d.SMS
		}
		var sendErr error
		if s == nil {
			logOnly(q.channel, q.subject)
			sendErr = errNotConfigured
		} else {
			sendErr = s.Send(ctx, q.to, q.subject, q.body)
		}
		status, errText := "sent", ""
		switch {
		case sendErr == errNotConfigured:
			status, errText = "skipped", sendErr.Error()
		case sendErr != nil:
			errText = sendErr.Error()
			status = "queued" // try again next minute
			if q.attempts+1 >= MaxAttempts {
				status = "failed"
			}
			slog.Error("notification failed", "id", q.id, "channel", q.channel, "attempt", q.attempts+1, "err", sendErr)
		default:
			sent++
		}
		var sentAt any
		if status == "sent" {
			sentAt = now().UTC()
		}
		if _, err := d.DB.ExecContext(ctx,
			`UPDATE notifications SET status = ?, attempts = attempts + 1, last_error = ?, sent_at = ? WHERE id = ?`,
			status, errText, sentAt, q.id); err != nil {
			return sent, err
		}
	}
	return sent, nil
}
