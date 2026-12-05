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

- **Phase 4 (trials and notifications):** free trial sessions, sending email and SMS,
  messages for parents and the coach, scheduled reminders, and a monthly payment overview.
- **Phase 5 (coach tools):** children and parents list with editing, deactivating and deleting,
  adding and removing kids in sessions, attendance, reports, CSV export for Excel, daily backups.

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
- **Payment overview** (`/admin/report`): for one month, who paid (with the total), whose package
  is waiting for payment, and which kids have no paid package yet.
- **Trial session** (`/trial`): public form, open from Monday 10:00 (when regular booking closes) for
  sessions of the current week that have a free spot (total capacity minus all kids). One trial per child,
  recognised by the parent's phone and the birth year; kids who are already enrolled cannot book one.
  The parent gets a confirmation and the coach a notice.
- **Trials list** (`/admin/trials`): trials of the last 60 days and upcoming ones; the coach marks
  "came" and "enrolled", and sees how many came and enrolled.
- **Notifications:** every change queues a message in the `notifications` table, and every minute the
  app sends what is queued: email over SMTP, SMS through Infobip. A failed message is tried 3 times.
  If a channel is not set up (see the environment variables), its messages are marked "skipped".
  Parents get: payment details, payment confirmation, login codes, booking results with the new
  balance (with a warning when 1 or 0 sessions are left), cancellation confirmations, trial confirmations,
  on the 25th a reminder to buy next month's package, and on the 1st and 7th a note about sessions
  that expire on the 10th. Parent messages respect the on/off switch in settings.
  The coach gets (at "Coach email" from settings): new purchases, cancellations, new trials,
  on Sunday at 20:00 a text to paste into the parents' Viber group, and on Monday at 10:00 the week
  overview with names, birth years and age warnings.
- **Scheduled jobs** are recorded in the `job_runs` table, so restarting the app never sends the same
  reminder twice. A weekly message more than 12 hours late (the app was down) is skipped.
- **Children and parents** (`/admin/children`): all children with parent, phone and remaining sessions,
  with search. The detail page shows the family, packages and booked sessions, and lets the coach edit
  the child and parent, deactivate a child (hidden from the portal, no booking, no reminders) or delete it.
  Deleting the last child also deletes the parent with all their data (packages, bookings, messages,
  trials booked with their phone, login codes); the audit log keeps only ids (right to erasure).
- **Coach booking** on the Sessions page: add any active kid to a session (also outside the booking
  window, capacity and package are still checked), remove a kid at any time (the session goes back to
  the package, the parent gets a message), and after a session starts mark "came" / "did not come".
  A no-show still uses the session.
- **Reports** (`/admin/stats`): the last 6 months with revenue, kids with a paid package, sessions held,
  occupancy, no-shows and trials (came / enrolled).
- **CSV export** (on the Reports page): children and parents, payments, bookings and trials for a month.
  The files open directly in Excel (UTF-8, columns separated by `;`).
- **Daily backup:** every day after 03:00 the app writes a copy of the database to the `backups` folder
  next to the database file and keeps the last 14 copies.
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

To test the parent side without an SMS account, start the app with `FK_DEV=1` so parent login
codes are printed in the terminal:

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
| `FK_BASE_URL` | – | public address, e.g. `https://fitklinci.rs`, used for links in messages |
| `FK_SMTP_HOST`, `FK_SMTP_PORT` | –, `587` | email server (port 465 = TLS, 587 = STARTTLS) |
| `FK_SMTP_USER`, `FK_SMTP_PASS` | – | email server login |
| `FK_SMTP_FROM` | – | sender, e.g. `Fit Klinci <info@fitklinci.rs>` |
| `FK_INFOBIP_BASE_URL`, `FK_INFOBIP_API_KEY` | – | Infobip account API address and key, for SMS |
| `FK_SMS_FROM` | `FitKlinci` | SMS sender name |
| `FK_BACKUP_DIR` | `backups` next to the database | folder for daily backups; `off` turns them off |

Passwords and API keys go only into environment variables on the server, never into the code or git.

**Backup:** the app makes a daily copy in `backups/`. On a real server, also copy that folder to another
machine or cloud storage now and then. To restore, stop the app and put a backup file in place of `fitklinci.db`.

## Assumptions (open questions from the spec, chapter 13)

These are temporary decisions so work can continue. All of them can change later.

- **Session price:** set to 1000 RSD, no discounts. Change it in settings.
- **Multiple coaches:** you can create several admin accounts, all with the same rights.
- **Cancelled session (holiday):** the coach cancels it manually on the Sessions page; generating again does not bring it back.
  Booked kids get the session back in their package, with no extra validity.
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
internal/notify/        notification queue, dispatcher.go (sends every minute), sender.go (SMTP, Infobip)
internal/bookings/      weekly session booking, capacity, FIFO, cancellation
internal/trials/        trial sessions for new kids
internal/jobs/          scheduled jobs: Viber text, week overview, daily reminders, daily backup
internal/reports/       monthly statistics and CSV exports
internal/web/           HTTP layer: server.go (router), admin*.go (coach pages), public.go
                        (enrollment, parent login), portal.go (parent pages), portal_book.go
                        (booking), trials.go (trial form and list), admin_children.go (children
                        and parents), admin_stats.go (reports, CSV), templates/, static/
```

Tech: Go, `chi` (routing), `modernc.org/sqlite` (SQLite without CGO), `goose` (migrations),
`html/template` (pages are rendered on the server, fast even on phones).
