package bookings

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/tanovicm/fit-klinci/internal/apperr"
	"github.com/tanovicm/fit-klinci/internal/children"
	"github.com/tanovicm/fit-klinci/internal/notify"
	"github.com/tanovicm/fit-klinci/internal/packages"
	"github.com/tanovicm/fit-klinci/internal/schedule"
	"github.com/tanovicm/fit-klinci/internal/settings"
	"github.com/tanovicm/fit-klinci/internal/store"
	"github.com/tanovicm/fit-klinci/internal/text"
)

var (
	// ErrNotFound means the booking does not exist or belongs to another parent.
	ErrNotFound = apperr.New(text.BookingNotFound)
	// ErrTooLate means the booking can no longer be cancelled.
	ErrTooLate = apperr.New(text.BookingCancelTooLate)
	// ErrNotStarted means attendance cannot be marked before the session starts.
	ErrNotStarted = apperr.New(text.AttendanceTooEarly)
)

// Service holds the booking rules.
type Service struct {
	db       *sql.DB
	repo     *Repository
	schedule *schedule.Service
	settings *settings.Service
	now      func() time.Time
}

// NewService creates the bookings service.
func NewService(db *sql.DB, sched *schedule.Service, st *settings.Service) *Service {
	return &Service{db: db, repo: NewRepository(db), schedule: sched, settings: st, now: time.Now}
}

// Week is one week of sessions with who is booked.
type Week struct {
	Start  time.Time // Monday 00:00 Belgrade
	Window schedule.Window
	Open   bool // booking for this week has opened
	Slots  []Slot
}

// BookingWeek returns the week parents can book now: next week after Sunday's
// opening time, otherwise the current week (spec 3.4, and booking stays open
// after Monday 10:00 while there are free spots).
func (s *Service) BookingWeek(ctx context.Context) (Week, error) {
	st, err := s.settings.Load(ctx)
	if err != nil {
		return Week{}, err
	}
	ws, err := schedule.DueWeek(s.now(), st)
	if err != nil {
		return Week{}, err
	}
	return s.Week(ctx, ws)
}

// Week returns the sessions of the week containing weekStart with their bookings.
func (s *Service) Week(ctx context.Context, weekStart time.Time) (Week, error) {
	ws := schedule.WeekStart(weekStart)
	w := Week{Start: ws}
	opens, ok, err := s.repo.WindowOpensAt(ctx, ws)
	if err != nil {
		return Week{}, err
	}
	w.Open = ok && !s.now().Before(opens)

	sessions, err := s.schedule.ListWeek(ctx, ws)
	if err != nil {
		return Week{}, err
	}
	from, to := ws.UTC(), ws.AddDate(0, 0, 7).UTC()
	kids, err := s.repo.KidsInRange(ctx, from, to)
	if err != nil {
		return Week{}, err
	}
	trials, err := s.repo.TrialsInRange(ctx, from, to)
	if err != nil {
		return Week{}, err
	}
	for _, sess := range sessions {
		w.Slots = append(w.Slots, Slot{Session: sess, Kids: kids[sess.ID], Trials: trials[sess.ID]})
	}
	return w, nil
}

// Book books a parent's child into the given sessions, one by one, and returns the
// result for each session. A failure for one session does not stop the others.
func (s *Service) Book(ctx context.Context, parentID, childID int64, sessionIDs []int64) ([]Result, error) {
	if _, err := children.NewRepository(s.db).GetForParent(ctx, childID, parentID); errors.Is(err, sql.ErrNoRows) {
		return nil, apperr.New(text.ChildNotFound)
	} else if err != nil {
		return nil, err
	}
	results := make([]Result, 0, len(sessionIDs))
	for _, id := range sessionIDs {
		reason, err := s.bookOne(ctx, childID, id, false)
		if err != nil {
			return results, err
		}
		results = append(results, Result{SessionID: id, Reason: reason})
	}
	return results, s.notifyBooked(ctx, childID, results)
}

