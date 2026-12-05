// Fit Klinci – veb aplikacija za upis dece i prijavu na treninge.
//
// Upotreba:
//
//	fitklinci                       pokreće server (podrazumevano)
//	fitklinci admin EMAIL           pravi admina ili menja lozinku (lozinka iz FK_ADMIN_PASSWORD ili se unosi)
//	fitklinci generisi [DATUM]      pravi termine za nedelju u kojoj je DATUM (npr. 2026-12-07)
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
	"strings"
	"syscall"
	"time"

	"github.com/tanovicm/fit-klinci/internal/auth"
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
		fmt.Fprintln(os.Stderr, "Greška:", err)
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

	cmd := ""
	if len(args) > 0 {
		cmd = args[0]
	}
	switch cmd {
	case "", "server":
		return serve(db)
	case "admin":
		if len(args) < 2 {
			return errors.New("upotreba: fitklinci admin EMAIL")
		}
		pw := os.Getenv("FK_ADMIN_PASSWORD")
		if pw == "" {
			fmt.Print("Nova lozinka (bar 10 znakova): ")
			line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
			pw = strings.TrimRight(line, "\r\n")
		}
		if err := auth.CreateOrUpdateAdmin(ctx, db, args[1], pw); err != nil {
			return err
		}
		fmt.Println("Admin sačuvan:", args[1])
		return nil
	case "generisi":
		st, err := settings.Load(ctx, db)
		if err != nil {
			return err
		}
		day := time.Now()
		if len(args) > 1 {
			if day, err = time.ParseInLocation("2006-01-02", args[1], schedule.Loc); err != nil {
				return errors.New("datum mora biti u obliku 2026-12-07")
			}
		}
		ws := schedule.WeekStart(day)
		n, err := schedule.Generate(ctx, db, ws, st, "cli")
		if err != nil {
			return err
		}
		fmt.Printf("Nedelja od %s: napravljeno novih termina: %d\n", ws.Format("02.01.2006."), n)
		return nil
	default:
		return fmt.Errorf("nepoznata komanda %q", cmd)
	}
}

func serve(db *sql.DB) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// Prvi admin iz promenljivih okruženja, ako još nijedan ne postoji.
	if email := os.Getenv("FK_ADMIN_EMAIL"); email != "" {
		n, err := auth.CountAdmins(ctx, db)
		if err != nil {
			return err
		}
		if n == 0 {
			if err := auth.CreateOrUpdateAdmin(ctx, db, email, os.Getenv("FK_ADMIN_PASSWORD")); err != nil {
				return fmt.Errorf("pravljenje prvog admina: %w", err)
			}
			slog.Info("napravljen prvi admin", "email", email)
		}
	}

	go weekGenerator(ctx, db)

	srv, err := web.New(db, env("FK_SECURE_COOKIES", "") == "1")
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
	slog.Info("server pokrenut", "adresa", addr)
	if err := hs.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// weekGenerator svakog minuta proverava da li treba napraviti termine za narednu nedelju
// (nedeljom u vreme otvaranja prijave). Bezbedno je pokretati ga više puta.
func weekGenerator(ctx context.Context, db *sql.DB) {
	tick := func() {
		ws, n, err := schedule.EnsureDue(ctx, db, time.Now())
		if err != nil {
			slog.Error("generisanje termina", "err", err)
		} else if n > 0 {
			slog.Info("napravljeni termini", "nedelja", ws.Format("2006-01-02"), "novih", n)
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
