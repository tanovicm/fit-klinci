package notify

import (
	"context"
	"time"

	"github.com/tanovicm/fit-klinci/internal/store"
)

// Channels.
const (
	ChannelEmail = "email"
	ChannelSMS   = "sms"
)

// Recipient is where a message goes.
type Recipient struct {
	ParentID int64
	Channel  string // ChannelEmail or ChannelSMS
	Address  string // email address or normalized phone
}

// Message is one notification.
type Message struct {
	To      Recipient
	Subject string // only used for email
	Body    string
}

// Enqueue stores a message in the queue. When enabled is false (parent notifications
// are switched off in settings) it is stored as "skipped", so there is still a record of it.
// Pass a transaction as db to queue the message together with the change that caused it.
func Enqueue(ctx context.Context, db store.DBTX, m Message, enabled bool) error {
	status := "queued"
	if !enabled {
		status = "skipped"
	}
	var parentID any
	if m.To.ParentID != 0 {
		parentID = m.To.ParentID
	}
	_, err := db.ExecContext(ctx,
		`INSERT INTO notifications (parent_id, channel, to_addr, subject, body, status, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?)`,
		parentID, m.To.Channel, m.To.Address, m.Subject, m.Body, status, time.Now().UTC())
	return err
}

// EnqueueAdmin queues a message for the coach at adminEmail. It does nothing when no
// coach email is set in settings. Coach messages ignore the parent on/off switch.
func EnqueueAdmin(ctx context.Context, db store.DBTX, adminEmail, subject, body string) error {
	if adminEmail == "" {
		return nil
	}
	return Enqueue(ctx, db, Message{To: Recipient{Channel: ChannelEmail, Address: adminEmail},
		Subject: subject, Body: body}, true)
}

// RecipientFor picks the parent's channel: email if they chose email and have an address,
// otherwise SMS to their phone (spec 3.7: the phone is required, email is optional).
func RecipientFor(parentID int64, channel, email, phone string) Recipient {
	if channel == ChannelEmail && email != "" {
		return Recipient{ParentID: parentID, Channel: ChannelEmail, Address: email}
	}
	return Recipient{ParentID: parentID, Channel: ChannelSMS, Address: phone}
}
