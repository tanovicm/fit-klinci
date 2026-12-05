// Package notify sends email and SMS notifications to parents through a queue
// (the notifications table), respecting the global on/off switch in settings.
//
// Not implemented yet (later phase). It will follow the same layout as
// internal/schedule: model types, service.go (rules), repository.go (SQL),
// with HTTP handlers in internal/web.
package notify
