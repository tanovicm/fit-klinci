package notify

import (
	"context"
	"errors"
	"testing"

	"github.com/tanovicm/fit-klinci/internal/store"
)

type fakeSender struct {
	sent []string
	fail bool
}

func (f *fakeSender) Send(_ context.Context, to, _, _ string) error {
	if f.fail {
		return errors.New("boom")
	}
	f.sent = append(f.sent, to)
	return nil
}

func TestDispatcher(t *testing.T) {
	ctx := context.Background()
	db, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, m := range []Message{
		{To: Recipient{Channel: ChannelEmail, Address: "a@example.com"}, Subject: "s", Body: "b"},
		{To: Recipient{Channel: ChannelSMS, Address: "641234567"}, Body: "b"},
	} {
		if err := Enqueue(ctx, db, m, true); err != nil {
			t.Fatal(err)
		}
	}
	if err := Enqueue(ctx, db, Message{To: Recipient{Channel: ChannelSMS, Address: "1"}, Body: "off"}, false); err != nil {
		t.Fatal(err)
	}
	status := func(id int) (s string, attempts int) {
		db.QueryRow(`SELECT status, attempts FROM notifications WHERE id = ?`, id).Scan(&s, &attempts)
		return
	}

	// No SMS sender: email goes out, SMS is skipped, the switched-off message is untouched.
	email := &fakeSender{}
	d := &Dispatcher{DB: db, Email: email}
	if n, err := d.RunOnce(ctx); err != nil || n != 1 || len(email.sent) != 1 {
		t.Fatalf("run: %d %v %v", n, err, email.sent)
	}
	if s, _ := status(1); s != "sent" {
		t.Errorf("email: %s", s)
	}
	if s, _ := status(2); s != "skipped" {
		t.Errorf("sms without sender: %s", s)
	}
	if s, _ := status(3); s != "skipped" {
		t.Errorf("switched off: %s", s)
	}

	// A failing sender is retried until MaxAttempts, then the message is failed.
	Enqueue(ctx, db, Message{To: Recipient{Channel: ChannelSMS, Address: "642222222"}, Body: "x"}, true)
	d.SMS = &fakeSender{fail: true}
	for i := 1; i <= MaxAttempts; i++ {
		d.RunOnce(ctx)
		s, a := status(4)
		want := "queued"
		if i == MaxAttempts {
			want = "failed"
		}
		if s != want || a != i {
			t.Errorf("attempt %d: %s %d", i, s, a)
		}
	}
	if n, _ := d.RunOnce(ctx); n != 0 {
		t.Errorf("nothing left to send, sent %d", n)
	}
}