// notifyBooked sends the parent one message with the result for each session and the
// new balance, with a warning when 1 or 0 sessions are left (spec 3.7).
func (s *Service) notifyBooked(ctx context.Context, childID int64, results []Result) error {
	if len(results) == 0 {
		return nil
	}
	st, err := s.settings.Load(ctx)
	if err != nil {
		return err
	}
	prepo := packages.NewRepository(s.db)
	c, err := prepo.ChildContact(ctx, childID)
	if err != nil {
		return err
	}
	balance, err := s.balance(ctx, childID)
	if err != nil {
		return err
	}
	brepo := NewRepository(s.db)
	lines := []string{fmt.Sprintf(text.BookingIntro, children.Child{FullName: c.ChildName}.FirstName())}
	for _, r := range results {
		sess, err := brepo.Session(ctx, r.SessionID)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return err
		}
		label := text.BookingBooked
		if r.Reason != ReasonOK {
			label = text.BookingReasons[r.Reason]
		}
		lines = append(lines, fmt.Sprintf(text.BookingLine, text.When(sess.StartsAt.In(schedule.Loc)), label))
	}
	lines = append(lines, fmt.Sprintf(text.BookingBalance, balance))
	if w := BalanceWarning(balance); w != "" {
		lines = append(lines, w)
	}
	return notify.Enqueue(ctx, s.db, notify.Message{To: packages.Recipient(c), Subject: text.BookingSubject,
		Body: strings.Join(lines, "\n")}, st.NotifyParents)
}

// BalanceWarning returns the low-balance warning for 1 or 0 sessions left, or "".
func BalanceWarning(balance int) string {
	switch balance {
	case 0:
		return text.BalanceNoneLeft
	case 1:
		return text.BalanceOneLeft
	}
	return ""
}

func (s *Service) balance(ctx context.Context, childID int64) (int, error) {
	pkgs, err := packages.NewRepository(s.db).ListByChild(ctx, childID)
	if err != nil {
		return 0, err
	}
	return packages.Balance(pkgs, s.now()), nil
}

// bookOne books one session in its own transaction (spec 6.1). The database allows
// a single connection, so two parents can never take the same last spot.
// For the coach (byCoach) the booking window and the start time are not checked,
// so a kid can also be added on the spot or after the session.
func (s *Service) bookOne(ctx context.Context, childID, sessionID int64, byCoach bool) (reason string, err error) {
	now := s.now().UTC()
	err = store.InTx(ctx, s.db, func(tx *sql.Tx) error {
		repo := NewRepository(tx)
		sess, err := repo.Session(ctx, sessionID)
		if errors.Is(err, sql.ErrNoRows) {
			reason = ReasonNotFound
			return nil
		}
		if err != nil {
			return err
		}
		if sess.Status != schedule.StatusOpen {
			reason = ReasonCancelled
			return nil
		}
		if !byCoach {
			if !now.Before(sess.StartsAt) {
				reason = ReasonPast
				return nil
			}
			opens, ok, err := repo.WindowOpensAt(ctx, schedule.WeekStart(sess.StartsAt))
			if err != nil {
				return err
			}
			if !ok || now.Before(opens) {
				reason = ReasonNotOpen
				return nil
			}
		}
		if booked, err := repo.IsBooked(ctx, childID, sessionID); err != nil {
			return err
		} else if booked {
			reason = ReasonAlready
			return nil
		}
		regular, trials, err := repo.Counts(ctx, sessionID)
		if err != nil {
			return err
		}
		slot := Slot{Session: sess, Kids: make([]Kid, regular), Trials: trials}
		if slot.FreeRegular() <= 0 {
			reason = ReasonFull
			return nil
		}
		pkgs, err := packages.NewRepository(tx).ListByChild(ctx, childID)
		if err != nil {
			return err
		}
		pkg, ok := packages.PickFIFO(pkgs, sess.StartsAt)
		if !ok {
			reason = ReasonNoPackage
			return nil
		}
		id, err := repo.Insert(ctx, childID, sessionID, pkg.ID, now)
		if err != nil {
			return err
		}
		reason = ReasonOK
		actor := "child:" + itoa(childID)
		if byCoach {
			actor = "coach"
		}
		return store.Audit(ctx, tx, actor, "booking_create", "booking", id,
			map[string]any{"session_id": sessionID, "package_id": pkg.ID})
	})
	return reason, err
}

