package bookings

import (
	"sort"
	"strconv"
	"time"

	"github.com/tanovicm/fit-klinci/internal/schedule"
)

// Booking statuses.
const (
	StatusBooked    = "booked"
	StatusCancelled = "cancelled"
	StatusAttended  = "attended"
	StatusNoShow    = "no_show"
)

// Reasons a booking can fail. The HTTP layer turns them into text for the parent.
const (
	ReasonOK        = "ok"
	ReasonNotFound  = "notfound"  // no such session
	ReasonCancelled = "cancelled" // the coach cancelled the session
	ReasonNotOpen   = "notopen"   // booking for that week has not opened yet
	ReasonPast      = "past"      // the session has already started
	ReasonAlready   = "already"   // the child is already booked
	ReasonFull      = "full"      // no free spots
	ReasonNoPackage = "nopackage" // no paid, valid sessions left
)

// Result is the outcome of booking one session.
type Result struct {
	SessionID int64
	Reason    string // ReasonOK on success
}

// Kid is a child booked into a session.
type Kid struct {
	BookingID int64
	ChildID   int64
	Name      string
	BirthYear int
	Status    string // StatusBooked, StatusAttended or StatusNoShow
}

// Slot is a session with who is booked into it.
type Slot struct {
	schedule.Session
	Kids   []Kid
	Trials int // trial bookings in this session
}

// FreeRegular returns the free spots for kids with a package (spec 6.2):
// min(cap_regular − regular, cap_total − (regular + trial)).
func (s Slot) FreeRegular() int {
	free := min(s.CapRegular-len(s.Kids), s.CapTotal-(len(s.Kids)+s.Trials))
	return max(free, 0)
}

// FreeTrial returns the free spots for trial kids (spec 3.3): cap_total − (regular + trial).
func (s Slot) FreeTrial() int {
	return max(s.CapTotal-(len(s.Kids)+s.Trials), 0)
}

// Has reports whether the child is booked into this session.
func (s Slot) Has(childID int64) (bookingID int64, ok bool) {
	for _, k := range s.Kids {
		if k.ChildID == childID {
			return k.BookingID, true
		}
	}
	return 0, false
}

// YearsLabel shows the birth years of the booked kids, e.g. "2018–2020" (spec 3.5).
func (s Slot) YearsLabel() string {
	lo, hi := s.yearRange()
	switch {
	case lo == 0:
		return ""
	case lo == hi:
		return strconv.Itoa(lo)
	default:
		return strconv.Itoa(lo) + "–" + strconv.Itoa(hi)
	}
}

// AgeGapTooBig reports whether the birth years differ by more than maxGap (spec 3.5).
func (s Slot) AgeGapTooBig(maxGap int) bool {
	lo, hi := s.yearRange()
	return lo != 0 && hi-lo > maxGap
}

func (s Slot) yearRange() (lo, hi int) {
	for _, k := range s.Kids {
		if lo == 0 || k.BirthYear < lo {
			lo = k.BirthYear
		}
		if k.BirthYear > hi {
			hi = k.BirthYear
		}
	}
	return lo, hi
}

// SortedNames returns the booked kids' names in alphabetical order.
func (s Slot) SortedNames() []string {
	names := make([]string, len(s.Kids))
	for i, k := range s.Kids {
		names[i] = k.Name
	}
	sort.Strings(names)
	return names
}

// CanCancel reports whether a booking can still be cancelled at now:
// until midnight before the day of the session (spec 6.3).
func CanCancel(sessionStart, now time.Time) bool {
	l := sessionStart.In(schedule.Loc)
	dayStart := time.Date(l.Year(), l.Month(), l.Day(), 0, 0, 0, 0, schedule.Loc)
	return now.Before(dayStart)
}
