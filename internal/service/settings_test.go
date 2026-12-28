package service_test

import (
	"errors"
	"maps"
	"strings"
	"testing"

	"mikao/internal/authz"
	"mikao/internal/netguard"
	"mikao/internal/password"
	"mikao/internal/service"
)

const servers, connections, perUser = "allowed-servers", "new-connections", "connections-per-user"

// newSettingsFixture has a guard that lets one development server use
// plain HTTP.
func newSettingsFixture(t *testing.T) (*fixture, *netguard.Guard) {
	t.Helper()
	guard, err := netguard.New("misskey.localhost:4101")
	if err != nil {
		t.Fatal(err)
	}
	f := newFixture(t)
	f.restart(guard, "")
	return f, guard
}

func (f *fixture) setting(name string) string {
	f.t.Helper()
	setting, err := f.GetSetting(f.t.Context(), commandLine, name)
	if err != nil {
		f.t.Fatal(err)
	}
	return setting.Value
}

func (f *fixture) set(name, value string) {
	f.t.Helper()
	if _, err := f.ChangeSetting(f.t.Context(), commandLine, name, value, nil); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) countSettings() (n int) {
	f.t.Helper()
	f.scan(&n, "SELECT count(*) FROM settings")
	return n
}

func TestSettingsPermissions(t *testing.T) {
	t.Parallel()
	f, _ := newSettingsFixture(t)
	actors := map[string]service.Actor{"nobody": {}, "command line": commandLine}
	for _, role := range authz.Roles {
		actors[string(role)] = service.AsUser(f.add(string(role), role).ID)
	}
	before := f.countAudit()
	for name, actor := range actors {
		want := service.ErrNotAllowed
		if name == "command line" || name == string(authz.Superadmin) {
			want = nil
		}
		_, listErr := f.ListSettings(t.Context(), actor)
		_, getErr := f.GetSetting(t.Context(), actor, connections)
		_, changeErr := f.ChangeSetting(t.Context(), actor, connections, "false", nil)
		_, resetErr := f.ResetSetting(t.Context(), actor, connections)
		for what, err := range map[string]error{"list": listErr, "get": getErr, "change": changeErr, "reset": resetErr} {
			if !errors.Is(err, want) {
				t.Errorf("%s as %s: got %v, want %v", what, name, err, want)
			}
		}
	}
	if got := f.countAudit() - before; got != 4 {
		t.Errorf("got %d audit entries, want those of two changes by two actors", got)
	}
}

// The definitions have to agree with themselves.
func TestSettingDefaults(t *testing.T) {
	t.Parallel()
	f, _ := newSettingsFixture(t)
	list, err := f.ListSettings(t.Context(), commandLine)
	if err != nil || len(list) != 3 {
		t.Fatalf("got %v, %v", list, err)
	}
	for _, setting := range list {
		if setting.Value != setting.Default || setting.Title == "" || setting.Description == "" {
			t.Errorf("got %+v", setting)
		}
		change, err := f.ChangeSetting(t.Context(), commandLine, setting.Name, setting.Default, nil)
		if err != nil || change.Value != setting.Default {
			t.Errorf("%s: its default gives %+v, %v", setting.Name, change, err)
		}
	}
	if f.countSettings() != 0 || f.countAudit() != 0 {
		t.Error("setting a default changed something")
	}
}

