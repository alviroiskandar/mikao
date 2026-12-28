package misskey

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"testing"
)

const secret = "Vq3sEcReTvAlUeTh4tMustNotBeShown"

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

func TestKeyIsNeverShown(t *testing.T) {
	key := NewKey(secret)
	type exported struct{ Key Key }
	type unexported struct{ key Key }
	for _, v := range []any{
		key, &key, exported{key}, &exported{key}, unexported{key}, &unexported{key},
		[]Key{key}, map[string]Key{"a": key}, []unexported{{key}},
	} {
		checkSecret(t, v)
	}
	if got := fmt.Sprint(key); got != redacted {
		t.Errorf("got %q", got)
	}
}

func TestKey(t *testing.T) {
	if k := NewKey(secret); k.Reveal() != secret || k.IsZero() {
		t.Error("the key lost its token")
	}
	if k := NewKey(""); k.Reveal() != "" || !k.IsZero() || !k.usable() {
		t.Error("an empty token is no key")
	}
	for _, token := range []string{"a b", "a\r\nb", "key\n", "\u043a\u043b\u044e\u0447", "\x7f"} {
		if NewKey(token).usable() {
			t.Errorf("%q is usable", token)
		}
	}
}
