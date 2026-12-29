package web

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"mikao/internal/authz"
	"mikao/internal/service"
)

// settingsShown returns the values on the settings page.
func (b *browser) settingsShown() map[string]string {
	b.site.t.Helper()
	w := b.send("GET", pagesAPI+"/admin/settings", "")
	var view struct {
		Page struct {
			Name string
			Data struct {
				Settings []struct{ Name, Value string }
			}
		}
	}
	if err := json.Unmarshal(w.Body.Bytes(), &view); err != nil || w.Code != http.StatusOK || view.Page.Name != "system-settings" {
		b.site.t.Fatalf("got %d %s", w.Code, w.Body)
	}
	values := map[string]string{}
	for _, setting := range view.Page.Data.Settings {
		values[setting.Name] = setting.Value
	}
	return values
}

func TestSettingsPage(t *testing.T) {
	const path = "/api/v1/admin/settings/new-connections"
	s := newSite(t, nil)
	s.add("admin", authz.Admin)
	s.add("boss", authz.Superadmin)
	for _, name := range []string{"alice", "admin"} {
		b := s.browser().loginAs(name)
		w := b.send("GET", "/admin/settings", "")
		if w.Code != http.StatusNotFound || strings.Contains(w.Body.String(), "allowed-servers") {
			t.Errorf("%s: got %d %s", name, w.Code, w.Body)
		}
		checkError(t, name, b.send("PUT", path, object("value", "false", "seen", "true")), http.StatusForbidden, "not_allowed")
		// Nor do they learn which settings there are, or what they take.
		checkError(t, name, b.send("PUT", path+"x", object("value", "false", "seen", "true")), http.StatusForbidden, "not_allowed")
		checkError(t, name, b.send("PUT", path, object("value", "x", "seen", "true")), http.StatusForbidden, "not_allowed")
	}

	b := s.browser().loginAs("boss")
	if got := b.settingsShown(); got["new-connections"] != "true" || got["allowed-servers"] != "any" {
		t.Errorf("got %v", got)
	}
	checkError(t, "without what was seen", b.send("PUT", path, object("value", "false")), http.StatusUnprocessableEntity, "invalid")
	checkError(t, "a wrong value", b.send("PUT", path, object("value", "x", "seen", "true")), http.StatusUnprocessableEntity, "invalid")
	checkError(t, "an unknown setting", b.send("PUT", path+"x", object("value", "true", "seen", "true")), http.StatusNotFound, "not_found")
	if w := b.send("PUT", path, object("value", "false", "seen", "true")); w.Code != http.StatusNoContent {
		t.Fatalf("got %d %s", w.Code, w.Body)
	}
	if got := b.settingsShown(); got["new-connections"] != "false" {
		t.Errorf("after the change: got %v", got)
	}

	// The command line changes it while the page is open.
	if _, err := s.service.ResetSetting(t.Context(), service.AsCommandLine("test"), "new-connections"); err != nil {
		t.Fatal(err)
	}
	if got := b.settingsShown(); got["new-connections"] != "true" {
		t.Errorf("after the command: got %v", got)
	}
	if w := b.send("PUT", path, object("value", "true", "seen", "false")); w.Code != http.StatusNoContent {
		t.Errorf("to what it is already: got %d %s", w.Code, w.Body)
	}
}

func TestSettingConflict(t *testing.T) {
	const path = "/api/v1/admin/settings/new-connections"
	s := newSite(t, nil)
	s.add("boss", authz.Superadmin)
	b := s.browser().loginAs("boss")
	checkError(t, "an outdated value", b.send("PUT", path, object("value", "false", "seen", "false")), http.StatusConflict, "setting_changed")
	if got := b.settingsShown(); got["new-connections"] != "true" {
		t.Errorf("the refused change was made: %v", got)
	}
}
