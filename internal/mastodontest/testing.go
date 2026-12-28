package mastodontest

import (
	"os"
	"testing"
)

// Instances returns the running instances. It fails the test if they
// were never seeded.
func Instances(t testing.TB) []*Instance {
	t.Helper()
	directory := os.Getenv(StateEnv)
	if directory == "" {
		t.Fatalf("%s is not set; run the tests with \"make test-mastodon\"", StateEnv)
	}
	c, err := Load(directory)
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Instances) == 0 {
		t.Fatalf("no Mastodon instances in %s; run \"make mastodon-up\"", directory)
	}
	return c.Instances
}

// Each runs f as a parallel subtest against every instance.
func Each(t *testing.T, f func(t *testing.T, in *Instance)) {
	t.Helper()
	for _, in := range Instances(t) {
		t.Run(in.Name, func(t *testing.T) {
			t.Parallel()
			f(t, in)
		})
	}
}
