// Command fakeserver runs a misskeytest.Fake for browser tests, with the
// page on which users approve a MiAuth session. It serves whoever can
// reach it, so it is for tests only.
package main

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"flag"
	"fmt"
	"html/template"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"mikao/internal/misskeytest"
)

// approval is what Misskey's page does, with a field for whose account it
// is in place of a login.
var approval = template.Must(template.New("").Parse(`<!DOCTYPE html>
<title>Approval</title>
<h1>Allow {{.Get "name"}}?</h1>
<form method="post">
<label>Account <input name="username"></label>
<button>Accept</button>
</form>
`))

// photo is large enough to show smaller than it is.
const photo = `<svg xmlns="http://www.w3.org/2000/svg" width="2400" height="1600" viewBox="0 0 1200 800">
<rect width="1200" height="800" fill="#8cf"/><circle cx="900" cy="200" r="90" fill="#fd4"/>
<path d="M0 800V500l300-150 400 250 300-120 200 100v220z" fill="#496"/></svg>`

// film lasts ten seconds and has no sound.
//
//go:embed film.webm
var film []byte

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if err := run(log); err != nil {
		log.Error("fakeserver failed", "error", err)
		os.Exit(1)
	}
}

func run(log *slog.Logger) error {
	listen := flag.String("listen", "127.0.0.1:0", "address to listen on")
	// Another site than mikao, which the browser tests open at 127.0.0.1.
	name := flag.String("name", "localhost", "host name the server calls itself")
	flag.Parse()
	ln, err := net.Listen("tcp", *listen)
	if err != nil {
		return err
	}
	port := ln.Addr().(*net.TCPAddr).Port
	fake := misskeytest.NewFakeAt(fmt.Sprintf("%s:%d", *name, port), func(format string, args ...any) {
		log.Error("problem: " + fmt.Sprintf(format, args...))
	})

	mux := http.NewServeMux()
	mux.Handle("/api/", fake)
	mux.Handle("/streaming", fake)
	mux.HandleFunc("GET /miauth/{session}", func(w http.ResponseWriter, r *http.Request) {
		_ = approval.Execute(w, r.URL.Query())
	})
	mux.HandleFunc("POST /miauth/{session}", func(w http.ResponseWriter, r *http.Request) {
		session := r.PathValue("session")
		callback, err := url.Parse(r.URL.Query().Get("callback"))
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		fake.Approve(session, fake.AddKey(r.FormValue("username")))
		callback.RawQuery = url.Values{"session": {session}}.Encode()
		http.Redirect(w, r, callback.String(), http.StatusSeeOther) //nolint:gosec // MiAuth lets anybody name the callback
	})
	mux.HandleFunc("GET /media/avatar.svg", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "image/svg+xml")
		_, _ = w.Write([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="8" height="8"><rect width="8" height="8" fill="teal"/></svg>`))
	})
	mux.HandleFunc("GET /media/files/{id}", fake.ServeFile)
	mux.HandleFunc("GET /media/photo.svg", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "image/svg+xml")
		_, _ = w.Write([]byte(photo))
	})
	// With ranges, which browsers need to go to a place in it.
	mux.HandleFunc("GET /media/film.webm", func(w http.ResponseWriter, r *http.Request) {
		http.ServeContent(w, r, "film.webm", time.Time{}, bytes.NewReader(film))
	})
	// For the tests: makes a key, or ends one, makes notes, or lets
	// something fail.
	mux.HandleFunc("POST /test/key", func(w http.ResponseWriter, r *http.Request) {
		name := r.FormValue("username")
		_, _ = w.Write([]byte(fake.Add(misskeytest.FakeKey{
			ID: "id" + name, Username: name, Permissions: strings.Fields(r.FormValue("permissions")),
		})))
	})
	mux.HandleFunc("POST /test/revoke", func(_ http.ResponseWriter, r *http.Request) {
		fake.Revoke(r.FormValue("key"))
	})
	mux.HandleFunc("POST /test/notes", func(w http.ResponseWriter, r *http.Request) {
		var notes []misskeytest.FakeNote
		if err := json.Unmarshal([]byte(r.FormValue("notes")), &notes); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		_ = json.NewEncoder(w).Encode(fake.AddNotes(notes...))
	})
	mux.HandleFunc("POST /test/hashtags", func(w http.ResponseWriter, r *http.Request) {
		var tags []misskeytest.FakeHashtag
		if err := json.Unmarshal([]byte(r.FormValue("tags")), &tags); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		fake.SetHashtags(tags...)
	})
	mux.HandleFunc("POST /test/forget-notes", func(_ http.ResponseWriter, _ *http.Request) {
		fake.ForgetNotes()
	})
	mux.HandleFunc("POST /test/users", func(w http.ResponseWriter, r *http.Request) {
		var users []misskeytest.FakeUser
		if err := json.Unmarshal([]byte(r.FormValue("users")), &users); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		fake.AddUsers(users...)
	})
	mux.HandleFunc("POST /test/follow", func(_ http.ResponseWriter, r *http.Request) {
		if r.FormValue("request") == "true" {
			fake.AddFollowRequest(r.FormValue("from"), r.FormValue("to"))
			return
		}
		fake.AddFollow(r.FormValue("from"), r.FormValue("to"))
	})
	mux.HandleFunc("POST /test/notify", func(w http.ResponseWriter, r *http.Request) {
		var notifications []misskeytest.FakeNotification
		if err := json.Unmarshal([]byte(r.FormValue("notifications")), &notifications); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		_ = json.NewEncoder(w).Encode(fake.Notify(notifications...))
	})
	mux.HandleFunc("POST /test/unread", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(fake.Unread(r.FormValue("username")))
	})
	mux.HandleFunc("POST /test/fail", func(_ http.ResponseWriter, r *http.Request) {
		status, _ := strconv.Atoi(r.FormValue("status"))
		wait, _ := strconv.Atoi(r.FormValue("retryAfter"))
		fake.Fail(r.FormValue("endpoint"), misskeytest.FakeFailure{
			Status: status, Code: r.FormValue("code"), After: r.FormValue("after") == "true", RetryAfter: wait,
		})
	})
	mux.HandleFunc("POST /test/written", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"posts": append([]misskeytest.FakePost{}, fake.Posts()...), "files": append([]misskeytest.FakeFile{}, fake.Files()...),
		})
	})
	mux.HandleFunc("POST /test/emojis", func(w http.ResponseWriter, r *http.Request) {
		var emojis map[string]map[string]any
		if err := json.Unmarshal([]byte(r.FormValue("emojis")), &emojis); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		urls := map[string]string{}
		for name, details := range emojis {
			urls[name] = fake.URL + "/media/avatar.svg"
			fake.SetEmojiDetails(name, details)
		}
		fake.SetEmojis(urls)
	})
	mux.HandleFunc("POST /test/limits", func(_ http.ResponseWriter, r *http.Request) {
		text, _ := strconv.Atoi(r.FormValue("text"))
		file, _ := strconv.Atoi(r.FormValue("file"))
		fake.SetLimits(text, file)
	})
	mux.HandleFunc("POST /test/calls", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(append([]string{}, fake.Calls()...))
	})
	mux.HandleFunc("POST /test/down", func(_ http.ResponseWriter, r *http.Request) {
		fake.SetDown(r.FormValue("down") == "true")
	})

	mux.HandleFunc("POST /test/streaming", func(_ http.ResponseWriter, r *http.Request) {
		fake.SetStreaming(r.FormValue("on") == "true")
	})
	mux.HandleFunc("POST /test/end-streams", func(_ http.ResponseWriter, _ *http.Request) {
		fake.EndStreams(0)
	})
	mux.HandleFunc("POST /test/streams", func(w http.ResponseWriter, r *http.Request) {
		open, opened := fake.StreamsOf(r.FormValue("username"))
		_ = json.NewEncoder(w).Encode(map[string]int{"open": open, "opened": opened})
	})

	log.Info("listening", "port", port)
	server := &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	return server.Serve(ln)
}
