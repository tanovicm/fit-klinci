// Package web: HTTP server, admin stranice i šabloni.
package web

import (
	"bytes"
	"context"
	"database/sql"
	"embed"
	"errors"
	"html/template"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"github.com/tanovicm/fit-klinci/internal/auth"
)

//go:embed templates/*.html
var templateFS embed.FS

//go:embed static
var staticFS embed.FS

const cookieName = "fk_admin"

// Server drži zavisnosti HTTP sloja.
type Server struct {
	DB            *sql.DB
	SecureCookies bool // uključiti kad aplikacija radi preko HTTPS-a
	Now           func() time.Time

	pages        map[string]*template.Template
	loginLimiter *auth.Limiter
}

// New pravi server i učitava šablone.
func New(db *sql.DB, secureCookies bool) (*Server, error) {
	s := &Server{
		DB:            db,
		SecureCookies: secureCookies,
		Now:           time.Now,
		pages:         map[string]*template.Template{},
		loginLimiter:  auth.NewLimiter(10, 15*time.Minute),
	}
	names, err := fs.Glob(templateFS, "templates/*.html")
	if err != nil {
		return nil, err
	}
	for _, n := range names {
		base := strings.TrimSuffix(strings.TrimPrefix(n, "templates/"), ".html")
		if base == "layout" {
			continue
		}
		t, err := template.New("layout.html").ParseFS(templateFS, "templates/layout.html", n)
		if err != nil {
			return nil, err
		}
		s.pages[base] = t
	}
	return s, nil
}

// Handler vraća kompletan HTTP handler.
func (s *Server) Handler() http.Handler {
	r := chi.NewRouter()
	r.Use(middleware.RequestID, requestLogger, middleware.Recoverer, securityHeaders)

	static, _ := fs.Sub(staticFS, "static")
	r.Handle("/static/*", http.StripPrefix("/static/", http.FileServer(http.FS(static))))
	r.Get("/", s.home)
	r.Get("/zdravlje", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("ok")) })

	r.Route("/admin", func(r chi.Router) {
		r.Get("/prijava", s.loginForm)
		r.Post("/prijava", s.login)
		r.Group(func(r chi.Router) {
			r.Use(s.requireAdmin)
			r.Post("/odjava", s.logout)
			r.Get("/", func(w http.ResponseWriter, r *http.Request) {
				http.Redirect(w, r, "/admin/termini", http.StatusSeeOther)
			})
			r.Get("/termini", s.weekPage)
			r.Post("/termini/generisi", s.generateWeek)
			r.Post("/termini/dodaj", s.addSession)
			r.Post("/termini/{id}/status", s.setSessionStatus)
			r.Get("/podesavanja", s.settingsPage)
			r.Post("/podesavanja", s.saveSettings)
		})
	})

	// CSRF zaštita: odbija POST zahteve koji ne dolaze sa našeg sajta
	// (provera Sec-Fetch-Site / Origin zaglavlja, ugrađena u Go).
	cop := http.NewCrossOriginProtection()
	return cop.Handler(r)
}

func requestLogger(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		ww := middleware.NewWrapResponseWriter(w, r.ProtoMajor)
		next.ServeHTTP(ww, r)
		slog.Info("http", "method", r.Method, "path", r.URL.Path, "status", ww.Status(), "ms", time.Since(start).Milliseconds())
	})
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "same-origin")
		h.Set("Content-Security-Policy", "default-src 'self'; style-src 'self'; img-src 'self' data:; form-action 'self'; frame-ancestors 'none'")
		next.ServeHTTP(w, r)
	})
}

type ctxKey struct{}

func adminFrom(ctx context.Context) (auth.Admin, bool) {
	a, ok := ctx.Value(ctxKey{}).(auth.Admin)
	return a, ok
}

func (s *Server) requireAdmin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie(cookieName)
		if err == nil {
			a, err := auth.Lookup(r.Context(), s.DB, c.Value)
			if err == nil {
				next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), ctxKey{}, a)))
				return
			}
			if !errors.Is(err, sql.ErrNoRows) {
				s.serverError(w, r, err)
				return
			}
		}
		http.Redirect(w, r, "/admin/prijava", http.StatusSeeOther)
	})
}

// page su podaci koje dobija svaki šablon.
type page struct {
	Title  string
	Admin  *auth.Admin
	Flash  string
	Error  string
	Active string
	Data   any
}

func (s *Server) render(w http.ResponseWriter, r *http.Request, name string, status int, p page) {
	if a, ok := adminFrom(r.Context()); ok {
		p.Admin = &a
	}
	if p.Flash == "" {
		p.Flash = flashText[r.URL.Query().Get("ok")]
	}
	t, ok := s.pages[name]
	if !ok {
		s.serverError(w, r, errors.New("nema šablona "+name))
		return
	}
	var buf bytes.Buffer
	if err := t.ExecuteTemplate(&buf, "layout", p); err != nil {
		s.serverError(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	buf.WriteTo(w)
}

func (s *Server) serverError(w http.ResponseWriter, r *http.Request, err error) {
	slog.Error("greška", "path", r.URL.Path, "err", err)
	http.Error(w, "Došlo je do greške na serveru. Pokušajte ponovo.", http.StatusInternalServerError)
}

// flashText su poruke posle uspešne radnje (šalju se kao ?ok=kod).
var flashText = map[string]string{
	"podesavanja": "Podešavanja su sačuvana.",
	"otkazan":     "Termin je otkazan.",
	"vracen":      "Termin je ponovo otvoren.",
	"dodat":       "Termin je dodat.",
}

func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func (s *Server) home(w http.ResponseWriter, r *http.Request) {
	s.render(w, r, "home", http.StatusOK, page{Title: "Fit Klinci"})
}
