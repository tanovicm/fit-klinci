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

// ByID returns a parent, or sql.ErrNoRows.
func (r *Repository) ByID(ctx context.Context, id int64) (Parent, error) {
	return scanParent(r.db.QueryRowContext(ctx, `SELECT `+parentCols+` FROM parents WHERE id = ?`, id))
}

// Update changes a parent's name and contact details.
func (r *Repository) Update(ctx context.Context, p Parent) error {
	var email any
	if p.Email != "" {
		email = p.Email
	}
	_, err := r.db.ExecContext(ctx,
		`UPDATE parents SET full_name = ?, phone_norm = ?, email = ?, notify_channel = ? WHERE id = ?`,
		p.FullName, p.Phone, email, p.NotifyChannel, p.ID)
	return err
}

// Delete removes a parent with everything about them: children, packages, bookings,
// login sessions and codes, queued and sent messages, and trials booked with their phone.
// The audit log keeps only ids, with the phone replaced (right to erasure, spec 3.6).
func (r *Repository) Delete(ctx context.Context, p Parent) error {
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{`DELETE FROM bookings WHERE child_id IN (SELECT id FROM children WHERE parent_id = ?)`, []any{p.ID}},
		{`DELETE FROM packages WHERE child_id IN (SELECT id FROM children WHERE parent_id = ?)`, []any{p.ID}},
		{`DELETE FROM children WHERE parent_id = ?`, []any{p.ID}},
		{`DELETE FROM notifications WHERE parent_id = ? OR to_addr = ? OR (to_addr = ? AND ? <> '')`, []any{p.ID, p.Phone, p.Email, p.Email}},
		{`DELETE FROM login_codes WHERE phone_norm = ?`, []any{p.Phone}},
		{`DELETE FROM trial_bookings WHERE phone = ?`, []any{p.Phone}},
		{`UPDATE audit_log SET actor = 'parent:deleted' WHERE actor IN (?, ?)`, []any{"parent:" + p.Phone, "trial:" + p.Phone}},
		{`DELETE FROM parents WHERE id = ?`, []any{p.ID}},
	} {
		if _, err := r.db.ExecContext(ctx, q.sql, q.args...); err != nil {
			return err
		}
	}
	return nil
}

// Member is a child with its parent and session balance, for the coach's list.
type Member struct {
	ChildID    int64
	ChildName  string
	BirthYear  int
	Active     bool
	ParentID   int64
	ParentName string
	Phone      string
	Email      string
	Balance    int // remaining sessions in paid, valid packages
	Pending    int // packages waiting for payment
}

// Members returns all children with their parents, by child name.
func (r *Repository) Members(ctx context.Context, now time.Time) ([]Member, error) {
	rows, err := r.db.QueryContext(ctx,
		`SELECT c.id, c.full_name, c.birth_year, c.active, p.id, p.full_name, p.phone_norm, COALESCE(p.email, ''),
		   COALESCE((SELECT SUM(k.size - (SELECT COUNT(*) FROM bookings b WHERE b.package_id = k.id AND b.status <> 'cancelled'))
		             FROM packages k WHERE k.child_id = c.id AND k.status = 'paid' AND k.valid_until >= ?), 0),
		   (SELECT COUNT(*) FROM packages k WHERE k.child_id = c.id AND k.status = 'pending')
		 FROM children c JOIN parents p ON p.id = c.parent_id
		 ORDER BY c.full_name, c.id`, now)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Member
	for rows.Next() {
		var m Member
		if err := rows.Scan(&m.ChildID, &m.ChildName, &m.BirthYear, &m.Active, &m.ParentID, &m.ParentName,
			&m.Phone, &m.Email, &m.Balance, &m.Pending); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}
