package parents

import (
	"context"
	"time"

	"github.com/tanovicm/fit-klinci/internal/store"
)

// Repository is the database layer for parents, login codes and parent sessions.
// It only runs SQL; all rules live in Service.
type Repository struct {
	db store.DBTX
}

// NewRepository creates a repository on a database or a transaction.
func NewRepository(db store.DBTX) *Repository { return &Repository{db: db} }

const parentCols = `id, full_name, phone_norm, COALESCE(email, ''), notify_channel, consent_at, created_at`

func scanParent(s interface{ Scan(...any) error }) (Parent, error) {
	var p Parent
	err := s.Scan(&p.ID, &p.FullName, &p.Phone, &p.Email, &p.NotifyChannel, &p.ConsentAt, &p.CreatedAt)
	return p, err
}

// Insert stores a new parent and returns its id.
func (r *Repository) Insert(ctx context.Context, p Parent) (int64, error) {
	var email any
	if p.Email != "" {
		email = p.Email
	}
	res, err := r.db.ExecContext(ctx,
		`INSERT INTO parents (full_name, phone_norm, email, notify_channel, consent_at, created_at)
		 VALUES (?, ?, ?, ?, ?, ?)`,
		p.FullName, p.Phone, email, p.NotifyChannel, p.ConsentAt, p.CreatedAt)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// ByPhone returns the parent with this normalized phone, or sql.ErrNoRows.
func (r *Repository) ByPhone(ctx context.Context, phone string) (Parent, error) {
	return scanParent(r.db.QueryRowContext(ctx, `SELECT `+parentCols+` FROM parents WHERE phone_norm = ?`, phone))
}

// SaveLoginCode stores a new code for the phone, replacing any older one.
func (r *Repository) SaveLoginCode(ctx context.Context, phone, codeHash string, expiresAt time.Time) error {
	_, err := r.db.ExecContext(ctx,
		`INSERT INTO login_codes (phone_norm, code_hash, expires_at, attempts) VALUES (?, ?, ?, 0)
		 ON CONFLICT (phone_norm) DO UPDATE SET code_hash = excluded.code_hash,
		   expires_at = excluded.expires_at, attempts = 0`,
		phone, codeHash, expiresAt)
	return err
}

// LoginCode returns the stored code hash, expiry and attempts for the phone, or sql.ErrNoRows.
func (r *Repository) LoginCode(ctx context.Context, phone string) (codeHash string, expiresAt time.Time, attempts int, err error) {
	err = r.db.QueryRowContext(ctx,
		`SELECT code_hash, expires_at, attempts FROM login_codes WHERE phone_norm = ?`, phone).
		Scan(&codeHash, &expiresAt, &attempts)
	return codeHash, expiresAt, attempts, err
}

// AddLoginAttempt counts one wrong attempt.
func (r *Repository) AddLoginAttempt(ctx context.Context, phone string) error {
	_, err := r.db.ExecContext(ctx, `UPDATE login_codes SET attempts = attempts + 1 WHERE phone_norm = ?`, phone)
	return err
}

// DeleteLoginCode removes the code for the phone.
func (r *Repository) DeleteLoginCode(ctx context.Context, phone string) error {
	_, err := r.db.ExecContext(ctx, `DELETE FROM login_codes WHERE phone_norm = ?`, phone)
	return err
}

// InsertSession stores a new parent session and removes expired ones.
func (r *Repository) InsertSession(ctx context.Context, tokenHash string, parentID int64, expiresAt, now time.Time) error {
	if _, err := r.db.ExecContext(ctx, `DELETE FROM parent_sessions WHERE expires_at < ?`, now); err != nil {
		return err
	}
	_, err := r.db.ExecContext(ctx,
		`INSERT INTO parent_sessions (token_hash, parent_id, expires_at, created_at) VALUES (?, ?, ?, ?)`,
		tokenHash, parentID, expiresAt, now)
	return err
}

// ParentBySession returns the parent for a valid session, or sql.ErrNoRows.
func (r *Repository) ParentBySession(ctx context.Context, tokenHash string, now time.Time) (Parent, error) {
	return scanParent(r.db.QueryRowContext(ctx,
		`SELECT p.id, p.full_name, p.phone_norm, COALESCE(p.email, ''), p.notify_channel, p.consent_at, p.created_at
		 FROM parent_sessions s JOIN parents p ON p.id = s.parent_id
		 WHERE s.token_hash = ? AND s.expires_at > ?`, tokenHash, now))
}

// DeleteSession removes a parent session.
func (r *Repository) DeleteSession(ctx context.Context, tokenHash string) error {
	_, err := r.db.ExecContext(ctx, `DELETE FROM parent_sessions WHERE token_hash = ?`, tokenHash)
	return err
}
