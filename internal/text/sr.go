// Package text holds every user-facing string that is produced in Go code.
//
// The UI is in Serbian (Latin script), as required by the spec. Keeping all
// of these strings in one place makes them easy to find, review and later
// translate. HTML templates in internal/web/templates hold the rest of the UI text.
package text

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
