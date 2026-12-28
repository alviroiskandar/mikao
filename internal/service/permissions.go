package service

import (
	"slices"

	"mikao/internal/authz"
)

// What follows tells an interface what to offer to whom. It is no
// permission: the operations decide for themselves, by the state of the
// database at that time.

// Administration is what a user may administer.
type Administration struct {
	// Roles are those of the users they may manage, and those they may
	// give to a new one. Nobody else but these users is shown to them.
	Roles             []authz.Role
	ManageConnections bool
	ReadAudit         bool
	ChangeSettings    bool
}

// AdministrationBy returns what the user may administer.
func AdministrationBy(user User) Administration {
	return Administration{
		Roles: manageableRoles(user.Role),
		ManageConnections: slices.ContainsFunc(authz.Roles, func(owner authz.Role) bool {
			return authz.Allowed(user.Role, authz.ManageConnections, owner)
		}),
		ReadAudit:      authz.Allowed(user.Role, authz.ReadAudit, ""),
		ChangeSettings: authz.Allowed(user.Role, authz.ChangeSettings, ""),
	}
}

func manageableRoles(actor authz.Role) []authz.Role {
	var roles []authz.Role
	for _, role := range authz.Roles {
		if authz.Allowed(actor, authz.ManageUser, role) {
			roles = append(roles, role)
		}
	}
	return roles
}

// UserActions is what somebody may do to a user.
type UserActions struct {
	Manage        bool // Rename, disable, enable and delete.
	ResetPassword bool
	DisableTOTP   bool
	ChangeRole    bool
}

// ActionsOn returns what the actor may do to the subject, who can be the
// same user.
func ActionsOn(actor, subject User) UserActions {
	manage := authz.Allowed(actor.Role, authz.ManageUser, subject.Role)
	return UserActions{
		Manage:        manage,
		ResetPassword: manage && actor.ID != subject.ID,
		DisableTOTP:   manage && actor.ID != subject.ID && subject.TOTP,
		ChangeRole:    authz.Allowed(actor.Role, authz.ChangeRole, subject.Role),
	}
}
