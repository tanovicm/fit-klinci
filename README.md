# Fit Klinci

Web app for enrolling kids, selling monthly session packages and weekly training session booking.
It replaces the current Google Sheets + Apps Script setup.

Done so far:
- **Phase 1 (foundation):** data model, database, coach (admin) login, settings and automatic
  weekly session creation.
- **Phase 2 (parents):** enrollment form, parent login with a one-time code, parent portal with
  the session balance, buying packages, and payment confirmation by the coach.
- **Phase 3 (bookings):** weekly booking calendar for parents, capacity, taking sessions from
  packages in FIFO order, cancelling until midnight before the session day.

Trial sessions and actually sending emails/SMS come in later phases.

The user interface is in Serbian (Latin script). All code, comments and logs are in English.
User-facing strings produced in Go live in `internal/text`; the rest of the UI text is in
the HTML templates in `internal/web/templates`.

## What's inside

- **Database:** SQLite, a single file (`fitklinci.db`). No separate database server needed.
  The schema is written so it can easily move to PostgreSQL later.
- **Coach login:** email + password (stored as a bcrypt hash), 14-day cookie session,
  protection against cross-site requests (CSRF) and a limit of 10 login attempts per 15 minutes.
- **Settings** (`/admin/settings`): session price, capacity, package validity day, training days and times,
  session length, booking open and close times, age gap warning, parent notification switch,
  payment details.
- **Sessions** (`/admin/sessions`): week view, a button to create the week's sessions, cancelling and
  reopening a single session (holiday, sick day), adding an extra session.
- **Automatic session creation:** every minute the app checks whether Sunday 20:00
  (or the time from settings) has passed and then creates the sessions for the next week.
  If the server was down, it does this as soon as it starts. Running it again never creates
  duplicate sessions and never brings back sessions the coach cancelled.
- **Enrollment** (`/enroll`): public form with the child, the parent and the first package.
  It creates the parent, the child and a package waiting for payment, and shows the payment details.
- **Parent login** (`/login`): the parent types their phone number and gets a 6-digit code
  (valid 10 minutes, at most 5 tries). The session lasts 60 days.
- **Parent portal** (`/portal`): each child (first name only) with the remaining sessions and packages,
  buying a package for the current or next month, adding another child.
- **Payments** (`/admin/payments`): packages waiting for payment, with "Paid" and "Cancel" buttons.
  A parent can also cancel their own package while it waits for payment.
- **Booking** (`/portal/book`): the week that is open for booking (next week from Sunday 20:00,
  otherwise the current week), with free spots and the birth years of booked kids in each session.
  The parent ticks sessions and books them at once; each session shows if it worked and why not.
  A session is taken from the oldest paid package that is still valid on that day.
  Booking stays possible after Monday 10:00 while there are free spots.
  Cancelling is possible until midnight before the session day; the session goes back to the package.
- **Coach view of sessions** shows the booked kids, their birth years and a warning when the
  birth years differ more than the setting allows. When the coach cancels a session, its bookings
  are cancelled and the sessions go back to the packages.
- **Notifications** are only queued in the `notifications` table for now (payment details,
  payment confirmation, login codes). Sending them comes in a later phase.
- All times are calculated in Belgrade time (including daylight saving time) and stored in UTC.

## Running on your computer

1. Install Go (version 1.26 or newer): <https://go.dev/dl/>
2. In the project folder run:

   ```sh
   FK_ADMIN_EMAIL=you@example.com FK_ADMIN_PASSWORD='some-long-password' go run ./cmd/fitklinci
   ```

   On the first run this creates a coach account with that email and password (at least 10 characters).
   After that, `go run ./cmd/fitklinci` is enough.
3. Open <http://localhost:8080/admin/login> and log in.

To test the parent side, start the app with `FK_DEV=1` so parent login codes are printed in the terminal
(SMS sending does not exist yet):

```sh
FK_DEV=1 go run ./cmd/fitklinci
```

Then open <http://localhost:8080/enroll>, enroll a child, and log in at <http://localhost:8080/login>
with the same phone number. The code appears in the terminal as `DEV ONLY: parent login code`.

### Useful commands

| Command | What it does |
|---|---|
| `go run ./cmd/fitklinci` | starts the app |
| `go run ./cmd/fitklinci admin you@example.com` | creates a new coach or changes a password (asks for the password) |
| `go run ./cmd/fitklinci generate 2026-12-07` | creates sessions right away for the week containing that date |
| `go test ./...` | runs the automated tests |
| `go build -o fitklinci ./cmd/fitklinci` | builds a single executable for the server |

### Environment variables

| Variable | Default | Meaning |
|---|---|---|
| `FK_DB` | `fitklinci.db` | path to the database file |
| `FK_ADDR` | `:8080` | address and port the app listens on |
| `FK_ADMIN_EMAIL`, `FK_ADMIN_PASSWORD` | – | first coach, created only if no coach exists yet |
| `FK_SECURE_COOKIES` | – | set to `1` when the site runs over HTTPS |
| `FK_DEV` | – | set to `1` on your own computer to see parent login codes in the terminal (never on the real server) |

**Backup:** copy the `fitklinci.db` file (while the app is stopped), or run
`sqlite3 fitklinci.db ".backup copy.db"` while it is running. Automatic daily backups come in a later phase.

## Assumptions (open questions from the spec, chapter 13)

These are temporary decisions so work can continue. All of them can change later.

- **Session price:** set to 1000 RSD, no discounts. Change it in settings.
- **Multiple coaches:** you can create several admin accounts, all with the same rights.
- **Cancelled session (holiday):** the coach cancels it manually on the Sessions page; generating again does not bring it back.
  What happens to booked kids (returning the session to their package) is handled in Phase 3.
- **Only one session can exist at a given time** (one location, one coach).
- **Capacity or schedule changes** apply to weeks created after the change; existing sessions stay as they are.

## Code structure

The code is split into layers. Each layer only talks to the one below it:

```
web (HTTP handlers)  →  service (business rules)  →  repository (SQL)  →  SQLite
```

- **Handlers** (`internal/web`) read the request, call a service and render a page. No SQL here.
- **Services** (`service.go` in each package) hold the rules: validation, what is allowed,
  transactions and the audit log.
- **Repositories** (`repository.go` in each package) only run SQL queries.

```
cmd/fitklinci/          app startup: creates the services and starts the server and commands
internal/store/         database setup, migrations (migrations/*.sql), transactions, audit log
internal/text/          Serbian user-facing strings used by Go code
internal/apperr/        marks errors that can be shown to the user (form validation)

internal/auth/          admin accounts and login: auth.go (service), repository.go, limiter.go
internal/settings/      settings model and validation (settings.go), service.go, repository.go
internal/schedule/      week planning math (schedule.go), service.go, repository.go (+ tests)
internal/parents/       enrollment, phone login with a one-time code, parent sessions
internal/children/      kids enrolled by parents
internal/packages/      monthly packages: ordering, payment confirmation, balance
internal/notify/        notification queue (sending comes later)
internal/bookings/      weekly session booking, capacity, FIFO, cancellation
internal/web/           HTTP layer: server.go (router), admin*.go (coach pages), public.go
                        (enrollment, parent login), portal.go (parent pages), portal_book.go
                        (booking), templates/, static/

Not implemented yet (has a doc.go describing what it will do):
internal/trials/        trial sessions for new kids
```

Tech: Go, `chi` (routing), `modernc.org/sqlite` (SQLite without CGO), `goose` (migrations),
`html/template` (pages are rendered on the server, fast even on phones).
