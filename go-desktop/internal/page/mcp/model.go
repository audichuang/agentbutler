package mcp

import (
	"github.com/audichuang/agentbutler/go-desktop/internal/api"
	"github.com/audichuang/agentbutler/go-desktop/internal/page"
)

func deref(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

// why is reason in the user's language, where it has words for the failure.
func (v *view) why(err error) string { return v.e.Why(api.ErrorCode(err), page.Reason(err)) }
