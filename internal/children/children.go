package children

import (
	"errors"
	"strings"
	"time"

	"github.com/tanovicm/fit-klinci/internal/apperr"
	"github.com/tanovicm/fit-klinci/internal/text"
)

// Child is a kid enrolled by a parent.
type Child struct {
	ID        int64
	ParentID  int64
	FullName  string
	BirthYear int
	Active    bool
	CreatedAt time.Time
}

// FirstName returns only the first name. Parents see their child without the surname (spec 3.6).
func (c Child) FirstName() string {
	if f := strings.Fields(c.FullName); len(f) > 0 {
		return f[0]
	}
	return c.FullName
}

// Validate checks a new child's data. now is used to check the birth year.
func Validate(fullName string, birthYear int, now time.Time) error {
	var errs []error
	if len(strings.Fields(fullName)) < 2 {
		errs = append(errs, apperr.New(text.ChildNameRequired))
	}
	if y := now.Year(); birthYear < y-18 || birthYear > y-2 {
		errs = append(errs, apperr.New(text.ChildBirthYearInvalid))
	}
	return errors.Join(errs...)
}
