package reports

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/tanovicm/fit-klinci/internal/schedule"
	"github.com/tanovicm/fit-klinci/internal/settings"
	"github.com/tanovicm/fit-klinci/internal/store"
)

func bg(y int, m time.Month, d, h, min int) time.Time {
	return time.Date(y, m, d, h, min, 0, 0, schedule.Loc)
}

func TestReports(t *testing.T) {
	ctx := context.Background()
	db, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	stSvc := settings.NewService(db)
	sched := schedule.NewService(db, stSvc)
	if _, err := sched.Generate(ctx, bg(2026, 12, 7, 0, 0), settings.Defaults(), "t"); err != nil {
		t.Fatal(err)
	}
	now := bg(2026, 12, 8, 12, 0) // Mon 7th: 4 sessions held
	svc := NewService(db)
	svc.now = func() time.Time { return now }
	dec := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	db.Exec(`INSERT INTO parents (id, full_name, phone_norm, notify_channel, consent_at, created_at) VALUES (1, 'Mira Anić', '641111111', 'sms', ?, ?)`, now, now)
	db.Exec(`INSERT INTO children (id, parent_id, full_name, birth_year, active, created_at) VALUES (1, 1, 'Ana Anić', 2019, 1, ?)`, now)
	db.Exec(`INSERT INTO packages (id, child_id, month, size, price_per_session, amount, status, paid_at, valid_until, created_at)
	         VALUES (1, 1, ?, 8, 1000, 8000, 'paid', ?, ?, ?), (2, 1, ?, 4, 1000, 4000, 'pending', NULL, ?, ?)`,
		dec, now, bg(2027, 1, 10, 23, 59), now, dec, bg(2027, 1, 10, 23, 59), now)
	var mon16 int64
	db.QueryRow(`SELECT id FROM sessions WHERE starts_at = ?`, bg(2026, 12, 7, 16, 0).UTC()).Scan(&mon16)
	db.Exec(`INSERT INTO bookings (child_id, session_id, package_id, status, created_at) VALUES (1, ?, 1, 'no_show', ?)`, mon16, now)
	db.Exec(`INSERT INTO trial_bookings (session_id, child_name, birth_year, parent_name, phone, attended, enrolled, created_at)
	         VALUES (?, 'Nina N', 2019, 'Jela N', '651111111', 1, 0, ?)`, mon16, now)

	months, err := svc.LastMonths(ctx, 2)
	if err != nil {
		t.Fatal(err)
	}
	m := months[0]
	if !m.Month.Equal(dec) || m.Revenue != 8000 || m.PaidPackages != 1 || m.ActiveKids != 1 || m.Sessions != 4 ||
		m.Spots != 16 || m.Booked != 1 || m.NoShows != 1 || m.Trials != 1 || m.TrialsAttended != 1 || m.Occupancy() != 6 {
		t.Errorf("december: %+v occupancy %d", m, m.Occupancy())
	}
	if months[1].Month.Month() != time.November || months[1].Revenue != 0 {
		t.Errorf("november: %+v", months[1])
	}

	for kind, want := range map[string]string{
		ExportChildren: "Ana Anić;2019;da;Mira Anić;0641111111;;sms;7;",
		ExportPackages: "1;Ana Anić;Mira Anić;0641111111;8;8000;plaćeno;08.12.2026. 12:00;08.12.2026. 12:00;10.01.2027. 23:59;1",
		ExportBookings: "07.12.2026. 16:00;Ana Anić;2019;nije došao;1;08.12.2026. 12:00;",
		ExportTrials:   "07.12.2026. 16:00;Nina N;2019;Jela N;0651111111;;da;ne",
	} {
		tb, err := svc.Export(ctx, kind, now)
		if err != nil {
			t.Fatal(kind, err)
		}
		var lines []string
		for _, r := range tb.Rows {
			lines = append(lines, strings.Join(r, ";"))
		}
		if !strings.Contains(strings.Join(lines, "\n"), want) {
			t.Errorf("%s:\n%s\nwant line starting %s", kind, strings.Join(lines, "\n"), want)
		}
	}
}
