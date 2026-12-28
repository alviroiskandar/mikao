package main

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"

	"mikao/internal/config"
)

func TestMisskeyGuardWarnsOfExemptHosts(t *testing.T) {
	for hosts, want := range map[string]bool{"": false, "misskey-a:3000": true} {
		var out bytes.Buffer
		log := slog.New(slog.NewJSONHandler(&out, nil))
		if _, err := misskeyGuard(config.Config{DevMisskeyHosts: hosts}, log); err != nil {
			t.Fatal(err)
		}
		got := strings.Contains(out.String(), `"level":"WARN"`) && strings.Contains(out.String(), "misskey-a:3000")
		if got != want {
			t.Errorf("%q: logged %q", hosts, out.String())
		}
	}
}

func TestServeRefusesMalformedExemptHosts(t *testing.T) {
	t.Setenv("MIKAO_LISTEN", "127.0.0.1:0")
	t.Setenv("MIKAO_DEV_MISSKEY_HOSTS", "misskey-a")
	cmd := rootCommand()
	cmd.SetArgs([]string{"serve"})
	if err := cmd.ExecuteContext(t.Context()); err == nil || !strings.Contains(err.Error(), "MIKAO_DEV_MISSKEY_HOSTS") {
		t.Errorf("got error %v, want one naming MIKAO_DEV_MISSKEY_HOSTS", err)
	}
}
