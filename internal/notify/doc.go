// Package notify sends email and SMS notifications.
//
// Code that changes something queues a message with Enqueue (the notifications
// table), usually in the same transaction as the change. The Dispatcher then
// sends queued messages every minute through an email sender (SMTP) and an SMS
// sender (Infobip). If a sender is not configured, its messages are logged and
// marked "skipped".
package notify
