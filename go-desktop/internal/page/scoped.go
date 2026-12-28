package page

import "github.com/egoist/mygo/ui"

// Scoped is a copy of e for panels that another page shows: where they navigate
// stays theirs.
//
// Take it once the agents have loaded: it does not follow what e opens later.
func (e *Env) Scoped() *Env {
	c := *e
	c.Router, c.open = ui.NewRouter("/"), nil
	return &c
}
