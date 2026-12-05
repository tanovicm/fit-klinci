// Package bookings handles weekly session booking by parents: the booking window
// (opens Sunday evening, closes Monday morning), capacity checks, cancellation
// and attendance.
//
// Not implemented yet (later phase). It will follow the same layout as
// internal/schedule: model types, service.go (rules), repository.go (SQL),
// with HTTP handlers in internal/web.
package bookings
