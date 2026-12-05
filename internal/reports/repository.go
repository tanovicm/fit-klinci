package reports

import (
	"context"
	"time"

	"github.com/tanovicm/fit-klinci/internal/store"
)

// Repository is the database layer for reports. It only runs SQL.
type Repository struct {
	db store.DBTX
}

// NewRepository creates a repository on a database or a transaction.
func NewRepository(db store.DBTX) *Repository { return &Repository{db: db} }

// Month fills the statistics for the month [from, to). month is the packages.month key.
func (r *Repository) Month(ctx context.Context, month, from, to, now time.Time) (Month, error) {
	m := Month{Month: month}
	if err := r.db.QueryRowContext(ctx,
		`SELECT COALESCE(SUM(amount), 0), COUNT(*), COUNT(DISTINCT child_id)
		 FROM packages WHERE month = ? AND status = 'paid'`, month).
		Scan(&m.Revenue, &m.PaidPackages, &m.ActiveKids); err != nil {
		return m, err
	}
	end := to
	if now.Before(end) {
		end = now
	}
	if err := r.db.QueryRowContext(ctx,
		`SELECT COUNT(*), COALESCE(SUM(cap_regular), 0),
		   COALESCE(SUM((SELECT COUNT(*) FROM bookings b WHERE b.session_id = s.id AND b.status <> 'cancelled')), 0),
		   COALESCE(SUM((SELECT COUNT(*) FROM bookings b WHERE b.session_id = s.id AND b.status = 'no_show')), 0)
		 FROM sessions s WHERE s.status = 'open' AND s.starts_at >= ? AND s.starts_at < ?`, from, end).
		Scan(&m.Sessions, &m.Spots, &m.Booked, &m.NoShows); err != nil {
		return m, err
	}
	err := r.db.QueryRowContext(ctx,
		`SELECT COUNT(*), COALESCE(SUM(COALESCE(t.attended, 0)), 0), COALESCE(SUM(COALESCE(t.enrolled, 0)), 0)
		 FROM trial_bookings t JOIN sessions s ON s.id = t.session_id
		 WHERE s.starts_at >= ? AND s.starts_at < ?`, from, to).
		Scan(&m.Trials, &m.TrialsAttended, &m.TrialsEnrolled)
	return m, err
}

// query runs a query and returns all rows as strings.
func (r *Repository) query(ctx context.Context, q string, args ...any) ([][]string, error) {
	rows, err := r.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	cols, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	var out [][]string
	for rows.Next() {
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, err
		}
		row := make([]string, len(cols))
		for i, v := range vals {
			row[i] = format(v)
		}
		out = append(out, row)
	}
	return out, rows.Err()
}

// Children returns all children with their parents and balance.
func (r *Repository) Children(ctx context.Context, now time.Time) ([][]string, error) {
	return r.query(ctx,
		`SELECT c.full_name, c.birth_year, CASE WHEN c.active THEN 'da' ELSE 'ne' END,
		   p.full_name, '0' || p.phone_norm, COALESCE(p.email, ''), p.notify_channel,
		   COALESCE((SELECT SUM(k.size - (SELECT COUNT(*) FROM bookings b WHERE b.package_id = k.id AND b.status <> 'cancelled'))
		             FROM packages k WHERE k.child_id = c.id AND k.status = 'paid' AND k.valid_until >= ?), 0),
		   c.created_at
		 FROM children c JOIN parents p ON p.id = c.parent_id ORDER BY c.full_name`, now)
}

// Packages returns the packages for a month (not cancelled).
func (r *Repository) Packages(ctx context.Context, month time.Time) ([][]string, error) {
	return r.query(ctx,
		`SELECT k.id, c.full_name, p.full_name, '0' || p.phone_norm, k.size, k.amount,
		   CASE k.status WHEN 'paid' THEN 'plaćeno' ELSE 'čeka uplatu' END,
		   k.created_at, k.paid_at, k.valid_until,
		   (SELECT COUNT(*) FROM bookings b WHERE b.package_id = k.id AND b.status <> 'cancelled')
		 FROM packages k JOIN children c ON c.id = k.child_id JOIN parents p ON p.id = c.parent_id
		 WHERE k.month = ? AND k.status <> 'cancelled' ORDER BY c.full_name, k.id`, month)
}

// Bookings returns the bookings in sessions in [from, to), including cancelled ones.
func (r *Repository) Bookings(ctx context.Context, from, to time.Time) ([][]string, error) {
	return r.query(ctx,
		`SELECT s.starts_at, c.full_name, c.birth_year,
		   CASE b.status WHEN 'booked' THEN 'prijavljen' WHEN 'attended' THEN 'došao'
		                 WHEN 'no_show' THEN 'nije došao' ELSE 'otkazano' END,
		   b.package_id, b.created_at, b.cancelled_at
		 FROM bookings b JOIN sessions s ON s.id = b.session_id JOIN children c ON c.id = b.child_id
		 WHERE s.starts_at >= ? AND s.starts_at < ? ORDER BY s.starts_at, c.full_name`, from, to)
}

// Trials returns the trials in sessions in [from, to).
func (r *Repository) Trials(ctx context.Context, from, to time.Time) ([][]string, error) {
	return r.query(ctx,
		`SELECT s.starts_at, t.child_name, t.birth_year, t.parent_name, '0' || t.phone, COALESCE(t.email, ''),
		   CASE WHEN t.attended THEN 'da' ELSE 'ne' END, CASE WHEN t.enrolled THEN 'da' ELSE 'ne' END
		 FROM trial_bookings t JOIN sessions s ON s.id = t.session_id
		 WHERE s.starts_at >= ? AND s.starts_at < ? ORDER BY s.starts_at`, from, to)
}
