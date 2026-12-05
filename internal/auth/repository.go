package auth

import (
	"context"
	"time"

	"github.com/tanovicm/fit-klinci/internal/store"
)

// Repository is the database layer for admins and their login sessions.
// It only runs SQL; all rules live in Service.
type Repository struct {
	db store.DBTX
}

// NewRepository creates a repository on a database or a transaction.
func NewRepository(db store.DBTX) *Repository { return &Repository{db: db} }

// UpsertAdmin creates an admin or replaces their password hash.
func (r *Repository) UpsertAdmin(ctx context.Context, email, passwordHash string, now time.Time) error {
	_, err := r.db.ExecContext(ctx,
		`INSERT INTO admins (email, password_hash, created_at) VALUES (?, ?, ?)
		 ON CONFLICT (email) DO UPDATE SET password_hash = excluded.password_hash`,
		email, passwordHash, now)
	return err
}

// CountAdmins returns the number of admins.
func (r *Repository) CountAdmins(ctx context.Context) (int, error) {
	var n int
	err := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM admins`).Scan(&n)
	return n, err
}

// AdminByEmail returns the admin id and password hash. It returns sql.ErrNoRows if there is no such admin.
func (r *Repository) AdminByEmail(ctx context.Context, email string) (id int64, passwordHash string, err error) {
	err = r.db.QueryRowContext(ctx, `SELECT id, password_hash FROM admins WHERE email = ?`, email).Scan(&id, &passwordHash)
	return id, passwordHash, err
}

// DeleteExpiredSessions removes sessions that expired before now.
func (r *Repository) DeleteExpiredSessions(ctx context.Context, now time.Time) error {
	_, err := r.db.ExecContext(ctx, `DELETE FROM admin_sessions WHERE expires_at < ?`, now)
	return err
}

// InsertSession stores a new login session.
func (r *Repository) InsertSession(ctx context.Context, tokenHash string, adminID int64, expiresAt, now time.Time) error {
	_, err := r.db.ExecContext(ctx,
		`INSERT INTO admin_sessions (token_hash, admin_id, expires_at, created_at) VALUES (?, ?, ?, ?)`,
		tokenHash, adminID, expiresAt, now)
	return err
}

// AdminBySession returns the admin for a valid (not expired) session.
// It returns sql.ErrNoRows if the session does not exist or has expired.
func (r *Repository) AdminBySession(ctx context.Context, tokenHash string, now time.Time) (Admin, error) {
	var a Admin
	err := r.db.QueryRowContext(ctx,
		`SELECT a.id, a.email FROM admin_sessions s JOIN admins a ON a.id = s.admin_id
		 WHERE s.token_hash = ? AND s.expires_at > ?`, tokenHash, now).Scan(&a.ID, &a.Email)
	return a, err
}

// DeleteSession removes a login session.
func (r *Repository) DeleteSession(ctx context.Context, tokenHash string) error {
	_, err := r.db.ExecContext(ctx, `DELETE FROM admin_sessions WHERE token_hash = ?`, tokenHash)
	return err
}
