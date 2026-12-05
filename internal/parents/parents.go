package parents

import (
	"errors"
	"net/mail"
	"strings"
	"time"
	"unicode"

	"github.com/tanovicm/fit-klinci/internal/apperr"
	"github.com/tanovicm/fit-klinci/internal/children"
	"github.com/tanovicm/fit-klinci/internal/notify"
	"github.com/tanovicm/fit-klinci/internal/text"
)

// Parent is a parent account.
type Parent struct {
	ID            int64
	FullName      string
	Phone         string // normalized, see NormalizePhone
	Email         string // empty if not given
	NotifyChannel string // notify.ChannelEmail or notify.ChannelSMS
	ConsentAt     time.Time
	CreatedAt     time.Time
}

// Recipient returns where notifications for this parent go.
func (p Parent) Recipient() notify.Recipient {
	return notify.RecipientFor(p.ID, p.NotifyChannel, p.Email, p.Phone)
}

// NormalizePhone keeps only digits and removes the country code or leading zero,
// so "+381 64 123 4567", "064/123-4567" and "0641234567" all become "641234567" (spec 5).
// It returns "" if the result does not look like a Serbian phone number.
func NormalizePhone(raw string) string {
	var b strings.Builder
	for _, r := range raw {
		if unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	d := b.String()
	for _, prefix := range []string{"00381", "381", "0"} {
		if strings.HasPrefix(d, prefix) {
			d = d[len(prefix):]
			break
		}
	}
	if len(d) < 8 || len(d) > 10 {
		return ""
	}
	return d
}

// DisplayPhone formats a normalized phone for showing, e.g. "064 1234567".
func DisplayPhone(norm string) string { return text.Phone(norm) }

// Contact is a parent's name and contact details from a form.
type Contact struct {
	FullName string
	Phone    string // as typed; normalized by Validate
	Email    string
	Channel  string
}

// Validate checks the details and normalizes the name, phone, email and channel.
func (c *Contact) Validate() error {
	var errs []error
	c.FullName = strings.Join(strings.Fields(c.FullName), " ")
	c.Email = strings.ToLower(strings.TrimSpace(c.Email))
	if len(strings.Fields(c.FullName)) < 2 {
		errs = append(errs, apperr.New(text.ParentNameRequired))
	}
	if c.Phone = NormalizePhone(c.Phone); c.Phone == "" {
		errs = append(errs, apperr.New(text.PhoneInvalid))
	}
	if c.Email != "" {
		if _, err := mail.ParseAddress(c.Email); err != nil {
			errs = append(errs, apperr.New(text.BadEmail))
		}
	}
	if c.Channel != notify.ChannelEmail {
		c.Channel = notify.ChannelSMS
	}
	if c.Channel == notify.ChannelEmail && c.Email == "" {
		errs = append(errs, apperr.New(text.EmailRequiredForChannel))
	}
	return errors.Join(errs...)
}

// Enrollment is the data from the first sign-up form (spec 4.2).
type Enrollment struct {
	ParentName string
	Phone      string // as typed; normalized by Validate
	Email      string
	Channel    string
	Consent    bool
	ChildName  string
	BirthYear  int
	Month      time.Time
	Size       int
}

// Validate checks the form and normalizes the phone, email and channel.
// Package month and size are checked when the package is created.
func (e *Enrollment) Validate(now time.Time) error {
	var errs []error
	e.ChildName = strings.Join(strings.Fields(e.ChildName), " ")
	c := Contact{FullName: e.ParentName, Phone: e.Phone, Email: e.Email, Channel: e.Channel}
	if err := c.Validate(); err != nil {
		errs = append(errs, err)
	}
	e.ParentName, e.Phone, e.Email, e.Channel = c.FullName, c.Phone, c.Email, c.Channel
	if !e.Consent {
		errs = append(errs, apperr.New(text.ConsentRequired))
	}
	if err := children.Validate(e.ChildName, e.BirthYear, now); err != nil {
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}
