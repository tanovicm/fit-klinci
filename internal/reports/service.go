package reports

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/tanovicm/fit-klinci/internal/packages"
	"github.com/tanovicm/fit-klinci/internal/schedule"
	"github.com/tanovicm/fit-klinci/internal/text"
)

// Service builds reports.
type Service struct {
	repo *Repository
	now  func() time.Time
}

// NewService creates the reports service.
func NewService(db *sql.DB) *Service {
	return &Service{repo: NewRepository(db), now: time.Now}
}

// monthRange returns the packages.month key and the start and end of the month in Belgrade time.
func monthRange(m time.Time) (key, from, to time.Time) {
	l := m.In(schedule.Loc)
	from = time.Date(l.Year(), l.Month(), 1, 0, 0, 0, 0, schedule.Loc)
	return packages.MonthKey(from.AddDate(0, 0, 14)), from.UTC(), from.AddDate(0, 1, 0).UTC()
}

// LastMonths returns statistics for the last n months, newest first.
func (s *Service) LastMonths(ctx context.Context, n int) ([]Month, error) {
	now := s.now()
	l := now.In(schedule.Loc)
	var out []Month
	for i := 0; i < n; i++ {
		key, from, to := monthRange(time.Date(l.Year(), l.Month()-time.Month(i), 15, 12, 0, 0, 0, schedule.Loc))
		m, err := s.repo.Month(ctx, key, from, to, now.UTC())
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, nil
}

// Export kinds.
const (
	ExportChildren = "deca"
	ExportPackages = "uplate"
	ExportBookings = "prijave"
	ExportTrials   = "probni"
)

// Export builds a CSV table. month is used for everything except children.
func (s *Service) Export(ctx context.Context, kind string, month time.Time) (Table, error) {
	key, from, to := monthRange(month)
	suffix := "-" + key.Format("2006-01")
	var t Table
	var err error
	switch kind {
	case ExportChildren:
		t = Table{Name: "deca", Header: text.CSVChildren}
		t.Rows, err = s.repo.Children(ctx, s.now().UTC())
	case ExportPackages:
		t = Table{Name: "uplate" + suffix, Header: text.CSVPackages}
		t.Rows, err = s.repo.Packages(ctx, key)
	case ExportBookings:
		t = Table{Name: "prijave" + suffix, Header: text.CSVBookings}
		t.Rows, err = s.repo.Bookings(ctx, from, to)
	case ExportTrials:
		t = Table{Name: "probni" + suffix, Header: text.CSVTrials}
		t.Rows, err = s.repo.Trials(ctx, from, to)
	default:
		return Table{}, fmt.Errorf("reports: unknown export %q", kind)
	}
	return t, err
}

// format turns a database value into text for a CSV cell. Times are shown in Belgrade time.
func format(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case time.Time:
		l := x.In(schedule.Loc)
		if l.Hour() == 0 && l.Minute() == 0 {
			return l.Format("02.01.2006.")
		}
		return l.Format("02.01.2006. 15:04")
	case []byte:
		return string(x)
	case string:
		if t, err := time.Parse("2006-01-02 15:04:05.999999999-07:00", x); err == nil {
			return format(t)
		}
		return x
	default:
		return fmt.Sprint(x)
	}
}
