package packages

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/tanovicm/fit-klinci/internal/apperr"
	"github.com/tanovicm/fit-klinci/internal/children"
	"github.com/tanovicm/fit-klinci/internal/notify"
	"github.com/tanovicm/fit-klinci/internal/settings"
	"github.com/tanovicm/fit-klinci/internal/store"
	"github.com/tanovicm/fit-klinci/internal/text"
)

// ErrNotPending means the package does not exist or is not waiting for payment.
var ErrNotPending = apperr.New(text.PackageNotPending)

// ErrNotFound means the package does not exist or belongs to another parent.
var ErrNotFound = apperr.New(text.PackageNotFound)

// repeatWindow: ordering the same package again within this time is treated as an
// accidental repeat (double click, page refresh) and returns the first order instead.
const repeatWindow = 2 * time.Minute

// Service holds the rules for ordering and paying packages.
type Service struct {
	db       *sql.DB
	repo     *Repository
	settings *settings.Service
	now      func() time.Time
}

// NewService creates the packages service.
func NewService(db *sql.DB, st *settings.Service) *Service {
	return &Service{db: db, repo: NewRepository(db), settings: st, now: time.Now}
}

// Order creates a pending package for a parent's child and queues the payment details for the parent.
func (s *Service) Order(ctx context.Context, parentID, childID int64, month time.Time, size int) (Package, error) {
	st, err := s.settings.Load(ctx)
	if err != nil {
		return Package{}, err
	}
	var p Package
	err = store.InTx(ctx, s.db, func(tx *sql.Tx) error {
		child, err := children.NewRepository(tx).GetForParent(ctx, childID, parentID)
		if errors.Is(err, sql.ErrNoRows) {
			return apperr.New(text.ChildNotFound)
		}
		if err != nil {
			return err
		}
		p, err = PlaceOrder(ctx, tx, child.ID, child.FirstName(), month, size, st, s.now())
		return err
	})
	return p, err
}

// PlaceOrder stores a pending package and queues the payment details for the parent, inside tx.
// It is shared by Order and by enrollment (which creates the parent and child in the same transaction).
func PlaceOrder(ctx context.Context, tx *sql.Tx, childID int64, childFirstName string, month time.Time, size int, st settings.Settings, now time.Time) (Package, error) {
	p, err := NewOrder(childID, month, size, st, now)
	if err != nil {
		return Package{}, err
	}
	repo := NewRepository(tx)
	// The same order a moment ago is a double click or a page refresh, not a second purchase.
	if id, found, err := repo.FindRecent(ctx, childID, p.Month, p.Size, now.UTC().Add(-repeatWindow)); err != nil {
		return Package{}, err
	} else if found {
		existing, err := repo.GetWithContact(ctx, id)
		return existing.Package, err
	}
	if p.ID, err = repo.Insert(ctx, p); err != nil {
		return Package{}, err
	}
	full, err := repo.GetWithContact(ctx, p.ID)
	if err != nil {
		return Package{}, err
	}
	subject, body := OrderMessage(p, childFirstName, st)
	msg := notify.Message{To: Recipient(full.Contact), Subject: subject, Body: body}
	if err := notify.Enqueue(ctx, tx, msg, st.NotifyParents); err != nil {
		return Package{}, err
	}
	if err := notify.EnqueueAdmin(ctx, tx, st.AdminEmail, text.OrderAdminSubject,
		fmt.Sprintf(text.OrderAdminBody, full.ChildName, p.Size, text.MonthLabel(p.Month), text.RSD(p.Amount),
			full.ParentName, text.Phone(full.Phone))); err != nil {
		return Package{}, err
	}
	return p, store.Audit(ctx, tx, "parent:"+full.Phone, "package_order", "package", p.ID,
		map[string]any{"size": p.Size, "month": p.Month.Format("2006-01"), "amount": p.Amount})
}

