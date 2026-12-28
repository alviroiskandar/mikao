package main

import (
	"regexp"
	"strings"
	"testing"

	"mikao/internal/api"
	"mikao/internal/authz"
	"mikao/internal/service"
)

func TestAuditList(t *testing.T) {
	c := newCLI(t)
	alice := c.add("alice", authz.User)
	t.Setenv("SUDO_USER", "")
	t.Setenv("MIKAO_OPERATOR", "carol")
	c.run(exitOK, "", "user", "rename", "alice", "alicia")
	c.run(exitOK, "", "user", "disable", "alicia")
	actor, err := currentOSUser()
	if err != nil || !strings.HasSuffix(actor, " (carol)") {
		t.Fatalf("got the actor %q, %v", actor, err)
	}

	out, errOut := c.run(exitOK, "", "audit", "list", "--limit", "2")
	want := `^TIME +KIND +ACTOR +ACTION +SUBJECT  DETAILS\n` +
		`\S+ \S+ \S+  command_line  ` + regexp.QuoteMeta(actor) + `  user\.disable  alicia\n` +
		`\S+ \S+ \S+  command_line  ` + regexp.QuoteMeta(actor) + `  user\.rename   alicia   from=alice to=alicia\n$`
	if !regexp.MustCompile(want).MatchString(out) {
		t.Errorf("got\n%s", out)
	}
	next := regexp.MustCompile(`--after (\S+)\n$`).FindStringSubmatch(errOut)
	if next == nil {
		t.Fatalf("no word of the next page: %q", errOut)
	}
	out, _ = c.run(exitOK, "", "audit", "list", "--json", "--after", next[1])
	page := decode[api.Page[api.AuditEntry]](t, out)
	if len(page.Items) != 1 || page.Next != nil {
		t.Fatalf("the last page: got %s", out)
	}
	if got := page.Items[0]; got.Action != service.ActionUserCreate || got.Actor.Name != "test" || got.Actor.ID != nil ||
		got.Subject.ID == nil || *got.Subject.ID != alice.ID.String() || got.Details["role"] != "user" {
		t.Errorf("got %+v", got)
	}
}

// What the database holds must not control the terminal.
func TestAuditListIsSafeToPrint(t *testing.T) {
	c := newCLI(t)
	const evil = "a\x1b[2J\u009b2J\nb\u202e"
	_, err := c.pool.Exec(t.Context(), `INSERT INTO audit_log (id, actor_kind, actor_name, action, subject_name, details)
		VALUES (gen_random_uuid(), 'command_line', $1, $1, $1, jsonb_build_object('key', $1::text))`, evil)
	if err != nil {
		t.Fatal(err)
	}
	table, _ := c.run(exitOK, "", "audit", "list")
	asJSON, _ := c.run(exitOK, "", "audit", "list", "--json")
	for _, out := range []string{table, asJSON} {
		if strings.ContainsAny(out, "\x1b\u009b\u202e") {
			t.Errorf("got %q", out)
		}
	}
	if strings.Count(table, "\n") != 2 {
		t.Errorf("a name broke the line: %q", table)
	}
	if got := decode[api.Page[api.AuditEntry]](t, asJSON).Items[0]; got.Subject.Name != evil || got.Details["key"] != evil {
		t.Errorf("JSON changed the text: %+v", got)
	}
}
