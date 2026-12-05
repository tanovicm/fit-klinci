package packages

import (
	"fmt"
	"slices"
	"time"

	"github.com/tanovicm/fit-klinci/internal/apperr"
	"github.com/tanovicm/fit-klinci/internal/schedule"
	"github.com/tanovicm/fit-klinci/internal/settings"
	"github.com/tanovicm/fit-klinci/internal/text"
)

// Package statuses.
const (
	StatusPending   = "pending"
	StatusPaid      = "paid"
	StatusCancelled = "cancelled"
)

// Sizes are the package sizes a parent can buy (spec 3.1).
var Sizes = []int{4, 8, 12, 16, 20}

// Package is a monthly package of sessions for one child.
type Package struct {
	ID              int64
	ChildID         int64
	Month           time.Time // first day of the month, stored as midnight UTC
	Size            int
	PricePerSession int
	Amount          int
	Status          string
	PaidAt          *time.Time
	ValidUntil      time.Time // UTC
	CreatedAt       time.Time
	Used            int // sessions already booked from this package
}

// Remaining returns how many sessions are left in the package.
func (p Package) Remaining() int { return p.Size - p.Used }

// Usable reports whether sessions from this package can be used at time now.
func (p Package) Usable(now time.Time) bool {
	return p.Status == StatusPaid && !now.After(p.ValidUntil) && p.Remaining() > 0
}

// MonthKey returns the first day of t's month (Belgrade time), stored as midnight UTC.
func MonthKey(t time.Time) time.Time {
	l := t.In(schedule.Loc)
	return time.Date(l.Year(), l.Month(), 1, 0, 0, 0, 0, time.UTC)
}

// MonthOptions returns the months a parent can buy a package for: the current and the next month.
func MonthOptions(now time.Time) []time.Time {
	cur := MonthKey(now)
	return []time.Time{cur, cur.AddDate(0, 1, 0)}
}

// ValidUntil returns when a package for month expires: validDay of the next month at 23:59:59 Belgrade time.
func ValidUntil(month time.Time, validDay int) time.Time {
	next := month.AddDate(0, 1, 0)
	return time.Date(next.Year(), next.Month(), validDay, 23, 59, 59, 0, schedule.Loc).UTC()
}

// NewOrder checks the order and builds a pending package. month is any day in the wanted month.
func NewOrder(childID int64, month time.Time, size int, st settings.Settings, now time.Time) (Package, error) {
	if !slices.Contains(Sizes, size) {
		return Package{}, apperr.New(text.PackageSizeInvalid)
	}
	m := MonthKey(month)
	if !slices.ContainsFunc(MonthOptions(now), m.Equal) {
		return Package{}, apperr.New(text.PackageMonthInvalid)
	}
	return Package{
		ChildID:         childID,
		Month:           m,
		Size:            size,
		PricePerSession: st.PricePerSession,
		Amount:          size * st.PricePerSession,
		Status:          StatusPending,
		ValidUntil:      ValidUntil(m, st.ValidDay),
		CreatedAt:       now.UTC(),
	}, nil
}

// PaymentReference is the "poziv na broj" the parent writes on the payment slip.
func PaymentReference(p Package) string { return fmt.Sprintf("%d", p.ID) }

// OrderMessage is the notification sent to the parent after ordering: amount and payment details.
func OrderMessage(p Package, childFirstName string, st settings.Settings) (subject, body string) {
	subject = text.OrderSubject
	body = fmt.Sprintf(text.OrderBody, childFirstName, p.Size, text.MonthLabel(p.Month),
		text.RSD(p.Amount), st.PaymentDetails, PaymentReference(p))
	return subject, body
}

// PaidMessage is the notification sent to the parent when an admin confirms the payment.
func PaidMessage(p Package, childFirstName string) (subject, body string) {
	subject = text.PaidSubject
	body = fmt.Sprintf(text.PaidBody, childFirstName, p.Size, text.DateLabel(p.ValidUntil.In(schedule.Loc)))
	return subject, body
}

// PickFIFO chooses the package a session on sessionStart is taken from (spec 6.1):
// a paid package for that month or earlier, still valid on that day, with sessions left.
// The oldest month wins, then the oldest order. It returns false if there is none.
func PickFIFO(pkgs []Package, sessionStart time.Time) (Package, bool) {
	month := MonthKey(sessionStart)
	var best Package
	found := false
	for _, p := range pkgs {
		if p.Status != StatusPaid || p.Month.After(month) || sessionStart.After(p.ValidUntil) || p.Remaining() <= 0 {
			continue
		}
		if !found || p.Month.Before(best.Month) || (p.Month.Equal(best.Month) && p.CreatedAt.Before(best.CreatedAt)) {
			best, found = p, true
		}
	}
	return best, found
}