// MarkPaid confirms a payment (admin) and queues a confirmation for the parent.
func (s *Service) MarkPaid(ctx context.Context, id int64, actor string) error {
	st, err := s.settings.Load(ctx)
	if err != nil {
		return err
	}
	return store.InTx(ctx, s.db, func(tx *sql.Tx) error {
		repo := NewRepository(tx)
		ok, err := repo.MarkPaid(ctx, id, s.now().UTC())
		if err != nil {
			return err
		}
		if !ok {
			return ErrNotPending
		}
		full, err := repo.GetWithContact(ctx, id)
		if err != nil {
			return err
		}
		child := children.Child{FullName: full.ChildName}
		subject, body := PaidMessage(full.Package, child.FirstName())
		msg := notify.Message{To: Recipient(full.Contact), Subject: subject, Body: body}
		if err := notify.Enqueue(ctx, tx, msg, st.NotifyParents); err != nil {
			return err
		}
		return store.Audit(ctx, tx, actor, "package_paid", "package", id, nil)
	})
}

// GetForParent returns a package and the child's first name, only if the child belongs to the parent.
func (s *Service) GetForParent(ctx context.Context, parentID, id int64) (Package, string, error) {
	full, err := s.repo.GetWithContact(ctx, id)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && full.ParentID != parentID) {
		return Package{}, "", ErrNotFound
	}
	if err != nil {
		return Package{}, "", err
	}
	return full.Package, children.Child{FullName: full.ChildName}.FirstName(), nil
}

// Cancel cancels a package that is still waiting for payment. If parentID is not 0,
// the package must belong to that parent's child (a parent cancelling their own order).
func (s *Service) Cancel(ctx context.Context, id, parentID int64, actor string) error {
	return store.InTx(ctx, s.db, func(tx *sql.Tx) error {
		repo := NewRepository(tx)
		if parentID != 0 {
			full, err := repo.GetWithContact(ctx, id)
			if errors.Is(err, sql.ErrNoRows) || (err == nil && full.ParentID != parentID) {
				return ErrNotFound
			}
			if err != nil {
				return err
			}
		}
		ok, err := repo.Cancel(ctx, id)
		if err != nil {
			return err
		}
		if !ok {
			return ErrNotPending
		}
		return store.Audit(ctx, tx, actor, "package_cancel", "package", id, nil)
	})
}

// ListPending returns all packages waiting for payment.
func (s *Service) ListPending(ctx context.Context) ([]Pending, error) {
	return s.repo.ListPending(ctx)
}

// ListByChild returns a child's packages, newest first.
func (s *Service) ListByChild(ctx context.Context, childID int64) ([]Package, error) {
	return s.repo.ListByChild(ctx, childID)
}

// Balance returns how many paid, still valid sessions a child has left (spec 6.4).
func Balance(pkgs []Package, now time.Time) int {
	n := 0
	for _, p := range pkgs {
		if p.Usable(now) {
			n += p.Remaining()
		}
	}
	return n
}

// Recipient returns where messages for the parent go.
func Recipient(c Contact) notify.Recipient {
	return notify.RecipientFor(c.ParentID, c.NotifyChannel, c.Email, c.Phone)
}

// MonthReport is the coach's overview of one month: who paid, who is waiting, who has nothing.
type MonthReport struct {
	Month        time.Time
	Paid         []Pending
	Waiting      []Pending
	Unpaid       []Contact // active children without a paid package for the month
	PaidTotal    int
	WaitingTotal int
}

// Report builds the overview for the month containing month.
func (s *Service) Report(ctx context.Context, month time.Time) (MonthReport, error) {
	m := MonthKey(month)
	r := MonthReport{Month: m}
	list, err := s.repo.ListByMonth(ctx, m)
	if err != nil {
		return r, err
	}
	for _, p := range list {
		if p.Status == StatusPaid {
			r.Paid = append(r.Paid, p)
			r.PaidTotal += p.Amount
		} else {
			r.Waiting = append(r.Waiting, p)
			r.WaitingTotal += p.Amount
		}
	}
	r.Unpaid, err = s.repo.Unpaid(ctx, m)
	return r, err
}
