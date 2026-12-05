package web

import (
	"encoding/csv"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/tanovicm/fit-klinci/internal/reports"
	"github.com/tanovicm/fit-klinci/internal/schedule"
	"github.com/tanovicm/fit-klinci/internal/text"
)

// Reports page and CSV exports (spec 4.4).

type statsRow struct {
	reports.Month
	Label, Revenue string
}

type statsView struct {
	Rows   []statsRow
	Months []option // for the export form
}

func (s *Server) statsPage(w http.ResponseWriter, r *http.Request) {
	list, err := s.Reports.LastMonths(r.Context(), 6)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	var v statsView
	for i, m := range list {
		v.Rows = append(v.Rows, statsRow{Month: m, Label: text.MonthLabel(m.Month), Revenue: text.RSD(m.Revenue)})
		v.Months = append(v.Months, option{Value: m.Month.Format("2006-01"), Label: text.MonthLabel(m.Month), Selected: i == 0})
	}
	s.render(w, r, "admin_stats", http.StatusOK, page{Title: text.TitleAdminStats, Active: "stats", Data: v})
}

// export sends a CSV file that opens directly in Excel: UTF-8 with a BOM, and ";" between
// columns (Excel with Serbian settings expects ";", because "," is the decimal separator).
func (s *Server) export(w http.ResponseWriter, r *http.Request) {
	month := time.Now().In(schedule.Loc)
	if m := parseMonth(r.URL.Query().Get("month")); !m.IsZero() {
		month = m
	}
	kind := strings.TrimSuffix(chi.URLParam(r, "kind"), ".csv")
	switch kind {
	case reports.ExportChildren, reports.ExportPackages, reports.ExportBookings, reports.ExportTrials:
	default:
		http.NotFound(w, r)
		return
	}
	t, err := s.Reports.Export(r.Context(), kind, month)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="fitklinci-`+t.Name+`.csv"`)
	w.Write([]byte("\ufeff"))
	cw := csv.NewWriter(w)
	cw.Comma = ';'
	cw.UseCRLF = true
	cw.Write(t.Header)
	cw.WriteAll(t.Rows)
}