func TestSettingValues(t *testing.T) {
	t.Parallel()
	f, _ := newSettingsFixture(t)
	for _, test := range []struct{ name, typed, want string }{
		{connections, " False\n", "false"},
		{connections, "true", "true"},
		{servers, "misskey.example.com", "https://misskey.example.com"},
		{servers, "https://B.example.com/, a.example.com:443\n\tb.example.com", "https://a.example.com https://b.example.com"},
		{servers, "b\uff0eexample.com:8443", "https://b.example.com:8443"},
		{servers, "http://misskey.localhost:4101", "http://misskey.localhost:4101"},
		{servers, " any ", "any"},
		{perUser, " 007\n", "7"},
		{perUser, "1000", "1000"},
	} {
		change, err := f.ChangeSetting(t.Context(), commandLine, test.name, test.typed, nil)
		if err != nil || change.Value != test.want || f.setting(test.name) != test.want {
			t.Errorf("%q: got %q, %v, want %q", test.typed, change.Value, err, test.want)
		}
	}
	f.set(servers, "a.example.com")
	f.set(connections, "false")
	before := f.countAudit()
	for _, test := range []struct{ name, typed, problem string }{
		{connections, "", "true or false"},
		{connections, "yes", "true or false"},
		{perUser, "", "from 1 to 1000"},
		{perUser, "0", "from 1 to 1000"},
		{perUser, "-1", "from 1 to 1000"},
		{perUser, "1001", "from 1 to 1000"},
		{perUser, "1.5", "from 1 to 1000"},
		{perUser, "many", "from 1 to 1000"},
		// Such as from a variable that is not set.
		{servers, "", "is empty"},
		{servers, " , ", "is empty"},
		{servers, "b.example.com any", `"any"`},
		{servers, "b.example.com http://c.example.com", `"http://c.example.com", which does not use HTTPS`},
		{servers, "postgres", `"postgres", which is not a public host name`},
		{servers, "192.0.2.1", "not a public host name"},
		{servers, "https://b.example.com/path", "without a path"},
		{servers, "*.example.com", "is not a host name"},
		{servers, "b.example.com\x00", "is not a host name"},
	} {
		_, err := f.ChangeSetting(t.Context(), commandLine, test.name, test.typed, nil)
		if input := new(service.InputError); !errors.As(err, &input) || input.Field != "value" || !strings.Contains(err.Error(), test.problem) {
			t.Errorf("%q: got %v, want %q", test.typed, err, test.problem)
		}
	}
	if f.setting(servers) != "https://a.example.com" || f.setting(connections) != "false" || f.countAudit() != before {
		t.Error("a refused value changed something")
	}
	for _, name := range []string{"", "unknown", "Allowed-Servers"} {
		_, getErr := f.GetSetting(t.Context(), commandLine, name)
		_, changeErr := f.ChangeSetting(t.Context(), commandLine, name, "true", nil)
		_, resetErr := f.ResetSetting(t.Context(), commandLine, name)
		for _, err := range []error{getErr, changeErr, resetErr} {
			if !errors.Is(err, service.ErrNotFound) {
				t.Errorf("%q: got %v", name, err)
			}
		}
	}
}

func TestSettingChangesAreRecorded(t *testing.T) {
	t.Parallel()
	f, _ := newSettingsFixture(t)
	f.set(servers, "b.example.com")
	f.set(servers, "a.example.com b.example.com")
	f.set(servers, "b.example.com a.example.com") // The same.
	if f.countSettings() != 1 {
		t.Error("the value is not stored")
	}
	change, err := f.ResetSetting(t.Context(), commandLine, servers)
	if err != nil || change.Previous != "https://a.example.com https://b.example.com" || change.Value != "any" {
		t.Errorf("got %+v, %v", change, err)
	}
	if f.countSettings() != 0 {
		t.Error("a default is stored")
	}
	page, err := f.ListAudit(t.Context(), commandLine, service.PageRequest{})
	if err != nil {
		t.Fatal(err)
	}
	want := []service.Details{ // Newest first.
		{"from": "https://a.example.com https://b.example.com", "to": "any"},
		{"from": "https://b.example.com", "to": "https://a.example.com https://b.example.com"},
		{"from": "any", "to": "https://b.example.com"},
	}
	if len(page.Items) != len(want) {
		t.Fatalf("got %+v", page.Items)
	}
	for i, got := range page.Items {
		if got.Action != service.ActionSettingChange || got.SubjectName != servers || got.SubjectID != nil || !maps.Equal(got.Details, want[i]) {
			t.Errorf("got %+v, want %v", got, want[i])
		}
	}
}

// Neither of two superadmins undoes what the other did without knowing.
func TestSettingChangedMeanwhile(t *testing.T) {
	t.Parallel()
	f, _ := newSettingsFixture(t)
	a := service.AsUser(f.add("a", authz.Superadmin).ID)
	b := service.AsUser(f.add("b", authz.Superadmin).ID)
	change := func(actor service.Actor, name, value, seen string) func() error {
		return func() error {
			_, err := f.ChangeSetting(t.Context(), actor, name, value, &seen)
			return err
		}
	}
	before := f.countAudit()
	errs := f.atOnceOn("settings",
		change(a, servers, "a.example.com", "any"), change(b, servers, "b.example.com", "any"))
	if errs[0] != nil || !errors.Is(errs[1], service.ErrSettingChanged) || f.setting(servers) != "https://a.example.com" {
		t.Errorf("got %v and %q", errs, f.setting(servers))
	}
	if got := f.countAudit() - before; got != 1 {
		t.Errorf("got %d audit entries", got)
	}

	now := f.setting(servers)
	if err := change(b, servers, "any", "any")(); !errors.Is(err, service.ErrSettingChanged) {
		t.Errorf("back to the default: got %v", err)
	}
	if f.setting(servers) != now {
		t.Error("the refused change was made")
	}
	for _, test := range []struct {
		what   string
		change func() error
	}{
		{"another setting", change(b, connections, "false", "true")},
		{"to what it is already", change(b, servers, now, "any")},
		{"with the value it has now", change(b, servers, "c.example.com", now)},
		{"back to the default", change(a, servers, "any", "https://c.example.com")},
	} {
		if err := test.change(); err != nil {
			t.Errorf("%s: got %v", test.what, err)
		}
	}
}

