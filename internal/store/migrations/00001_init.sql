-- Osnovni model podataka (specifikacija, poglavlje 5).
-- Pisano tako da radi u SQLite-u, a da se lako prenese na PostgreSQL:
-- ENUM vrednosti su TEXT + CHECK, vremena su u UTC.

-- +goose Up
CREATE TABLE admins (
    id            INTEGER PRIMARY KEY,
    email         TEXT NOT NULL UNIQUE,
    password_hash TEXT NOT NULL,
    created_at    TIMESTAMP NOT NULL
);

CREATE TABLE admin_sessions (
    token_hash TEXT PRIMARY KEY,
    admin_id   INTEGER NOT NULL REFERENCES admins(id) ON DELETE CASCADE,
    expires_at TIMESTAMP NOT NULL,
    created_at TIMESTAMP NOT NULL
);

CREATE TABLE parents (
    id             INTEGER PRIMARY KEY,
    full_name      TEXT NOT NULL,
    phone_norm     TEXT NOT NULL UNIQUE,
    email          TEXT,
    notify_channel TEXT NOT NULL DEFAULT 'sms' CHECK (notify_channel IN ('email', 'sms')),
    consent_at     TIMESTAMP NOT NULL,
    created_at     TIMESTAMP NOT NULL
);

CREATE TABLE children (
    id         INTEGER PRIMARY KEY,
    parent_id  INTEGER NOT NULL REFERENCES parents(id) ON DELETE CASCADE,
    full_name  TEXT NOT NULL,
    birth_year INTEGER NOT NULL,
    active     BOOLEAN NOT NULL DEFAULT TRUE,
    created_at TIMESTAMP NOT NULL
);
CREATE INDEX children_parent_idx ON children(parent_id);

CREATE TABLE settings (
    key   TEXT PRIMARY KEY,
    value TEXT NOT NULL
);

CREATE TABLE sessions (
    id          INTEGER PRIMARY KEY,
    starts_at   TIMESTAMP NOT NULL UNIQUE,
    ends_at     TIMESTAMP NOT NULL,
    cap_regular INTEGER NOT NULL DEFAULT 4,
    cap_total   INTEGER NOT NULL DEFAULT 5,
    status      TEXT NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'cancelled'))
);

CREATE TABLE week_windows (
    id             INTEGER PRIMARY KEY,
    week_start     DATE NOT NULL UNIQUE,
    opens_at       TIMESTAMP NOT NULL,
    closes_at      TIMESTAMP NOT NULL,
    trial_opens_at TIMESTAMP NOT NULL
);

CREATE TABLE packages (
    id                INTEGER PRIMARY KEY,
    child_id          INTEGER NOT NULL REFERENCES children(id) ON DELETE CASCADE,
    month             DATE NOT NULL,
    size              INTEGER NOT NULL CHECK (size IN (4, 8, 12, 16, 20)),
    price_per_session INTEGER NOT NULL,
    amount            INTEGER NOT NULL,
    status            TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'paid', 'cancelled')),
    paid_at           TIMESTAMP,
    valid_until       TIMESTAMP NOT NULL,
    created_at        TIMESTAMP NOT NULL
);
CREATE INDEX packages_child_idx ON packages(child_id, month);

CREATE TABLE bookings (
    id           INTEGER PRIMARY KEY,
    child_id     INTEGER NOT NULL REFERENCES children(id) ON DELETE CASCADE,
    session_id   INTEGER NOT NULL REFERENCES sessions(id),
    package_id   INTEGER NOT NULL REFERENCES packages(id),
    status       TEXT NOT NULL DEFAULT 'booked' CHECK (status IN ('booked', 'cancelled', 'attended', 'no_show')),
    created_at   TIMESTAMP NOT NULL,
    cancelled_at TIMESTAMP
);
CREATE UNIQUE INDEX bookings_active_uniq ON bookings(child_id, session_id) WHERE status = 'booked';
CREATE INDEX bookings_session_idx ON bookings(session_id);
CREATE INDEX bookings_package_idx ON bookings(package_id);

CREATE TABLE trial_bookings (
    id          INTEGER PRIMARY KEY,
    session_id  INTEGER NOT NULL REFERENCES sessions(id),
    child_name  TEXT NOT NULL,
    birth_year  INTEGER NOT NULL,
    parent_name TEXT NOT NULL,
    phone       TEXT NOT NULL,
    email       TEXT,
    attended    BOOLEAN,
    enrolled    BOOLEAN,
    created_at  TIMESTAMP NOT NULL
);
CREATE INDEX trial_bookings_session_idx ON trial_bookings(session_id);

CREATE TABLE notifications (
    id         INTEGER PRIMARY KEY,
    parent_id  INTEGER REFERENCES parents(id) ON DELETE SET NULL,
    channel    TEXT NOT NULL CHECK (channel IN ('email', 'sms')),
    to_addr    TEXT NOT NULL,
    subject    TEXT NOT NULL DEFAULT '',
    body       TEXT NOT NULL,
    status     TEXT NOT NULL DEFAULT 'queued' CHECK (status IN ('queued', 'sent', 'failed', 'skipped')),
    created_at TIMESTAMP NOT NULL,
    sent_at    TIMESTAMP
);
CREATE INDEX notifications_status_idx ON notifications(status);

CREATE TABLE login_codes (
    phone_norm TEXT PRIMARY KEY,
    code_hash  TEXT NOT NULL,
    expires_at TIMESTAMP NOT NULL,
    attempts   INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE audit_log (
    id         INTEGER PRIMARY KEY,
    actor      TEXT NOT NULL,
    action     TEXT NOT NULL,
    entity     TEXT NOT NULL,
    entity_id  INTEGER,
    data       TEXT,
    created_at TIMESTAMP NOT NULL
);

-- +goose Down
DROP TABLE audit_log;
DROP TABLE login_codes;
DROP TABLE notifications;
DROP TABLE trial_bookings;
DROP TABLE bookings;
DROP TABLE packages;
DROP TABLE week_windows;
DROP TABLE sessions;
DROP TABLE settings;
DROP TABLE children;
DROP TABLE parents;
DROP TABLE admin_sessions;
DROP TABLE admins;
