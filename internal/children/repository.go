package children

import (
	"context"
	"time"

	"github.com/tanovicm/fit-klinci/internal/store"
)

// Repository is the database layer for children. It only runs SQL.
type Repository struct {
	db store.DBTX
}

// NewRepository creates a repository on a database or a transaction.
func NewRepository(db store.DBTX) *Repository { return &Repository{db: db} }

// Insert stores a new active child and returns its id.
func (r *Repository) Insert(ctx context.Context, parentID int64, fullName string, birthYear int, now time.Time) (int64, error) {
	res, err := r.db.ExecContext(ctx,
		`INSERT INTO children (parent_id, full_name, birth_year, active, created_at) VALUES (?, ?, ?, TRUE, ?)`,
		parentID, fullName, birthYear, now)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// ListByParent returns a parent's active children, oldest first.
func (r *Repository) ListByParent(ctx context.Context, parentID int64) ([]Child, error) {
	rows, err := r.db.QueryContext(ctx,
		`SELECT id, parent_id, full_name, birth_year, active, created_at FROM children
		 WHERE parent_id = ? AND active ORDER BY birth_year, id`, parentID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Child
	for rows.Next() {
		var c Child
		if err := rows.Scan(&c.ID, &c.ParentID, &c.FullName, &c.BirthYear, &c.Active, &c.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// GetForParent returns a child only if it belongs to the parent. It returns sql.ErrNoRows otherwise.
func (r *Repository) GetForParent(ctx context.Context, id, parentID int64) (Child, error) {
	var c Child
	err := r.db.QueryRowContext(ctx,
		`SELECT id, parent_id, full_name, birth_year, active, created_at FROM children
		 WHERE id = ? AND parent_id = ? AND active`, id, parentID).
		Scan(&c.ID, &c.ParentID, &c.FullName, &c.BirthYear, &c.Active, &c.CreatedAt)
	return c, err
}

// Get returns a child (active or not), or sql.ErrNoRows.
func (r *Repository) Get(ctx context.Context, id int64) (Child, error) {
	var c Child
	err := r.db.QueryRowContext(ctx,
		`SELECT id, parent_id, full_name, birth_year, active, created_at FROM children WHERE id = ?`, id).
		Scan(&c.ID, &c.ParentID, &c.FullName, &c.BirthYear, &c.Active, &c.CreatedAt)
	return c, err
}

// ListAllByParent returns all of a parent's children, also inactive ones.
func (r *Repository) ListAllByParent(ctx context.Context, parentID int64) ([]Child, error) {
	rows, err := r.db.QueryContext(ctx,
		`SELECT id, parent_id, full_name, birth_year, active, created_at FROM children
		 WHERE parent_id = ? ORDER BY birth_year, id`, parentID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Child
	for rows.Next() {
		var c Child
		if err := rows.Scan(&c.ID, &c.ParentID, &c.FullName, &c.BirthYear, &c.Active, &c.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// Update changes a child's name and birth year.
func (r *Repository) Update(ctx context.Context, id int64, fullName string, birthYear int) error {
	_, err := r.db.ExecContext(ctx, `UPDATE children SET full_name = ?, birth_year = ? WHERE id = ?`, fullName, birthYear, id)
	return err
}

// SetActive turns a child on or off. Inactive children are hidden from the parent
// portal, cannot be booked and get no reminders.
func (r *Repository) SetActive(ctx context.Context, id int64, active bool) error {
	_, err := r.db.ExecContext(ctx, `UPDATE children SET active = ? WHERE id = ?`, active, id)
	return err
}

// Delete removes a child with all its packages and bookings.
func (r *Repository) Delete(ctx context.Context, id int64) error {
	if _, err := r.db.ExecContext(ctx, `DELETE FROM bookings WHERE child_id = ?`, id); err != nil {
		return err
	}
	if _, err := r.db.ExecContext(ctx, `DELETE FROM packages WHERE child_id = ?`, id); err != nil {
		return err
	}
	_, err := r.db.ExecContext(ctx, `DELETE FROM children WHERE id = ?`, id)
	return err
}
