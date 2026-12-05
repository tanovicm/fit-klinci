// Package settings holds the app settings (settings table, key → value).
//
// Layers: settings.go is the model with defaults and validation, Service (service.go)
// loads and saves, Repository (repository.go) runs the SQL, and the HTTP handlers
// live in internal/web.
package settings

import (
	"errors"
	"fmt"
	"net/mail"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/tanovicm/fit-klinci/internal/text"
)

// Settings are all the settings an admin can change in the app.
type Settings struct {
	PricePerSession int      // price of one session in RSD
	CapRegular      int      // spots for kids with a package
	CapTotal        int      // total spots (regular + trial)
	ValidDay        int      // a package for month M is valid until this day of month M+1 (23:59)
	Days            []int    // training days: 1=Mon ... 7=Sun
	Times           []string // session start times, "HH:MM"
	SessionMinutes  int      // session length
	OpenTime        string   // Sunday at this time: booking opens for the next week
	CloseTime       string   // Monday at this time: regular booking closes, trial booking opens
	AgeGapWarn      int      // warn if the birth year gap is larger than this
	NotifyParents   bool     // global on/off switch for parent notifications
	PaymentDetails  string   // payment info shown to parents
	AdminEmail      string   // where messages for the coach go (new purchase, trial, weekly overview); empty = none
}

// Defaults are the initial values from the spec.
// PricePerSession is an ASSUMPTION (open question 13.1) and should be changed in settings.
func Defaults() Settings {
	return Settings{
		PricePerSession: 1000,
		CapRegular:      4,
		CapTotal:        5,
		ValidDay:        10,
		Days:            []int{1, 2, 3, 4, 5},
		Times:           []string{"16:00", "17:00", "18:00", "19:00"},
		SessionMinutes:  45,
		OpenTime:        "20:00",
		CloseTime:       "10:00",
		AgeGapWarn:      3,
		NotifyParents:   true,
		PaymentDetails:  text.DefaultPaymentDetails,
	}
}

// FromForm builds settings from form values (the form uses the same keys as the database).
func FromForm(get func(string) string) (Settings, error) {
	s := Defaults()
	kv := map[string]string{}
	for k := range s.toMap() {
		kv[k] = strings.TrimSpace(get(k))
	}
	// an unchecked checkbox is not sent with the form
	if kv["notify_parents"] == "" {
		kv["notify_parents"] = "0"
	}
	if err := s.apply(kv); err != nil {
		return Settings{}, err
	}
	return s, s.Validate()
}

// Validate checks that the values make sense.
func (s Settings) Validate() error {
	var errs []error
	if s.PricePerSession <= 0 {
		errs = append(errs, errors.New(text.PriceMustBePositive))
	}
	if s.CapRegular < 0 || s.CapTotal < 1 || s.CapRegular > s.CapTotal {
		errs = append(errs, errors.New(text.CapacityInvalid))
	}
	if s.ValidDay < 1 || s.ValidDay > 28 {
		errs = append(errs, errors.New(text.ValidDayRange))
	}
	if len(s.Days) == 0 {
		errs = append(errs, errors.New(text.NoTrainingDays))
	}
	for _, d := range s.Days {
		if d < 1 || d > 7 {
			errs = append(errs, fmt.Errorf(text.UnknownDay, d))
		}
	}
	if len(s.Times) == 0 {
		errs = append(errs, errors.New(text.NoSessionTimes))
	}
	for _, t := range append([]string{s.OpenTime, s.CloseTime}, s.Times...) {
		if _, _, err := ParseHHMM(t); err != nil {
			errs = append(errs, err)
		}
	}
	if s.SessionMinutes < 10 || s.SessionMinutes > 240 {
		errs = append(errs, errors.New(text.SessionMinutesRange))
	}
	if s.AgeGapWarn < 0 {
		errs = append(errs, errors.New(text.AgeGapNegative))
	}
	if s.AdminEmail != "" {
		if _, err := mail.ParseAddress(s.AdminEmail); err != nil {
			errs = append(errs, errors.New(text.BadEmail))
		}
	}
	return errors.Join(errs...)
}

// ParseHHMM parses a time like "16:00".
func ParseHHMM(v string) (h, m int, err error) {
	t, err := time.Parse("15:04", v)
	if err != nil {
		return 0, 0, fmt.Errorf(text.InvalidTime, v)
	}
	return t.Hour(), t.Minute(), nil
}

func (s Settings) toMap() map[string]string {
	days := make([]string, len(s.Days))
	for i, d := range s.Days {
		days[i] = strconv.Itoa(d)
	}
	notify := "0"
	if s.NotifyParents {
		notify = "1"
	}
	return map[string]string{
		"price_per_session": strconv.Itoa(s.PricePerSession),
		"cap_regular":       strconv.Itoa(s.CapRegular),
		"cap_total":         strconv.Itoa(s.CapTotal),
		"valid_day":         strconv.Itoa(s.ValidDay),
		"schedule_days":     strings.Join(days, ","),
		"schedule_times":    strings.Join(s.Times, ","),
		"session_minutes":   strconv.Itoa(s.SessionMinutes),
		"open_time":         s.OpenTime,
		"close_time":        s.CloseTime,
		"age_gap_warn":      strconv.Itoa(s.AgeGapWarn),
		"notify_parents":    notify,
		"payment_details":   s.PaymentDetails,
		"admin_email":       s.AdminEmail,
	}
}

func (s *Settings) apply(kv map[string]string) error {
	ints := map[string]*int{
		"price_per_session": &s.PricePerSession,
		"cap_regular":       &s.CapRegular,
		"cap_total":         &s.CapTotal,
		"valid_day":         &s.ValidDay,
		"session_minutes":   &s.SessionMinutes,
		"age_gap_warn":      &s.AgeGapWarn,
	}
	for k, p := range ints {
		v, ok := kv[k]
		if !ok {
			continue
		}
		n, err := strconv.Atoi(v)
		if err != nil {
			return fmt.Errorf(text.NotAnInteger, k, v)
		}
		*p = n
	}
	if v, ok := kv["schedule_days"]; ok {
		s.Days = nil
		for _, part := range splitList(v) {
			n, err := strconv.Atoi(part)
			if err != nil {
				return fmt.Errorf(text.TrainingDayNotNumber, part)
			}
			s.Days = append(s.Days, n)
		}
		sort.Ints(s.Days)
	}
	if v, ok := kv["schedule_times"]; ok {
		s.Times = splitList(v)
		sort.Strings(s.Times)
	}
	if v, ok := kv["open_time"]; ok {
		s.OpenTime = v
	}
	if v, ok := kv["close_time"]; ok {
		s.CloseTime = v
	}
	if v, ok := kv["notify_parents"]; ok {
		s.NotifyParents = v == "1" || v == "on" || v == "true"
	}
	if v, ok := kv["payment_details"]; ok {
		s.PaymentDetails = v
	}
	if v, ok := kv["admin_email"]; ok {
		s.AdminEmail = strings.ToLower(strings.TrimSpace(v))
	}
	return nil
}

func splitList(v string) []string {
	var out []string
	for _, p := range strings.FieldsFunc(v, func(r rune) bool { return r == ',' || r == ' ' || r == ';' }) {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}
