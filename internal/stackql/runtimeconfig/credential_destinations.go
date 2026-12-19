package dto

import (
	"errors"
	"net/url"
	"strings"

	"github.com/stackql-labs/omnisdk/pkg/omnisdk"
	"gopkg.in/yaml.v2"
)

var errCredentialDestinationsInvalid = errors.New("invalid " + HTTPCredentialDestinationsKey)

// credentialDestinations maps a provider, or "*" for any other, to the origins its credentials may
// be sent to. A provider with neither is unrestricted.
type credentialDestinations struct {
	origins map[string][]*url.URL
	invalid bool
}

// GetCredentialDestinations parses the operator's policy; an invalid one refuses every destination.
func GetCredentialDestinations(s string) omnisdk.CredentialDestinationPolicy {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	var raw map[string][]string
	if err := yaml.Unmarshal([]byte(s), &raw); err != nil {
		return &credentialDestinations{invalid: true}
	}
	policy := &credentialDestinations{origins: map[string][]*url.URL{}}
	for provider, origins := range raw {
		for _, origin := range origins {
			u, err := url.Parse(strings.ToLower(strings.TrimSpace(origin)))
			if err != nil || u.Scheme == "" || u.Host == "" || (u.Path != "" && u.Path != "/") {
				return &credentialDestinations{invalid: true}
			}
			policy.origins[provider] = append(policy.origins[provider], u)
		}
	}
	return policy
}

func (c *credentialDestinations) AllowDestination(provider string, destination *url.URL) error {
	if c.invalid {
		return errCredentialDestinationsInvalid
	}
	origins, found := c.origins[provider]
	if !found {
		origins, found = c.origins["*"]
	}
	if !found {
		return nil
	}
	for _, origin := range origins {
		host := origin.Hostname()
		if origin.Scheme == destination.Scheme && origin.Port() == destination.Port() &&
			(host == destination.Hostname() ||
				strings.HasPrefix(host, "*.") && strings.HasSuffix(destination.Hostname(), host[1:])) {
			return nil
		}
	}
	return errors.New("not in " + HTTPCredentialDestinationsKey)
}
