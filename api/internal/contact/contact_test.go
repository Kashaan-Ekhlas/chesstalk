package contact

import (
	"strings"
	"testing"
)

func TestValidateUserAgent(t *testing.T) {
	valid := []string{
		"chesstalk/0.1 (contact: you@example.com)",
		"chesstalk/0.1 (contact: ops@example.test)",
		"chesstalk/0.1 (contact: https://example.test/team)",
		"CHESSTALK (CONTACT: dev@example.org)",
	}
	for _, ua := range valid {
		if err := ValidateUserAgent(ua); err != nil {
			t.Errorf("ValidateUserAgent(%q) = %v", ua, err)
		}
	}
	invalid := []string{
		"",
		"chesstalk/0.1",
		"chesstalk/0.1 (contact)",
		"chesstalk/0.1 (contact: @)",
		"chesstalk/0.1 (contact: https://)",
		"chesstalk/0.1 (contact: not-an-address)",
	}
	for _, ua := range invalid {
		if err := ValidateUserAgent(ua); err == nil {
			t.Errorf("ValidateUserAgent(%q) = nil, want error", ua)
		}
	}
}

func TestValidateUserAgentErrorMentionsContact(t *testing.T) {
	err := ValidateUserAgent("chesstalk/0.1")
	if err == nil || !strings.Contains(err.Error(), "contact") {
		t.Fatalf("error = %v, want contact error", err)
	}
	err = ValidateUserAgent("chesstalk/0.1 (contact: @)")
	if err == nil || !strings.Contains(err.Error(), "email or URL") {
		t.Fatalf("error = %v, want email/URL error", err)
	}
}
