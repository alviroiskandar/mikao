package service

import "errors"

// The errors that callers turn into messages, besides InputError. Any
// other error is a failure of mikao or its database.
var (
	// ErrNotFound means that there is no such thing, or that the
	// actor may not know that there is.
	ErrNotFound = errors.New("not found")
	// ErrNotAllowed means that the actor may not do this. It is also
	// the answer to an actor who was disabled or deleted meanwhile.
	ErrNotAllowed = errors.New("not allowed")
	// ErrNameTaken means that another user has the name, perhaps in
	// other case.
	ErrNameTaken = errors.New("the name is taken")
	// ErrLastSuperadmin means that nobody could administer mikao
	// afterwards.
	ErrLastSuperadmin = errors.New("this is the last enabled superadmin")
	// ErrSuperadminExists means that mikao is already set up.
	ErrSuperadminExists = errors.New("there is a superadmin already")
	// ErrWrongPassword means that a login or one's current password
	// is wrong. For a login it also stands for an unknown name and a
	// disabled user.
	ErrWrongPassword = errors.New("wrong password")
	// ErrNoSession means that a token belongs to no session, or to one
	// that has ended.
	ErrNoSession = errors.New("not logged in")
)

// InputError means that a value cannot be accepted.
type InputError struct {
	Field   string // the parameter, such as "name"
	Problem string // completes a sentence that begins with the field
}

func (e *InputError) Error() string { return e.Field + " " + e.Problem }
