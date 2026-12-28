package main

import (
	"bytes"
	"encoding/json"
	"testing"
)

func TestEscape(t *testing.T) {
	for in, want := range map[string]string{
		"plain, é 日本　語 👍":    "plain, é 日本　語 👍",
		"\x1b[31m\r\n\t\x7f": `\u001b[31m\u000d\u000a\u0009\u007f`,
		"\u009b\u202e\u200b": `\u009b\u202e\u200b`,
		"\U000e0041":         `\U000e0041`,
		"a\xffb\ufffd":       `a\xffb` + "\ufffd",
	} {
		if got := escape(in, ""); got != want {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
	if got, want := escape("a\n\tb\x1b", "\n\t"), "a\n\tb"+`\u001b`; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestWriteTable(t *testing.T) {
	var out bytes.Buffer
	err := writeTable(&out, [][]string{
		{"NAME", "X", "LAST"}, {"日本語", "e\u0301", ""}, {"a\n", "", "end"},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := "NAME     X  LAST\n" +
		"日本語   e\u0301\n" +
		`a\u000a     end` + "\n"
	if out.String() != want {
		t.Errorf("got\n%swant\n%s", out.String(), want)
	}
}

func TestWriteJSON(t *testing.T) {
	const text = "<日本> \x1b\x7f\u009b\u202e\U000e0041\n\"\\"
	var out bytes.Buffer
	if err := writeJSON(&out, map[string]string{"text": text}); err != nil {
		t.Fatal(err)
	}
	want := "{\n" + `  "text": "<日本> \u001b\u007f\u009b\u202e\udb40\udc41\n\"\\"` + "\n}\n"
	if out.String() != want {
		t.Errorf("got %s, want %s", out.String(), want)
	}
	var back map[string]string
	if err := json.Unmarshal(out.Bytes(), &back); err != nil || back["text"] != text {
		t.Errorf("reads as %q, %v", back["text"], err)
	}
}
