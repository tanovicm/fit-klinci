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
	TitleAdminReport   = "Pregled po mesecu"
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
	PhoneInUse              = "drugi roditelj već ima ovaj broj telefona"
	TitleAdminChildren      = "Deca i roditelji"
	DeleteConfirmRequired   = "za brisanje označite potvrdu"
	FlashChildSaved         = "Sačuvano."
	FlashParentSaved        = "Podaci roditelja su sačuvani."
	FlashChildDeleted       = "Obrisano."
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
	PaidBody = "Uplata je potvrđena. %s ima %d novih termina, koji važe do %s"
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
	AttendanceTooEarly   = "prisustvo može da se upiše tek kad trening počne"
	AdminBookFailed      = "Dete nije dodato: "
	FlashKidAdded        = "Dete je dodato u termin."
	FlashKidRemoved      = "Dete je odjavljeno. Termin je vraćen u paket."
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

// When formats a session start like "ponedeljak 07.12. u 16:00". Convert t to local time first.
func When(t time.Time) string {
	return strings.ToLower(DayNames[t.Weekday()]) + " " + t.Format("02.01.") + " u " + t.Format("15:04")
}

// Trial sessions.
const (
	TitleTrial           = "Probni trening"
	TitleTrialBooked     = "Probni trening je zakazan"
	TitleAdminTrials     = "Probni treninzi"
	TrialChooseSession   = "izaberite termin za probni trening"
	TrialAlreadyHad      = "ovo dete je već bilo na probnom treningu. Za dalje treninge upišite dete i kupite paket."
	TrialAlreadyEnrolled = "ovo dete je već upisano. Prijavite se na svoj nalog i izaberite termine."
	TrialNotAvailable    = "taj termin više nije slobodan. Izaberite drugi."
	TrialNotFound        = "probni trening nije pronađen"
	TrialSubject         = "Probni trening – Fit Klinci"
	// TrialBody: child first name, session time.
	TrialBody         = "Probni trening je zakazan: %s dolazi %s. Ako ne možete da dođete, javite treneru. Vidimo se!"
	TrialAdminSubject = "Novi probni trening"
	// TrialAdminBody: child full name, birth year, session time, parent name, phone.
	TrialAdminBody  = "Novi probni trening: %s (%s), %s.\nRoditelj: %s, %s"
	FlashTrialSaved = "Sačuvano."
)

// Phone formats a normalized phone for showing, e.g. "064 1234567".
func Phone(norm string) string {
	if len(norm) < 3 {
		return norm
	}
	return "0" + norm[:2] + " " + norm[2:]
}

// Messages for the coach and booking messages for parents.
const (
	OrderAdminSubject = "Nova kupovina paketa"
	// OrderAdminBody: child, sessions, month, amount, parent, phone.
	OrderAdminBody = "Nova kupovina: %s, %d termina za %s, %s.\nRoditelj: %s, %s\nPotvrdite uplatu kad stigne."
	BookingSubject = "Prijava na termine – Fit Klinci"
	// BookingIntro: child first name.
	BookingIntro = "Prijava na termine za %s:"
	// BookingLine: session time, result.
	BookingLine = "- %s: %s"
	// BookingBalance: sessions left.
	BookingBalance  = "Preostalo termina: %d."
	BalanceOneLeft  = "Ostao je još samo 1 termin. Novi paket možete kupiti na svom nalogu."
	BalanceNoneLeft = "Nemate više termina. Novi paket možete kupiti na svom nalogu."
	CancelSubject   = "Otkazan termin – Fit Klinci"
	// CancelBody: child first name, session time, sessions left.
	CancelBody         = "Otkazano: %s, %s. Termin je vraćen u paket. Preostalo termina: %d."
	CancelAdminSubject = "Roditelj je otkazao termin"
	// CancelAdminBody: child full name, session time.
	CancelAdminBody = "Otkazan termin: %s, %s."
)

// Scheduled messages.
const (
	ViberSubject = "Tekst za Viber grupu"
	// ViberBody: week start date, booking close time.
	ViberBody       = "Otvorena je prijava za treninge u nedelji od %s\nPrijava za upisanu decu traje do %s.\nPrijavite dete na portalu:"
	OverviewSubject = "Pregled nedelje od %s"
	// OverviewLine: session time, regular kids, regular spots, trials.
	OverviewLine       = "%s: %d/%d, probni: %d"
	OverviewCancelled  = "%s: OTKAZAN"
	OverviewAgeWarning = "PAŽNJA: velika razlika u godištu"
	// OverviewWarnings: number of sessions, max gap.
	OverviewWarnings   = "Termina sa razlikom u godištu većom od %[2]d godine: %[1]d."
	OverviewEmpty      = "Nema termina za ovu nedelju."
	OverviewTrialOpen  = "Prijava za probni trening je sada otvorena za slobodna mesta."
	BuyReminderSubject = "Paket za sledeći mesec – Fit Klinci"
	// BuyReminderBody: child first name, month, link (may be empty).
	BuyReminderBody = "Podsetnik: %s još nema paket termina za %s. Paket možete kupiti na svom nalogu. %s"
	ExpiringSubject = "Termini ističu – Fit Klinci"
	// ExpiringBody: child first name, sessions left, valid until, link (may be empty).
	ExpiringBody = "%s ima još neiskorišćenih termina iz prošlog meseca: %d. Važe do %s, posle toga propadaju. %s"
)

// Reports and CSV exports.
const (
	TitleAdminStats = "Izveštaji"
)

// CSV column headers.
var (
	CSVChildren = []string{"Dete", "Godište", "Aktivno", "Roditelj", "Telefon", "Mejl", "Obaveštenja", "Preostalo termina", "Upisano"}
	CSVPackages = []string{"Poziv na broj", "Dete", "Roditelj", "Telefon", "Termina", "Iznos (din)", "Stanje", "Naručeno", "Plaćeno", "Važi do", "Iskorišćeno"}
	CSVBookings = []string{"Termin", "Dete", "Godište", "Status", "Paket", "Prijavljeno", "Otkazano"}
	CSVTrials   = []string{"Termin", "Dete", "Godište", "Roditelj", "Telefon", "Mejl", "Došao", "Upisao se"}
)
