package mastodon

import (
	"encoding/json"
	"os"
	"testing"
)

type lengthSample struct {
	Text   string `json:"text"`
	Length int    `json:"length"`
}

// lengthSamples are also for web/test/length.test.ts, and TestMastodonCountsCharacters
// asks real servers about them.
func lengthSamples(t *testing.T) (samples []lengthSample) {
	t.Helper()
	data, err := os.ReadFile("testdata/lengths.json")
	if err == nil {
		err = json.Unmarshal(data, &samples)
	}
	if err != nil {
		t.Fatal(err)
	}
	return samples
}

func TestLength(t *testing.T) {
	for _, s := range lengthSamples(t) {
		if got := Length(s.Text, "", 23); got != s.Length {
			t.Errorf("%q: got %d, want %d", s.Text, got, s.Length)
		}
	}
	if got := Length("https://a.example", "https://a.example", 23); got != 40 {
		t.Errorf("a warning counts as %d", got-23)
	}
}
