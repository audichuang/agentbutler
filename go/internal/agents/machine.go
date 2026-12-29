package agents

import (
	"errors"
	"os"
	"os/exec"
)

// Available is whether the agent has left its directory here, and its program.
func (d *Descriptor) Available() (dir, cli bool) {
	if d.DataDir != nil {
		if path := d.DataDir(); path != "" {
			_, err := os.Stat(path)
			dir = err == nil
		}
	}
	// A relative PATH entry counts, as it does for the Rust `which` crate.
	_, err := exec.LookPath(d.CLIName)
	return dir, err == nil || errors.Is(err, exec.ErrDot)
}

// OnThisMachine reports that the agent is installed here, as far as can be told.
func (d *Descriptor) OnThisMachine() bool {
	dir, cli := d.Available()
	return dir || cli
}
