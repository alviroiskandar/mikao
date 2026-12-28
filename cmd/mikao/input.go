package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/spf13/cobra"
	"golang.org/x/term"

	"mikao/internal/config"
)

// maxInputBytes is far above every limit on a secret, which the service
// checks. It only keeps a wrong file from being read to its end.
const maxInputBytes = 64 * 1024

// readNewSecret asks for a new secret, such as "password for alice":
// twice on a terminal, without showing it. Otherwise standard input must
// hold nothing else; one line ending after it is ignored.
func readNewSecret(cmd *cobra.Command, what string) (config.Secret, error) {
	ctx, in := cmd.Context(), cmd.InOrStdin()
	fd, isTerminal := terminal(in)
	if !isTerminal {
		return pipedSecret(ctx, in, what)
	}
	first, err := hiddenLine(ctx, fd, cmd.ErrOrStderr(), "New "+what+": ")
	if err != nil {
		return config.Secret{}, err
	}
	second, err := hiddenLine(ctx, fd, cmd.ErrOrStderr(), "Repeat it: ")
	if err != nil {
		return config.Secret{}, err
	}
	if first != second {
		return config.Secret{}, usageError("the two entries differ")
	}
	return config.NewSecret(first), nil
}

// readSecret is readNewSecret for one that was made elsewhere, so that a
// typing error does no harm. It asks once.
func readSecret(cmd *cobra.Command, what string) (config.Secret, error) {
	ctx, in := cmd.Context(), cmd.InOrStdin()
	fd, isTerminal := terminal(in)
	if !isTerminal {
		return pipedSecret(ctx, in, what)
	}
	line, err := hiddenLine(ctx, fd, cmd.ErrOrStderr(), "The "+what+": ")
	return config.NewSecret(line), err
}

func pipedSecret(ctx context.Context, in io.Reader, what string) (config.Secret, error) {
	read, err := await(ctx, func() ([]byte, error) {
		return io.ReadAll(io.LimitReader(in, maxInputBytes+1))
	})
	if err != nil {
		return config.Secret{}, fmt.Errorf("read the %s: %w", what, err)
	}
	text := strings.TrimSuffix(strings.TrimSuffix(string(read), "\n"), "\r")
	switch {
	case text == "":
		return config.Secret{}, usageError("standard input is empty and no terminal, so there is no " + what +
			`; in a container, "docker exec" needs -i, and -t to type it`)
	case len(read) > maxInputBytes:
		return config.Secret{}, usageError("standard input is too long for a " + what)
	case strings.ContainsAny(text, "\r\n"):
		return config.Secret{}, usageError("standard input has more than one line; it must hold only the " + what)
	}
	return config.NewSecret(text), nil
}

// hiddenLine reads a line that the terminal does not show.
func hiddenLine(ctx context.Context, fd int, errOut io.Writer, prompt string) (string, error) {
	state, err := term.GetState(fd)
	if err != nil {
		return "", fmt.Errorf("read the terminal's state: %w", err)
	}
	_, _ = fmt.Fprint(errOut, escape(prompt, ""))
	line, err := await(ctx, func() ([]byte, error) { return term.ReadPassword(fd) })
	if ctx.Err() != nil {
		// ReadPassword still waits, with the echo switched off.
		_ = term.Restore(fd, state)
	}
	_, _ = fmt.Fprintln(errOut) // The one that was typed is hidden, too.
	if err != nil {
		return "", fmt.Errorf("read from the terminal: %w", err)
	}
	return string(line), nil
}

// confirm asks a question on the terminal, and returns errDeclined unless
// the answer is yes.
func confirm(cmd *cobra.Command, question string) error {
	_, _ = fmt.Fprint(cmd.ErrOrStderr(), escape(question, ""), " [y/N] ")
	answer, err := await(cmd.Context(), func() (string, error) {
		return bufio.NewReader(cmd.InOrStdin()).ReadString('\n')
	})
	if err != nil {
		_, _ = fmt.Fprintln(cmd.ErrOrStderr())
		if errors.Is(err, io.EOF) {
			return errDeclined
		}
		return fmt.Errorf("read the answer: %w", err)
	}
	switch strings.ToLower(strings.TrimSpace(answer)) {
	case "y", "yes":
		return nil
	}
	return errDeclined
}

func addYesFlag(cmd *cobra.Command, yes *bool) {
	cmd.Flags().BoolVar(yes, "yes", false, "do not ask")
}

// confirmUnless is confirm unless yes is set. Without a terminal it is a
// mistake not to set it; doing completes "add --yes".
func confirmUnless(yes bool, cmd *cobra.Command, doing, question string) error {
	if yes {
		return nil
	}
	if _, ok := terminal(cmd.InOrStdin()); !ok {
		return usageError("there is no terminal to ask for confirmation; add --yes " + doing)
	}
	return confirm(cmd, question)
}

// terminal returns the file descriptor of in, and whether it is a
// terminal.
func terminal(in io.Reader) (fd int, ok bool) {
	file, ok := in.(*os.File)
	if !ok {
		return 0, false
	}
	fd = int(file.Fd())
	return fd, term.IsTerminal(fd)
}

// await returns what read returns, or ctx's error if that ends first. A
// read from a terminal or a pipe cannot be interrupted, and Ctrl-C only
// ends ctx. The read then goes on until the process exits, which it must
// do soon.
func await[T any](ctx context.Context, read func() (T, error)) (T, error) {
	type result struct {
		value T
		err   error
	}
	done := make(chan result, 1)
	go func() {
		value, err := read()
		done <- result{value, err}
	}()
	select {
	case r := <-done:
		return r.value, r.err
	case <-ctx.Done():
		var zero T
		return zero, ctx.Err()
	}
}
