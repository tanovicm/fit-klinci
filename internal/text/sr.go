// Package text holds every user-facing string that is produced in Go code.
//
// The UI is in Serbian (Latin script), as required by the spec. Keeping all
// of these strings in one place makes them easy to find, review and later
// translate. HTML templates in internal/web/templates hold the rest of the UI text.
package text

import (
	"strconv"
	"strings"
	"time"
)

// Day names, indexed by time.Weekday (0 = Sunday).
var DayNames = [...]string{"Nedelja", "Ponedeljak", "Utorak", "Sreda", "Četvrtak", "Petak", "Subota"}

// Page titles.
const (
	TitleHome     = "Fit Klinci"
	TitleLogin    = "Prijava"
	TitleSessions = "Termini"
	TitleSettings = "Podešavanja"
)

// Login and accounts.
const (
	BadCredentials  = "pogrešan mejl ili lozinka"
	WeakPassword    = "lozinka mora imati bar 10 znakova"
	BadEmail        = "neispravan mejl"
	TooManyAttempts = "Previše pokušaja. Sačekajte 15 minuta pa pokušajte ponovo."
)

// Flash messages shown after a successful action.
const (
	FlashSettingsSaved   = "Podešavanja su sačuvana."
	FlashSessionCanceled = "Termin je otkazan."
	FlashSessionReopened = "Termin je ponovo otvoren."
	FlashSessionAdded    = "Termin je dodat."
	FlashGenerated       = "Generisanje završeno. Novih termina: %d." // %d = number of new sessions
)

// Sessions page.
const (
	// BookingWindow: regular opens, regular closes, trial opens.
	BookingWindow = "Prijava za redovne: od %s do %s. Probni od %s."
	// DateTimeAt formats "<day> <date> u <time>".
	DateTimeAt         = "%s %s u %s"
	InvalidDate        = "Neispravan datum."
	UnknownSessionStat = "nepoznat status termina"
	SessionNotFound    = "termin ne postoji"
	SessionExists      = "u to vreme već postoji termin"
)

// Settings validation.
const (
	InvalidForm          = "Neispravna forma."
	PriceMustBePositive  = "cena po terminu mora biti veća od 0"
	CapacityInvalid      = "kapacitet: mesta za redovne ne mogu biti više od ukupnog broja mesta"
	ValidDayRange        = "dan važenja mora biti između 1 i 28"
	NoTrainingDays       = "izaberite bar jedan dan treninga"
	UnknownDay           = "nepoznat dan: %d"
	NoSessionTimes       = "unesite bar jedno vreme termina"
	SessionMinutesRange  = "trajanje termina mora biti između 10 i 240 minuta"
	AgeGapNegative       = "razlika u godištu ne može biti negativna"
	InvalidTime          = "neispravno vreme %q (očekuje se npr. 16:00)"
	NotAnInteger         = "%s: očekuje se ceo broj, a dobijeno %q"
	TrainingDayNotNumber = "dani treninga: %q nije broj"
)

// General.
const (
	ServerError = "Došlo je do greške na serveru. Pokušajte ponovo."
)

// DefaultPaymentDetails is the initial payment info shown to parents.
const DefaultPaymentDetails = "Primalac: Fit Klinci\nRačun: (upisati broj računa)\nSvrha: paket termina"

// Phase 2 page titles.
const (
	TitleEnroll        = "Upis"
	TitleEnrolled      = "Upis je primljen"
	TitleParentLogin   = "Prijava za roditelje"
	TitleEnterCode     = "Unesite kod"
	TitlePortal        = "Moj nalog"
	TitleBuyPackage    = "Kupovina paketa"
	TitlePaymentInfo   = "Podaci za uplatu"
	TitleAddChild      = "Dodaj dete"
	TitleAdminPayments = "Uplate"
)

