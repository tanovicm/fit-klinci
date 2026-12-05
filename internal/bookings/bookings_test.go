package bookings

import (
	"context"
	"database/sql"
	"strings"
	"testing"
	"time"

	"github.com/tanovicm/fit-klinci/internal/children"
	"github.com/tanovicm/fit-klinci/internal/packages"
	"github.com/tanovicm/fit-klinci/internal/schedule"
	"github.com/tanovicm/fit-klinci/internal/settings"
	"github.com/tanovicm/fit-klinci/internal/store"
)

func bg(y int, m time.Month, d, h, min int) time.Time {
	return time.Date(y, m, d, h, min, 0, 0, schedule.Loc)
}

type fixture struct {
	db    *sql.DB
	svc   *Service
	sched *schedule.Service
	now   time.Time
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	db, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	st := settings.NewService(db)
	sched := schedule.NewService(db, st)
	f := &fixture{db: db, sched: sched, now: bg(2026, 12, 6, 21, 0)} // Sunday 21:00, booking open for Dec 7
	f.svc = NewService(db, sched, st)
	f.svc.now = func() time.Time { return f.now }
	if _, err := sched.Generate(context.Background(), bg(2026, 12, 7, 0, 0), settings.Defaults(), "test"); err != nil {
		t.Fatal(err)
	}
	return f
}

// addChild creates a parent, a child and a paid December package of the given size.
func (f *fixture) addChild(t *testing.T, phone string, birthYear, size int) (parentID, childID int64) {
	t.Helper()
	ctx := context.Background()
	res, err := f.db.Exec(`INSERT INTO parents (full_name, phone_norm, notify_channel, consent_at, created_at) VALUES ('P P', ?, 'sms', ?, ?)`,
		phone, f.now, f.now)
	if err != nil {
		t.Fatal(err)
	}
	parentID, _ = res.LastInsertId()
	childID, err = children.NewRepository(f.db).Insert(ctx, parentID, "Kid "+phone, birthYear, f.now)
	if err != nil {
		t.Fatal(err)
	}
	if size > 0 {
		p, err := packages.NewOrder(childID, f.now, size, settings.Defaults(), f.now)
		if err != nil {
			t.Fatal(err)
		}
		p.Status = packages.StatusPaid
		if _, err := packages.NewRepository(f.db).Insert(ctx, p); err != nil {
			t.Fatal(err)
		}
	}
	return parentID, childID
}

