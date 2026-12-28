package secret

import (
	"bytes"
	"encoding/base64"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
)

const token = "a token of somebody"

var here, elsewhere = []byte("row 1"), []byte("row 2")

func newFile(t *testing.T) (path, keyID string) {
	t.Helper()
	path = filepath.Join(t.TempDir(), "mikao.key")
	keyID, err := CreateFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return path, keyID
}

func addKey(t *testing.T, path string) string {
	t.Helper()
	id, err := AddKey(path)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func encrypt(t *testing.T, r *Keyring) Value {
	t.Helper()
	v, err := r.Encrypt([]byte(token), here)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestEncrypt(t *testing.T) {
	path, id := newFile(t)
	r := NewKeyring(path)
	v := encrypt(t, r)
	if v.KeyID != id || bytes.Contains(v.Data, []byte(token)) {
		t.Errorf("got %+v", v)
	}
	if again := encrypt(t, r); bytes.Equal(again.Data, v.Data) {
		t.Error("the same value twice gives the same result")
	}
	// Another process with the same file can read it.
	if got, err := NewKeyring(path).Decrypt(v, here); err != nil || string(got) != token {
		t.Errorf("got %q, %v", got, err)
	}
}

func TestDecryptRefuses(t *testing.T) {
	path, _ := newFile(t)
	r := NewKeyring(path)
	v := encrypt(t, r)
	if _, err := r.Decrypt(v, elsewhere); !errors.Is(err, ErrDamaged) {
		t.Errorf("in another place: got %v", err)
	}
	for i := range v.Data {
		altered := Value{v.KeyID, slices.Clone(v.Data)}
		altered.Data[i] ^= 1
		if _, err := r.Decrypt(altered, here); !errors.Is(err, ErrDamaged) {
			t.Fatalf("with byte %d altered: got %v", i, err)
		}
	}
	for _, data := range [][]byte{nil, v.Data[:5], v.Data[:len(v.Data)-1]} {
		if _, err := r.Decrypt(Value{v.KeyID, data}, here); !errors.Is(err, ErrDamaged) {
			t.Errorf("cut off to %d bytes: got %v", len(data), err)
		}
	}
	other, _ := newFile(t)
	var unknown *UnknownKeyError
	if _, err := NewKeyring(other).Decrypt(v, here); !errors.As(err, &unknown) || unknown.KeyID != v.KeyID {
		t.Errorf("with another file: got %v", err)
	}
}

// A process that runs while a key is added uses it from then on, and can
// read what others encrypted with it.
func TestAddedKeyIsUsedAtOnce(t *testing.T) {
	path, first := newFile(t)
	running := NewKeyring(path)
	old := encrypt(t, running)

	second := addKey(t, path)
	byOther := encrypt(t, NewKeyring(path))
	if byOther.KeyID != second {
		t.Fatalf("encrypted with %s, want the new key %s", byOther.KeyID, second)
	}
	for _, v := range []Value{old, byOther} {
		if got, err := running.Decrypt(v, here); err != nil || string(got) != token {
			t.Errorf("key %s: got %q, %v", v.KeyID, got, err)
		}
	}
	if v := encrypt(t, running); v.KeyID != second {
		t.Errorf("the running process still encrypts with %s", v.KeyID)
	}
	if ids, err := running.KeyIDs(); err != nil || !slices.Equal(ids, []string{second, first}) {
		t.Errorf("got %v, %v", ids, err)
	}
}

func TestAddKeyKeepsTheRest(t *testing.T) {
	path, _ := newFile(t)
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0o640); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(path, link); err != nil {
		t.Fatal(err)
	}
	addKey(t, link)
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(after), header) || !bytes.HasSuffix(after, bytes.TrimPrefix(before, []byte(header))) {
		t.Error("the comment or the old key is gone")
	}
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o640 {
		t.Errorf("got %v, %v", info.Mode(), err)
	}
	if entries, err := os.ReadDir(filepath.Dir(path)); err != nil || len(entries) != 1 {
		t.Errorf("files were left behind: %v, %v", entries, err)
	}
}

