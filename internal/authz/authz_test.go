package authz

import "testing"

// Every cell of the matrix, written out rather than computed.
func TestAllowed(t *testing.T) {
	const none, unknown = Role(""), Role("root")
	subjects := []Role{User, Admin, Superadmin, none, unknown}
	type row [5]bool // In the order of subjects.
	var (
		never     = row{}
		always    = row{true, true, true, true, true}
		ofUsers   = row{true, false, false, false, false}
		ofAnybody = row{true, true, true, false, false}
	)
	for action, want := range map[Action]map[Role]row{
		UseOwnAccounts:    {User: always, Admin: always, Superadmin: always},
		ManageUser:        {User: never, Admin: ofUsers, Superadmin: ofAnybody},
		ChangeRole:        {User: never, Admin: never, Superadmin: ofAnybody},
		ManageConnections: {User: never, Admin: ofUsers, Superadmin: ofAnybody},
		ChangeSettings:    {User: never, Admin: never, Superadmin: always},
		ReadAudit:         {User: never, Admin: never, Superadmin: always},
		0:                 {User: never, Admin: never, Superadmin: never},
		ReadAudit + 1:     {User: never, Admin: never, Superadmin: never},
	} {
		want[none], want[unknown] = never, never
		for actor, row := range want {
			for i, subject := range subjects {
				if got := Allowed(actor, action, subject); got != row[i] {
					t.Errorf("Allowed(%q, %d, %q) = %v", actor, action, subject, got)
				}
			}
		}
	}
}

func TestRoles(t *testing.T) {
	if len(Roles) != 3 {
		t.Errorf("got %v", Roles)
	}
	for _, role := range Roles {
		if !role.Valid() {
			t.Errorf("%q is not valid", role)
		}
	}
	for _, role := range []Role{"", "root", "Admin"} {
		if role.Valid() {
			t.Errorf("%q is valid", role)
		}
	}
}
