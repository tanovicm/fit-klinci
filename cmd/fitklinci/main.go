// Fit Klinci – web app for kids' enrollment and training session booking.
//
// Usage:
//
//	fitklinci                       start the server (default)
//	fitklinci admin EMAIL           create an admin or change their password (password from FK_ADMIN_PASSWORD or typed in)
//	fitklinci generate [DATE]       create sessions for the week containing DATE (e.g. 2026-12-07)
package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/tanovicm/fit-klinci/internal/auth"
	"github.com/tanovicm/fit-klinci/internal/bookings"
	"github.com/tanovicm/fit-klinci/internal/packages"
	"github.com/tanovicm/fit-klinci/internal/parents"
	"github.com/tanovicm/fit-klinci/internal/schedule"
	"github.com/tanovicm/fit-klinci/internal/settings"
	"github.com/tanovicm/fit-klinci/internal/store"
	"github.com/tanovicm/fit-klinci/internal/web"
)

func env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func main() {
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, nil)))
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "Error:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	db, err := store.Open(env("FK_DB", "fitklinci.db"))
	if err != nil {
		return err
	}
	defer db.Close()
	ctx := context.Background()

	// Services: the business logic layer. Each one uses its own repository for SQL.
	authSvc := auth.NewService(db)
	settingsSvc := settings.NewService(db)
	scheduleSvc := schedule.NewService(db, settingsSvc)
	parentsSvc := parents.NewService(db, settingsSvc)
	packagesSvc := packages.NewService(db, settingsSvc)
	// Until SMS sending exists, FK_DEV=1 writes parent login codes to the log for local testing.
	parentsSvc.LogCodes = os.Getenv("FK_DEV") == "1"
	bookingsSvc := bookings.NewService(db, scheduleSvc, settingsSvc)
	svc := web.Services{Auth: authSvc, Settings: settingsSvc, Schedule: scheduleSvc,
		Parents: parentsSvc, Packages: packagesSvc, Bookings: bookingsSvc}

	cmd := ""
	if len(args) > 0 {
		cmd = args[0]
	}
	switch cmd {
	case "", "server":
		return serve(svc)
	case "admin":
		if len(args) < 2 {
			return errors.New("usage: fitklinci admin EMAIL")
		}
		pw := os.Getenv("FK_ADMIN_PASSWORD")
		if pw == "" {
			fmt.Print("New password (at least 10 characters): ")
			line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
			pw = strings.TrimRight(line, "\r\n")
		}
		if err := authSvc.CreateOrUpdateAdmin(ctx, args[1], pw); err != nil {
			return err
		}
		fmt.Println("Admin saved:", args[1])
		return nil
	case "generate":
		st, err := settingsSvc.Load(ctx)
		if err != nil {
			return err
		}
		day := time.Now()
		if len(args) > 1 {
			if day, err = time.ParseInLocation("2006-01-02", args[1], schedule.Loc); err != nil {
				return errors.New("date must look like 2026-12-07")
			}
		}
		ws := schedule.WeekStart(day)
		n, err := scheduleSvc.Generate(ctx, ws, st, "cli")
		if err != nil {
			return err
		}
		fmt.Printf("Week of %s: new sessions created: %d\n", ws.Format("2006-01-02"), n)
		return nil
	default:
		return fmt.Errorf("unknown command %q", cmd)
	}
}

func serve(svc web.Services) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// Create the first admin from environment variables if none exists yet.
	if email := os.Getenv("FK_ADMIN_EMAIL"); email != "" {
		n, err := svc.Auth.CountAdmins(ctx)
		if err != nil {
			return err
		}
		if n == 0 {
			if err := svc.Auth.CreateOrUpdateAdmin(ctx, email, os.Getenv("FK_ADMIN_PASSWORD")); err != nil {
				return fmt.Errorf("creating first admin: %w", err)
			}
			slog.Info("first admin created", "email", email)
		}
	}

	go weekGenerator(ctx, svc.Schedule)

	srv, err := web.New(svc, env("FK_SECURE_COOKIES", "") == "1")
	if err != nil {
		return err
	}
	addr := env("FK_ADDR", ":8080")
	hs := &http.Server{Addr: addr, Handler: srv.Handler(), ReadHeaderTimeout: 10 * time.Second}
	go func() {
		<-ctx.Done()
		shCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		hs.Shutdown(shCtx)
	}()
	slog.Info("server started", "addr", addr)
	if err := hs.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// weekGenerator checks every minute whether next week's sessions should be created
// (on Sunday at the booking open time). It is safe to run more than once.
func weekGenerator(ctx context.Context, scheduleSvc *schedule.Service) {
	tick := func() {
		ws, n, err := scheduleSvc.EnsureDue(ctx, time.Now())
		if err != nil {
			slog.Error("generating sessions", "err", err)
		} else if n > 0 {
			slog.Info("sessions created", "week", ws.Format("2006-01-02"), "new", n)
		}
	}
	tick()
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			tick()
		}
	}
}
