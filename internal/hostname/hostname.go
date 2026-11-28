// Package hostname checks and matches DNS hostnames, such as the server names that clients send.
package hostname

import (
	"errors"
	"net/netip"
	"strings"
)

// Check returns why name is not a lowercase DNS hostname, or nil. IP addresses are not hostnames.
func Check(name string) error {
	if _, err := netip.ParseAddr(name); err == nil {
		return errors.New("is an IP address, not a hostname")
	}

	if strings.ToLower(name) != name {
		return errors.New("must be lowercase")
	}

	if name == "" || len(name) > 253 {
		return errors.New("must be 1 to 253 characters long")
	}

	for label := range strings.SplitSeq(name, ".") {
		if !validLabel(label) {
			return errors.New("is not a hostname")
		}
	}

	return nil
}

// CheckPattern returns why pattern is not a hostname or "*." followed by a hostname, or nil.
func CheckPattern(pattern string) error {
	return Check(strings.TrimPrefix(pattern, "*."))
}

// Match reports whether name matches one of patterns: an exact name, or "*.example.com" for every name below
// example.com. Without patterns, every name matches.
func Match(name string, patterns []string) bool {
	if len(patterns) == 0 {
		return true
	}

	for _, pattern := range patterns {
		suffix, isWildcard := strings.CutPrefix(pattern, "*")

		if isWildcard && strings.HasSuffix(name, suffix) {
			return true
		}

		if name == pattern {
			return true
		}
	}

	return false
}

// validLabel accepts a DNS label of 1 to 63 letters, digits and hyphens, not starting or ending with a hyphen.
func validLabel(label string) bool {
	if label == "" || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
		return false
	}

	for _, char := range label {
		isLetter := char >= 'a' && char <= 'z'
		isDigit := char >= '0' && char <= '9'

		if !isLetter && !isDigit && char != '-' {
			return false
		}
	}

	return true
}
