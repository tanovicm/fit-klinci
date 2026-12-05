// Package schedule pravi termine (sessions) i prozor za prijavu za jednu nedelju.
//
// Sve računice su u vremenskoj zoni Europe/Belgrade, a u bazu se upisuje UTC.
// Generisanje je idempotentno: ponovno pokretanje ne pravi duple termine i
// ne vraća termine koje je admin otkazao.
package schedule

import (
	"context"
	"database/sql"
	"errors"
	"time"
	_ "time/tzdata" // zona radi i na serveru bez instalirane tz baze

	"github.com/tanovicm/fit-klinci/internal/settings"
	"github.com/tanovicm/fit-klinci/internal/store"
)

// Loc je vremenska zona u kojoj radi klub.
var Loc = mustLoad("Europe/Belgrade")

func mustLoad(name string) *time.Location {
	l, err := time.LoadLocation(name)
	if err != nil {
		panic(err)
	}
	return l
}

// Slot je jedan planirani termin.
type Slot struct {
	Start, End time.Time // UTC
}

// Window je prozor za prijavu za jednu nedelju.
type Window struct {
	WeekStart    time.Time // ponedeljak 00:00 po beogradskom vremenu
	OpensAt      time.Time // UTC: nedelja pre te nedelje, u OpenTime
	ClosesAt     time.Time // UTC: ponedeljak te nedelje, u CloseTime
	TrialOpensAt time.Time // UTC: isto kao ClosesAt
}

// WeekStart vraća ponedeljak 00:00 (Beograd) nedelje u kojoj je t.
func WeekStart(t time.Time) time.Time {
	l := t.In(Loc)
	offset := (int(l.Weekday()) + 6) % 7 // pon=0 ... ned=6
	return time.Date(l.Year(), l.Month(), l.Day()-offset, 0, 0, 0, 0, Loc)
}

// at vraća trenutak "dan + HH:MM" po beogradskom vremenu, u UTC.
func at(day time.Time, hhmm string) (time.Time, error) {
	h, m, err := settings.ParseHHMM(hhmm)
	if err != nil {
		return time.Time{}, err
	}
	d := day.In(Loc)
	return time.Date(d.Year(), d.Month(), d.Day(), h, m, 0, 0, Loc).UTC(), nil
}

// Plan računa termine i prozor prijave za nedelju koja počinje weekStart (bez upisa u bazu).
func Plan(weekStart time.Time, s settings.Settings) ([]Slot, Window, error) {
	ws := WeekStart(weekStart)
	var slots []Slot
	for _, d := range s.Days {
		l := ws.In(Loc)
		day := time.Date(l.Year(), l.Month(), l.Day()+d-1, 0, 0, 0, 0, Loc)
		for _, t := range s.Times {
			start, err := at(day, t)
			if err != nil {
				return nil, Window{}, err
			}
			slots = append(slots, Slot{Start: start, End: start.Add(time.Duration(s.SessionMinutes) * time.Minute)})
		}
	}
	l := ws.In(Loc)
	sunday := time.Date(l.Year(), l.Month(), l.Day()-1, 0, 0, 0, 0, Loc)
	opens, err := at(sunday, s.OpenTime)
	if err != nil {
		return nil, Window{}, err
	}
	closes, err := at(ws, s.CloseTime)
	if err != nil {
		return nil, Window{}, err
	}
	return slots, Window{WeekStart: ws, OpensAt: opens, ClosesAt: closes, TrialOpensAt: closes}, nil
}

// weekKey je datum ponedeljka zapisan kao ponoć UTC, da bi se u bazi uvek isto upisivao.
func weekKey(ws time.Time) time.Time {
	l := ws.In(Loc)
	return time.Date(l.Year(), l.Month(), l.Day(), 0, 0, 0, 0, time.UTC)
}

