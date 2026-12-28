//go:build misskey

package service_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"mikao/internal/netguard"
	"mikao/internal/service"
)

// What a server in front of a real one says about notes/create.
const (
	saysWhatItIs = iota
	saysItKeeps
	saysItDoesNot
	saysNothing
)

// startUpgradedProxy passes everything on to a server, but for what the
// server says about notes/create. That is as if it were upgraded.
func startUpgradedProxy(t *testing.T, server string) (address string, says *atomic.Int32) {
	t.Helper()
	to, err := url.Parse(server)
	must(t, err)
	says = new(atomic.Int32)
	proxy := httputil.NewSingleHostReverseProxy(to)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/endpoint" || says.Load() == saysWhatItIs {
			proxy.ServeHTTP(w, r)
			return
		}
		const others = `{"name":"text","type":"String"},{"name":"visibility","type":"String"}`
		_, _ = io.WriteString(w, map[int32]string{
			saysItKeeps:   `{"params":[` + others + `,{"name":"localOnly","type":"Boolean"}]}`,
			saysItDoesNot: `{"params":[` + others + `]}`,
			saysNothing:   `null`,
		}[says.Load()])
	}))
	t.Cleanup(srv.Close)
	return srv.URL, says
}

func TestMisskeyLocalNotes(t *testing.T) {
	eachMisskey(t, func(t *testing.T, m *onMisskey) {
		c, err := m.connectKey(m.account.Token)
		must(t, err)
		address, says := startUpgradedProxy(t, m.in.URL)
		m.guard, err = netguard.New(m.host + "," + strings.TrimPrefix(address, "http://"))
		must(t, err)
		m.restart(m.guard, m.keyFile)
		m.exec("UPDATE connections SET origin = $1", address)
		p := &planned{m.connected, m.owner, m.actor, c, m.account.Token}
		stays := m.in.TakesWithNotes(t, "localOnly")
		notes := func(want int) {
			t.Helper()
			var list []struct{ Text string }
			must(t, m.in.Call(t.Context(), m.account.Token, "users/notes", map[string]string{"userId": m.account.ID}, &list))
			if len(list) != want {
				t.Errorf("there are %d notes, want %d: %v", len(list), want, list)
			}
		}
		post := func(text string) (service.Posted, error) {
			return m.Post(t.Context(), m.actor, c.ID, service.NewSubmissionKey(), local(text))
		}

		var meanwhile []service.ScheduledPost
		says.Store(saysItKeeps)
		for _, text := range []string{"lost", "not told", "other"} {
			meanwhile = append(meanwhile, p.schedule(c, inAnHour(), local(text)))
		}

		says.Store(saysItDoesNot)
		_, err = post("a")
		wantError(t, "does not", err, service.ErrLocalNotesLeave)
		stop := p.run()
		p.moveTo(meanwhile[0], time.Second)
		p.wait("lost", meanwhile[0], service.ScheduledFailed)
		p.want("lost", meanwhile[0], service.ScheduledFailed, "local_notes_leave")

		says.Store(saysNothing)
		_, err = post("b")
		wantError(t, "says nothing", err, service.ErrLocalNotesUnsure)
		p.moveTo(meanwhile[1], time.Second)
		p.wait("not told", meanwhile[1], service.ScheduledFailed)
		p.want("not told", meanwhile[1], service.ScheduledFailed, "local_notes_unsure")
		notes(0)

		// If it says so and does otherwise, its answer tells.
		says.Store(saysItKeeps)
		posted, err := post("c")
		must(t, err)
		if posted.Note == nil || posted.Note.LocalOnly != stays || (posted.Warning == "") != stays {
			t.Errorf("got %+v, want that it stays: %v", posted, stays)
		}
		problem := service.ScheduleProblem("")
		if !stays {
			problem = service.ProblemOtherAudience
		}
		p.moveTo(meanwhile[2], time.Second)
		p.wait("other", meanwhile[2], service.ScheduledPosted)
		p.want("other", meanwhile[2], service.ScheduledPosted, problem)
		stop()
		notes(2)

		says.Store(saysWhatItIs)
		if _, err = post("d"); stays {
			must(t, err)
			notes(3)
		} else {
			wantError(t, "what it is", err, service.ErrLocalNotesLeave)
			notes(2)
		}
	})
}
