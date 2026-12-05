// Package reports builds the coach's statistics and the CSV exports (spec 4.4).
package reports

import "time"

// Month is one month of statistics.
type Month struct {
	Month          time.Time // first day, UTC
	Revenue        int       // paid packages for the month, RSD
	PaidPackages   int
	ActiveKids     int // kids with a paid package for the month
	Sessions       int // sessions held (not cancelled, already started)
	Booked         int // regular bookings in those sessions (not cancelled)
	Spots          int // regular spots in those sessions
	NoShows        int
	Trials         int
	TrialsAttended int
	TrialsEnrolled int
}

// Occupancy returns booked / spots in percent, or 0.
func (m Month) Occupancy() int {
	if m.Spots == 0 {
		return 0
	}
	return (m.Booked*100 + m.Spots/2) / m.Spots
}

// Table is a CSV export: a header row and data rows.
type Table struct {
	Name   string // file name without extension
	Header []string
	Rows   [][]string
}
