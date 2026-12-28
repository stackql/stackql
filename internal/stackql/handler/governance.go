package handler

import (
	"encoding/json"
	"errors"
	"io"
	"path/filepath"
	"strings"
	"time"

	"github.com/stackql-labs/omnisdk/pkg/omnisdk"
)

type protectedFields map[string]bool

func (fields protectedFields) Drop(column string, credential bool) bool {
	return credential || fields[strings.ToLower(strings.TrimSpace(column))]
}

func clientOptions(raw, root string) (omnisdk.ClientOptions, error) {
	var cfg struct {
		LatchDir         string   `json:"latchDir"`
		Timeout          string   `json:"timeout"`
		ProviderInterval string   `json:"providerInterval"`
		Protect          []string `json:"protect"`
		Requests         uint64   `json:"requests"`
		Bytes            uint64   `json:"bytes"`
		Host             int      `json:"host"`
		Queue            int      `json:"queue"`
		Tenant           int      `json:"tenant"`
		Principal        int      `json:"principal"`
		Provider         int      `json:"provider"`
	}
	cfg.Host, cfg.Queue = 32, 4096
	cfg.LatchDir = "locks"
	invalid := errors.New("invalid governance configuration")
	var opts omnisdk.ClientOptions
	if raw != "" {
		d := json.NewDecoder(strings.NewReader(raw))
		d.DisallowUnknownFields()
		if !strings.HasPrefix(strings.TrimSpace(raw), "{") || d.Decode(&cfg) != nil || d.Decode(new(any)) != io.EOF {
			return opts, invalid
		}
	}
	if cfg.Host <= 0 || cfg.Queue <= 0 || cfg.Tenant < 0 || cfg.Principal < 0 || cfg.Provider < 0 {
		return opts, invalid
	}
	limits := omnisdk.ClientLimits{Host: cfg.Host, Queue: cfg.Queue, Principal: cfg.Principal,
		Tenant: cfg.Tenant, Provider: cfg.Provider,
		Bytes: cfg.Bytes, Requests: cfg.Requests}
	durations := map[*time.Duration]string{&limits.Timeout: cfg.Timeout, &limits.ProviderInterval: cfg.ProviderInterval}
	for dest, value := range durations {
		if value != "" {
			duration, err := time.ParseDuration(value)
			if err != nil || duration <= 0 {
				return opts, invalid
			}
			*dest = duration
		}
	}
	fields := protectedFields{"password": true, "client_secret": true, "access_token": true,
		"refresh_token": true, "private_key": true, "secret_access_key": true,
		"authorization": true, "api_key": true}
	for _, field := range cfg.Protect {
		key := strings.ToLower(strings.TrimSpace(field))
		if key == "" {
			return opts, invalid
		}
		fields[key] = true
	}
	if !filepath.IsLocal(cfg.LatchDir) || filepath.Clean(cfg.LatchDir) == "." {
		return opts, invalid
	}
	if root != "" {
		opts.LatchRoot = filepath.Join(root, cfg.LatchDir)
	}
	return omnisdk.ClientOptions{LatchRoot: opts.LatchRoot, TrustedLocal: true, Limits: limits, Redaction: fields}, nil
}
