package security

import (
	"errors"
	"net/mail"
	"regexp"
	"strings"
)

var (
	slugRegex       = regexp.MustCompile(`^[a-z0-9][a-z0-9\-]{1,62}[a-z0-9]$`)
	identifierRegex = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_\-\.]{0,127}$`)
	hostRegex       = regexp.MustCompile(`^[a-zA-Z0-9\.\-\_]{1,253}$`)
)

// ValidateEmail verifies RFC 5322 email syntax and normalizes to lowercase.
func ValidateEmail(email string) (string, error) {
	email = strings.TrimSpace(strings.ToLower(email))
	if email == "" || len(email) > 254 {
		return "", errors.New("email must be between 1 and 254 characters")
	}
	addr, err := mail.ParseAddress(email)
	if err != nil || addr.Address != email {
		return "", errors.New("invalid email address format")
	}
	return email, nil
}

// ValidatePassword enforces minimum password strength.
func ValidatePassword(pw string) error {
	if len(pw) < 8 || len(pw) > 128 {
		return errors.New("password must be between 8 and 128 characters")
	}
	return nil
}

// ValidateSlug verifies URL-safe organization/project slugs.
func ValidateSlug(slug string) (string, error) {
	slug = strings.TrimSpace(strings.ToLower(slug))
	if !slugRegex.MatchString(slug) {
		return "", errors.New("slug must be 3-64 lowercase alphanumeric characters or hyphens")
	}
	return slug, nil
}

// ValidateIdentifier ensures cluster/node/stanza keys contain no SQL or shell metacharacters.
func ValidateIdentifier(id string) (string, error) {
	id = strings.TrimSpace(id)
	if !identifierRegex.MatchString(id) {
		return "", errors.New("identifier contains invalid characters")
	}
	return id, nil
}

// ValidateHost validates a database hostname or IP literal.
func ValidateHost(host string) (string, error) {
	host = strings.TrimSpace(host)
	if !hostRegex.MatchString(host) {
		return "", errors.New("invalid host format")
	}
	return host, nil
}

// ValidatePort verifies TCP port range.
func ValidatePort(port int) error {
	if port <= 0 || port > 65535 {
		return errors.New("port must be between 1 and 65535")
	}
	return nil
}