// Cancel cancels a parent's booking. It is allowed until midnight before the session day,
// and the session goes back to the package automatically (spec 6.3).
func (s *Service) Cancel(ctx context.Context, parentID, bookingID int64) error {
	now := s.now().UTC()
	// Load settings before the transaction: the database has a single connection.
	st, err := s.settings.Load(ctx)
	if err != nil {
		return err
	}
	return store.InTx(ctx, s.db, func(tx *sql.Tx) error {
		repo := NewRepository(tx)
		b, err := repo.Get(ctx, bookingID)
		if errors.Is(err, sql.ErrNoRows) || (err == nil && (b.ParentID != parentID || b.Status != StatusBooked)) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if !CanCancel(b.StartsAt, now) {
			return ErrTooLate
		}
		if _, err := repo.Cancel(ctx, bookingID, now); err != nil {
			return err
		}
		if err := store.Audit(ctx, tx, "parent:"+itoa(parentID), "booking_cancel", "booking", bookingID, nil); err != nil {
			return err
		}
		return s.notifyCancelled(ctx, tx, b, st)
	})
}

// notifyCancelled confirms a cancellation to the parent and tells the coach.
func (s *Service) notifyCancelled(ctx context.Context, tx *sql.Tx, b Owned, st settings.Settings) error {
	prepo := packages.NewRepository(tx)
	c, err := prepo.ChildContact(ctx, b.ChildID)
	if err != nil {
		return err
	}
	pkgs, err := prepo.ListByChild(ctx, b.ChildID)
	if err != nil {
		return err
	}
	when := text.When(b.StartsAt.In(schedule.Loc))
	body := fmt.Sprintf(text.CancelBody, children.Child{FullName: c.ChildName}.FirstName(), when,
		packages.Balance(pkgs, s.now()))
	if err := notify.Enqueue(ctx, tx, notify.Message{To: packages.Recipient(c), Subject: text.CancelSubject,
		Body: body}, st.NotifyParents); err != nil {
		return err
	}
	return notify.EnqueueAdmin(ctx, tx, st.AdminEmail, text.CancelAdminSubject,
		fmt.Sprintf(text.CancelAdminBody, c.ChildName, when))
}

// Upcoming returns a child's future bookings.
func (s *Service) Upcoming(ctx context.Context, childID int64) ([]Upcoming, error) {
	return s.repo.UpcomingForChild(ctx, childID, s.now().UTC())
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

// AdminBook books a child into a session for the coach. Capacity and the package are
// checked as for parents, but not the booking window or the start time. The parent
// gets the usual message. It returns the reason code (ReasonOK on success).
func (s *Service) AdminBook(ctx context.Context, childID, sessionID int64) (string, error) {
	reason, err := s.bookOne(ctx, childID, sessionID, true)
	if err != nil {
		return "", err
	}
	if reason == ReasonOK {
		err = s.notifyBooked(ctx, childID, []Result{{SessionID: sessionID, Reason: reason}})
	}
	return reason, err
}

// AdminCancel removes a child from a session for the coach, at any time. The session
// goes back to the package and the parent gets the cancellation message.
func (s *Service) AdminCancel(ctx context.Context, bookingID int64, actor string) error {
	st, err := s.settings.Load(ctx)
	if err != nil {
		return err
	}
	return store.InTx(ctx, s.db, func(tx *sql.Tx) error {
		repo := NewRepository(tx)
		b, err := repo.Get(ctx, bookingID)
		if errors.Is(err, sql.ErrNoRows) || (err == nil && b.Status == StatusCancelled) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if _, err := repo.Cancel(ctx, bookingID, s.now().UTC()); err != nil {
			return err
		}
		if err := store.Audit(ctx, tx, actor, "booking_cancel", "booking", bookingID, nil); err != nil {
			return err
		}
		st.AdminEmail = "" // the coach did it, no notice for the coach
		return s.notifyCancelled(ctx, tx, b, st)
	})
}

// SetAttendance marks whether a booked child came: StatusAttended, StatusNoShow, or
// StatusBooked to clear it. Only for sessions that have started. A no-show still uses
// the session from the package (spec 13.3 answer).
func (s *Service) SetAttendance(ctx context.Context, bookingID int64, status, actor string) error {
	if status != StatusAttended && status != StatusNoShow && status != StatusBooked {
		return ErrNotFound
	}
	return store.InTx(ctx, s.db, func(tx *sql.Tx) error {
		repo := NewRepository(tx)
		b, err := repo.Get(ctx, bookingID)
		if errors.Is(err, sql.ErrNoRows) || (err == nil && b.Status == StatusCancelled) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if s.now().Before(b.StartsAt) {
			return ErrNotStarted
		}
		if err := repo.SetStatus(ctx, bookingID, status); err != nil {
			return err
		}
		return store.Audit(ctx, tx, actor, "booking_attendance", "booking", bookingID, map[string]any{"status": status})
	})
}
