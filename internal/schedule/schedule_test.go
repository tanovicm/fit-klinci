package schedule

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/tanovicm/fit-klinci/internal/settings"
	"github.com/tanovicm/fit-klinci/internal/store"
)

func openDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func newService(t *testing.T) (*Service, *sql.DB) {
	t.Helper()
	db := openDB(t)
	return NewService(db, settings.NewService(db)), db
}

func bg(y int, m time.Month, d, h, min int) time.Time {
	return time.Date(y, m, d, h, min, 0, 0, Loc)
}

func TestWeekStart(t *testing.T) {
	cases := []struct {
		in   time.Time
		want time.Time
	}{
		{bg(2026, 12, 7, 0, 0), bg(2026, 12, 7, 0, 0)},    // Monday
		{bg(2026, 12, 9, 15, 30), bg(2026, 12, 7, 0, 0)},  // Wednesday
		{bg(2026, 12, 13, 23, 59), bg(2026, 12, 7, 0, 0)}, // late Sunday
		{bg(2027, 1, 1, 12, 0), bg(2026, 12, 28, 0, 0)},   // across the year boundary
		// 23:30 UTC on Sunday is already Monday in Belgrade
		{time.Date(2026, 12, 13, 23, 30, 0, 0, time.UTC), bg(2026, 12, 14, 0, 0)},
	}
	for _, c := range cases {
		if got := WeekStart(c.in); !got.Equal(c.want) {
			t.Errorf("WeekStart(%v) = %v, want %v", c.in, got, c.want)
		}
	}
}

func TestPlanDefaults(t *testing.T) {
	s := settings.Defaults()
	slots, win, err := Plan(bg(2026, 12, 9, 0, 0), s)
	if err != nil {
		t.Fatal(err)
	}
	if len(slots) != 20 {
		t.Fatalf("expected 20 sessions (5 days × 4), got %d", len(slots))
	}
	first, last := slots[0], slots[len(slots)-1]
	if got := first.Start.In(Loc); !got.Equal(bg(2026, 12, 7, 16, 0)) {
		t.Errorf("first session = %v", got)
	}
	if got := last.Start.In(Loc); !got.Equal(bg(2026, 12, 11, 19, 0)) {
		t.Errorf("last session = %v", got)
	}
	if d := first.End.Sub(first.Start); d != 45*time.Minute {
		t.Errorf("duration = %v", d)
	}
	if first.Start.Location() != time.UTC {
		t.Errorf("sessions must be in UTC")
	}
	// winter time: 16:00 in Belgrade = 15:00 UTC
	if first.Start.Hour() != 15 {
		t.Errorf("16:00 Belgrade in winter should be 15:00 UTC, got %v", first.Start)
	}
	if !win.OpensAt.Equal(bg(2026, 12, 6, 20, 0)) {
		t.Errorf("booking opens at %v, want Sunday Dec 6 at 20:00", win.OpensAt.In(Loc))
	}
	if !win.ClosesAt.Equal(bg(2026, 12, 7, 10, 0)) || !win.TrialOpensAt.Equal(win.ClosesAt) {
		t.Errorf("booking closes at %v", win.ClosesAt.In(Loc))
	}
}

func TestPlanSummerTime(t *testing.T) {
	// Summer time 2027 starts on March 28; the week of March 29 is in summer time.
	slots, win, err := Plan(bg(2027, 3, 29, 0, 0), settings.Defaults())
	if err != nil {
		t.Fatal(err)
	}
	if slots[0].Start.Hour() != 14 {
		t.Errorf("16:00 Belgrade in summer should be 14:00 UTC, got %v", slots[0].Start)
	}
	// Sunday March 28 (the clock change day) at 20:00 is already summer time.
	if !win.OpensAt.Equal(bg(2027, 3, 28, 20, 0)) || win.OpensAt.Hour() != 18 {
		t.Errorf("booking open on the clock change day: %v", win.OpensAt)
	}
}

func TestPlanCustomSchedule(t *testing.T) {
	s := settings.Defaults()
	s.Days = []int{2, 6}
	s.Times = []string{"09:30"}
	s.SessionMinutes = 60
	slots, _, err := Plan(bg(2026, 12, 7, 0, 0), s)
	if err != nil {
		t.Fatal(err)
	}
	if len(slots) != 2 {
		t.Fatalf("expected 2 sessions, got %d", len(slots))
	}
	if !slots[0].Start.Equal(bg(2026, 12, 8, 9, 30)) || !slots[1].Start.Equal(bg(2026, 12, 12, 9, 30)) {
		t.Errorf("wrong days: %v, %v", slots[0].Start.In(Loc), slots[1].Start.In(Loc))
	}
}

