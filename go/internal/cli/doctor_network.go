package cli

// `doctor --network`.

import (
	"fmt"

	"github.com/audichuang/agentbutler/go/internal/netcheck"
	"github.com/audichuang/agentbutler/go/internal/output"
)

func doctorNetwork(c *Context) error {
	c.app.stopOnSignal()
	report := netcheck.Diagnose(sourceToken)
	if c.JSON {
		return output.JSON(c.Stdout, report)
	}
	_, err := fmt.Fprintln(c.Stdout, report.Text())
	return err
}
