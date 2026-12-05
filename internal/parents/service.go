package parents

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"math/big"
	"time"

	"github.com/tanovicm/fit-klinci/internal/apperr"
	"github.com/tanovicm/fit-klinci/internal/children"
	"github.com/tanovicm/fit-klinci/internal/notify"
	"github.com/tanovicm/fit-klinci/internal/packages"
	"github.com/tanovicm/fit-klinci/internal/settings"
	"github.com/tanovicm/fit-klinci/internal/store"
	"github.com/tanovicm/fit-klinci/internal/text"
)

// Login rules (spec 7.1).
const (
	CodeTTL        = 10 * time.Minute
	MaxCodeAttempt = 5
	SessionTTL     = 60 * 24 * time.Hour
)

var (
	ErrPhoneTaken = apperr.New(text.PhoneTaken)
	ErrBadCode    = apperr.New(text.LoginCodeInvalid)
	// ErrNoSession means the session token is unknown or expired.
	ErrNoSession = errors.New("no valid parent session")
)

// Service holds the rules for parent enrollment and login.
type Service struct {
	db       *sql.DB
	repo     *Repository
	settings *settings.Service
	now      func() time.Time

	// LogCodes writes login codes to the log. Only for local testing,
	// until SMS sending exists (turned on with FK_DEV=1).
	LogCodes bool
}

// NewService creates the parents service.
func NewService(db *sql.DB, st *settings.Service) *Service {
	return &Service{db: db, repo: NewRepository(db), settings: st, now: time.Now}
}

// Enroll handles the first sign-up form: it creates the parent, the child and the
// first package (waiting for payment) in one transaction.
func (s *Service) Enroll(ctx context.Context, e Enrollment) (packages.Package, error) {
	now := s.now()
	if err := e.Validate(now); err != nil {
		return packages.Package{}, err
	}
	st, err := s.settings.Load(ctx)
	if err != nil {
		return packages.Package{}, err
	}
	var pkg packages.Package
	err = store.InTx(ctx, s.db, func(tx *sql.Tx) error {
		repo := NewRepository(tx)
		if _, err := repo.ByPhone(ctx, e.Phone); err == nil {
			return ErrPhoneTaken
		} else if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		p := Parent{FullName: e.ParentName, Phone: e.Phone, Email: e.Email, NotifyChannel: e.Channel,
			ConsentAt: now.UTC(), CreatedAt: now.UTC()}
		id, err := repo.Insert(ctx, p)
		if err != nil {
			return err
		}
		childID, err := children.NewRepository(tx).Insert(ctx, id, e.ChildName, e.BirthYear, now.UTC())
		if err != nil {
			return err
		}
		if err := store.Audit(ctx, tx, "parent:"+e.Phone, "enroll", "parent", id, nil); err != nil {
			return err
		}
		child := children.Child{FullName: e.ChildName}
		pkg, err = packages.PlaceOrder(ctx, tx, childID, child.FirstName(), e.Month, e.Size, st, now)
		return err
	})
	return pkg, err
}

// AddChild adds another child to a logged-in parent.
func (s *Service) AddChild(ctx context.Context, parentID int64, fullName string, birthYear int) (int64, error) {
	now := s.now()
	if err := children.Validate(fullName, birthYear, now); err != nil {
		return 0, err
	}
	return children.NewRepository(s.db).Insert(ctx, parentID, fullName, birthYear, now.UTC())
}

// Children returns a parent's active children.
func (s *Service) Children(ctx context.Context, parentID int64) ([]children.Child, error) {
	return children.NewRepository(s.db).ListByParent(ctx, parentID)
}

func codeHash(phone, code string) string {
	h := sha256.Sum256([]byte(phone + ":" + code))
	return hex.EncodeToString(h[:])
}

// RequestCode sends a one-time login code to a known parent's phone (or email, if they chose email).
// For an unknown phone it does nothing and returns nil, so the page does not reveal which numbers exist.
func (s *Service) RequestCode(ctx context.Context, rawPhone string) error {
	phone := NormalizePhone(rawPhone)
	if phone == "" {
		return apperr.New(text.PhoneInvalid)
	}
	p, err := s.repo.ByPhone(ctx, phone)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	n, err := rand.Int(rand.Reader, big.NewInt(1_000_000))
	if err != nil {
		return err
	}
	code := fmt.Sprintf("%06d", n.Int64())
	now := s.now().UTC()
	err = store.InTx(ctx, s.db, func(tx *sql.Tx) error {
		if err := NewRepository(tx).SaveLoginCode(ctx, phone, codeHash(phone, code), now.Add(CodeTTL)); err != nil {
			return err
		}
		// The login code is always sent, even when parent notifications are switched off.
		msg := notify.Message{To: p.Recipient(), Subject: text.LoginCodeSubject, Body: fmt.Sprintf(text.LoginCodeBody, code)}
		return notify.Enqueue(ctx, tx, msg, true)
	})
	if err == nil && s.LogCodes {
		slog.Warn("DEV ONLY: parent login code", "phone", phone, "code", code)
	}
	return err
}

// VerifyCode checks the code and starts a parent session. It returns the cookie token and when it expires.
func (s *Service) VerifyCode(ctx context.Context, rawPhone, code string) (token string, expires time.Time, err error) {
	phone := NormalizePhone(rawPhone)
	now := s.now().UTC()
	hash, exp, attempts, err := s.repo.LoginCode(ctx, phone)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && (now.After(exp) || attempts >= MaxCodeAttempt)) {
		return "", time.Time{}, ErrBadCode
	}
	if err != nil {
		return "", time.Time{}, err
	}
	if subtle.ConstantTimeCompare([]byte(hash), []byte(codeHash(phone, code))) != 1 {
		if err := s.repo.AddLoginAttempt(ctx, phone); err != nil {
			return "", time.Time{}, err
		}
		return "", time.Time{}, ErrBadCode
	}
	p, err := s.repo.ByPhone(ctx, phone)
	if err != nil {
		return "", time.Time{}, err
	}
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", time.Time{}, err
	}
	token = base64.RawURLEncoding.EncodeToString(b)
	expires = now.Add(SessionTTL)
	err = store.InTx(ctx, s.db, func(tx *sql.Tx) error {
		repo := NewRepository(tx)
		if err := repo.DeleteLoginCode(ctx, phone); err != nil {
			return err
		}
		if err := repo.InsertSession(ctx, tokenHash(token), p.ID, expires, now); err != nil {
			return err
		}
		return store.Audit(ctx, tx, "parent:"+phone, "login", "parent", p.ID, nil)
	})
	return token, expires, err
}

func tokenHash(tok string) string {
	h := sha256.Sum256([]byte(tok))
	return hex.EncodeToString(h[:])
}

// Lookup returns the parent for a cookie token, or ErrNoSession.
func (s *Service) Lookup(ctx context.Context, token string) (Parent, error) {
	p, err := s.repo.ParentBySession(ctx, tokenHash(token), s.now().UTC())
	if errors.Is(err, sql.ErrNoRows) {
		return Parent{}, ErrNoSession
	}
	return p, err
}

// Logout ends a parent session.
func (s *Service) Logout(ctx context.Context, token string) error {
	return s.repo.DeleteSession(ctx, tokenHash(token))
}
