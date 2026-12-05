// Package bookings handles weekly session booking by parents: the booking window,
// capacity checks, taking sessions from packages in FIFO order, and cancellation.
//
// Layers: bookings.go is the model and the pure rules, Service (service.go) holds
// the rules that need the database, Repository (repository.go) runs the SQL,
// and the HTTP handlers live in internal/web.
package bookings
