package packages

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/tanovicm/fit-klinci/internal/store"
)

// Repository is the database layer for packages. It only runs SQL.
type Repository struct {
	db store.DBTX
}

// NewRepository creates a repository on a database or a transaction.
func NewRepository(db store.DBTX) *Repository { return &Repository{db: db} }

// usedSQL counts the bookings that use up a session: everything except cancelled ones
// (a no-show also counts as used).
const usedSQL = `(SELECT COUNT(*) FROM bookings b WHERE b.package_id = p.id AND b.status <> 'cancelled')`

const packageCols = `p.id, p.child_id, p.month, p.size, p.price_per_session, p.amount, p.status,
	p.paid_at, p.valid_until, p.created_at, ` + usedSQL

func scanPackage(s interface{ Scan(...any) error }, extra ...any) (Package, error) {
	var p Package
	var paidAt sql.NullTime
	dest := append([]any{&p.ID, &p.ChildID, &p.Month, &p.Size, &p.PricePerSession, &p.Amount, &p.Status,
		&paidAt, &p.ValidUntil, &p.CreatedAt, &p.Used}, extra...)
	if err := s.Scan(dest...); err != nil {
		return Package{}, err
	}
	if paidAt.Valid {
		t := paidAt.Time
		p.PaidAt = &t
	}
	return p, nil
}

// Insert stores a new package and returns its id.
func (r *Repository) Insert(ctx context.Context, p Package) (int64, error) {
	res, err := r.db.ExecContext(ctx,
		`INSERT INTO packages (child_id, month, size, price_per_session, amount, status, valid_until, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		p.ChildID, p.Month, p.Size, p.PricePerSession, p.Amount, p.Status, p.ValidUntil, p.CreatedAt)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// ListByChild returns a child's packages (not cancelled), newest month first.
func (r *Repository) ListByChild(ctx context.Context, childID int64) ([]Package, error) {
	rows, err := r.db.QueryContext(ctx,
		`SELECT `+packageCols+` FROM packages p
		 WHERE p.child_id = ? AND p.status <> 'cancelled'
		 ORDER BY p.month DESC, p.created_at DESC`, childID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Package
	for rows.Next() {
		p, err := scanPackage(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// Contact is who to notify about a package.
type Contact struct {
	ChildName     string
	ParentID      int64
	ParentName    string
	Phone         string
	Email         string
	NotifyChannel string
}

// Pending is a package waiting for payment, with who it is for.
type Pending struct {
	Package
	Contact
}

const contactCols = `c.full_name, par.id, par.full_name, par.phone_norm, COALESCE(par.email, ''), par.notify_channel`
const contactJoin = ` JOIN children c ON c.id = p.child_id JOIN parents par ON par.id = c.parent_id`

// ListPending returns all packages waiting for payment, oldest first.
func (r *Repository) ListPending(ctx context.Context) ([]Pending, error) {
	rows, err := r.db.QueryContext(ctx,
		`SELECT `+packageCols+`, `+contactCols+` FROM packages p`+contactJoin+`
		 WHERE p.status = 'pending' ORDER BY p.created_at, p.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Pending
	for rows.Next() {
		var c Contact
		p, err := scanPackage(rows, &c.ChildName, &c.ParentID, &c.ParentName, &c.Phone, &c.Email, &c.NotifyChannel)
		if err != nil {
			return nil, err
		}
		out = append(out, Pending{Package: p, Contact: c})
	}
	return out, rows.Err()
}

// ChildContact returns the child's name and the parent's contact details, or sql.ErrNoRows.
func (r *Repository) ChildContact(ctx context.Context, childID int64) (Contact, error) {
	var c Contact
	err := r.db.QueryRowContext(ctx,
		`SELECT `+contactCols+` FROM children c JOIN parents par ON par.id = c.parent_id WHERE c.id = ?`, childID).
		Scan(&c.ChildName, &c.ParentID, &c.ParentName, &c.Phone, &c.Email, &c.NotifyChannel)
	return c, err
}

// GetWithContact returns a package and who it is for. It returns sql.ErrNoRows if it does not exist.
func (r *Repository) GetWithContact(ctx context.Context, id int64) (Pending, error) {
	var c Contact
	p, err := scanPackage(r.db.QueryRowContext(ctx,
		`SELECT `+packageCols+`, `+contactCols+` FROM packages p`+contactJoin+` WHERE p.id = ?`, id),
		&c.ChildName, &c.ParentID, &c.ParentName, &c.Phone, &c.Email, &c.NotifyChannel)
	return Pending{Package: p, Contact: c}, err
}

// MarkPaid sets a pending package to paid. It reports whether a pending package was found.
func (r *Repository) MarkPaid(ctx context.Context, id int64, now time.Time) (bool, error) {
	res, err := r.db.ExecContext(ctx,
		`UPDATE packages SET status = 'paid', paid_at = ? WHERE id = ? AND status = 'pending'`, now, id)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// FindRecent returns the id of a package with the same child, month and size that is
// still pending or paid and was created after since. found is false if there is none.
func (r *Repository) FindRecent(ctx context.Context, childID int64, month time.Time, size int, since time.Time) (id int64, found bool, err error) {
	err = r.db.QueryRowContext(ctx,
		`SELECT id FROM packages WHERE child_id = ? AND month = ? AND size = ?
		 AND status <> 'cancelled' AND created_at > ? ORDER BY id DESC LIMIT 1`,
		childID, month, size, since).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, false, nil
	}
	return id, err == nil, err
}

// Cancel sets a pending package to cancelled. It reports whether a pending package was found.
func (r *Repository) Cancel(ctx context.Context, id int64) (bool, error) {
	res, err := r.db.ExecContext(ctx, `UPDATE packages SET status = 'cancelled' WHERE id = ? AND status = 'pending'`, id)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// ListByMonth returns all packages (not cancelled) for a month with who they are for,
// ordered by child name.
func (r *Repository) ListByMonth(ctx context.Context, month time.Time) ([]Pending, error) {
	rows, err := r.db.QueryContext(ctx,
		`SELECT `+packageCols+`, `+contactCols+` FROM packages p`+contactJoin+`
		 WHERE p.month = ? AND p.status <> 'cancelled' ORDER BY c.full_name, p.created_at`, month)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Pending
	for rows.Next() {
		var c Contact
		p, err := scanPackage(rows, &c.ChildName, &c.ParentID, &c.ParentName, &c.Phone, &c.Email, &c.NotifyChannel)
		if err != nil {
			return nil, err
		}
		out = append(out, Pending{Package: p, Contact: c})
	}
	return out, rows.Err()
}

// Unpaid returns active children who have no paid package for the month.
func (r *Repository) Unpaid(ctx context.Context, month time.Time) ([]Contact, error) {
	rows, err := r.db.QueryContext(ctx,
		`SELECT c.full_name, par.id, par.full_name, par.phone_norm, COALESCE(par.email, ''), par.notify_channel
		 FROM children c JOIN parents par ON par.id = c.parent_id
		 WHERE c.active AND NOT EXISTS (
		   SELECT 1 FROM packages p WHERE p.child_id = c.id AND p.month = ? AND p.status = 'paid')
		 ORDER BY c.full_name`, month)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Contact
	for rows.Next() {
		var c Contact
		if err := rows.Scan(&c.ChildName, &c.ParentID, &c.ParentName, &c.Phone, &c.Email, &c.NotifyChannel); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}
