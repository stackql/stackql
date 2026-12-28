package accessmanagement

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"sync"

	"github.com/stackql-labs/omnisdk/public/authorization"
	"github.com/stackql-labs/omnisdk/public/iam"
	"github.com/stackql-labs/omnisdk/public/principal"
)

// Listener settings stay fixed. Only fully validated snapshots replace the
// current policy, at login or statement boundaries. In-flight calls retain
// their original authorisation and expiry.
type livePolicy struct {
	mode, issuer string
	transport    *tls.Config
	mu           sync.Mutex
	path         string
	directory    principal.Directory
	local        bool
	current      Manager
	digest       [32]byte
	cfg          Config
}

func loadPolicy(path string, directory principal.Directory, local bool) (Manager, error) {
	p := &livePolicy{path: path, directory: directory, local: local}
	if err := p.refresh(); err != nil {
		return nil, err
	}
	p.mode, p.issuer, p.transport = p.current.Mode(), p.current.Issuer(), p.current.TLSConfig()
	return p, nil
}

func (p *livePolicy) refresh() error {
	if p.local {
		if err := privatePath(p.path, false); err != nil {
			return err
		}
	}
	data, err := os.ReadFile(p.path)
	if err != nil {
		return errors.New("cannot read caller access configuration")
	}
	hash := sha256.Sum256(data)
	if p.current != nil && hash == p.digest {
		return nil
	}
	var cfg Config
	if err = decodeStrict(data, &cfg); err != nil {
		return err
	}
	if p.local && (cfg.Type != "local_os" || cfg.Issuer != "os") {
		return errLoginFailure
	}
	if p.current != nil && (cfg.Type != p.cfg.Type || cfg.Issuer != p.cfg.Issuer ||
		cfg.ClientCAPEM != p.cfg.ClientCAPEM || cfg.CertificateIdentity != p.cfg.CertificateIdentity) {
		return errLoginFailure
	}
	directory, err := p.resolveDirectory(cfg)
	if err != nil {
		return err
	}
	candidate, err := p.compile(cfg, directory)
	if err != nil {
		return err
	}
	p.current, p.cfg, p.digest = candidate, cfg, hash
	return nil
}

func (p *livePolicy) snapshot() Manager {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.refresh(); err != nil && p.local {
		return nil
	}
	return p.current
}
func (p *livePolicy) Establish(ctx context.Context) (
	authorization.Session, context.Context, context.CancelFunc, error,
) {
	current := p.snapshot()
	if current == nil {
		return nil, nil, nil, errLoginFailure
	}
	return current.Establish(ctx)
}

func (p *livePolicy) Mode() string   { return p.mode }
func (p *livePolicy) Issuer() string { return p.issuer }
func (p *livePolicy) TLSConfig() *tls.Config {
	if p.transport == nil {
		return nil
	}
	cfg := p.transport.Clone()
	if cfg.ClientCAs != nil {
		cfg.ClientCAs = cfg.ClientCAs.Clone()
	}
	return cfg
}

func (p *livePolicy) resolveDirectory(cfg Config) (principal.Directory, error) {
	var err error
	directory := p.directory
	if p.current != nil && (cfg.Directory == nil) != (p.cfg.Directory == nil) {
		return nil, errLoginFailure
	}
	if cfg.Directory != nil {
		if p.local {
			return nil, errLoginFailure
		}
		contents, marshalErr := json.Marshal(cfg.Directory)
		if marshalErr != nil {
			return nil, marshalErr
		}
		directory, err = principal.NewMemoryDirectoryFromBytes(contents)
		if err != nil {
			return nil, err
		}
	}
	return directory, nil
}

func (p *livePolicy) compile(cfg Config, directory principal.Directory) (Manager, error) {
	if cfg.Type != postgresMode {
		if len(cfg.PostgresUsers) > 0 {
			return nil, errLoginFailure
		}
		return newManager(cfg.Config, directory)
	}
	if p.current == nil || !maps.Equal(cfg.PostgresUsers, p.cfg.PostgresUsers) {
		return newPostgresManager(cfg, directory)
	}
	active, ok := p.current.(*manager)
	if !ok || active.postgres == nil {
		return nil, errLoginFailure
	}
	core, err := iam.NewExternal(cfg.Config, directory, active.postgres)
	if err != nil {
		return nil, err
	}
	return &manager{Manager: core, postgres: active.postgres}, nil
}
