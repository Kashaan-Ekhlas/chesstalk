// Package contact validates the contact information required in a polite
// upstream User-Agent. It is shared by configuration and the PubAPI client so
// both enforce the same rule.
package contact

import (
	"errors"
	"net/mail"
	"net/url"
	"regexp"
	"strings"
)

const example = "chesstalk/0.1 (contact: you@example.com)"

var (
	emailRE = regexp.MustCompile(`[A-Za-z0-9._%+\-]+@[A-Za-z0-9.\-]+\.[A-Za-z]{2,}`)
	urlRE   = regexp.MustCompile(`https?://[^\s)]+`)
)

// ValidateUserAgent requires a marker word "contact" and a syntactically valid
// email address or HTTP(S) URL with a host.
func ValidateUserAgent(ua string) error {
	ua = strings.TrimSpace(ua)
	if ua == "" {
		return errors.New("CHESSCOM_USER_AGENT is required and must include contact information")
	}
	if !strings.Contains(strings.ToLower(ua), "contact") {
		return errors.New("CHESSCOM_USER_AGENT must include contact information, e.g. '" + example + "'")
	}
	for _, candidate := range emailRE.FindAllString(ua, -1) {
		if addr, err := mail.ParseAddress(candidate); err == nil && strings.Contains(addr.Address, "@") {
			return nil
		}
	}
	for _, candidate := range urlRE.FindAllString(ua, -1) {
		u, err := url.Parse(candidate)
		if err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != "" {
			return nil
		}
	}
	return errors.New("CHESSCOM_USER_AGENT must include a real contact email or URL, not just the word 'contact'")
}
