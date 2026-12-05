// Package packages handles monthly session packages (4, 8, 12, 16 or 20 sessions):
// ordering, payment confirmation by an admin, validity until the configured day
// of the next month, and using sessions in FIFO order (oldest package first).
//
// Not implemented yet (later phase). It will follow the same layout as
// internal/schedule: model types, service.go (rules), repository.go (SQL),
// with HTTP handlers in internal/web.
package packages
