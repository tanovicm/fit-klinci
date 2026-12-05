package trials

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/tanovicm/fit-klinci/internal/bookings"
	"github.com/tanovicm/fit-klinci/internal/schedule"
	"github.com/tanovicm/fit-klinci/internal/settings"
	"github.com/tanovicm/fit-klinci/internal/store"
)

func bg(y int, m time.Month, d, h, min int) time.Time {
	return time.Date(y, m, d, h, min, 0, 0, schedule.Loc)
}

func TestTrialRules(t *testing.T) {
	ctx := context.Background()
	db, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	stSvc := settings.NewService(db)
	st := settings.Defaults()
	st.AdminEmail = "coach@example.com"
	if err := stSvc.Save(ctx, st, "test"); err != nil {
		t.Fatal(err)
	}
	sched := schedule.NewService(db, stSvc)
	if _, err := sched.Generate(ctx, bg(2026, 12, 7, 0, 0), st, "test"); err != nil {
		t.Fatal(err)
	}
	now := bg(2026, 12, 7, 9, 0) // Monday before 10:00: trials not open yet
	svc := NewService(db, bookings.NewService(db, sched, stSvc), stSvc)
	svc.now = func() time.Time { return now }

	var mon16 int64
	if err := db.QueryRow(`SELECT id FROM sessions WHERE starts_at = ?`, bg(2026, 12, 7, 16, 0).UTC()).Scan(&mon16); err != nil {
		t.Fatal(err)
	}
	req := func(phone string, year int, session int64) Request {
		return Request{ChildName: "Ana Anić", BirthYear: year, ParentName: "Mira Anić", Phone: phone,
			SessionID: session, Consent: true}
	}

	if opts, _ := svc.Available(ctx); len(opts) != 0 {
		t.Errorf("before 10:00: %d options", len(opts))
	}
	if at, ok, _ := svc.NextOpening(ctx); !ok || !at.Equal(bg(2026, 12, 7, 10, 0)) {
		t.Errorf("next opening %v %v", at, ok)
	}
	if _, err := svc.Book(ctx, req("641111111", 2019, mon16)); !errors.Is(err, ErrNotAvailable) {
		t.Errorf("before opening: %v", err)
	}

	now = bg(2026, 12, 7, 10, 30)
	opts, err := svc.Available(ctx)
	if err != nil || len(opts) != 20 || opts[0].SessionID != mon16 || opts[0].Free != 5 {
		t.Fatalf("available: %d %+v %v", len(opts), opts, err)
	}
	if _, err := svc.Book(ctx, req("064 111 1111", 2019, mon16)); err != nil {
		t.Fatal(err)
	}
	var queued int
	db.QueryRow(`SELECT COUNT(*) FROM notifications WHERE status = 'queued'`).Scan(&queued)
	if queued != 2 {
		t.Errorf("queued messages: %d, want 2 (parent + coach)", queued)
	}
	// Once per child: same phone and birth year.
	if _, err := svc.Book(ctx, req("0641111111", 2019, mon16)); !errors.Is(err, ErrHadTrial) {
		t.Errorf("second trial: %v", err)
	}
	// A sibling (other birth year) can come.
	if _, err := svc.Book(ctx, req("0641111111", 2017, mon16)); err != nil {
		t.Errorf("sibling: %v", err)
	}

	// Fill the session: 3 regular kids + 2 trials = 5.
	for i, phone := range []string{"642000001", "642000002", "642000003"} {
		res, _ := db.Exec(`INSERT INTO parents (full_name, phone_norm, notify_channel, consent_at, created_at) VALUES ('P P', ?, 'sms', ?, ?)`, phone, now, now)
		pid, _ := res.LastInsertId()
		res, _ = db.Exec(`INSERT INTO children (parent_id, full_name, birth_year, active, created_at) VALUES (?, 'K K', 2018, 1, ?)`, pid, now)
		cid, _ := res.LastInsertId()
		res, _ = db.Exec(`INSERT INTO packages (child_id, month, size, price_per_session, amount, status, valid_until, created_at) VALUES (?, ?, 4, 1000, 4000, 'paid', ?, ?)`, cid, now, now.AddDate(0, 1, 0), now)
		pkg, _ := res.LastInsertId()
		if _, err := db.Exec(`INSERT INTO bookings (child_id, session_id, package_id, status, created_at) VALUES (?, ?, ?, 'booked', ?)`, cid, mon16, pkg, now); err != nil {
			t.Fatal(i, err)
		}
	}
	if _, err := svc.Book(ctx, req("643333333", 2019, mon16)); !errors.Is(err, ErrNotAvailable) {
		t.Errorf("full session: %v", err)
	}
	if opts, _ := svc.Available(ctx); len(opts) != 19 {
		t.Errorf("full session still offered: %d options", len(opts))
	}
	// An enrolled child cannot book a trial.
	if _, err := svc.Book(ctx, req("642000001", 2018, opts[1].SessionID)); !errors.Is(err, ErrEnrolled) {
		t.Errorf("enrolled child: %v", err)
	}

	// The coach marks attendance; stats count only past sessions.
	list, err := svc.Recent(ctx)
	if err != nil || len(list) != 2 {
		t.Fatalf("recent: %d %v", len(list), err)
	}
	if err := svc.SetFlag(ctx, list[0].ID, FlagAttended, true, "test"); err != nil {
		t.Fatal(err)
	}
	if err := svc.SetFlag(ctx, list[0].ID, "bogus", true, "test"); !errors.Is(err, ErrNotFound) {
		t.Errorf("bogus flag: %v", err)
	}
	list, _ = svc.Recent(ctx)
	if s := StatsOf(list, now); s.Total != 0 {
		t.Errorf("stats before the session: %+v", s)
	}
	if s := StatsOf(list, bg(2026, 12, 7, 17, 0)); s.Total != 2 || s.Attended != 1 || s.Enrolled != 0 {
		t.Errorf("stats after: %+v", s)
	}
}
