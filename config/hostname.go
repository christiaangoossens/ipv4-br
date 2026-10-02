package config

import (
	"errors"
	"strings"
)

// checkHostnamePattern accepts a hostname, or "*." followed by a hostname.
func checkHostnamePattern(pattern string) error {
	return checkHostname(strings.TrimPrefix(pattern, "*."))
}

// checkHostname accepts lowercase DNS names: labels of letters, digits and inner hyphens.
func checkHostname(hostname string) error {
	if strings.ToLower(hostname) != hostname {
		return errors.New("must be lowercase")
	}

	if hostname == "" || len(hostname) > 253 {
		return errors.New("must be 1 to 253 characters long")
	}

	for label := range strings.SplitSeq(hostname, ".") {
		if !validLabel(label) {
			return errors.New("is not a hostname")
		}
	}

	return nil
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
