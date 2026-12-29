// Package authz decides which role may do what. It knows nothing about
// who acts or on what; internal/service finds that out and asks here.
package authz

// Role is the role of a mikao user.
type Role string

// The roles, as the database stores them.
const (
	User       Role = "user"
	Admin      Role = "admin"
	Superadmin Role = "superadmin"
)

// Roles lists every role.
var Roles = []Role{User, Admin, Superadmin}

// Valid reports whether r is one of Roles.
func (r Role) Valid() bool {
	return r == User || r == Admin || r == Superadmin
}

// Values returns the roles as text, for the TypeScript of the pages.
func (Role) Values() []string {
	values := make([]string, 0, len(Roles))
	for _, role := range Roles {
		values = append(values, string(role))
	}
	return values
}

// Action is something that needs permission.
type Action int

// The rows of the table of roles in docs/admin/README.md, in its order.
const (
	// UseOwnAccounts is anything done with one's own Misskey accounts.
	UseOwnAccounts Action = iota + 1
	// ManageUser is to view, create, edit, disable, enable or delete
	// a user, or to reset their password.
	ManageUser
	// ChangeRole is to give an existing user another role.
	ChangeRole
	// ManageConnections is to view, disable or remove somebody
	// else's Misskey connections.
	ManageConnections
	// ChangeSettings is to read or change system settings.
	ChangeSettings
	// ReadAudit is to read the audit log.
	ReadAudit
)

// Allowed reports whether the role actor may take the action. subject is
// the role of the user it is done to; only ManageUser, ChangeRole and
// ManageConnections have one, the other actions ignore it. Whatever is
// unknown is refused.
func Allowed(actor Role, action Action, subject Role) bool {
	switch action {
	case UseOwnAccounts:
		return actor.Valid()
	case ManageUser, ManageConnections:
		return actor == Superadmin && subject.Valid() ||
			actor == Admin && subject == User
	case ChangeRole:
		return actor == Superadmin && subject.Valid()
	case ChangeSettings, ReadAudit:
		return actor == Superadmin
	}
	return false
}
