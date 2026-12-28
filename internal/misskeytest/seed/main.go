// Command seed prepares the local Misskey instances for tests and writes
// their credentials to a file. "make misskey-up" runs it.
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"syscall"
	"time"

	"mikao/internal/misskeytest"
)

func main() {
	if err := run(os.Getenv(misskeytest.CredentialsEnv), os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "seed:", err)
		os.Exit(1)
	}
}

func run(path string, args []string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	if path == "" || len(args) == 0 {
		return errors.New("set " + misskeytest.CredentialsEnv + " to a file and give each instance as <name>=<url>")
	}

	// Work trees share the instances, and may run this at the same time.
	lock, err := os.OpenFile(path+".lock", os.O_CREATE|os.O_RDWR, 0o600) //nolint:gosec // the path is the developer's own setting
	if err != nil {
		return err
	}
	defer func() { _ = lock.Close() }()
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
		return fmt.Errorf("locking %s: %w", lock.Name(), err)
	}

	c, err := misskeytest.Load(path)
	if err != nil {
		return err
	}
	save := func() error { return c.Save(path) }
	for _, arg := range args {
		name, url, ok := strings.Cut(arg, "=")
		if !ok {
			return fmt.Errorf("%q is not <name>=<url>", arg)
		}
		i := slices.IndexFunc(c.Instances, func(in *misskeytest.Instance) bool { return in.Name == name })
		if i < 0 {
			i = len(c.Instances)
			c.Instances = append(c.Instances, &misskeytest.Instance{Name: name})
		}
		in := c.Instances[i]
		in.URL = url
		if err := in.Seed(ctx, save); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		if err := save(); err != nil {
			return err
		}
		fmt.Printf("%s: Misskey %s at %s\n", in.Name, in.Version, in.URL)
	}
	return nil
}
