package jobs

import (
	"context"
	"path/filepath"
	"strings"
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

func TestJobs(t *testing.T) {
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
	now := bg(2026, 12, 6, 19, 0)
	svc := NewService(db, bookings.NewService(db, sched, stSvc), stSvc, "https://fitklinci.rs/")
	svc.now = func() time.Time { return now }

	// Parent with a child: a paid November package with 2 of 4 sessions used,
	// and nothing ordered for January.
	db.Exec(`INSERT INTO parents (id, full_name, phone_norm, notify_channel, consent_at, created_at) VALUES (1, 'Mira Anić', '641111111', 'sms', ?, ?)`, now, now)
	db.Exec(`INSERT INTO children (id, parent_id, full_name, birth_year, active, created_at) VALUES (1, 1, 'Ana Anić', 2019, 1, ?)`, now)
	db.Exec(`INSERT INTO packages (id, child_id, month, size, price_per_session, amount, status, valid_until, created_at)
	         VALUES (1, 1, ?, 4, 1000, 4000, 'paid', ?, ?)`, time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC), bg(2026, 12, 10, 23, 59), now)
	var mon16 int64
	db.QueryRow(`SELECT id FROM sessions WHERE starts_at = ?`, bg(2026, 12, 7, 16, 0).UTC()).Scan(&mon16)
	for i := 0; i < 2; i++ {
		db.Exec(`INSERT INTO bookings (child_id, session_id, package_id, status, created_at) VALUES (1, ?, 1, ?, ?)`,
			mon16, []string{"booked", "no_show"}[i], now)
	}

	messages := func() []string {
		rows, _ := db.Query(`SELECT to_addr || ' | ' || subject || ' | ' || body FROM notifications ORDER BY id`)
		defer rows.Close()
		var out []string
		for rows.Next() {
			var s string
			rows.Scan(&s)
			out = append(out, s)
		}
		return out
	}
	run := func(at time.Time) {
		t.Helper()
		now = at
		if err := svc.RunDue(ctx); err != nil {
			t.Fatal(err)
		}
	}

	run(bg(2026, 12, 6, 19, 0)) // before Sunday 20:00: nothing
	if m := messages(); len(m) != 0 {
		t.Fatalf("too early: %v", m)
	}
	run(bg(2026, 12, 6, 20, 1))
	run(bg(2026, 12, 6, 20, 2)) // again: no duplicate
	m := messages()
	if len(m) != 1 || !strings.Contains(m[0], "coach@example.com | Tekst za Viber grupu") ||
		!strings.Contains(m[0], "07.12.2026.") || !strings.Contains(m[0], "https://fitklinci.rs/portal/book") {
		t.Fatalf("viber: %q", m)
	}

	// December 7th, 09:00: sessions from November expire on the 10th (4 − 2 used = 2 left;
	// the no-show counts as used).
	run(bg(2026, 12, 7, 8, 59))
	if len(messages()) != 1 {
		t.Fatal("reminder before 09:00")
	}
	run(bg(2026, 12, 7, 9, 0))
	run(bg(2026, 12, 7, 9, 30))
	m = messages()
	if len(m) != 2 || !strings.Contains(m[1], "641111111 | Termini ističu") || !strings.Contains(m[1], "Ana ima još neiskorišćenih termina iz prošlog meseca: 2.") ||
		!strings.Contains(m[1], "10.12.2026.") {
		t.Fatalf("expiring: %q", m)
	}

	// Monday 10:00: the coach gets the week overview.
	run(bg(2026, 12, 7, 10, 5))
	run(bg(2026, 12, 7, 10, 6))
	m = messages()
	if len(m) != 3 || !strings.Contains(m[2], "Pregled nedelje od 07.12.2026.") ||
		!strings.Contains(m[2], "ponedeljak 07.12. u 16:00: 2/4, probni: 0 · 2019") || !strings.Contains(m[2], "Ana Anić") {
		t.Fatalf("overview: %q", m)
	}

	// December 25th: no January package yet.
	run(bg(2026, 12, 25, 9, 30))
	m = messages()
	if len(m) != 4 || !strings.Contains(m[3], "Ana još nema paket termina za januar 2027") {
		t.Fatalf("buy reminder: %q", m)
	}
	// Old weekly messages are not sent after a long downtime.
	if _, err := sched.Generate(ctx, bg(2026, 12, 28, 0, 0), st, "test"); err != nil {
		t.Fatal(err)
	}
	run(bg(2026, 12, 28, 23, 0))
	if len(messages()) != 4 {
		t.Errorf("stale weekly message sent: %q", messages()[4:])
	}
}

func TestBackup(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	db, err := store.Open(dir + "/app.db")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	stSvc := settings.NewService(db)
	svc := NewService(db, nil, stSvc, "")
	svc.BackupDir = dir + "/backups"
	for day := 1; day <= BackupKeep+3; day++ {
		if err := svc.backup(ctx, settings.Settings{}, bg(2027, 1, day, 2, 0)); err != nil {
			t.Fatal(err)
		}
		if err := svc.backup(ctx, settings.Settings{}, bg(2027, 1, day, 3, 0)); err != nil {
			t.Fatal(err)
		}
	}
	files, _ := filepath.Glob(svc.BackupDir + "/*")
	if len(files) != BackupKeep || !strings.HasSuffix(files[0], "fitklinci-2027-01-04.db") {
		t.Fatalf("backups: %d %v", len(files), files)
	}
	copyDB, err := store.Open(files[len(files)-1])
	if err != nil {
		t.Fatal(err)
	}
	defer copyDB.Close()
	var n int
	if err := copyDB.QueryRow(`SELECT COUNT(*) FROM settings`).Scan(&n); err != nil {
		t.Errorf("backup is not a usable database: %v", err)
	}
}
