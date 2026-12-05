// Package parents manages parent accounts: enrollment (the first sign-up form),
// login with a one-time code sent to the phone, and parent sessions.
//
// Layers: parents.go is the model and validation, Service (service.go) holds the rules,
// Repository (repository.go) runs the SQL, and the HTTP handlers live in internal/web.
package parents
