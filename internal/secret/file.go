package secret

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
)

// The key file has a key on each line: its id, a space and 32 bytes in
// base64. The first encrypts, the others only decrypt what is older.
// Empty lines and those that begin with # mean nothing.
const header = `# Keys with which mikao encrypts the access tokens in its database, and the
# secrets of authenticator apps. The first one is for new values, the others
# are for reading older ones. Whoever has this file and the database has
# every connected account, so never back up the two together. Without this
# file, every account has to be connected again.
`

const maxFileBytes = 64 << 10

type key struct {
	id    string
	bytes [32]byte
	// offset is where the key's line begins in the file.
	offset int
}

func newKey() key {
	var k key
	_, _ = rand.Read(k.bytes[:]) // It never fails.
	k.id = k.computeID()
	return k
}

// computeID derives the id from the key. So two keys never share one, and
// a damaged line is noticed. It tells nothing about the key, which is too
// random to guess.
func (k key) computeID() string {
	sum := sha256.Sum256(append([]byte("mikao key id\x00"), k.bytes[:]...))
	return hex.EncodeToString(sum[:8])
}

func (k key) line() string {
	return k.id + " " + base64.StdEncoding.EncodeToString(k.bytes[:]) + "\n"
}

// CreateFile makes a key file with one key, which only its owner can
// read, and returns the key's id. If the file exists, it is left alone
// and the error is fs.ErrExist.
func CreateFile(path string) (keyID string, err error) {
	if path == "" {
		return "", errNoPath
	}
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600) //nolint:gosec // The path is the administrator's choice.
	if err != nil {
		return "", fmt.Errorf("create the key file: %w", err)
	}
	k := newKey()
	_, err = file.WriteString(header + k.line())
	if err := errors.Join(err, file.Sync(), file.Close()); err != nil {
		_ = os.Remove(path)
		return "", fmt.Errorf("write the key file: %w", err)
	}
	return k.id, nil
}

// AddKey puts a new key first in the file and returns its id. The other
// keys stay. The file is replaced as a whole, so its directory must be
// writable.
func AddKey(path string) (keyID string, err error) {
	if path == "" {
		return "", errNoPath
	}
	// The file itself is replaced, not a link to it.
	path, err = filepath.EvalSymlinks(path)
	if err != nil {
		return "", fmt.Errorf("find the key file: %w", err)
	}
	// Of two processes at once, one would drop the other's key. The lock
	// ends when the directory is closed.
	dir, err := os.Open(filepath.Dir(path))
	if err != nil {
		return "", fmt.Errorf("lock the key file: %w", err)
	}
	defer func() { _ = dir.Close() }()
	if err := syscall.Flock(int(dir.Fd()), syscall.LOCK_EX); err != nil {
		return "", fmt.Errorf("lock the key file: %w", err)
	}

	content, keys, err := readFile(path)
	if err != nil {
		return "", err
	}
	k := newKey()
	content = slices.Insert(content, keys[0].offset, []byte(k.line())...)
	if err := replaceFile(path, content); err != nil {
		return "", fmt.Errorf("write the key file: %w", err)
	}
	return k.id, dir.Sync()
}

// replaceFile gives a file other content but the same owner and mode, so
// that whoever could read it still can.
func replaceFile(path string, content []byte) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".mikao-key-*") // Has the mode 0600.
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	_, err = tmp.Write(content)
	if owner, ok := info.Sys().(*syscall.Stat_t); ok && err == nil {
		err = tmp.Chown(int(owner.Uid), int(owner.Gid))
	}
	if err == nil {
		err = tmp.Chmod(info.Mode().Perm())
	}
	if err := errors.Join(err, tmp.Sync(), tmp.Close()); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

var errNoPath = errors.New("MIKAO_KEY_FILE is not set; it names the file with the encryption key")

// readFile returns the file and its keys, at least one. Its errors never
// quote the file.
func readFile(path string) ([]byte, []key, error) {
	if path == "" {
		return nil, nil, errNoPath
	}
	file, err := os.Open(path) //nolint:gosec // The path is the administrator's choice.
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil, fmt.Errorf(`the key file is missing: %s: %w; "mikao key create" makes one, but only the original decrypts what is stored already`, path, fs.ErrNotExist)
	}
	if err != nil {
		return nil, nil, fmt.Errorf("read the key file: %w", err)
	}
	defer func() { _ = file.Close() }()
	info, err := file.Stat()
	if err != nil {
		return nil, nil, fmt.Errorf("read the key file: %w", err)
	}
	// The group may read it, for a server that runs as another user than
	// the one who made the file.
	if mode := info.Mode().Perm(); mode&0o027 != 0 {
		return nil, nil, fmt.Errorf(`the key file %s is open to others, with the mode %04o; use "chmod 600", or 640 for a group`, path, mode)
	}
	content, err := io.ReadAll(io.LimitReader(file, maxFileBytes+1))
	if err != nil {
		return nil, nil, fmt.Errorf("read the key file: %w", err)
	}
	if len(content) > maxFileBytes {
		return nil, nil, fmt.Errorf("the key file %s is too large to be one", path)
	}
	keys, err := parse(string(content))
	if err != nil {
		return nil, nil, fmt.Errorf("the key file %s: %w", path, err)
	}
	return content, keys, nil
}

func parse(content string) ([]key, error) {
	var keys []key
	number, next := 0, 0
	for line := range strings.Lines(content) {
		offset := next
		next += len(line)
		number++
		if strings.HasPrefix(line, "#") || strings.TrimSpace(line) == "" {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) != 2 {
			return nil, fmt.Errorf("line %d is not an id and a key", number)
		}
		k := key{offset: offset}
		decoded, err := base64.StdEncoding.DecodeString(fields[1])
		if err != nil || len(decoded) != len(k.bytes) {
			return nil, fmt.Errorf("line %d has no key of %d bytes in base64", number, len(k.bytes))
		}
		k.bytes = [32]byte(decoded)
		k.id = k.computeID()
		if k.id != fields[0] {
			return nil, fmt.Errorf("line %d is damaged: the id does not fit the key", number)
		}
		keys = append(keys, k)
	}
	if keys == nil {
		return nil, errors.New("it has no key")
	}
	return keys, nil
}
