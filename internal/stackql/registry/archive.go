package registry

import (
	"archive/tar"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"github.com/Masterminds/semver"
)

const (
	defaultArchiveMaxEntries    = 100000
	defaultArchiveMaxEntryBytes = 256 << 20
	defaultArchiveMaxTotalBytes = 2 << 30
	archiveDirMode              = 0o755
	archiveFileMode             = 0o600
)

// archiveLimits bounds provider archive extraction.
type archiveLimits interface {
	maxEntries() int
	maxEntryBytes() int64
	maxTotalBytes() int64
}

type standardArchiveLimits struct {
	entries    int
	entryBytes int64
	totalBytes int64
}

func newArchiveLimits(entries int, entryBytes, totalBytes int64) archiveLimits {
	return &standardArchiveLimits{entries: entries, entryBytes: entryBytes, totalBytes: totalBytes}
}

func defaultArchiveLimits() archiveLimits {
	return newArchiveLimits(defaultArchiveMaxEntries, defaultArchiveMaxEntryBytes, defaultArchiveMaxTotalBytes)
}

func (l *standardArchiveLimits) maxEntries() int      { return l.entries }
func (l *standardArchiveLimits) maxEntryBytes() int64 { return l.entryBytes }
func (l *standardArchiveLimits) maxTotalBytes() int64 { return l.totalBytes }

func latestVersion(versions []string) (string, error) {
	available := make([]*semver.Version, 0, len(versions))
	for _, v := range versions {
		parsed, err := semver.NewVersion(v)
		if err != nil {
			return "", err
		}
		available = append(available, parsed)
	}
	if len(available) == 0 {
		return "", fmt.Errorf("no versions available")
	}
	sort.Sort(semver.Collection(available))
	return available[len(available)-1].Original(), nil
}

// installProviderArchive extracts a provider version archive into a private staging directory and
// replaces providerDir/version only once the whole archive has been validated, so a rejected
// archive leaves the working version untouched.
func installProviderArchive(reader io.Reader, providerDir, version string, limits archiveLimits) error {
	if !singlePathComponent(version) {
		return fmt.Errorf("invalid provider version %q", version)
	}
	if err := os.MkdirAll(providerDir, archiveDirMode); err != nil {
		return err
	}
	staging, err := os.MkdirTemp(providerDir, ".staging-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(staging)
	extracted := filepath.Join(staging, "archive")
	if err = os.Mkdir(extracted, archiveDirMode); err != nil {
		return err
	}
	root, err := os.OpenRoot(extracted)
	if err != nil {
		return err
	}
	extractErr := extractArchive(reader, root, version, limits)
	closeErr := root.Close()
	if extractErr != nil {
		return extractErr
	}
	if closeErr != nil {
		return closeErr
	}
	staged := filepath.Join(extracted, version)
	if info, statErr := os.Lstat(filepath.Join(staged, "provider.yaml")); statErr != nil || !info.Mode().IsRegular() {
		return fmt.Errorf("provider archive has no %s/provider.yaml", version)
	}
	return activateProviderVersion(staged, filepath.Join(providerDir, version), filepath.Join(staging, "previous"))
}

func activateProviderVersion(staged, active, previous string) error {
	if err := os.Rename(active, previous); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err := os.Rename(staged, active); err != nil {
		if _, statErr := os.Lstat(previous); statErr == nil {
			_ = os.Rename(previous, active)
		}
		return err
	}
	return nil
}

//nolint:gocognit // One pass validates and extracts each member against the limits.
func extractArchive(reader io.Reader, root *os.Root, version string, limits archiveLimits) error {
	compressed, err := gzip.NewReader(reader)
	if err != nil {
		return fmt.Errorf("invalid provider archive: %w", err)
	}
	defer compressed.Close()
	archive := tar.NewReader(compressed)
	var entries int
	var total int64
	for {
		header, nextErr := archive.Next()
		if errors.Is(nextErr, io.EOF) {
			return nil
		}
		if nextErr != nil {
			return fmt.Errorf("invalid provider archive: %w", nextErr)
		}
		entries++
		if entries > limits.maxEntries() {
			return fmt.Errorf("provider archive exceeds %d entries", limits.maxEntries())
		}
		name, nameErr := archiveMemberPath(header.Name, version)
		if nameErr != nil {
			return nameErr
		}
		switch header.Typeflag {
		case tar.TypeDir:
			if err = root.MkdirAll(name, archiveDirMode); err != nil {
				return err
			}
		case tar.TypeReg, tar.TypeRegA: //nolint:staticcheck // Older archives still mark regular files with TypeRegA.
			if header.Size < 0 || header.Size > limits.maxEntryBytes() {
				return fmt.Errorf("provider archive entry %q exceeds %d bytes", header.Name, limits.maxEntryBytes())
			}
			total += header.Size
			if total > limits.maxTotalBytes() {
				return fmt.Errorf("provider archive exceeds %d expanded bytes", limits.maxTotalBytes())
			}
			if err = extractFile(archive, root, name, header.Size); err != nil {
				return fmt.Errorf("provider archive entry %q: %w", header.Name, err)
			}
		default:
			return fmt.Errorf("unsupported provider archive entry %q", header.Name)
		}
	}
}

// archiveMemberPath accepts only relative, slash-separated names inside the version directory.
func archiveMemberPath(name, version string) (string, error) {
	cleaned := path.Clean(name)
	if strings.ContainsAny(name, `\:`) || path.IsAbs(name) || !filepath.IsLocal(filepath.FromSlash(cleaned)) {
		return "", fmt.Errorf("invalid provider archive path %q", name)
	}
	if cleaned != version && !strings.HasPrefix(cleaned, version+"/") {
		return "", fmt.Errorf("provider archive path %q is outside version %q", name, version)
	}
	return filepath.FromSlash(cleaned), nil
}

func extractFile(reader io.Reader, root *os.Root, name string, size int64) error {
	if dir := filepath.Dir(name); dir != "." {
		if err := root.MkdirAll(dir, archiveDirMode); err != nil {
			return err
		}
	}
	file, err := root.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, archiveFileMode)
	if err != nil {
		return err
	}
	_, copyErr := io.CopyN(file, reader, size)
	closeErr := file.Close()
	if copyErr != nil {
		return copyErr
	}
	return closeErr
}

func singlePathComponent(name string) bool {
	return name != "" && name != "." && !strings.ContainsAny(name, `/\:`) && filepath.IsLocal(name)
}

// LatestVersion selects the latest published semantic version from a registry entry.
func LatestVersion(versions []string) (string, error) { return latestVersion(versions) }
