package schedule

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/tanovicm/fit-klinci/internal/store"
)

// Repository is the database layer for sessions and weekly booking windows.
// It only runs SQL; all rules live in Service.
type Repository struct {
	db store.DBTX
}

// NewRepository creates a repository on a database or a transaction.
func NewRepository(db store.DBTX) *Repository { return &Repository{db: db} }

// InsertWindow stores the booking window for a week, unless one already exists.
func (r *Repository) InsertWindow(ctx context.Context, w Window) error {
	_, err := r.db.ExecContext(ctx,
		`INSERT INTO week_windows (week_start, opens_at, closes_at, trial_opens_at) VALUES (?, ?, ?, ?)
		 ON CONFLICT (week_start) DO NOTHING`,
		WeekKey(w.WeekStart), w.OpensAt, w.ClosesAt, w.TrialOpensAt)
	return err
}

// WindowExists reports whether a booking window exists for the week.
func (r *Repository) WindowExists(ctx context.Context, weekStart time.Time) (bool, error) {
	var id int64
	err := r.db.QueryRowContext(ctx, `SELECT id FROM week_windows WHERE week_start = ?`, WeekKey(weekStart)).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

// InsertSession stores an open session unless one already starts at that time.
// It returns the new id and whether a row was created.
func (r *Repository) InsertSession(ctx context.Context, start, end time.Time, capRegular, capTotal int) (id int64, created bool, err error) {
	res, err := r.db.ExecContext(ctx,
		`INSERT INTO sessions (starts_at, ends_at, cap_regular, cap_total, status) VALUES (?, ?, ?, ?, 'open')
		 ON CONFLICT (starts_at) DO NOTHING`,
		start, end, capRegular, capTotal)
	if err != nil {
		return 0, false, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return 0, false, nil
	}
	id, err = res.LastInsertId()
	return id, true, err
}

// ListSessions returns sessions starting in [from, to), ordered by time.
func (r *Repository) ListSessions(ctx context.Context, from, to time.Time) ([]Session, error) {
	rows, err := r.db.QueryContext(ctx,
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

// SetSessionStatus changes a session's status. It reports whether the session exists.
func (r *Repository) SetSessionStatus(ctx context.Context, id int64, status string) (found bool, err error) {
	res, err := r.db.ExecContext(ctx, `UPDATE sessions SET status = ? WHERE id = ?`, status, id)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// CancelBookings cancels all active bookings of a session, so the sessions go back to the packages.
// It returns how many bookings were cancelled.
func (r *Repository) CancelBookings(ctx context.Context, sessionID int64, now time.Time) (int, error) {
	res, err := r.db.ExecContext(ctx,
		`UPDATE bookings SET status = 'cancelled', cancelled_at = ? WHERE session_id = ? AND status <> 'cancelled'`,
		now, sessionID)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return int(n), nil
}
