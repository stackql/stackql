package accessmanagement //nolint:testpackage // Tests unexported policy constructors.

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/stackql-labs/omnisdk/public/authentication"
	"github.com/stackql-labs/omnisdk/public/authorization"
)

func TestLocalPolicyPreserved(t *testing.T) {
	path := filepath.Join(t.TempDir(), "private", "policy.json")
	manager, err := NewLocalReader(path)
	if err != nil {
		t.Fatal(err)
	}
	caller, ctx, done, err := manager.Establish(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer done()
	if authorization.Check(caller.Context(ctx), "host/sql/read", "execute") != nil || authorization.Check(caller.Context(ctx), "host/sql/delete", "execute") == nil {
		t.Fatal("unexpected grants")
	}
	if _, _, _, err = manager.Establish(WithEvidence(t.Context(), authentication.Evidence{})); err == nil {
		t.Fatal("remote accepted")
	}
	if err = os.WriteFile(path, []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = NewLocalReader(path); err == nil {
		t.Fatal("broken policy overwritten")
	}
	if _, _, _, err = manager.Establish(t.Context()); err == nil {
		t.Fatal("broken local policy accepted")
	}
}

func TestLiveRotation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "access.json")
	write := func(token, resource string) {
		t.Helper()
		data := fmt.Sprintf(`{"type":"bearer","issuer":"host","tokens":[{"subject":"reader","sha256":"%x"}],"rules":[{"subject":"user:id","resource":"%s","action":"execute"}],"directory":{"groups":[],"principals":[{"id":"id","identities":[{"issuer":"host","subject":"reader"}]}]}}`, sha256.Sum256([]byte(token)), resource)
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("first", "host/sql/read")
	m, err := loadPolicy(path, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	login := func(token string) authorization.Session {
		t.Helper()
		caller, _, cancel, e := m.Establish(WithEvidence(t.Context(), authentication.Evidence{Token: token}))
		if e != nil {
			return nil
		}
		t.Cleanup(cancel)
		return caller
	}
	old := login("first")
	if old == nil {
		t.Fatal("initial login failed")
	}
	write("second", "")
	if login("first") == nil || login("second") != nil {
		t.Fatal("invalid change replaced policy")
	}
	write("second", "host/sql/other")
	next := login("second")
	if next == nil || login("first") != nil || authorization.Check(next.Context(t.Context()), "host/sql/read", "execute") == nil || authorization.Check(old.Context(t.Context()), "host/sql/read", "execute") != nil {
		t.Fatal("rotation or active snapshot failed")
	}
}
