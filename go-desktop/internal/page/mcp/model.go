package mcp

import (
	"errors"
	"net/url"

	"github.com/audichuang/agentbutler/go-desktop/internal/api"
)

func deref(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

// why is reason in the user's language, where it has words for the failure.
func (v *view) why(err error) string { return v.e.Why(api.ErrorCode(err), reason(err)) }

// reason is what went wrong, without the URL a transport error carries.
func reason(err error) string {
	var u *url.Error
	if errors.As(err, &u) {
		return u.Err.Error()
	}
	return err.Error()
}