func TestNewConnections(t *testing.T) {
	t.Parallel()
	f, guard := newSettingsFixture(t)
	// The running server, for which the command line makes the changes.
	server := service.New(f.pool, password.New(cheap, 4))
	alice := service.AsUser(f.add("alice", authz.User).ID)
	boss := service.AsUser(f.add("boss", authz.Superadmin).ID)
	check := func(address string, want error) {
		t.Helper()
		origin, err := guard.Parse(address)
		if err != nil {
			t.Fatal(err)
		}
		for name, actor := range map[string]service.Actor{"a user": alice, "a superadmin": boss, "the command line": commandLine} {
			if err := server.CheckNewConnection(t.Context(), actor, origin); !errors.Is(err, want) {
				t.Errorf("%s for %s: got %v, want %v", address, name, err, want)
			}
		}
	}
	check("a.example.com", nil)
	f.set(servers, "A.example.com http://misskey.localhost:4101")
	check("https://a.example.com:443/", nil)
	check("http://misskey.localhost:4101", nil)
	check("https://misskey.localhost:4101", service.ErrServerNotAllowed)
	check("a.example.com:8443", service.ErrServerNotAllowed)
	check("b.a.example.com", service.ErrServerNotAllowed)
	check("example.com", service.ErrServerNotAllowed)
	f.set(connections, "false")
	check("a.example.com", service.ErrConnectionsClosed)
	check("b.example.com", service.ErrConnectionsClosed)
	f.set(connections, "true")
	f.set(servers, "any")
	check("b.example.com", nil)
}

// A newer or older mikao may have stored settings that this one lacks.
func TestUnknownSettings(t *testing.T) {
	t.Parallel()
	f, guard := newSettingsFixture(t)
	f.exec("INSERT INTO settings (name, value) VALUES ('from-the-future', 'x')")
	origin, err := guard.Parse("a.example.com")
	if err != nil {
		t.Fatal(err)
	}
	list, err := f.ListSettings(t.Context(), commandLine)
	if err != nil || len(list) != 3 {
		t.Errorf("got %v, %v", list, err)
	}
	if err := f.CheckNewConnection(t.Context(), commandLine, origin); err != nil {
		t.Error(err)
	}
	f.set(connections, "false")
	if _, err := f.ResetSetting(t.Context(), commandLine, connections); err != nil {
		t.Error(err)
	}
	if f.countSettings() != 1 {
		t.Error("the unknown setting is gone")
	}
}

// A value that cannot be read must not count as the default, which allows
// everything. It can be replaced all the same.
func TestUnreadableSettings(t *testing.T) {
	t.Parallel()
	f, guard := newSettingsFixture(t)
	origin, err := guard.Parse("a.example.com")
	if err != nil {
		t.Fatal(err)
	}
	for name, stored := range map[string]string{servers: "", connections: "perhaps", perUser: "0"} {
		f.exec("INSERT INTO settings (name, value) VALUES ($1, $2)", name, stored)
		_, listErr := f.ListSettings(t.Context(), commandLine)
		_, getErr := f.GetSetting(t.Context(), commandLine, name)
		for _, err := range []error{listErr, getErr, f.CheckNewConnection(t.Context(), commandLine, origin)} {
			if !errors.Is(err, service.ErrSettingUnreadable) || !strings.Contains(err.Error(), name) {
				t.Errorf("%s: got %v", name, err)
			}
		}
		change, err := f.ResetSetting(t.Context(), commandLine, name)
		if err != nil || change.Previous != "" {
			t.Errorf("%s: got %+v, %v", name, change, err)
		}
		if err := f.CheckNewConnection(t.Context(), commandLine, origin); err != nil {
			t.Error(err)
		}
	}
}
