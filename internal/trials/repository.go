package trials

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/tanovicm/fit-klinci/internal/schedule"
	"github.com/tanovicm/fit-klinci/internal/store"
)

// Repository is the database layer for trials. It only runs SQL.
type Repository struct {
	db store.DBTX
}

// NewRepository creates a repository on a database or a transaction.
func NewRepository(db store.DBTX) *Repository { return &Repository{db: db} }

// TrialOpensAt returns when trial booking opens for the week, or ok=false if the week has no window.
func (r *Repository) TrialOpensAt(ctx context.Context, weekStart time.Time) (t time.Time, ok bool, err error) {
	err = r.db.QueryRowContext(ctx, `SELECT trial_opens_at FROM week_windows WHERE week_start = ?`,
		schedule.WeekKey(weekStart)).Scan(&t)
	if errors.Is(err, sql.ErrNoRows) {
		return time.Time{}, false, nil
	}
	return t, err == nil, err
}

// HadTrial reports whether a child with this parent phone and birth year already had a trial.
func (r *Repository) HadTrial(ctx context.Context, phone string, birthYear int) (bool, error) {
	var n int
	err := r.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM trial_bookings WHERE phone = ? AND birth_year = ?`, phone, birthYear).Scan(&n)
	return n > 0, err
}

// IsEnrolled reports whether the parent with this phone already has a child with this birth year.
func (r *Repository) IsEnrolled(ctx context.Context, phone string, birthYear int) (bool, error) {
	var n int
	err := r.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM children c JOIN parents p ON p.id = c.parent_id
		 WHERE p.phone_norm = ? AND c.birth_year = ?`, phone, birthYear).Scan(&n)
	return n > 0, err
}

// Insert stores a new trial booking and returns its id.
func (r *Repository) Insert(ctx context.Context, q Request, now time.Time) (int64, error) {
	var email any
	if q.Email != "" {
		email = q.Email
	}
	res, err := r.db.ExecContext(ctx,
		`INSERT INTO trial_bookings (session_id, child_name, birth_year, parent_name, phone, email, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?)`,
		q.SessionID, q.ChildName, q.BirthYear, q.ParentName, q.Phone, email, now)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// ListFrom returns trials in sessions starting at or after from, newest session first.
func (r *Repository) ListFrom(ctx context.Context, from time.Time) ([]Trial, error) {
	rows, err := r.db.QueryContext(ctx,
		`SELECT t.id, t.session_id, s.starts_at, s.ends_at, t.child_name, t.birth_year, t.parent_name,
		        t.phone, COALESCE(t.email, ''), COALESCE(t.attended, 0), COALESCE(t.enrolled, 0), t.created_at
		 FROM trial_bookings t JOIN sessions s ON s.id = t.session_id
		 WHERE s.starts_at >= ?
		 ORDER BY s.starts_at DESC, t.id DESC`, from)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []Trial
	for rows.Next() {
		var t Trial
		if err := rows.Scan(&t.ID, &t.SessionID, &t.StartsAt, &t.EndsAt, &t.ChildName, &t.BirthYear,
			&t.ParentName, &t.Phone, &t.Email, &t.Attended, &t.Enrolled, &t.CreatedAt); err != nil {
			return nil, err
		}
		list = append(list, t)
	}
	return list, rows.Err()
}

// SetFlag sets "attended" or "enrolled" on a trial. found is false if the trial does not exist.
func (r *Repository) SetFlag(ctx context.Context, id int64, flag string, value bool) (found bool, err error) {
	var q string
	switch flag {
	case FlagAttended:
		q = `UPDATE trial_bookings SET attended = ? WHERE id = ?`
	case FlagEnrolled:
		q = `UPDATE trial_bookings SET enrolled = ? WHERE id = ?`
	default:
		return false, errors.New("trials: unknown flag " + flag)
	}
	res, err := r.db.ExecContext(ctx, q, value, id)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}
