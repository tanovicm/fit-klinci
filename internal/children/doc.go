// Package children manages the kids enrolled by parents: name, birth year
// and whether the child is active.
//
// Layers: children.go is the model and validation, Repository (repository.go) runs the SQL.
// Children are created through the parents service (enrollment) and the parent portal.
package children
