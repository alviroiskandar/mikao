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
	// ErrAlreadyConnected means that the owner has a connection to the
	// account, or one with the same name on the same server.
	ErrAlreadyConnected = errors.New("the account is already connected")
	// ErrSeveralOwners means that several users have connected the
	// account, and the actor did not say whose connection to take.
	ErrSeveralOwners = errors.New("several users have connected this account")
	// ErrOtherAccount means that a new key belongs to another account
	// than the connection.
	ErrOtherAccount = errors.New("the key belongs to another account")
	// ErrDisabledByAdministrator means that the owner has to wait until
	// an administrator enables the connection.
	ErrDisabledByAdministrator = errors.New("an administrator has disabled the connection")
	// ErrDisabled means that the owner has disabled the connection.
	ErrDisabled = errors.New("the connection is disabled")
	// ErrKeyInvalid means that Misskey refused the connection's key
	// earlier, so that it needs a new one.
	ErrKeyInvalid = errors.New("the connection needs a new key")
	// ErrTimelineOff means that the server or a role of the account turns
	// the timeline off.
	ErrTimelineOff = errors.New("the server has turned this timeline off for the account")
	// ErrUserUnresolved means that the account's server does not know a
	// user of another server, and could not get them from there either.
	ErrUserUnresolved = errors.New("the account's server cannot find this user on the other server")
	// ErrListHidden means that a user does not let the account see who
	// follows them or whom they follow.
	ErrListHidden = errors.New("the user hides this list from the account")
	// ErrBlocked means that a user has blocked the account.
	ErrBlocked = errors.New("the user blocks the account")
	// ErrBlocking means that the account has blocked a user.
	ErrBlocking = errors.New("the account blocks the user")
	// ErrNoFollowRequest means that a user does not ask to follow the
	// account, or not any more.
	ErrNoFollowRequest = errors.New("the user does not ask to follow the account")
	// ErrNotApproved means that a MiAuth request was not approved, or
	// that its key was collected before.
	ErrNotApproved = errors.New("the server knows of no approval")
	// ErrNoSession means that a token belongs to no session, or to one
	// that has ended.
	ErrNoSession = errors.New("not logged in")
	// ErrSettingChanged means that a setting no longer has the value the
	// actor has seen.
	ErrSettingChanged = errors.New("the setting has been changed in the meantime")
	// ErrSettingUnreadable means that the database holds a value which
	// mikao does not understand.
	ErrSettingUnreadable = errors.New("the stored value of a setting cannot be read")
	// ErrConnectionsClosed means that the settings allow no new
	// connections.
	ErrConnectionsClosed = errors.New("no further accounts may be connected")
	// ErrServerNotAllowed means that the settings do not list the server.
	ErrServerNotAllowed = errors.New("accounts on this server may not be connected")
	// ErrTooManyConnections means that the owner has as many connections
	// as the settings allow.
	ErrTooManyConnections = errors.New("the user has as many connections as allowed")
)

// InputError means that a value cannot be accepted.
type InputError struct {
	Field   string // the parameter, such as "name"
	Problem string // completes a sentence that begins with the field
}

func (e *InputError) Error() string { return e.Field + " " + e.Problem }

// UnrevokedKeyError means that an operation failed for the reason in Err
// after a server had given mikao a key, which could not be revoked. The
// user can revoke it there.
type UnrevokedKeyError struct {
	Err error
	// Cause says why the key may still be valid. It is not part of the
	// chain, or it could be taken for the reason of the failure.
	Cause error
}

func (e *UnrevokedKeyError) Error() string {
	return e.Err.Error() + "; the key that was approved could not be revoked: " + e.Cause.Error()
}

func (e *UnrevokedKeyError) Unwrap() error { return e.Err }
