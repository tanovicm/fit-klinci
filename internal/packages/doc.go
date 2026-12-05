// Package packages handles monthly session packages (4, 8, 12, 16 or 20 sessions):
// ordering, payment confirmation by an admin, validity until the configured day
// of the next month, and the remaining balance.
//
// Layers: packages.go is the model and the pure calculations, Service (service.go)
// holds the rules, Repository (repository.go) runs the SQL.
//
// Using sessions in FIFO order (oldest package first) comes with bookings in a later phase.
package packages
