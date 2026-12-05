package bookings

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/tanovicm/fit-klinci/internal/schedule"
	"github.com/tanovicm/fit-klinci/internal/store"
)

// Repository is the database layer for bookings. It only runs SQL.
type Repository struct {
	db store.DBTX
}

// NewRepository creates a repository on a database or a transaction.
func NewRepository(db store.DBTX) *Repository { return &Repository{db: db} }

// Session returns one session, or sql.ErrNoRows.
func (r *Repository) Session(ctx context.Context, id int64) (schedule.Session, error) {
	var s schedule.Session
	err := r.db.QueryRowContext(ctx,
		`SELECT id, starts_at, ends_at, cap_regular, cap_total, status FROM sessions WHERE id = ?`, id).
		Scan(&s.ID, &s.StartsAt, &s.EndsAt, &s.CapRegular, &s.CapTotal, &s.Status)
	return s, err
}

// WindowOpensAt returns when booking opens for the week, or ok=false if the week has no window yet.
func (r *Repository) WindowOpensAt(ctx context.Context, weekStart time.Time) (opensAt time.Time, ok bool, err error) {
	err = r.db.QueryRowContext(ctx, `SELECT opens_at FROM week_windows WHERE week_start = ?`,
		schedule.WeekKey(weekStart)).Scan(&opensAt)
	if errors.Is(err, sql.ErrNoRows) {
		return time.Time{}, false, nil
	}
	return opensAt, err == nil, err
}

// Counts returns the number of regular bookings that take a spot (anything not cancelled) and trial bookings for a session.
func (r *Repository) Counts(ctx context.Context, sessionID int64) (regular, trials int, err error) {
	err = r.db.QueryRowContext(ctx,
		`SELECT (SELECT COUNT(*) FROM bookings WHERE session_id = ? AND status <> 'cancelled'),
		        (SELECT COUNT(*) FROM trial_bookings WHERE session_id = ?)`, sessionID, sessionID).
		Scan(&regular, &trials)
	return regular, trials, err
}

// IsBooked reports whether the child has a booking for the session that is not cancelled.
func (r *Repository) IsBooked(ctx context.Context, childID, sessionID int64) (bool, error) {
	var n int
	err := r.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM bookings WHERE child_id = ? AND session_id = ? AND status <> 'cancelled'`,
		childID, sessionID).Scan(&n)
	return n > 0, err
}

// Insert stores a new active booking and returns its id.
func (r *Repository) Insert(ctx context.Context, childID, sessionID, packageID int64, now time.Time) (int64, error) {
	res, err := r.db.ExecContext(ctx,
		`INSERT INTO bookings (child_id, session_id, package_id, status, created_at) VALUES (?, ?, ?, 'booked', ?)`,
		childID, sessionID, packageID, now)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// KidsInRange returns the kids with bookings that are not cancelled (booked, attended, no-show) in sessions starting in [from, to).
// The key is the session id.
func (r *Repository) KidsInRange(ctx context.Context, from, to time.Time) (map[int64][]Kid, error) {
	rows, err := r.db.QueryContext(ctx,
		`SELECT b.session_id, b.id, c.id, c.full_name, c.birth_year, b.status
		 FROM bookings b JOIN sessions s ON s.id = b.session_id JOIN children c ON c.id = b.child_id
		 WHERE b.status <> 'cancelled' AND s.starts_at >= ? AND s.starts_at < ?
		 ORDER BY b.created_at, b.id`, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64][]Kid{}
	for rows.Next() {
		var sid int64
		var k Kid
		if err := rows.Scan(&sid, &k.BookingID, &k.ChildID, &k.Name, &k.BirthYear, &k.Status); err != nil {
			return nil, err
		}
		out[sid] = append(out[sid], k)
	}
	return out, rows.Err()
}

// TrialsInRange returns the number of trial bookings per session starting in [from, to).
func (r *Repository) TrialsInRange(ctx context.Context, from, to time.Time) (map[int64]int, error) {
	rows, err := r.db.QueryContext(ctx,
		`SELECT t.session_id, COUNT(*) FROM trial_bookings t JOIN sessions s ON s.id = t.session_id
		 WHERE s.starts_at >= ? AND s.starts_at < ? GROUP BY t.session_id`, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]int{}
	for rows.Next() {
		var sid int64
		var n int
		if err := rows.Scan(&sid, &n); err != nil {
			return nil, err
		}
		out[sid] = n
	}
	return out, rows.Err()
}

// Owned is a booking together with its session time and the parent who owns it.
type Owned struct {
	ID       int64
	ChildID  int64
	ParentID int64
	StartsAt time.Time
	Status   string
}

// Get returns a booking with its session time and parent, or sql.ErrNoRows.
func (r *Repository) Get(ctx context.Context, id int64) (Owned, error) {
	var o Owned
	err := r.db.QueryRowContext(ctx,
		`SELECT b.id, b.child_id, c.parent_id, s.starts_at, b.status
		 FROM bookings b JOIN children c ON c.id = b.child_id JOIN sessions s ON s.id = b.session_id
		 WHERE b.id = ?`, id).Scan(&o.ID, &o.ChildID, &o.ParentID, &o.StartsAt, &o.Status)
	return o, err
}

// Cancel sets a booking to cancelled. It reports whether a booking that was not cancelled was found.
func (r *Repository) Cancel(ctx context.Context, id int64, now time.Time) (bool, error) {
	res, err := r.db.ExecContext(ctx,
		`UPDATE bookings SET status = 'cancelled', cancelled_at = ? WHERE id = ? AND status <> 'cancelled'`, now, id)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// Upcoming is an active booking in the future.
type Upcoming struct {
	ID       int64
	StartsAt time.Time
	EndsAt   time.Time
}

// UpcomingForChild returns the child's active bookings for sessions that have not started yet.
func (r *Repository) UpcomingForChild(ctx context.Context, childID int64, now time.Time) ([]Upcoming, error) {
	rows, err := r.db.QueryContext(ctx,
		`SELECT b.id, s.starts_at, s.ends_at FROM bookings b JOIN sessions s ON s.id = b.session_id
		 WHERE b.child_id = ? AND b.status = 'booked' AND s.starts_at > ? ORDER BY s.starts_at`, childID, now)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Upcoming
	for rows.Next() {
		var u Upcoming
		if err := rows.Scan(&u.ID, &u.StartsAt, &u.EndsAt); err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

// SetStatus changes the status of a booking that is not cancelled.
func (r *Repository) SetStatus(ctx context.Context, id int64, status string) error {
	_, err := r.db.ExecContext(ctx, `UPDATE bookings SET status = ? WHERE id = ? AND status <> 'cancelled'`, status, id)
	return err
}
