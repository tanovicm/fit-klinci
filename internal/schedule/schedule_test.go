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

func bg(y int, m time.Month, d, h, min int) time.Time {
	return time.Date(y, m, d, h, min, 0, 0, Loc)
}

func TestWeekStart(t *testing.T) {
	cases := []struct {
		in   time.Time
		want time.Time
	}{
		{bg(2026, 12, 7, 0, 0), bg(2026, 12, 7, 0, 0)},    // ponedeljak
		{bg(2026, 12, 9, 15, 30), bg(2026, 12, 7, 0, 0)},  // sreda
		{bg(2026, 12, 13, 23, 59), bg(2026, 12, 7, 0, 0)}, // nedelja kasno
		{bg(2027, 1, 1, 12, 0), bg(2026, 12, 28, 0, 0)},   // preko granice godine
		// 23:30 UTC u nedelju je već ponedeljak u Beogradu
		{time.Date(2026, 12, 13, 23, 30, 0, 0, time.UTC), bg(2026, 12, 14, 0, 0)},
	}
	for _, c := range cases {
		if got := WeekStart(c.in); !got.Equal(c.want) {
			t.Errorf("WeekStart(%v) = %v, želeli smo %v", c.in, got, c.want)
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
		t.Fatalf("očekivano 20 termina (5 dana × 4), dobijeno %d", len(slots))
	}
	first, last := slots[0], slots[len(slots)-1]
	if got := first.Start.In(Loc); !got.Equal(bg(2026, 12, 7, 16, 0)) {
		t.Errorf("prvi termin = %v", got)
	}
	if got := last.Start.In(Loc); !got.Equal(bg(2026, 12, 11, 19, 0)) {
		t.Errorf("poslednji termin = %v", got)
	}
	if d := first.End.Sub(first.Start); d != 45*time.Minute {
		t.Errorf("trajanje = %v", d)
	}
	if first.Start.Location() != time.UTC {
		t.Errorf("termini moraju biti u UTC")
	}
	// zimsko vreme: 16:00 u Beogradu = 15:00 UTC
	if first.Start.Hour() != 15 {
		t.Errorf("16:00 Beograd zimi treba da bude 15:00 UTC, a dobijeno %v", first.Start)
	}
	if !win.OpensAt.Equal(bg(2026, 12, 6, 20, 0)) {
		t.Errorf("prijava se otvara %v, želeli smo nedelju 6.12. u 20:00", win.OpensAt.In(Loc))
	}
	if !win.ClosesAt.Equal(bg(2026, 12, 7, 10, 0)) || !win.TrialOpensAt.Equal(win.ClosesAt) {
		t.Errorf("prijava se zatvara %v", win.ClosesAt.In(Loc))
	}
}

func TestPlanSummerTime(t *testing.T) {
	// Letnje vreme 2027. počinje 28. marta; nedelja 29.3. je u letnjem vremenu.
	slots, win, err := Plan(bg(2027, 3, 29, 0, 0), settings.Defaults())
	if err != nil {
		t.Fatal(err)
	}
	if slots[0].Start.Hour() != 14 {
		t.Errorf("16:00 Beograd leti treba da bude 14:00 UTC, a dobijeno %v", slots[0].Start)
	}
	// Nedelja 28.3. (dan promene satova) u 20:00 je već letnje vreme.
	if !win.OpensAt.Equal(bg(2027, 3, 28, 20, 0)) || win.OpensAt.Hour() != 18 {
		t.Errorf("otvaranje prijave na dan promene sata: %v", win.OpensAt)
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
		t.Fatalf("očekivana 2 termina, dobijeno %d", len(slots))
	}
	if !slots[0].Start.Equal(bg(2026, 12, 8, 9, 30)) || !slots[1].Start.Equal(bg(2026, 12, 12, 9, 30)) {
		t.Errorf("pogrešni dani: %v, %v", slots[0].Start.In(Loc), slots[1].Start.In(Loc))
	}
}

func TestGenerateIdempotent(t *testing.T) {
	ctx := context.Background()
	db := openDB(t)
	s := settings.Defaults()
	week := bg(2026, 12, 7, 0, 0)

	n, err := Generate(ctx, db, week, s, "test")
	if err != nil || n != 20 {
		t.Fatalf("prvo generisanje: n=%d err=%v", n, err)
	}
	n, err = Generate(ctx, db, week, s, "test")
	if err != nil || n != 0 {
		t.Fatalf("drugo generisanje ne sme da pravi nove termine: n=%d err=%v", n, err)
	}
	list, err := ListWeek(ctx, db, week)
	if err != nil || len(list) != 20 {
		t.Fatalf("ListWeek: %d termina, err=%v", len(list), err)
	}
	if !list[0].StartsAt.Equal(bg(2026, 12, 7, 16, 0)) {
		t.Errorf("prvi termin iz baze: %v", list[0].StartsAt.In(Loc))
	}
	if list[0].CapRegular != 4 || list[0].CapTotal != 5 {
		t.Errorf("kapacitet: %d/%d", list[0].CapRegular, list[0].CapTotal)
	}
	var windows int
	db.QueryRow(`SELECT COUNT(*) FROM week_windows`).Scan(&windows)
	if windows != 1 {
		t.Errorf("očekivan 1 prozor prijave, dobijeno %d", windows)
	}

	// Otkazan termin (praznik) ne sme da se vrati ponovnim generisanjem.
	if err := SetStatus(ctx, db, list[0].ID, "cancelled", "test"); err != nil {
		t.Fatal(err)
	}
	if n, _ := Generate(ctx, db, week, s, "test"); n != 0 {
		t.Errorf("otkazani termin je ponovo napravljen")
	}
	list, _ = ListWeek(ctx, db, week)
	if list[0].Status != "cancelled" {
		t.Errorf("status = %s", list[0].Status)
	}

	// Sledeća nedelja je odvojena.
	if n, _ := Generate(ctx, db, week.AddDate(0, 0, 7), s, "test"); n != 20 {
		t.Errorf("sledeća nedelja: %d", n)
	}
	if list, _ := ListWeek(ctx, db, week); len(list) != 20 {
		t.Errorf("tekuća nedelja posle generisanja sledeće: %d", len(list))
	}
}

func TestDueWeekAndEnsure(t *testing.T) {
	ctx := context.Background()
	db := openDB(t)
	s := settings.Defaults()

	// Nedelja 6.12. u 19:59 → još je na redu tekuća nedelja (30.11.)
	if ws, _ := DueWeek(bg(2026, 12, 6, 19, 59), s); !ws.Equal(bg(2026, 11, 30, 0, 0)) {
		t.Errorf("19:59: %v", ws)
	}
	// u 20:00 → sledeća nedelja (7.12.)
	if ws, _ := DueWeek(bg(2026, 12, 6, 20, 0), s); !ws.Equal(bg(2026, 12, 7, 0, 0)) {
		t.Errorf("20:00: %v", ws)
	}

	now := bg(2026, 12, 6, 20, 1)
	ws, n, err := EnsureDue(ctx, db, now)
	if err != nil || n != 20 || !ws.Equal(bg(2026, 12, 7, 0, 0)) {
		t.Fatalf("EnsureDue: ws=%v n=%d err=%v", ws, n, err)
	}
	// Ponovo, kao da je zakazani posao pokrenut još jednom.
	if _, n, _ := EnsureDue(ctx, db, now.Add(time.Minute)); n != 0 {
		t.Errorf("ponovni EnsureDue napravio %d termina", n)
	}
	// Admin otkaže sve termine; EnsureDue ih ne sme vratiti.
	list, _ := ListWeek(ctx, db, ws)
	for _, x := range list {
		SetStatus(ctx, db, x.ID, "cancelled", "test")
	}
	if _, n, _ := EnsureDue(ctx, db, now.Add(2*time.Minute)); n != 0 {
		t.Errorf("EnsureDue vratio otkazane termine")
	}
}

func TestAddSession(t *testing.T) {
	ctx := context.Background()
	db := openDB(t)
	s := settings.Defaults()
	day := bg(2026, 12, 12, 0, 0) // subota
	if _, err := Add(ctx, db, day, "11:00", s, "test"); err != nil {
		t.Fatal(err)
	}
	if _, err := Add(ctx, db, day, "11:00", s, "test"); err != ErrExists {
		t.Errorf("duplikat: %v", err)
	}
	list, _ := ListWeek(ctx, db, day)
	if len(list) != 1 || !list[0].StartsAt.Equal(bg(2026, 12, 12, 11, 0)) {
		t.Errorf("dodat termin: %+v", list)
	}
}
