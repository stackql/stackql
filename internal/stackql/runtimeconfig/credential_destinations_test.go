package dto_test

import (
	"net/url"
	"testing"

	dto "github.com/stackql/stackql/internal/stackql/runtimeconfig"
)

func TestGetCredentialDestinations(t *testing.T) {
	if dto.GetCredentialDestinations(" ") != nil {
		t.Fatal("an empty policy must allow every destination")
	}
	policy := dto.GetCredentialDestinations(`{"aws": ["https://*.amazonaws.com", "HTTP://127.0.0.1:1091"], "*": ["https://api.example.com"]}`)
	for _, tc := range []struct {
		provider, destination string
		allowed               bool
	}{
		{"aws", "https://s3.us-east-1.amazonaws.com", true},
		{"aws", "https://amazonaws.com", false},
		{"aws", "https://s3.amazonaws.com.evil.example", false},
		{"aws", "http://s3.amazonaws.com", false},
		{"aws", "https://s3.amazonaws.com:8443", false},
		{"aws", "http://127.0.0.1:1091", true},
		{"aws", "http://127.0.0.1:1092", false},
		{"aws", "https://api.example.com", false},
		{"github", "https://api.example.com", true},
		{"github", "https://api.github.com", false},
	} {
		destination, err := url.Parse(tc.destination)
		if err != nil {
			t.Fatal(err)
		}
		if err = policy.AllowDestination(tc.provider, destination); (err == nil) != tc.allowed {
			t.Errorf("%s -> %s: allowed = %t, want %t", tc.provider, tc.destination, err == nil, tc.allowed)
		}
	}
	if dto.GetCredentialDestinations(`{"aws": ["https://*.amazonaws.com"]}`).AllowDestination("github", &url.URL{Scheme: "https", Host: "api.github.com"}) != nil {
		t.Error("a provider with no entry and no default must be unrestricted")
	}
	for _, invalid := range []string{`[`, `{"aws": ["s3.amazonaws.com"]}`, `{"aws": ["https://s3.amazonaws.com/path"]}`} {
		if dto.GetCredentialDestinations(invalid).AllowDestination("aws", &url.URL{Scheme: "https", Host: "s3.amazonaws.com"}) == nil {
			t.Errorf("invalid policy %s allowed a destination", invalid)
		}
	}
}
