// Package settings čuva podešavanja aplikacije (tabela settings, ključ → vrednost).
package settings

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Settings su sva podešavanja koja admin menja iz aplikacije.
type Settings struct {
	PricePerSession int      // cena jednog termina u dinarima
	CapRegular      int      // mesta za decu sa paketom
	CapTotal        int      // ukupno mesta (redovni + probni)
	ValidDay        int      // paket za mesec M važi do ovog dana u mesecu M+1 (23:59)
	Days            []int    // dani treninga: 1=pon ... 7=ned
	Times           []string // početak termina, "HH:MM"
	SessionMinutes  int      // trajanje termina
	OpenTime        string   // nedelja u ovo vreme: otvara se prijava za narednu nedelju
	CloseTime       string   // ponedeljak u ovo vreme: zatvara se prijava redovnih, otvara probni
	AgeGapWarn      int      // upozorenje ako je razlika u godištu veća od ovoga
	NotifyParents   bool     // globalni prekidač obaveštenja roditeljima
	PaymentDetails  string   // podaci za uplatu koji se prikazuju roditelju
}

// Defaults su početne vrednosti iz specifikacije.
// PricePerSession je PRETPOSTAVKA (otvoreno pitanje 13.1) i treba je promeniti u podešavanjima.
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
		PaymentDetails:  "Primalac: Fit Klinci\nRačun: (upisati broj računa)\nSvrha: paket termina",
	}
}

// Load čita podešavanja; za ključeve kojih nema u bazi koristi podrazumevane vrednosti.
func Load(ctx context.Context, db *sql.DB) (Settings, error) {
	rows, err := db.QueryContext(ctx, `SELECT key, value FROM settings`)
	if err != nil {
		return Settings{}, err
	}
	defer rows.Close()
	kv := map[string]string{}
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return Settings{}, err
		}
		kv[k] = v
	}
	if err := rows.Err(); err != nil {
		return Settings{}, err
	}
	s := Defaults()
	if err := s.apply(kv); err != nil {
		return Settings{}, err
	}
	return s, nil
}

// Save proverava i upisuje sva podešavanja.
func Save(ctx context.Context, db *sql.DB, s Settings) error {
	if err := s.Validate(); err != nil {
		return err
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for k, v := range s.toMap() {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO settings (key, value) VALUES (?, ?)
			 ON CONFLICT (key) DO UPDATE SET value = excluded.value`, k, v); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// FromForm pravi podešavanja iz vrednosti forme (iste ključeve koristi i baza).
func FromForm(get func(string) string) (Settings, error) {
	s := Defaults()
	kv := map[string]string{}
	for k := range s.toMap() {
		kv[k] = strings.TrimSpace(get(k))
	}
	// checkbox: ako nije štikliran, ne dolazi u formi
	if kv["notify_parents"] == "" {
		kv["notify_parents"] = "0"
	}
	if err := s.apply(kv); err != nil {
		return Settings{}, err
	}
	return s, s.Validate()
}

// Validate proverava da li su vrednosti smislene.
func (s Settings) Validate() error {
	var errs []error
	if s.PricePerSession <= 0 {
		errs = append(errs, errors.New("cena po terminu mora biti veća od 0"))
	}
	if s.CapRegular < 0 || s.CapTotal < 1 || s.CapRegular > s.CapTotal {
		errs = append(errs, errors.New("kapacitet: mesta za redovne ne mogu biti više od ukupnog broja mesta"))
	}
	if s.ValidDay < 1 || s.ValidDay > 28 {
		errs = append(errs, errors.New("dan važenja mora biti između 1 i 28"))
	}
	if len(s.Days) == 0 {
		errs = append(errs, errors.New("izaberite bar jedan dan treninga"))
	}
	for _, d := range s.Days {
		if d < 1 || d > 7 {
			errs = append(errs, fmt.Errorf("nepoznat dan: %d", d))
		}
	}
	if len(s.Times) == 0 {
		errs = append(errs, errors.New("unesite bar jedno vreme termina"))
	}
	for _, t := range append([]string{s.OpenTime, s.CloseTime}, s.Times...) {
		if _, _, err := ParseHHMM(t); err != nil {
			errs = append(errs, err)
		}
	}
	if s.SessionMinutes < 10 || s.SessionMinutes > 240 {
		errs = append(errs, errors.New("trajanje termina mora biti između 10 i 240 minuta"))
	}
	if s.AgeGapWarn < 0 {
		errs = append(errs, errors.New("razlika u godištu ne može biti negativna"))
	}
	return errors.Join(errs...)
}

// ParseHHMM čita vreme oblika "16:00".
func ParseHHMM(v string) (h, m int, err error) {
	t, err := time.Parse("15:04", v)
	if err != nil {
		return 0, 0, fmt.Errorf("neispravno vreme %q (očekuje se npr. 16:00)", v)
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
			return fmt.Errorf("%s: očekuje se ceo broj, a dobijeno %q", k, v)
		}
		*p = n
	}
	if v, ok := kv["schedule_days"]; ok {
		s.Days = nil
		for _, part := range splitList(v) {
			n, err := strconv.Atoi(part)
			if err != nil {
				return fmt.Errorf("dani treninga: %q nije broj", part)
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
