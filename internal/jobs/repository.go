package jobs

import (
	"context"
	"time"

	"github.com/tanovicm/fit-klinci/internal/packages"
	"github.com/tanovicm/fit-klinci/internal/schedule"
	"github.com/tanovicm/fit-klinci/internal/store"
)

// Repository is the database layer for scheduled jobs. It only runs SQL.
type Repository struct {
	db store.DBTX
}

// NewRepository creates a repository on a database or a transaction.
func NewRepository(db store.DBTX) *Repository { return &Repository{db: db} }

// Claim records that a job ran for a key (e.g. a date). It returns false if it already ran,
// so a restart never sends the same messages twice (spec 7.2).
func (r *Repository) Claim(ctx context.Context, job, key string, now time.Time) (bool, error) {
	res, err := r.db.ExecContext(ctx,
		`INSERT OR IGNORE INTO job_runs (job, run_key, ran_at) VALUES (?, ?, ?)`, job, key, now)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// Window returns the booking window of a week, or ok=false if the week was not generated.
func (r *Repository) Window(ctx context.Context, weekStart time.Time) (w schedule.Window, ok bool, err error) {
	rows, err := r.db.QueryContext(ctx,
		`SELECT opens_at, closes_at, trial_opens_at FROM week_windows WHERE week_start = ?`, schedule.WeekKey(weekStart))
	if err != nil {
		return w, false, err
	}
	defer rows.Close()
	if rows.Next() {
		w.WeekStart = weekStart
		err = rows.Scan(&w.OpensAt, &w.ClosesAt, &w.TrialOpensAt)
		return w, err == nil, err
	}
	return w, false, rows.Err()
}

const contactCols = `c.full_name, par.id, par.full_name, par.phone_norm, COALESCE(par.email, ''), par.notify_channel`

func scanContacts(rows interface {
	Next() bool
	Scan(...any) error
	Err() error
}) ([]packages.Contact, error) {
	var out []packages.Contact
	for rows.Next() {
		var c packages.Contact
		if err := rows.Scan(&c.ChildName, &c.ParentID, &c.ParentName, &c.Phone, &c.Email, &c.NotifyChannel); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// WithoutOrder returns active children with no package (paid or waiting) for the month.
func (r *Repository) WithoutOrder(ctx context.Context, month time.Time) ([]packages.Contact, error) {
	rows, err := r.db.QueryContext(ctx,
		`SELECT `+contactCols+` FROM children c JOIN parents par ON par.id = c.parent_id
		 WHERE c.active AND NOT EXISTS (
		   SELECT 1 FROM packages p WHERE p.child_id = c.id AND p.month = ? AND p.status <> 'cancelled')
		 ORDER BY c.full_name`, month)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanContacts(rows)
}

// Expiring is a child with unused sessions in a package that ends soon.
type Expiring struct {
	packages.Contact
	Left       int
	ValidUntil time.Time
}

// ExpiringFrom returns, per child, the unused sessions of paid packages for the month
// that are still valid at now.
func (r *Repository) ExpiringFrom(ctx context.Context, month, now time.Time) ([]Expiring, error) {
	rows, err := r.db.QueryContext(ctx,
		`SELECT `+contactCols+`, SUM(p.size - (SELECT COUNT(*) FROM bookings b
		          WHERE b.package_id = p.id AND b.status <> 'cancelled')) AS left_n, MAX(p.valid_until)
		 FROM packages p JOIN children c ON c.id = p.child_id JOIN parents par ON par.id = c.parent_id
		 WHERE p.month = ? AND p.status = 'paid' AND p.valid_until >= ?
		 GROUP BY c.id HAVING left_n > 0 ORDER BY c.full_name`, month, now)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Expiring
	for rows.Next() {
		var e Expiring
		var until string
		if err := rows.Scan(&e.ChildName, &e.ParentID, &e.ParentName, &e.Phone, &e.Email, &e.NotifyChannel,
			&e.Left, &until); err != nil {
			return nil, err
		}
		e.ValidUntil, _ = parseTime(until)
		out = append(out, e)
	}
	return out, rows.Err()
}

// parseTime reads a timestamp that SQLite returns as text from an aggregate (MAX).
func parseTime(s string) (time.Time, error) {
	for _, layout := range []string{"2006-01-02 15:04:05.999999999-07:00", "2006-01-02 15:04:05-07:00",
		"2006-01-02T15:04:05Z07:00", time.RFC3339Nano} {
		if t, err := time.Parse(layout, s); err == nil {
			return t, nil
		}
	}
	return time.Parse("2006-01-02 15:04:05", s)
}
