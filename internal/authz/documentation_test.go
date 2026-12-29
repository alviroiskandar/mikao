package authz

import (
	"os"
	"strings"
	"testing"
)

// The table of roles that administrators read has a row for each action, in
// the order of the constants, and says what Allowed does.
func TestRolesAreDocumented(t *testing.T) {
	content, err := os.ReadFile("../../docs/admin/README.md")
	if err != nil {
		t.Fatal(err)
	}
	_, section, _ := strings.Cut(string(content), "\n## Roles\n")
	section, _, _ = strings.Cut(section, "\n## ")
	var rows [][]string
	for line := range strings.Lines(section) {
		if !strings.HasPrefix(line, "|") {
			continue
		}
		cells := strings.Split(strings.Trim(strings.TrimSpace(line), "|"), "|")
		for i := range cells {
			cells[i] = strings.TrimSpace(cells[i])
		}
		rows = append(rows, cells)
	}
	if len(rows) < 2 || strings.Join(rows[0], " ") != "Action `user` `admin` `superadmin`" {
		t.Fatalf("no table of roles in %q", rows)
	}
	rows = rows[2:]

	describe := func(actor Role, action Action) string {
		var of []string
		for _, subject := range Roles {
			if Allowed(actor, action, subject) {
				of = append(of, "`"+string(subject)+"`")
			}
		}
		switch len(of) {
		case 0:
			return "no"
		case len(Roles):
			return "yes"
		}
		return "of role " + strings.Join(of, ", ")
	}
	actions := 0
	// Whatever is not an action is refused to superadmins as well.
	for action := Action(1); describe(Superadmin, action) != "no"; action++ {
		actions++
		if actions > len(rows) {
			continue
		}
		row := rows[action-1]
		for i, role := range Roles {
			if want := describe(role, action); row[i+1] != want {
				t.Errorf("%q: the table says %q for %s, but it is %q", row[0], row[i+1], role, want)
			}
		}
	}
	if actions != len(rows) {
		t.Errorf("the table has %d actions, but there are %d", len(rows), actions)
	}
}
