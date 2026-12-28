package password

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"mikao/internal/config"
)

var cheap = Params{Memory: 64, Time: 1, Threads: 1}

func hash(t *testing.T, h *Hasher, password string) string {
	t.Helper()
	hash, err := h.Hash(t.Context(), config.NewSecret(password))
	if err != nil {
		t.Fatal(err)
	}
	return hash
}

func verify(t *testing.T, h *Hasher, hash, password string) bool {
	t.Helper()
	ok, err := h.Verify(t.Context(), hash, config.NewSecret(password))
	if err != nil {
		t.Fatal(err)
	}
	return ok
}

func TestHashAndVerify(t *testing.T) {
	h := New(cheap, 1)
	first := hash(t, h, "caf\u00e9 au lait")
	if !strings.HasPrefix(first, "$argon2id$v=19$m=64,t=1,p=1$") {
		t.Errorf("got %q", first)
	}
	if first == hash(t, h, "caf\u00e9 au lait") {
		t.Error("two hashes of a password are equal")
	}
	for password, want := range map[string]bool{
		"caf\u00e9 au lait":  true,
		"cafe\u0301 au lait": true, // The same letter, encoded in two characters.
		"cafe au lait":       false,
		"":                   false,
	} {
		if got := verify(t, h, first, password); got != want {
			t.Errorf("%q: got %v, want %v", password, got, want)
		}
	}
}

// The hash is one that the reference implementation is tested with.
func TestVerifyOtherParameters(t *testing.T) {
	const old = "$argon2id$v=19$m=65536,t=2,p=1$c29tZXNhbHQ$CTFhFdXPJO1aFaMaO6Mm5c8y7cJHAph8ArZWb2GRPPc"
	h := New(cheap, 1)
	if !verify(t, h, old, "password") || verify(t, h, old, "Password") {
		t.Error("the parameters of the hash were not used")
	}
	if !h.Outdated(old) || h.Outdated(hash(t, h, "password")) {
		t.Error("only a hash with other parameters is outdated")
	}
}

func TestMalformedHashes(t *testing.T) {
	const salt, key = "c29tZXNhbHQ", "CTFhFdXPJO1aFaMaO6Mm5c8y7cJHAph8ArZWb2GRPPc"
	h := New(cheap, 1)
	for _, hash := range []string{
		"",
		"password",
		"$argon2i$v=19$m=64,t=1,p=1$" + salt + "$" + key,
		"$argon2id$v=16$m=64,t=1,p=1$" + salt + "$" + key,
		"$argon2id$v=19$m=64,t=0,p=1$" + salt + "$" + key,
		"$argon2id$v=19$m=64,t=1,p=0$" + salt + "$" + key,
		"$argon2id$v=19$m=64,t=1,p=257$" + salt + "$" + key,
		"$argon2id$v=19$m=64,t=1,p=1,x=1$" + salt + "$" + key,
		"$argon2id$v=19$m=64,t=1,p=1$" + salt + "$",
		"$argon2id$v=19$m=64,t=1,p=1$" + salt + "$!",
		"$argon2id$v=19$m=64,t=1,p=1$!$" + key,
		"$argon2id$v=19$m=64,t=1,p=1$" + salt + "$" + key + "$",
	} {
		if ok, err := h.Verify(t.Context(), hash, config.NewSecret("")); ok || err == nil {
			t.Errorf("%q: got %v and no error", hash, ok)
		}
	}
}

// The decoy must be as much work as a real hash.
func TestDecoy(t *testing.T) {
	h := New(cheap, 1)
	params, salt, key, err := decode(h.Decoy())
	if err != nil {
		t.Fatal(err)
	}
	if params != cheap || len(salt) != saltLength || len(key) != keyLength {
		t.Errorf("got %v with a salt of %d and a key of %d bytes", params, len(salt), len(key))
	}
	if verify(t, h, h.Decoy(), "") {
		t.Error("the decoy matches")
	}
}

func TestHashesWaitForASlot(t *testing.T) {
	const concurrent = 2
	h := New(cheap, concurrent)
	stored := hash(t, h, "password")
	for range concurrent {
		h.slots <- struct{}{}
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	if _, err := h.Hash(ctx, config.NewSecret("password")); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("Hash: got %v, want it to wait", err)
	}
	if _, err := h.Verify(ctx, stored, config.NewSecret("password")); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("Verify: got %v, want it to wait", err)
	}
	<-h.slots
	for range concurrent + 1 { // More than are free, so each must give its slot back.
		if !verify(t, h, stored, "password") {
			t.Error("the password does not match")
		}
	}
}

func TestDefault(t *testing.T) {
	h := Default()
	if !verify(t, h, hash(t, h, "password"), "password") {
		t.Error("the password does not match")
	}
}
