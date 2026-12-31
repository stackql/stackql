package accessmanagement

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
)

// ErrCredentialSourceDenied is returned to remote clients that try to point a
// session credential at a server-side environment variable, file or profile.
var ErrCredentialSourceDenied = errors.New(
	"credential source changes are disabled for remote clients; " +
		"operator must allow the source with --allowed-client-credential-sources")

// CheckCredentialSources rejects remote changes that select a new, non-empty
// server-side credential source not named in the operator allowlist. Local
// surfaces (exec, shell, MCP stdio) are trusted, and clearing a source is
// always permitted.
func CheckCredentialSources(ctx context.Context, allowed string, before, after any) error {
	if ctx == nil || !Remote(ctx) {
		return nil
	}
	previous, err := credentialSources(before)
	if err != nil {
		return err
	}
	current, err := credentialSources(after)
	if err != nil {
		return err
	}
	permitted := map[string]bool{}
	for _, name := range strings.Split(allowed, ",") {
		if name = strings.TrimSpace(name); name != "" {
			permitted[name] = true
		}
	}
	for path, value := range current {
		if value == "" || previous[path] == value || permitted["*"] || permitted[value] {
			continue
		}
		return ErrCredentialSourceDenied
	}
	return nil
}

func credentialSources(value any) (map[string]string, error) {
	sources := map[string]string{}
	if value == nil {
		return sources, nil
	}
	raw, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	var fields any
	if err = json.Unmarshal(raw, &fields); err != nil {
		return nil, err
	}
	collectCredentialSources("", fields, sources)
	return sources, nil
}

func collectCredentialSources(prefix string, value any, sources map[string]string) {
	switch typed := value.(type) {
	case map[string]any:
		for key, child := range typed {
			path := prefix + "." + key
			if text, ok := child.(string); ok {
				if isCredentialSourceKey(key) {
					sources[path] = text
				}
				continue
			}
			collectCredentialSources(path, child, sources)
		}
	case []any:
		for _, child := range typed {
			collectCredentialSources(prefix+"[]", child, sources)
		}
	}
}

func isCredentialSourceKey(key string) bool {
	key = strings.ToLower(key)
	switch key {
	case "profile", "aws_profile", "source", "token_file":
		return true
	}
	for _, suffix := range []string{"envvar", "env_var", "_var", "filepath", "file_path", "_path"} {
		if strings.HasSuffix(key, suffix) {
			return true
		}
	}
	return false
}
