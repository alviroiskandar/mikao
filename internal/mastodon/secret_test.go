package mastodon

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"testing"
)

const secret = "Vq3sEcReTvAlUe-Th4tMust_NotBeShown"

// checkSecret fails if v shows the secret in any usual form of output.
func checkSecret(t *testing.T, v any) {
	t.Helper()
	outputs := map[string]string{}
	for _, verb := range []string{"%v", "%+v", "%#v", "%s", "%q", "%x", "%d"} {
		outputs[verb] = fmt.Sprintf(verb, v)
	}
	// Types that cannot be marshalled give an error, which is checked too.
	data, err := json.Marshal(v)
	outputs["JSON"] = fmt.Sprint(string(data), err)
	var b bytes.Buffer
	slog.New(slog.NewTextHandler(&b, nil)).Info("text", "v", v)
	slog.New(slog.NewJSONHandler(&b, nil)).Info("json", "v", v)
	outputs["slog"] = b.String()
	for form, out := range outputs {
		if strings.Contains(out, secret) || strings.Contains(out, fmt.Sprintf("%x", secret)) {
			t.Errorf("%s of %T shows the secret: %s", form, v, out)
		}
	}
}

func TestSecretIsNeverShown(t *testing.T) {
	s := NewSecret(secret)
	type unexported struct{ s Secret }
	for _, v := range []any{
		s, &s, unexported{s}, &unexported{s}, []Secret{s}, map[string]Secret{"a": s},
		App{Secret: s}, Grant{Token: s}, Approval{App: App{Secret: s}, State: s, Verifier: s}, Client{token: s}, &Client{token: s},
		request{secrets: []Secret{s}},
	} {
		checkSecret(t, v)
	}
	if got := fmt.Sprint(s); got != redacted {
		t.Errorf("got %q", got)
	}
}

func TestSecret(t *testing.T) {
	if s := NewSecret(secret); s.Reveal() != secret || s.IsZero() || !s.usable() {
		t.Error("the secret lost its text")
	}
	if s := NewSecret(""); s.Reveal() != "" || !s.IsZero() || !s.usable() {
		t.Error("an empty text is no secret")
	}
	for _, text := range []string{"a b", "a\r\nb", "key\n", "\u043a\u043b\u044e\u0447", "\x7f"} {
		if NewSecret(text).usable() {
			t.Errorf("%q is usable", text)
		}
	}
	// RFC 7636 wants 43 to 128 characters.
	a, b := RandomSecret().Reveal(), RandomSecret().Reveal()
	if a == b || len(a) != 52 || !NewSecret(a).usable() {
		t.Errorf("got %q and %q", a, b)
	}
}
