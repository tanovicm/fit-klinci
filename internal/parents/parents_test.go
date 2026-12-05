package parents

import (
	"context"
	"testing"
	"time"

	"github.com/tanovicm/fit-klinci/internal/settings"
	"github.com/tanovicm/fit-klinci/internal/store"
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

func TestCoachEditsAndDeletes(t *testing.T) {
	ctx := context.Background()
	db, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	svc := NewService(db, settings.NewService(db))
	y := time.Now().Year()
	e := Enrollment{ParentName: "Mira Anić", Phone: "064 111 1111", Channel: "sms", Consent: true,
		ChildName: "Ana Anić", BirthYear: y - 6, Month: time.Now(), Size: 4}
	if _, err := svc.Enroll(ctx, e); err != nil {
		t.Fatal(err)
	}
	e2 := e
	e2.Phone, e2.ParentName = "0652222222", "Pera Perić"
	if _, err := svc.Enroll(ctx, e2); err != nil {
		t.Fatal(err)
	}
	p, _ := NewRepository(db).ByPhone(ctx, "641111111")
	second, err := svc.AddChild(ctx, p.ID, "Bojan Anić", y-8)
	if err != nil {
		t.Fatal(err)
	}
	list, _ := svc.Members(ctx)
	if len(list) != 3 {
		t.Fatalf("members: %d", len(list))
	}

	// Phone already used by another parent.
	err = svc.UpdateParent(ctx, p.ID, Contact{FullName: "Mira Anić", Phone: "065 222 2222", Channel: "sms"}, "coach")
	if err != ErrPhoneInUse {
		t.Errorf("phone in use: %v", err)
	}
	if err := svc.UpdateParent(ctx, p.ID, Contact{FullName: "Mira Anić Jović", Phone: "063 333 3333", Email: "m@example.com", Channel: "email"}, "coach"); err != nil {
		t.Fatal(err)
	}
	f, _ := svc.FamilyOf(ctx, second)
	if f.Parent.Phone != "633333333" || f.Parent.NotifyChannel != "email" || len(f.Children) != 2 {
		t.Errorf("family: %+v", f)
	}

	// Deactivated children disappear from the parent's portal.
	if err := svc.SetChildActive(ctx, second, false, "coach"); err != nil {
		t.Fatal(err)
	}
	kids, _ := svc.Children(ctx, p.ID)
	if len(kids) != 1 {
		t.Errorf("active kids: %d", len(kids))
	}

	// Deleting one of two children keeps the parent; deleting the last one removes the parent too.
	if err := svc.DeleteChild(ctx, second, "coach"); err != nil {
		t.Fatal(err)
	}
	if _, err := NewRepository(db).ByID(ctx, p.ID); err != nil {
		t.Errorf("parent should stay: %v", err)
	}
	first := f.Children[0].ID
	if first == second {
		first = f.Children[1].ID
	}
	if err := svc.DeleteChild(ctx, first, "coach"); err != nil {
		t.Fatal(err)
	}
	if _, err := NewRepository(db).ByID(ctx, p.ID); err == nil {
		t.Error("parent should be deleted with the last child")
	}
	var n int
	db.QueryRow(`SELECT COUNT(*) FROM notifications WHERE to_addr IN ('641111111', '633333333', 'm@example.com')`).Scan(&n)
	if n != 0 {
		t.Errorf("messages of the deleted parent left: %d", n)
	}
	db.QueryRow(`SELECT COUNT(*) FROM packages`).Scan(&n)
	if n != 1 {
		t.Errorf("packages left: %d, want 1 (the other parent's)", n)
	}
	if err := svc.DeleteChild(ctx, second, "coach"); err != ErrNotFound {
		t.Errorf("delete missing: %v", err)
	}
}
