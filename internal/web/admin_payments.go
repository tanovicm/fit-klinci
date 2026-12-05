package web

import (
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/tanovicm/fit-klinci/internal/packages"
	"github.com/tanovicm/fit-klinci/internal/parents"
	"github.com/tanovicm/fit-klinci/internal/schedule"
	"github.com/tanovicm/fit-klinci/internal/text"
)

// Payments page handlers: packages waiting for payment and the "Paid" button.

type paymentRow struct {
	ID        int64
	Reference string
	Child     string
	Parent    string
	Phone     string
	Month     string
	Size      int
	Amount    string
	OrderedAt string
}

func (s *Server) paymentsPage(w http.ResponseWriter, r *http.Request) {
	list, err := s.Packages.ListPending(r.Context())
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	rows := make([]paymentRow, 0, len(list))
	for _, p := range list {
		rows = append(rows, paymentRow{
			ID:        p.ID,
			Reference: packages.PaymentReference(p.Package),
			Child:     p.ChildName,
			Parent:    p.ParentName,
			Phone:     parents.DisplayPhone(p.Phone),
			Month:     text.MonthLabel(p.Month),
			Size:      p.Size,
			Amount:    text.RSD(p.Amount),
			OrderedAt: p.CreatedAt.In(schedule.Loc).Format("02.01. 15:04"),
		})
	}
	s.render(w, r, "admin_payments", http.StatusOK, page{Title: text.TitleAdminPayments, Active: "payments", Data: rows})
}

func (s *Server) markPaid(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	err = s.Packages.MarkPaid(r.Context(), id, actor(r))
	if errors.Is(err, packages.ErrNotPending) {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	http.Redirect(w, r, "/admin/payments?ok=package_paid", http.StatusSeeOther)
}

func (s *Server) adminCancelPackage(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	err = s.Packages.Cancel(r.Context(), id, 0, actor(r))
	if errors.Is(err, packages.ErrNotPending) {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	http.Redirect(w, r, "/admin/payments?ok=package_canceled", http.StatusSeeOther)
}

type reportRow struct {
	Child, Parent, Phone, Package, Amount, Date string
}

type reportView struct {
	Month, Prev, Next       string
	Paid, Waiting           []reportRow
	Unpaid                  []reportRow
	PaidTotal, WaitingTotal string
}

// monthReport shows who paid for a month, who is still waiting, and who has no package.
func (s *Server) monthReport(w http.ResponseWriter, r *http.Request) {
	month := parseMonth(r.URL.Query().Get("month"))
	if month.IsZero() {
		month = s.Now()
	}
	rep, err := s.Packages.Report(r.Context(), month)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	row := func(p packages.Pending, date time.Time) reportRow {
		return reportRow{Child: p.ChildName, Parent: p.ParentName, Phone: parents.DisplayPhone(p.Phone),
			Package: strconv.Itoa(p.Size) + " termina", Amount: text.RSD(p.Amount),
			Date: text.DateLabel(date.In(schedule.Loc))}
	}
	v := reportView{Month: text.MonthLabel(rep.Month),
		Prev: rep.Month.AddDate(0, -1, 0).Format("2006-01"), Next: rep.Month.AddDate(0, 1, 0).Format("2006-01"),
		PaidTotal: text.RSD(rep.PaidTotal), WaitingTotal: text.RSD(rep.WaitingTotal)}
	for _, p := range rep.Paid {
		d := p.CreatedAt
		if p.PaidAt != nil {
			d = *p.PaidAt
		}
		v.Paid = append(v.Paid, row(p, d))
	}
	for _, p := range rep.Waiting {
		v.Waiting = append(v.Waiting, row(p, p.CreatedAt))
	}
	for _, c := range rep.Unpaid {
		v.Unpaid = append(v.Unpaid, reportRow{Child: c.ChildName, Parent: c.ParentName, Phone: parents.DisplayPhone(c.Phone)})
	}
	s.render(w, r, "admin_report", http.StatusOK, page{Title: text.TitleAdminReport, Active: "report", Data: v})
}
