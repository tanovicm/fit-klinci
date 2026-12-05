// Package notify puts email and SMS notifications to parents into a queue
// (the notifications table), respecting the global on/off switch in settings.
//
// Phase 2 only queues messages. Actually sending them through an email or SMS
// provider comes in a later phase.
package notify