func (f *fixture) session(t *testing.T, start time.Time) int64 {
	t.Helper()
	var id int64
	if err := f.db.QueryRow(`SELECT id FROM sessions WHERE starts_at = ?`, start.UTC()).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

func TestBookingRules(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	parent, child := f.addChild(t, "641111111", 2019, 4)
	mon16 := f.session(t, bg(2026, 12, 7, 16, 0))
	tue17 := f.session(t, bg(2026, 12, 8, 17, 0))

	// Before Sunday 20:00 booking is not open yet.
	f.now = bg(2026, 12, 6, 19, 0)
	if res, _ := f.svc.Book(ctx, parent, child, []int64{mon16}); res[0].Reason != ReasonNotOpen {
		t.Errorf("before opening: %s", res[0].Reason)
	}
	f.now = bg(2026, 12, 6, 21, 0)
	res, err := f.svc.Book(ctx, parent, child, []int64{mon16, tue17, mon16})
	if err != nil {
		t.Fatal(err)
	}
	if res[0].Reason != ReasonOK || res[1].Reason != ReasonOK || res[2].Reason != ReasonAlready {
		t.Errorf("book: %+v", res)
	}

	// Another parent's child cannot be booked.
	other, _ := f.addChild(t, "642222222", 2018, 4)
	if _, err := f.svc.Book(ctx, other, child, []int64{mon16}); err == nil {
		t.Errorf("booked someone else's child")
	}

	// The package has 4 sessions: 2 used, so only 2 more can be booked.
	wed := f.session(t, bg(2026, 12, 9, 16, 0))
	thu := f.session(t, bg(2026, 12, 10, 16, 0))
	fri := f.session(t, bg(2026, 12, 11, 16, 0))
	res, _ = f.svc.Book(ctx, parent, child, []int64{wed, thu, fri})
	if res[0].Reason != ReasonOK || res[1].Reason != ReasonOK || res[2].Reason != ReasonNoPackage {
		t.Errorf("package limit: %+v", res)
	}

	// Cancelling is allowed until midnight before the session day.
	up, _ := f.svc.Upcoming(ctx, child)
	if len(up) != 4 {
		t.Fatalf("upcoming = %d", len(up))
	}
	f.now = bg(2026, 12, 9, 0, 0) // Wednesday 00:00: too late for Wednesday, fine for Thursday
	if err := f.svc.Cancel(ctx, parent, up[2].ID); err != ErrTooLate {
		t.Errorf("cancel on the day: %v", err)
	}
	if err := f.svc.Cancel(ctx, other, up[3].ID); err != ErrNotFound {
		t.Errorf("cancel someone else's booking: %v", err)
	}
	if err := f.svc.Cancel(ctx, parent, up[3].ID); err != nil {
		t.Errorf("cancel Thursday: %v", err)
	}
	// The cancelled session went back to the package, so Friday can be booked now.
	if res, _ := f.svc.Book(ctx, parent, child, []int64{fri}); res[0].Reason != ReasonOK {
		t.Errorf("after cancel: %s", res[0].Reason)
	}
	// A session that has started cannot be booked.
	if res, _ := f.svc.Book(ctx, parent, child, []int64{mon16}); res[0].Reason != ReasonPast {
		t.Errorf("past session: %s", res[0].Reason)
	}
}

func TestCapacityAndCoachCancel(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	s := f.session(t, bg(2026, 12, 8, 18, 0))

	// 4 kids with packages fill the regular spots.
	for i, phone := range []string{"641000001", "641000002", "641000003", "641000004"} {
		p, c := f.addChild(t, phone, 2015+i, 4)
		if res, _ := f.svc.Book(ctx, p, c, []int64{s}); res[0].Reason != ReasonOK {
			t.Fatalf("kid %d: %s", i, res[0].Reason)
		}
	}
	p5, c5 := f.addChild(t, "641000005", 2019, 4)
	if res, _ := f.svc.Book(ctx, p5, c5, []int64{s}); res[0].Reason != ReasonFull {
		t.Errorf("5th kid: %s", res[0].Reason)
	}

	w, err := f.svc.Week(ctx, bg(2026, 12, 7, 0, 0))
	if err != nil {
		t.Fatal(err)
	}
	var slot Slot
	for _, x := range w.Slots {
		if x.ID == s {
			slot = x
		}
	}
	if slot.FreeRegular() != 0 || slot.YearsLabel() != "2015–2018" || !slot.AgeGapTooBig(2) || slot.AgeGapTooBig(3) {
		t.Errorf("slot: free=%d years=%s", slot.FreeRegular(), slot.YearsLabel())
	}

	// The coach cancels the session: all bookings are cancelled and the sessions return to the packages.
	if err := f.sched.SetStatus(ctx, s, schedule.StatusCancelled, "coach"); err != nil {
		t.Fatal(err)
	}
	var active int
	f.db.QueryRow(`SELECT COUNT(*) FROM bookings WHERE session_id = ? AND status = 'booked'`, s).Scan(&active)
	if active != 0 {
		t.Errorf("active bookings after the coach cancelled: %d", active)
	}
	if res, _ := f.svc.Book(ctx, p5, c5, []int64{s}); res[0].Reason != ReasonCancelled {
		t.Errorf("booking a cancelled session: %s", res[0].Reason)
	}
}

func TestFreeRegularWithTrials(t *testing.T) {
	s := Slot{Session: schedule.Session{CapRegular: 4, CapTotal: 5}, Kids: make([]Kid, 3), Trials: 2}
	if got := s.FreeRegular(); got != 0 {
		t.Errorf("3 regular + 2 trial of 5: free %d, want 0", got)
	}
	s.Trials = 1
	if got := s.FreeRegular(); got != 1 {
		t.Errorf("3 regular + 1 trial: free %d, want 1", got)
	}
}

func TestBookingMessages(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	parent, child := f.addChild(t, "641111111", 2019, 4)
	mon16 := f.session(t, bg(2026, 12, 7, 16, 0))
	tue16 := f.session(t, bg(2026, 12, 8, 16, 0))
	wed16 := f.session(t, bg(2026, 12, 9, 16, 0))
	if _, err := f.svc.Book(ctx, parent, child, []int64{mon16, tue16, wed16}); err != nil {
		t.Fatal(err)
	}
	var body string
	if err := f.db.QueryRow(`SELECT body FROM notifications ORDER BY id DESC LIMIT 1`).Scan(&body); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(body, "ponedeljak 07.12. u 16:00: prijavljeno") || !strings.Contains(body, "Preostalo termina: 1.") ||
		!strings.Contains(body, "Ostao je još samo 1 termin") {
		t.Errorf("booking message:\n%s", body)
	}

	var bookingID int64
	f.db.QueryRow(`SELECT id FROM bookings WHERE session_id = ?`, wed16).Scan(&bookingID)
	if err := f.svc.Cancel(ctx, parent, bookingID); err != nil {
		t.Fatal(err)
	}
	f.db.QueryRow(`SELECT body FROM notifications ORDER BY id DESC LIMIT 1`).Scan(&body)
	if !strings.Contains(body, "Otkazano: Kid, sreda 09.12. u 16:00") || !strings.Contains(body, "Preostalo termina: 2.") {
		t.Errorf("cancel message:\n%s", body)
	}
}

func TestCoachBooking(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	_, child := f.addChild(t, "641111111", 2019, 4)
	mon16 := f.session(t, bg(2026, 12, 7, 16, 0))

	// Before the window opens the coach can still add a kid.
	f.now = bg(2026, 12, 5, 12, 0)
	if r, err := f.svc.AdminBook(ctx, child, mon16); err != nil || r != ReasonOK {
		t.Fatalf("coach book: %s %v", r, err)
	}
	if r, _ := f.svc.AdminBook(ctx, child, mon16); r != ReasonAlready {
		t.Errorf("twice: %s", r)
	}
	var id int64
	f.db.QueryRow(`SELECT id FROM bookings WHERE session_id = ?`, mon16).Scan(&id)

	// Attendance only after the start.
	if err := f.svc.SetAttendance(ctx, id, StatusNoShow, "coach"); err != ErrNotStarted {
		t.Errorf("attendance before start: %v", err)
	}
	f.now = bg(2026, 12, 7, 16, 30)
	if err := f.svc.SetAttendance(ctx, id, StatusNoShow, "coach"); err != nil {
		t.Fatal(err)
	}
	w, _ := f.svc.Week(ctx, bg(2026, 12, 7, 0, 0))
	if len(w.Slots[0].Kids) != 1 || w.Slots[0].Kids[0].Status != StatusNoShow {
		t.Errorf("no-show kid should still be listed: %+v", w.Slots[0].Kids)
	}
	// Still counted as booked: a parent cannot book the same session again.
	if r, _ := f.svc.AdminBook(ctx, child, mon16); r != ReasonAlready {
		t.Errorf("after no-show: %s", r)
	}
	// The coach can remove a kid at any time; the session goes back to the package.
	if err := f.svc.AdminCancel(ctx, id, "coach"); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.AdminCancel(ctx, id, "coach"); err != ErrNotFound {
		t.Errorf("cancel twice: %v", err)
	}
	pkgs, _ := packages.NewRepository(f.db).ListByChild(ctx, child)
	if pkgs[0].Used != 0 {
		t.Errorf("used after coach cancel: %d", pkgs[0].Used)
	}
}
