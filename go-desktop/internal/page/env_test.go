package page

import (
	"context"
	"testing"

	"github.com/audichuang/agentbutler/go-desktop/internal/api/query"
)

func TestClosedQueriesAreForgotten(t *testing.T) {
	e := &Env{Queries: query.New(nil)}
	defer e.Queries.Close()
	answer := func(context.Context) (int, error) { return 1, nil }
	kept := Open(e, query.Options[int]{Key: query.Key{"kept"}, Fetch: answer})
	for range 3 {
		Open(e, query.Options[int]{Key: query.Key{"passing"}, Fetch: answer}).Close()
	}
	if len(e.open) != 1 {
		t.Errorf("%d queries are held with one open", len(e.open))
	}
	kept.Close()
	if len(e.open) != 0 || e.Busy() {
		t.Errorf("%d queries are held with none open", len(e.open))
	}
}