// Losing a key that another process has begun to use would lose data.
func TestAddKeyTwiceAtOnce(t *testing.T) {
	path, _ := newFile(t)
	var wg sync.WaitGroup
	for range 10 {
		wg.Go(func() {
			if _, err := AddKey(path); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if ids, err := NewKeyring(path).KeyIDs(); err != nil || len(ids) != 11 {
		t.Errorf("got %d keys, %v", len(ids), err)
	}
}

func TestCreateFile(t *testing.T) {
	path, id := newFile(t)
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("got %v, %v", info.Mode(), err)
	}
	if _, err := CreateFile(path); !errors.Is(err, fs.ErrExist) {
		t.Errorf("a second time: got %v", err)
	}
	if ids, err := NewKeyring(path).KeyIDs(); err != nil || !slices.Equal(ids, []string{id}) {
		t.Errorf("got %v, %v", ids, err)
	}
}

func TestBadFiles(t *testing.T) {
	good := newKey()
	secret := base64.StdEncoding.EncodeToString(good.bytes[:])
	other := newKey()
	for name, test := range map[string]struct {
		content string
		mode    os.FileMode
		want    string
	}{
		"readable by others": {good.line(), 0o604, "open to others"},
		"writable by group":  {good.line(), 0o620, "open to others"},
		"empty":              {"", 0o600, "no key"},
		"only comments":      {header, 0o600, "no key"},
		"no id":              {secret + "\n", 0o600, "line 1 is not"},
		"short key":          {"# x\n" + good.id + " " + secret[:20] + "\n", 0o600, "line 2 has no key"},
		"not base64":         {good.id + " " + secret + "!\n", 0o600, "line 1 has no key"},
		"id of another key":  {other.id + " " + secret + "\n", 0o600, "line 1 is damaged"},
		"huge":               {strings.Repeat("#\n", maxFileBytes), 0o600, "too large"},
	} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "key")
			if err := os.WriteFile(path, []byte(test.content), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.Chmod(path, test.mode); err != nil { // The umask limits WriteFile.
				t.Fatal(err)
			}
			_, err := NewKeyring(path).Encrypt([]byte(token), here)
			_, addErr := AddKey(path)
			for _, err := range []error{err, addErr} {
				if err == nil || !strings.Contains(err.Error(), test.want) {
					t.Fatalf("got %v, want %q", err, test.want)
				}
				if strings.Contains(err.Error(), secret[:20]) {
					t.Errorf("the error shows the key: %v", err)
				}
			}
		})
	}
	missing := filepath.Join(t.TempDir(), "missing")
	if _, err := NewKeyring(missing).KeyIDs(); !errors.Is(err, fs.ErrNotExist) || !strings.Contains(err.Error(), "mikao key create") {
		t.Errorf("no file: got %v", err)
	}
	if _, err := NewKeyring("").KeyIDs(); err == nil || !strings.Contains(err.Error(), "MIKAO_KEY_FILE") {
		t.Errorf("no path: got %v", err)
	}
}

func TestGroupMayRead(t *testing.T) {
	path, _ := newFile(t)
	if err := os.Chmod(path, 0o440); err != nil {
		t.Fatal(err)
	}
	if _, err := NewKeyring(path).KeyIDs(); err != nil {
		t.Error(err)
	}
}

// Administrators edit the file and may write about a key.
func TestAddKeyToAnEditedFile(t *testing.T) {
	old := newKey()
	for name, content := range map[string]string{
		"id in a comment": "# " + old.id + " is from December\n\n" + old.line(),
		"tab and indent":  "  " + strings.Replace(old.line(), " ", "\t", 1),
		"no final line":   strings.TrimSuffix(old.line(), "\n"),
	} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "key")
			if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
			added := addKey(t, path)
			if ids, err := NewKeyring(path).KeyIDs(); err != nil || !slices.Equal(ids, []string{added, old.id}) {
				t.Errorf("got %v, %v, want %s and %s", ids, err, added, old.id)
			}
		})
	}
}
