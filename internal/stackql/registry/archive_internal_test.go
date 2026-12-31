package registry

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type archiveMember struct {
	name     string
	typeflag byte
	body     string
	size     int64
	linkname string
}

func buildArchive(t *testing.T, members []archiveMember, truncate bool) *bytes.Reader {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, m := range members {
		size := m.size
		if size == 0 {
			size = int64(len(m.body))
		}
		if m.typeflag != tar.TypeReg {
			size = 0
		}
		if err := tw.WriteHeader(&tar.Header{Name: m.name, Typeflag: m.typeflag, Size: size, Mode: 0o644, Linkname: m.linkname}); err != nil {
			t.Fatal(err)
		}
		if m.typeflag == tar.TypeReg && !truncate {
			if _, err := tw.Write([]byte(m.body)); err != nil {
				t.Fatal(err)
			}
		}
	}
	if !truncate {
		if err := tw.Close(); err != nil {
			t.Fatal(err)
		}
	} else if err := tw.Flush(); err != nil && !strings.Contains(err.Error(), "missed writing") {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return bytes.NewReader(buf.Bytes())
}

func seedWorkingVersion(t *testing.T, providerDir string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(providerDir, "v1"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(providerDir, "v1", "provider.yaml"), []byte("working"), 0o600); err != nil {
		t.Fatal(err)
	}
}

func assertWorkingVersion(t *testing.T, providerDir string) {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(providerDir, "v1", "provider.yaml"))
	if err != nil || string(b) != "working" {
		t.Fatalf("working version was disturbed: %q %v", b, err)
	}
	entries, err := os.ReadDir(providerDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Fatalf("staging residue left behind: %v", entries)
	}
}

func TestProviderArchiveRejectionsPreserveWorkingVersion(t *testing.T) {
	small := newArchiveLimits(3, 8, 12)
	cases := map[string][]archiveMember{
		"traversal":          {{name: "v1/../../escape", typeflag: tar.TypeReg, body: "x"}},
		"absolute":           {{name: "/tmp/escape", typeflag: tar.TypeReg, body: "x"}},
		"backslash":          {{name: `v1\..\..\escape`, typeflag: tar.TypeReg, body: "x"}},
		"outside version":    {{name: "v2/provider.yaml", typeflag: tar.TypeReg, body: "x"}},
		"symlink":            {{name: "v1/link", typeflag: tar.TypeSymlink, linkname: "/etc"}},
		"hardlink":           {{name: "v1/link", typeflag: tar.TypeLink, linkname: "v1/provider.yaml"}},
		"oversize entry":     {{name: "v1/provider.yaml", typeflag: tar.TypeReg, body: "123456789"}},
		"oversize aggregate": {{name: "v1/a", typeflag: tar.TypeReg, body: "1234567"}, {name: "v1/provider.yaml", typeflag: tar.TypeReg, body: "1234567"}},
		"too many entries":   {{name: "v1/", typeflag: tar.TypeDir}, {name: "v1/a", typeflag: tar.TypeReg, body: "a"}, {name: "v1/b", typeflag: tar.TypeReg, body: "b"}, {name: "v1/provider.yaml", typeflag: tar.TypeReg, body: "p"}},
		"missing provider":   {{name: "v1/services/x.yaml", typeflag: tar.TypeReg, body: "x"}},
	}
	for name, members := range cases {
		t.Run(name, func(t *testing.T) {
			outside := t.TempDir()
			providerDir := filepath.Join(t.TempDir(), "demo")
			seedWorkingVersion(t, providerDir)
			if err := installProviderArchive(buildArchive(t, members, false), providerDir, "v1", small); err == nil {
				t.Fatal("expected archive to be rejected")
			}
			assertWorkingVersion(t, providerDir)
			if entries, _ := os.ReadDir(outside); len(entries) != 0 {
				t.Fatalf("archive wrote outside the provider directory: %v", entries)
			}
		})
	}
	t.Run("truncated", func(t *testing.T) {
		providerDir := filepath.Join(t.TempDir(), "demo")
		seedWorkingVersion(t, providerDir)
		archive := buildArchive(t, []archiveMember{{name: "v1/provider.yaml", typeflag: tar.TypeReg, body: "new", size: 3}}, true)
		if err := installProviderArchive(archive, providerDir, "v1", small); err == nil {
			t.Fatal("expected truncated archive to be rejected")
		}
		assertWorkingVersion(t, providerDir)
	})
}

func TestProviderArchiveCannotFollowPreexistingSymlink(t *testing.T) {
	outside := t.TempDir()
	providerDir := filepath.Join(t.TempDir(), "demo")
	if err := os.MkdirAll(providerDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(providerDir, "v1")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	archive := buildArchive(t, []archiveMember{{name: "v1/provider.yaml", typeflag: tar.TypeReg, body: "new"}}, false)
	if err := installProviderArchive(archive, providerDir, "v1", defaultArchiveLimits()); err != nil {
		t.Fatal(err)
	}
	if entries, _ := os.ReadDir(outside); len(entries) != 0 {
		t.Fatalf("archive followed a pre-existing symlink: %v", entries)
	}
	info, err := os.Lstat(filepath.Join(providerDir, "v1"))
	if err != nil || !info.IsDir() {
		t.Fatalf("version was not replaced by a real directory: %v", err)
	}
}

func TestProviderArchiveReplacesWorkingVersion(t *testing.T) {
	providerDir := filepath.Join(t.TempDir(), "demo")
	seedWorkingVersion(t, providerDir)
	if err := os.WriteFile(filepath.Join(providerDir, "v1", "stale.yaml"), []byte("stale"), 0o600); err != nil {
		t.Fatal(err)
	}
	archive := buildArchive(t, []archiveMember{
		{name: "./v1/", typeflag: tar.TypeDir},
		{name: "v1/provider.yaml", typeflag: tar.TypeReg, body: "new"},
		{name: "v1/services/x.yaml", typeflag: tar.TypeReg, body: "svc"},
	}, false)
	if err := installProviderArchive(archive, providerDir, "v1", defaultArchiveLimits()); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(filepath.Join(providerDir, "v1", "provider.yaml")); err != nil || string(b) != "new" {
		t.Fatalf("provider not installed: %q %v", b, err)
	}
	if _, err := os.Stat(filepath.Join(providerDir, "v1", "stale.yaml")); !os.IsNotExist(err) {
		t.Fatal("previous version contents leaked into the new version")
	}
	if entries, _ := os.ReadDir(providerDir); len(entries) != 1 {
		t.Fatalf("staging residue left behind: %v", entries)
	}
}
