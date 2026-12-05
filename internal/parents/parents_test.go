package parents

import (
	"testing"
	"time"
)

func TestNormalizePhone(t *testing.T) {
	cases := map[string]string{
		"+381 64 123 4567": "641234567",
		"064/123-4567":     "641234567",
		"0641234567":       "641234567",
		"00381641234567":   "641234567",
		"011 123456":       "11123456",
		"123":              "",
		"":                 "",
	}
	for in, want := range cases {
		if got := NormalizePhone(in); got != want {
			t.Errorf("NormalizePhone(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestEnrollmentValidate(t *testing.T) {
	now := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	ok := Enrollment{ParentName: " Ana  Anić ", Phone: "064 123 4567", ChildName: "Mia Anić",
		BirthYear: 2019, Consent: true, Channel: "sms"}
	if err := ok.Validate(now); err != nil {
		t.Fatalf("valid form: %v", err)
	}
	if ok.ParentName != "Ana Anić" || ok.Phone != "641234567" {
		t.Errorf("not normalized: %+v", ok)
	}

	bad := Enrollment{ParentName: "Ana", Phone: "12", ChildName: "Mia", BirthYear: 1990, Channel: "email"}
	if err := bad.Validate(now); err == nil {
		t.Errorf("invalid form passed")
	}
}