// Parents, children and enrollment.
const (
	ParentNameRequired      = "unesite ime i prezime roditelja"
	ChildNameRequired       = "unesite ime i prezime deteta"
	ChildBirthYearInvalid   = "godište deteta nije ispravno"
	PhoneInvalid            = "broj telefona nije ispravan (npr. 064 123 4567)"
	EmailRequiredForChannel = "za obaveštenja mejlom unesite mejl adresu"
	ConsentRequired         = "potrebna je saglasnost za obradu podataka"
	PhoneTaken              = "ovaj broj telefona je već upisan. Prijavite se i dodajte dete sa svog naloga."
	ChildNotFound           = "dete nije pronađeno"
	FlashChildAdded         = "Dete je dodato."
)

// Parent login with a one-time code.
const (
	LoginCodeSubject = "Kod za prijavu – Fit Klinci"
	LoginCodeBody    = "Vaš kod za prijavu na Fit Klinci je %s. Važi 10 minuta."
	LoginCodeSent    = "Ako je broj upisan, poslali smo vam kod za prijavu. Kod važi 10 minuta."
	LoginCodeInvalid = "kod nije ispravan ili je istekao. Zatražite novi kod."
)

// Packages and payments.
const (
	PackageSizeInvalid  = "izaberite paket od 4, 8, 12, 16 ili 20 termina"
	PackageMonthInvalid = "paket može da se kupi samo za tekući ili sledeći mesec"
	PackageNotPending   = "paket ne postoji ili je već plaćen"
	PackageNotFound     = "paket nije pronađen"
	FlashPackageCancel  = "Paket je otkazan."
	FlashPackagePaid    = "Uplata je potvrđena."
	OrderSubject        = "Podaci za uplatu – Fit Klinci"
	// OrderBody: child first name, sessions, month, amount, payment details, payment reference.
	OrderBody   = "Paket za %s: %d termina za %s.\nIznos: %s\n\n%s\nPoziv na broj: %s\n\nTermini se računaju kad trener potvrdi uplatu."
	PaidSubject = "Uplata je potvrđena – Fit Klinci"
	// PaidBody: child first name, sessions, valid until date.
	PaidBody = "Uplata je potvrđena. %s ima %d novih termina, koji važe do %s."
)

// MonthNames are month names in the nominative case, indexed by time.Month.
var MonthNames = [...]string{"", "januar", "februar", "mart", "april", "maj", "jun",
	"jul", "avgust", "septembar", "oktobar", "novembar", "decembar"}

// MonthLabel formats a month like "decembar 2026".
func MonthLabel(t time.Time) string {
	return MonthNames[t.Month()] + " " + strconv.Itoa(t.Year())
}

// DateLabel formats a date like "10.01.2027.". Convert t to local time first.
func DateLabel(t time.Time) string { return t.Format("02.01.2006.") }

// RSD formats an amount in dinars like "4.000 din".
func RSD(n int) string {
	s := strconv.Itoa(n)
	var b strings.Builder
	for i, r := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte('.')
		}
		b.WriteRune(r)
	}
	return b.String() + " din"
}

// Package status labels shown to parents.
const (
	PackageStatusPending = "čeka uplatu"
	PackageStatusActive  = "aktivan"
	PackageStatusUsedUp  = "iskorišćen"
	PackageStatusExpired = "istekao"
)

// Bookings.
const (
	TitleBook            = "Prijava na termine"
	BookingNotFound      = "prijava nije pronađena"
	BookingCancelTooLate = "termin može da se otkaže najkasnije do ponoći dan pre treninga"
	FlashBookingCanceled = "Prijava je otkazana. Termin je vraćen u paket."
	BookingNothingChosen = "izaberite bar jedan termin"
)

// BookingReasons explain why booking a session did not work, by reason code.
var BookingReasons = map[string]string{
	"notfound":  "termin ne postoji",
	"cancelled": "termin je otkazan",
	"notopen":   "prijava za tu nedelju još nije otvorena",
	"past":      "termin je već počeo",
	"already":   "dete je već prijavljeno",
	"full":      "nema slobodnih mesta",
	"nopackage": "nema dovoljno uplaćenih termina",
}

// Booking calendar labels.
const (
	SlotMine      = "prijavljen"
	SlotCancelled = "otkazan"
	SlotPast      = "prošao"
	SlotFull      = "popunjeno"
	BookingBooked = "prijavljeno"
)
