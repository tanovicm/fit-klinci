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
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/tanovicm/fit-klinci/internal/auth"
	"github.com/tanovicm/fit-klinci/internal/bookings"
	"github.com/tanovicm/fit-klinci/internal/jobs"
	"github.com/tanovicm/fit-klinci/internal/notify"
	"github.com/tanovicm/fit-klinci/internal/packages"
	"github.com/tanovicm/fit-klinci/internal/parents"
	"github.com/tanovicm/fit-klinci/internal/reports"
	"github.com/tanovicm/fit-klinci/internal/schedule"
	"github.com/tanovicm/fit-klinci/internal/settings"
	"github.com/tanovicm/fit-klinci/internal/store"
	"github.com/tanovicm/fit-klinci/internal/trials"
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
	// FK_DEV=1 writes parent login codes to the log, for local testing without SMS.
	parentsSvc.LogCodes = os.Getenv("FK_DEV") == "1"
	bookingsSvc := bookings.NewService(db, scheduleSvc, settingsSvc)
	trialsSvc := trials.NewService(db, bookingsSvc, settingsSvc)
	svc := web.Services{Auth: authSvc, Settings: settingsSvc, Schedule: scheduleSvc,
		Parents: parentsSvc, Packages: packagesSvc, Bookings: bookingsSvc, Trials: trialsSvc,
		Reports: reports.NewService(db)}

	cmd := ""
	if len(args) > 0 {
		cmd = args[0]
	}
	switch cmd {
	case "", "server":
		return serve(svc, background{
			schedule: scheduleSvc,
			jobs:     newJobs(db, bookingsSvc, settingsSvc),
			sender:   newDispatcher(db),
		})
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

// background holds the work that runs every minute next to the web server.
type background struct {
	schedule *schedule.Service
	jobs     *jobs.Service
	sender   *notify.Dispatcher
}

// newJobs sets up the scheduled jobs. Backups go to FK_BACKUP_DIR (default "backups"
// next to the database); FK_BACKUP_DIR=off turns them off.
func newJobs(db *sql.DB, b *bookings.Service, st *settings.Service) *jobs.Service {
	j := jobs.NewService(db, b, st, os.Getenv("FK_BASE_URL"))
	switch dir := os.Getenv("FK_BACKUP_DIR"); dir {
	case "off":
	case "":
		j.BackupDir = filepath.Join(filepath.Dir(env("FK_DB", "fitklinci.db")), "backups")
	default:
		j.BackupDir = dir
	}
	return j
}

// newDispatcher sets up email and SMS sending from environment variables.
// A channel without settings only logs its messages.
func newDispatcher(db *sql.DB) *notify.Dispatcher {
	d := &notify.Dispatcher{DB: db}
	if s := notify.NewSMTPSender(notify.SMTPConfig{
		Host: os.Getenv("FK_SMTP_HOST"), Port: os.Getenv("FK_SMTP_PORT"),
		User: os.Getenv("FK_SMTP_USER"), Pass: os.Getenv("FK_SMTP_PASS"), From: os.Getenv("FK_SMTP_FROM"),
	}); s != nil {
		d.Email = s
	} else {
		slog.Warn("email sending is off: set FK_SMTP_HOST and FK_SMTP_FROM to turn it on")
	}
	if s := notify.NewInfobipSender(notify.InfobipConfig{
		BaseURL: os.Getenv("FK_INFOBIP_BASE_URL"), APIKey: os.Getenv("FK_INFOBIP_API_KEY"),
		From: env("FK_SMS_FROM", "FitKlinci"),
	}); s != nil {
		d.SMS = s
	} else {
		slog.Warn("SMS sending is off: set FK_INFOBIP_BASE_URL and FK_INFOBIP_API_KEY to turn it on")
	}
	return d
}

func serve(svc web.Services, bg background) error {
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

	go everyMinute(ctx, bg)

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

// everyMinute runs the scheduled work (spec 8): creating next week's sessions on Sunday,
// the coach's weekly messages, daily reminders, and sending queued messages.
// Every step is safe to run more than once.
func everyMinute(ctx context.Context, bg background) {
	tick := func() {
		ws, n, err := bg.schedule.EnsureDue(ctx, time.Now())
		if err != nil {
			slog.Error("generating sessions", "err", err)
		} else if n > 0 {
			slog.Info("sessions created", "week", ws.Format("2006-01-02"), "new", n)
		}
		if err := bg.jobs.RunDue(ctx); err != nil {
			slog.Error("scheduled jobs", "err", err)
		}
		if n, err := bg.sender.RunOnce(ctx); err != nil {
			slog.Error("sending notifications", "err", err)
		} else if n > 0 {
			slog.Info("notifications sent", "count", n)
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
