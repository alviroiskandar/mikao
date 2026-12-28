// Command seed prepares the local Mastodon instances for tests and writes
// their credentials to a file. "make mastodon-up" runs it, after it has made
// the accounts.
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"mikao/internal/mastodontest"
)

func main() {
	if err := run(os.Getenv(mastodontest.StateEnv), os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "seed:", err)
		os.Exit(1)
	}
}

func run(directory string, args []string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	if directory == "" || len(args) == 0 {
		return errors.New("set " + mastodontest.StateEnv + " to a directory and give each instance as <name>=<url>")
	}

	// Work trees share the instances, and may run this at the same time.
	lock, err := os.OpenFile(filepath.Join(directory, "credentials.json.lock"), os.O_CREATE|os.O_RDWR, 0o600) //nolint:gosec // the path is the developer's own setting
	if err != nil {
		return err
	}
	defer func() { _ = lock.Close() }()
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
		return fmt.Errorf("locking %s: %w", lock.Name(), err)
	}

	c, err := mastodontest.Load(directory)
	if err != nil {
		return err
	}
	for _, arg := range args {
		name, url, ok := strings.Cut(arg, "=")
		if !ok {
			return fmt.Errorf("%q is not <name>=<url>", arg)
		}
		i := slices.IndexFunc(c.Instances, func(in *mastodontest.Instance) bool { return in.Name == name })
		if i < 0 {
			i = len(c.Instances)
			c.Instances = append(c.Instances, c.NewInstance(name, url))
		}
		in := c.Instances[i]
		if err := in.Seed(ctx, func() error { return c.Save(directory) }); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		fmt.Printf("%s: Mastodon %s at %s\n", in.Name, in.Version, in.URL)
	}
	return c.Save(directory)
}