// Generate upisuje termine i prozor prijave za datu nedelju. Vraća broj novih termina.
func Generate(ctx context.Context, db *sql.DB, weekStart time.Time, s settings.Settings, actor string) (int, error) {
	slots, win, err := Plan(weekStart, s)
	if err != nil {
		return 0, err
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()

	if _, err := tx.ExecContext(ctx,
		`INSERT INTO week_windows (week_start, opens_at, closes_at, trial_opens_at) VALUES (?, ?, ?, ?)
		 ON CONFLICT (week_start) DO NOTHING`,
		weekKey(win.WeekStart), win.OpensAt, win.ClosesAt, win.TrialOpensAt); err != nil {
		return 0, err
	}
	created := 0
	for _, sl := range slots {
		res, err := tx.ExecContext(ctx,
			`INSERT INTO sessions (starts_at, ends_at, cap_regular, cap_total, status) VALUES (?, ?, ?, ?, 'open')
			 ON CONFLICT (starts_at) DO NOTHING`,
			sl.Start, sl.End, s.CapRegular, s.CapTotal)
		if err != nil {
			return 0, err
		}
		n, _ := res.RowsAffected()
		created += int(n)
	}
	if err := store.Audit(ctx, tx, actor, "generate_week", "week", 0,
		map[string]any{"week_start": win.WeekStart.Format("2006-01-02"), "created": created}); err != nil {
		return 0, err
	}
	return created, tx.Commit()
}

// WeekGenerated kaže da li je nedelja već generisana (postoji prozor prijave).
func WeekGenerated(ctx context.Context, db *sql.DB, weekStart time.Time) (bool, error) {
	var id int64
	err := db.QueryRowContext(ctx, `SELECT id FROM week_windows WHERE week_start = ?`, weekKey(WeekStart(weekStart))).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

// DueWeek vraća nedelju koja bi do trenutka now već trebalo da bude generisana:
// sledeća nedelja ako je prošlo nedelja u OpenTime, inače tekuća.
func DueWeek(now time.Time, s settings.Settings) (time.Time, error) {
	next := WeekStart(now).AddDate(0, 0, 7)
	_, win, err := Plan(next, s)
	if err != nil {
		return time.Time{}, err
	}
	if !now.Before(win.OpensAt) {
		return next, nil
	}
	return WeekStart(now), nil
}

// EnsureDue generiše nedelju koja je na redu, ako već nije generisana.
// Poziva se na svaki minut i pri pokretanju, pa se nadoknađuje i ako je server bio ugašen u nedelju uveče.
func EnsureDue(ctx context.Context, db *sql.DB, now time.Time) (weekStart time.Time, created int, err error) {
	s, err := settings.Load(ctx, db)
	if err != nil {
		return time.Time{}, 0, err
	}
	ws, err := DueWeek(now, s)
	if err != nil {
		return time.Time{}, 0, err
	}
	done, err := WeekGenerated(ctx, db, ws)
	if err != nil || done {
		return ws, 0, err
	}
	n, err := Generate(ctx, db, ws, s, "system")
	return ws, n, err
}

// Session je termin iz baze.
type Session struct {
	ID         int64
	StartsAt   time.Time
	EndsAt     time.Time
	CapRegular int
	CapTotal   int
	Status     string
}

// ListWeek vraća sve termine nedelje, poređane po vremenu.
func ListWeek(ctx context.Context, db *sql.DB, weekStart time.Time) ([]Session, error) {
	ws := WeekStart(weekStart)
	from, to := ws.UTC(), ws.AddDate(0, 0, 7).UTC()
	rows, err := db.QueryContext(ctx,
		`SELECT id, starts_at, ends_at, cap_regular, cap_total, status FROM sessions
		 WHERE starts_at >= ? AND starts_at < ? ORDER BY starts_at`, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Session
	for rows.Next() {
		var s Session
		if err := rows.Scan(&s.ID, &s.StartsAt, &s.EndsAt, &s.CapRegular, &s.CapTotal, &s.Status); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// SetStatus otvara ili otkazuje pojedinačni termin.
func SetStatus(ctx context.Context, db *sql.DB, id int64, status, actor string) error {
	if status != "open" && status != "cancelled" {
		return errors.New("nepoznat status termina")
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `UPDATE sessions SET status = ? WHERE id = ?`, status, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return errors.New("termin ne postoji")
	}
	if err := store.Audit(ctx, tx, actor, "session_"+status, "session", id, nil); err != nil {
		return err
	}
	return tx.Commit()
}

// ErrExists znači da u to vreme već postoji termin.
var ErrExists = errors.New("u to vreme već postoji termin")

// Add dodaje pojedinačni termin (npr. nadoknada).
func Add(ctx context.Context, db *sql.DB, day time.Time, hhmm string, s settings.Settings, actor string) (int64, error) {
	start, err := at(day, hhmm)
	if err != nil {
		return 0, err
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx,
		`INSERT INTO sessions (starts_at, ends_at, cap_regular, cap_total, status) VALUES (?, ?, ?, ?, 'open')
		 ON CONFLICT (starts_at) DO NOTHING`,
		start, start.Add(time.Duration(s.SessionMinutes)*time.Minute), s.CapRegular, s.CapTotal)
	if err != nil {
		return 0, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return 0, ErrExists
	}
	id, _ := res.LastInsertId()
	if err := store.Audit(ctx, tx, actor, "session_add", "session", id, nil); err != nil {
		return 0, err
	}
	return id, tx.Commit()
}
