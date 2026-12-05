package packages

import (
	"testing"
	"time"

	"github.com/tanovicm/fit-klinci/internal/schedule"
	"github.com/tanovicm/fit-klinci/internal/settings"
)

func TestValidUntil(t *testing.T) {
	dec := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	got := ValidUntil(dec, 10)
	want := time.Date(2027, 1, 10, 23, 59, 59, 0, schedule.Loc)
	if !got.Equal(want) {
		t.Errorf("ValidUntil = %v, want %v", got.In(schedule.Loc), want)
	}
	if got.Location() != time.UTC {
		t.Errorf("must be UTC")
	}
}

func TestNewOrder(t *testing.T) {
	st := settings.Defaults()
	// Dec 31 at 23:30 in Belgrade is still December, although it is already
	// December 31 22:30 UTC – the months on offer must follow Belgrade time.
	now := time.Date(2026, 12, 31, 23, 30, 0, 0, schedule.Loc)

	p, err := NewOrder(1, time.Date(2027, 1, 15, 0, 0, 0, 0, time.UTC), 8, st, now)
	if err != nil {
		t.Fatal(err)
	}
	if p.Amount != 8000 || p.Status != StatusPending || p.Month.Month() != time.January {
		t.Errorf("order: %+v", p)
	}
	if _, err := NewOrder(1, now, 7, st, now); err == nil {
		t.Errorf("size 7 must be rejected")
	}
	if _, err := NewOrder(1, time.Date(2027, 2, 15, 0, 0, 0, 0, time.UTC), 8, st, now); err == nil {
		t.Errorf("a month two months ahead must be rejected")
	}
	if _, err := NewOrder(1, time.Date(2026, 11, 15, 0, 0, 0, 0, time.UTC), 8, st, now); err == nil {
		t.Errorf("a past month must be rejected")
	}
}

func TestBalance(t *testing.T) {
	now := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	future, past := now.AddDate(0, 1, 0), now.AddDate(0, 0, -1)
	pkgs := []Package{
		{Status: StatusPaid, Size: 8, Used: 3, ValidUntil: future},     // 5 left
		{Status: StatusPaid, Size: 4, Used: 0, ValidUntil: past},       // expired
		{Status: StatusPending, Size: 12, Used: 0, ValidUntil: future}, // not paid yet
		{Status: StatusPaid, Size: 4, Used: 4, ValidUntil: future},     // used up
	}
	if got := Balance(pkgs, now); got != 5 {
		t.Errorf("Balance = %d, want 5", got)
	}
}

func TestPickFIFO(t *testing.T) {
	nov := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	dec := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	jan := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	created := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	pkgs := []Package{
		{ID: 1, Status: StatusPaid, Month: nov, Size: 4, Used: 4, ValidUntil: ValidUntil(nov, 10), CreatedAt: created},             // used up
		{ID: 2, Status: StatusPaid, Month: dec, Size: 8, Used: 2, ValidUntil: ValidUntil(dec, 10), CreatedAt: created.Add(2)},      // December
		{ID: 3, Status: StatusPaid, Month: dec, Size: 4, Used: 0, ValidUntil: ValidUntil(dec, 10), CreatedAt: created.Add(1)},      // older December order
		{ID: 4, Status: StatusPaid, Month: jan, Size: 8, Used: 0, ValidUntil: ValidUntil(jan, 10), CreatedAt: created.Add(3)},      // January
		{ID: 5, Status: StatusPending, Month: dec, Size: 20, Used: 0, ValidUntil: ValidUntil(dec, 10), CreatedAt: created.Add(-1)}, // not paid
	}
	at := func(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 17, 0, 0, 0, schedule.Loc) }

	if p, _ := PickFIFO(pkgs, at(2026, 12, 15)); p.ID != 3 {
		t.Errorf("December session: package %d, want 3 (oldest December order)", p.ID)
	}
	// In the first 10 days of January, December's packages are used first.
	if p, _ := PickFIFO(pkgs, at(2027, 1, 8)); p.ID != 3 {
		t.Errorf("Jan 8 session: package %d, want 3 (December still valid)", p.ID)
	}
	// After January 10, December's packages have expired.
	if p, _ := PickFIFO(pkgs, at(2027, 1, 12)); p.ID != 4 {
		t.Errorf("Jan 12 session: package %d, want 4", p.ID)
	}
	// A January package cannot pay for a December session.
	if _, ok := PickFIFO(pkgs[3:4], at(2026, 12, 15)); ok {
		t.Errorf("January package used for December")
	}
}
