// Package redact keeps credentials out of error messages.
package redact

import (
	"errors"
	"net/url"
)

// URL drops the request URL, which can carry an API key, from an HTTP client
// error.
func URL(err error) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		return ue.Err
	}
	return err
}
