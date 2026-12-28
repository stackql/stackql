package accessmanagement

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"

	"github.com/stackql-labs/omnisdk/pkg/omnisdk"
	"github.com/stackql-labs/omnisdk/public/principal"
)

func NewLocalReader(path string) (Manager, error) {
	if path == "" {
		return nil, errors.New("missing reader policy path")
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	if err := privatePath(dir, true); err != nil {
		return nil, err
	}
	id, err := omnisdk.LocalBinding()
	if err != nil {
		return nil, err
	}
	// Exclusive creation prevents overwriting a policy edited by the user.
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err == nil {
		_, err = file.WriteString(`{"type":"local_os","issuer":"os",
 "rules":[{"subject":"group:readers","resource":"host/sql/read","action":"execute"}]}`)
		closeErr := file.Close()
		if err != nil {
			return nil, err
		}
		if closeErr != nil {
			return nil, closeErr
		}
	} else if !errors.Is(err, os.ErrExist) {
		return nil, err
	}
	if err = privatePath(path, false); err != nil {
		return nil, err
	}
	data, err := json.Marshal(principal.Config{Groups: []string{"readers"},
		Principals: []principal.Record{{ID: "os-" + id.Subject, Groups: []string{"readers"},
			Identities: []principal.IdentityRecord{{Issuer: id.Issuer, Subject: id.Subject}}}}})
	if err != nil {
		return nil, err
	}
	directory, err := principal.NewMemoryDirectoryFromBytes(data)
	if err != nil {
		return nil, err
	}
	return loadPolicy(path, directory, true)
}
func privatePath(path string, dir bool) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if info.IsDir() != dir || (!dir && !info.Mode().IsRegular()) ||
		(runtime.GOOS != "windows" && info.Mode().Perm()&0077 != 0) {
		return errors.New("reader policy requires private directory and file")
	}
	return nil
}