func TestGenerateIdempotent(t *testing.T) {
	ctx := context.Background()
	svc, db := newService(t)
	s := settings.Defaults()
	week := bg(2026, 12, 7, 0, 0)

	n, err := svc.Generate(ctx, week, s, "test")
	if err != nil || n != 20 {
		t.Fatalf("first generate: n=%d err=%v", n, err)
	}
	n, err = svc.Generate(ctx, week, s, "test")
	if err != nil || n != 0 {
		t.Fatalf("second generate must not create new sessions: n=%d err=%v", n, err)
	}
	list, err := svc.ListWeek(ctx, week)
	if err != nil || len(list) != 20 {
		t.Fatalf("ListWeek: %d sessions, err=%v", len(list), err)
	}
	if !list[0].StartsAt.Equal(bg(2026, 12, 7, 16, 0)) {
		t.Errorf("first session from db: %v", list[0].StartsAt.In(Loc))
	}
	if list[0].CapRegular != 4 || list[0].CapTotal != 5 {
		t.Errorf("capacity: %d/%d", list[0].CapRegular, list[0].CapTotal)
	}
	var windows int
	db.QueryRow(`SELECT COUNT(*) FROM week_windows`).Scan(&windows)
	if windows != 1 {
		t.Errorf("expected 1 booking window, got %d", windows)
	}

	// A cancelled session (holiday) must not come back when generating again.
	if err := svc.SetStatus(ctx, list[0].ID, "cancelled", "test"); err != nil {
		t.Fatal(err)
	}
	if n, _ := svc.Generate(ctx, week, s, "test"); n != 0 {
		t.Errorf("cancelled session was created again")
	}
	list, _ = svc.ListWeek(ctx, week)
	if list[0].Status != "cancelled" {
		t.Errorf("status = %s", list[0].Status)
	}

	// Next week is separate.
	if n, _ := svc.Generate(ctx, week.AddDate(0, 0, 7), s, "test"); n != 20 {
		t.Errorf("next week: %d", n)
	}
	if list, _ := svc.ListWeek(ctx, week); len(list) != 20 {
		t.Errorf("current week after generating the next one: %d", len(list))
	}
}

func TestDueWeekAndEnsure(t *testing.T) {
	ctx := context.Background()
	svc, _ := newService(t)
	s := settings.Defaults()

	// Sunday Dec 6 at 19:59 → the current week (Nov 30) is still due
	if ws, _ := DueWeek(bg(2026, 12, 6, 19, 59), s); !ws.Equal(bg(2026, 11, 30, 0, 0)) {
		t.Errorf("19:59: %v", ws)
	}
	// at 20:00 → next week (Dec 7)
	if ws, _ := DueWeek(bg(2026, 12, 6, 20, 0), s); !ws.Equal(bg(2026, 12, 7, 0, 0)) {
		t.Errorf("20:00: %v", ws)
	}

	now := bg(2026, 12, 6, 20, 1)
	ws, n, err := svc.EnsureDue(ctx, now)
	if err != nil || n != 20 || !ws.Equal(bg(2026, 12, 7, 0, 0)) {
		t.Fatalf("EnsureDue: ws=%v n=%d err=%v", ws, n, err)
	}
	// Again, as if the scheduled job ran one more time.
	if _, n, _ := svc.EnsureDue(ctx, now.Add(time.Minute)); n != 0 {
		t.Errorf("repeated EnsureDue created %d sessions", n)
	}
	// Admin cancels all sessions; EnsureDue must not bring them back.
	list, _ := svc.ListWeek(ctx, ws)
	for _, x := range list {
		svc.SetStatus(ctx, x.ID, "cancelled", "test")
	}
	if _, n, _ := svc.EnsureDue(ctx, now.Add(2*time.Minute)); n != 0 {
		t.Errorf("EnsureDue brought back cancelled sessions")
	}
}

func TestAddSession(t *testing.T) {
	ctx := context.Background()
	svc, _ := newService(t)
	s := settings.Defaults()
	day := bg(2026, 12, 12, 0, 0) // Saturday
	if _, err := svc.Add(ctx, day, "11:00", s, "test"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Add(ctx, day, "11:00", s, "test"); err != ErrExists {
		t.Errorf("duplicate: %v", err)
	}
	list, _ := svc.ListWeek(ctx, day)
	if len(list) != 1 || !list[0].StartsAt.Equal(bg(2026, 12, 12, 11, 0)) {
		t.Errorf("added session: %+v", list)
	}
}
