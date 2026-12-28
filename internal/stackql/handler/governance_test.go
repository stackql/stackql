package handler //nolint:testpackage // Tests unexported policy constructors.

import (
	"path/filepath"
	"testing"
	"time"
)

func TestGovernanceConfig(t *testing.T) {
	root := t.TempDir()
	for _, bad := range []string{"null", "{}{}", "{", "{\"host\":0}", "{\"tenant\":-1}", "{\"timeout\":\"0s\"}", "{\"latchDir\":\"../x\"}", "{\"unrecognised\":true}"} {
		if _, err := clientOptions(bad, root); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
	opts, err := clientOptions(`{"host":3,"providerInterval":"1s","protect":["CustomerID"]}`, root)
	if err != nil || opts.Limits.Host != 3 || opts.Limits.ProviderInterval != time.Second || opts.LatchRoot != filepath.Join(root, "locks") {
		t.Fatal(opts, err)
	}
	if !opts.Redaction.Drop("customerid", false) || !opts.Redaction.Drop("PASSWORD", false) || !opts.Redaction.Drop("other", true) || opts.Redaction.Drop("id", false) {
		t.Fatal("unexpected disclosure")
	}
}
