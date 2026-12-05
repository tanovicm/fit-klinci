// Package auth handles admin login (email + password), sessions and rate limiting.
//
// Layers: Service (this file) holds the rules, Repository (repository.go) runs the SQL,
// and the HTTP handlers live in internal/web.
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
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/tanovicm/fit-klinci/internal/store"
	"github.com/tanovicm/fit-klinci/internal/text"
)

// SessionTTL is how long an admin stays logged in.
const SessionTTL = 14 * 24 * time.Hour

var (
	ErrBadCredentials = errors.New(text.BadCredentials)
	ErrWeakPassword   = errors.New(text.WeakPassword)
	ErrBadEmail       = errors.New(text.BadEmail)
	// ErrNoSession means the session token is unknown or expired.
	ErrNoSession = errors.New("no valid session")
)

// dummyHash is used when the email does not exist, so the response takes the same time
// (it does not reveal which emails exist).
var dummyHash, _ = bcrypt.GenerateFromPassword([]byte("fit-klinci-dummy"), bcrypt.DefaultCost)

// Admin is a logged-in admin.
type Admin struct {
	ID    int64
	Email string
}

// Service holds the admin login rules.
type Service struct {
	db   *sql.DB
	repo *Repository
}

// NewService creates the auth service.
func NewService(db *sql.DB) *Service {
	return &Service{db: db, repo: NewRepository(db)}
}

func normEmail(e string) string { return strings.ToLower(strings.TrimSpace(e)) }

func hashToken(tok string) string {
	h := sha256.Sum256([]byte(tok))
	return hex.EncodeToString(h[:])
}

// CreateOrUpdateAdmin creates an admin or changes their password.
func (s *Service) CreateOrUpdateAdmin(ctx context.Context, email, password string) error {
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
	return s.repo.UpsertAdmin(ctx, email, string(hash), time.Now().UTC())
}

// CountAdmins returns the number of admins.
func (s *Service) CountAdmins(ctx context.Context) (int, error) {
	return s.repo.CountAdmins(ctx)
}

// Login checks the email and password and starts a session.
// It returns the cookie token and when it expires.
func (s *Service) Login(ctx context.Context, email, password string) (token string, expires time.Time, err error) {
	email = normEmail(email)
	id, hash, err := s.repo.AdminByEmail(ctx, email)
	if errors.Is(err, sql.ErrNoRows) {
		bcrypt.CompareHashAndPassword(dummyHash, []byte(password))
		return "", time.Time{}, ErrBadCredentials
	}
	if err != nil {
		return "", time.Time{}, err
	}
	if bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) != nil {
		return "", time.Time{}, ErrBadCredentials
	}

	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", time.Time{}, err
	}
	token = base64.RawURLEncoding.EncodeToString(b)
	now := time.Now().UTC()
	expires = now.Add(SessionTTL)
	// Only the token hash is stored, so a leaked database cannot be used to log in.
	err = store.InTx(ctx, s.db, func(tx *sql.Tx) error {
		repo := NewRepository(tx)
		if err := repo.DeleteExpiredSessions(ctx, now); err != nil {
			return err
		}
		if err := repo.InsertSession(ctx, hashToken(token), id, expires, now); err != nil {
			return err
		}
		return store.Audit(ctx, tx, email, "login", "admin", id, nil)
	})
	return token, expires, err
}

// Lookup returns the admin for a cookie token, or ErrNoSession if the session is not valid.
func (s *Service) Lookup(ctx context.Context, token string) (Admin, error) {
	a, err := s.repo.AdminBySession(ctx, hashToken(token), time.Now().UTC())
	if errors.Is(err, sql.ErrNoRows) {
		return Admin{}, ErrNoSession
	}
	return a, err
}

// Logout ends a session.
func (s *Service) Logout(ctx context.Context, token string) error {
	return s.repo.DeleteSession(ctx, hashToken(token))
}
