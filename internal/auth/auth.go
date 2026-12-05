// Package auth: prijava admina (mejl + lozinka), sesije i ograničenje pokušaja.
package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"net/mail"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"
)

// SessionTTL je koliko dugo admin ostaje prijavljen.
const SessionTTL = 14 * 24 * time.Hour

var (
	ErrBadCredentials = errors.New("pogrešan mejl ili lozinka")
	ErrWeakPassword   = errors.New("lozinka mora imati bar 10 znakova")
	ErrBadEmail       = errors.New("neispravan mejl")
)

// dummyHash se koristi kad mejl ne postoji, da odgovor traje isto (ne otkriva koji mejlovi postoje).
var dummyHash, _ = bcrypt.GenerateFromPassword([]byte("fit-klinci-dummy"), bcrypt.DefaultCost)

func normEmail(e string) string { return strings.ToLower(strings.TrimSpace(e)) }

// CreateOrUpdateAdmin pravi admina ili mu menja lozinku.
func CreateOrUpdateAdmin(ctx context.Context, db *sql.DB, email, password string) error {
	email = normEmail(email)
	if _, err := mail.ParseAddress(email); err != nil {
		return ErrBadEmail
	}
	if len([]rune(password)) < 10 {
		return ErrWeakPassword
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	_, err = db.ExecContext(ctx,
		`INSERT INTO admins (email, password_hash, created_at) VALUES (?, ?, ?)
		 ON CONFLICT (email) DO UPDATE SET password_hash = excluded.password_hash`,
		email, string(hash), time.Now().UTC())
	return err
}

// CountAdmins vraća broj admina.
func CountAdmins(ctx context.Context, db *sql.DB) (int, error) {
	var n int
	err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM admins`).Scan(&n)
	return n, err
}

// Authenticate proverava mejl i lozinku i vraća id admina.
func Authenticate(ctx context.Context, db *sql.DB, email, password string) (int64, error) {
	var id int64
	var hash string
	err := db.QueryRowContext(ctx, `SELECT id, password_hash FROM admins WHERE email = ?`, normEmail(email)).Scan(&id, &hash)
	if errors.Is(err, sql.ErrNoRows) {
		bcrypt.CompareHashAndPassword(dummyHash, []byte(password))
		return 0, ErrBadCredentials
	}
	if err != nil {
		return 0, err
	}
	if bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) != nil {
		return 0, ErrBadCredentials
	}
	return id, nil
}

func hashToken(tok string) string {
	h := sha256.Sum256([]byte(tok))
	return hex.EncodeToString(h[:])
}

// NewSession pravi sesiju i vraća token za kolačić. U bazi se čuva samo heš tokena.
func NewSession(ctx context.Context, db *sql.DB, adminID int64) (string, time.Time, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", time.Time{}, err
	}
	tok := base64.RawURLEncoding.EncodeToString(b)
	now := time.Now().UTC()
	exp := now.Add(SessionTTL)
	// usput obriši istekle sesije
	if _, err := db.ExecContext(ctx, `DELETE FROM admin_sessions WHERE expires_at < ?`, now); err != nil {
		return "", time.Time{}, err
	}
	_, err := db.ExecContext(ctx,
		`INSERT INTO admin_sessions (token_hash, admin_id, expires_at, created_at) VALUES (?, ?, ?, ?)`,
		hashToken(tok), adminID, exp, now)
	return tok, exp, err
}

// Admin je prijavljeni admin.
type Admin struct {
	ID    int64
	Email string
}

// Lookup vraća admina za token iz kolačića, ili grešku ako sesija ne važi.
func Lookup(ctx context.Context, db *sql.DB, tok string) (Admin, error) {
	var a Admin
	err := db.QueryRowContext(ctx,
		`SELECT a.id, a.email FROM admin_sessions s JOIN admins a ON a.id = s.admin_id
		 WHERE s.token_hash = ? AND s.expires_at > ?`, hashToken(tok), time.Now().UTC()).Scan(&a.ID, &a.Email)
	return a, err
}

// DeleteSession odjavljuje.
func DeleteSession(ctx context.Context, db *sql.DB, tok string) error {
	_, err := db.ExecContext(ctx, `DELETE FROM admin_sessions WHERE token_hash = ?`, hashToken(tok))
	return err
}

// Limiter ograničava broj pokušaja po ključu (npr. IP adresi) u vremenskom prozoru.
type Limiter struct {
	mu     sync.Mutex
	max    int
	window time.Duration
	hits   map[string][]time.Time
}

func NewLimiter(max int, window time.Duration) *Limiter {
	return &Limiter{max: max, window: window, hits: map[string][]time.Time{}}
}

// Allow beleži pokušaj i kaže da li je dozvoljen.
func (l *Limiter) Allow(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	cut := now.Add(-l.window)
	h := l.hits[key][:0]
	for _, t := range l.hits[key] {
		if t.After(cut) {
			h = append(h, t)
		}
	}
	if len(h) >= l.max {
		l.hits[key] = h
		return false
	}
	l.hits[key] = append(h, now)
	return true
}
