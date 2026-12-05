package trials

import (
	"errors"
	"net/mail"
	"strings"
	"time"

	"github.com/tanovicm/fit-klinci/internal/apperr"
	"github.com/tanovicm/fit-klinci/internal/children"
	"github.com/tanovicm/fit-klinci/internal/parents"
	"github.com/tanovicm/fit-klinci/internal/text"
)

// Trial is one trial booking.
type Trial struct {
	ID         int64
	SessionID  int64
	StartsAt   time.Time
	EndsAt     time.Time
	ChildName  string
	BirthYear  int
	ParentName string
	Phone      string // normalized
	Email      string
	Attended   bool
	Enrolled   bool
	CreatedAt  time.Time
}

// Request is the data from the public trial form.
type Request struct {
	ChildName  string
	BirthYear  int
	ParentName string
	Phone      string // as typed; normalized by Validate
	Email      string
	SessionID  int64
	Consent    bool
}

// Validate checks the form and normalizes names, phone and email.
func (q *Request) Validate(now time.Time) error {
	var errs []error
	q.ParentName = strings.Join(strings.Fields(q.ParentName), " ")
	q.ChildName = strings.Join(strings.Fields(q.ChildName), " ")
	q.Email = strings.ToLower(strings.TrimSpace(q.Email))
	if err := children.Validate(q.ChildName, q.BirthYear, now); err != nil {
		errs = append(errs, err)
	}
	if len(strings.Fields(q.ParentName)) < 2 {
		errs = append(errs, apperr.New(text.ParentNameRequired))
	}
	if q.Phone = parents.NormalizePhone(q.Phone); q.Phone == "" {
		errs = append(errs, apperr.New(text.PhoneInvalid))
	}
	if q.Email != "" {
		if _, err := mail.ParseAddress(q.Email); err != nil {
			errs = append(errs, apperr.New(text.BadEmail))
		}
	}
	if q.SessionID == 0 {
		errs = append(errs, apperr.New(text.TrialChooseSession))
	}
	if !q.Consent {
		errs = append(errs, apperr.New(text.ConsentRequired))
	}
	return errors.Join(errs...)
}

// Option is a session a trial can be booked into.
type Option struct {
	SessionID int64
	StartsAt  time.Time
	EndsAt    time.Time
	Free      int    // free trial spots
	Years     string // birth years of kids already booked, e.g. "2018–2019"
}

// Stats sums up trials for the coach (conversion tracking).
type Stats struct {
	Total, Attended, Enrolled int
}

// StatsOf counts trials that already happened.
func StatsOf(list []Trial, now time.Time) Stats {
	var s Stats
	for _, t := range list {
		if t.StartsAt.After(now) {
			continue
		}
		s.Total++
		if t.Attended {
			s.Attended++
		}
		if t.Enrolled {
			s.Enrolled++
		}
	}
	return s
}
