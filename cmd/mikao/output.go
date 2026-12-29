package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"time"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/spf13/cobra"
	"golang.org/x/text/width"

	"mikao/internal/service"
)

// addJSONFlag gives a command and those below it the option --json, which
// present obeys.
func addJSONFlag(cmd *cobra.Command) {
	cmd.PersistentFlags().Bool("json", false, "print JSON for programs")
}

// present prints a result: value with --json, and rows otherwise.
func present(cmd *cobra.Command, value any, rows [][]string) error {
	asJSON, err := cmd.Flags().GetBool("json")
	if err != nil {
		return err
	}
	if asJSON {
		return writeJSON(cmd.OutOrStdout(), value)
	}
	return writeTable(cmd.OutOrStdout(), rows)
}

// presentPage is present for a page of a list. Without --json, it tells
// on standard error if there is more.
func presentPage(cmd *cobra.Command, value any, rows [][]string, next string) error {
	if err := present(cmd, value, rows); err != nil {
		return err
	}
	if asJSON, _ := cmd.Flags().GetBool("json"); !asJSON && next != "" {
		_, _ = fmt.Fprintln(cmd.ErrOrStderr(), "There is more; continue with --after", escape(next, ""))
	}
	return nil
}

// addPageFlags gives a command the options that ask for a page.
func addPageFlags(cmd *cobra.Command, request *service.PageRequest) {
	cmd.Flags().StringVar(&request.After, "after", "", "continue a list where the page before ended")
	cmd.Flags().IntVar(&request.Limit, "limit", service.DefaultLimit,
		fmt.Sprintf("how many to print, up to %d", service.MaxLimit))
}

// writeTable prints rows in aligned columns.
func writeTable(w io.Writer, rows [][]string) error {
	var widths []int
	for i, row := range rows {
		rows[i] = make([]string, len(row))
		for column, cell := range row {
			cell = escape(cell, "")
			rows[i][column] = cell
			if column == len(widths) {
				widths = append(widths, 0)
			}
			widths[column] = max(widths[column], textWidth(cell))
		}
	}
	var out strings.Builder
	for _, row := range rows {
		line := ""
		for column, cell := range row {
			line += cell + strings.Repeat(" ", widths[column]-textWidth(cell)+2)
		}
		out.WriteString(strings.TrimRight(line, " ") + "\n")
	}
	_, err := io.WriteString(w, out.String())
	return notPrinted(err)
}

// textWidth returns how many columns a terminal needs for s.
func textWidth(s string) (columns int) {
	for _, r := range s {
		switch kind := width.LookupRune(r).Kind(); {
		case unicode.In(r, unicode.Mn, unicode.Me):
		case kind == width.EastAsianWide || kind == width.EastAsianFullwidth:
			columns += 2
		default:
			columns++
		}
	}
	return columns
}

// writeJSON prints value as JSON that a terminal can show, too.
func writeJSON(w io.Writer, value any) error { return encodeJSON(w, value, "  ") }

// writeJSONLine is writeJSON on one line.
func writeJSONLine(w io.Writer, value any) error { return encodeJSON(w, value, "") }

func encodeJSON(w io.Writer, value any, indent string) error {
	var encoded bytes.Buffer
	encoder := json.NewEncoder(&encoded)
	encoder.SetEscapeHTML(false)
	encoder.SetIndent("", indent)
	if err := encoder.Encode(value); err != nil {
		return err
	}
	// The encoder escapes only the control characters of ASCII before
	// the space. The others can only be inside strings.
	var out strings.Builder
	for _, r := range encoded.String() {
		switch {
		case r == '\n' || unicode.IsGraphic(r):
			out.WriteRune(r)
		case r > 0xffff:
			high, low := utf16.EncodeRune(r)
			fmt.Fprintf(&out, `\u%04x\u%04x`, high, low)
		default:
			fmt.Fprintf(&out, `\u%04x`, r)
		}
	}
	_, err := io.WriteString(w, out.String())
	return notPrinted(err)
}

// escape makes text from outside safe to print. A terminal obeys control
// characters, and others are invisible or change the direction of what
// follows. All of them are written as \u001b or the like, except those in
// keep.
func escape(s, keep string) string {
	var out strings.Builder
	for i, r := range s {
		switch {
		case r == utf8.RuneError && !strings.HasPrefix(s[i:], string(utf8.RuneError)):
			fmt.Fprintf(&out, `\x%02x`, s[i])
		case unicode.IsGraphic(r) || strings.ContainsRune(keep, r):
			out.WriteRune(r)
		case r > 0xffff:
			fmt.Fprintf(&out, `\U%08x`, r)
		default:
			fmt.Fprintf(&out, `\u%04x`, r)
		}
	}
	return out.String()
}

// formatTime returns a time for people, in the time zone of the system.
func formatTime(t time.Time) string {
	return t.Local().Format("2006-01-02 15:04:05 -07:00")
}
