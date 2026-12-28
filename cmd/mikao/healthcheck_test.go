package main

import (
	"bytes"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// The command needs nothing but MIKAO_LISTEN.
func TestHealthcheck(t *testing.T) {
	status := http.StatusOK
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/healthz" {
			t.Errorf("asked for %s", r.URL.Path)
		}
		w.WriteHeader(status)
	}))
	defer server.Close()
	address := server.Listener.Addr().String()
	_, port, err := net.SplitHostPort(address)
	if err != nil {
		t.Fatal(err)
	}

	check := func(listen string) (code int, printed string) {
		t.Setenv("MIKAO_LISTEN", listen)
		var out bytes.Buffer
		code = run(t.Context(), []string{"healthcheck"}, strings.NewReader(""), &out, &out)
		return code, out.String()
	}
	for _, listen := range []string{address, ":" + port, "0.0.0.0:" + port, "[::]:" + port} {
		if code, printed := check(listen); code != exitOK || printed != "" {
			t.Errorf("%s: got the exit code %d and %q", listen, code, printed)
		}
	}

	status = http.StatusServiceUnavailable
	if code, printed := check(address); code != exitFailure || !strings.Contains(printed, "503") {
		t.Errorf("answer 503: got the exit code %d and %q", code, printed)
	}
	server.Close()
	if code, _ := check(address); code != exitFailure {
		t.Errorf("no server: got the exit code %d", code)
	}
	if code, printed := check("nonsense"); code != exitFailure || !strings.Contains(printed, "MIKAO_LISTEN") {
		t.Errorf("bad address: got the exit code %d and %q", code, printed)
	}
}
