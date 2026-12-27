package cli

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/spf13/cobra"

	"github.com/audichuang/agentbutler/go/internal/git"
	"github.com/audichuang/agentbutler/go/internal/output"
	"github.com/audichuang/agentbutler/go/internal/selfupdate"
)

// Not in Rust, as audit.
func init() { scopePolicies["self-update"] = scopeFree }

func (a *app) selfUpdateCmd() *cobra.Command {
	var check bool
	cmd := &cobra.Command{
		Use:   "self-update",
		Short: "Replace this program with the newest release",
		Long: "Downloads the newest release from GitHub, checks it against the release's SHA256SUMS, starts it once and puts it in place of this program. " +
			"Whatever fails, this program stays as it is. Skills and settings are not touched.\n\n" +
			"A copy installed by Homebrew or with the desktop app is updated there: the command says how and changes nothing.",
		Args: cobra.NoArgs,
		RunE: a.run(func(c *Context, _ []string) error { return selfUpdate(c, check) }),
	}
	cmd.Flags().BoolVar(&check, "check", false, "Only say whether there is a newer release. Changes nothing")
	return cmd
}

const brewUpgrade = "brew update && brew upgrade audichuang/tap/agentbutler"

// managedBy is how a copy that does not update itself is updated.
var managedBy = map[string]string{
	selfupdate.Homebrew: "Homebrew installed it: " + brewUpgrade,
	selfupdate.Desktop:  "it comes with the desktop app and is updated with it: open the app, Settings, About",
}

// executable is a variable for the tests, whose own program is not agentbutler.
var executable = selfupdate.Executable

func selfUpdate(c *Context, check bool) error {
	if !selfupdate.Released(Version) {
		return fmt.Errorf("this is a build from source (%s); only a release updates itself", Version)
	}
	exe, err := executable()
	if err != nil {
		return err
	}
	c.app.noNews = true // it is what this command is about
	c.app.stopOnSignal()
	ctx := git.Life()
	ask, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	latest, err := selfupdate.Latest(ask)
	if err != nil {
		return fmt.Errorf("could not ask for the newest release; it can be downloaded in a browser from %s: %w", selfupdate.Releases, err)
	}
	result := struct {
		Current   string `json:"current"`
		Latest    string `json:"latest"`
		Available bool   `json:"update_available"`
		ManagedBy string `json:"managed_by"` // "" when it updates itself
		Updated   bool   `json:"updated"`
	}{Version, latest, selfupdate.Newer(latest, Version), selfupdate.Manager(exe), false}
	how := managedBy[result.ManagedBy]
	if result.Available && !check {
		if how != "" {
			return errors.New("version " + latest + " is out, but this copy does not update itself: " + how)
		}
		if err := selfupdate.Install(ctx, latest, exe); err != nil {
			return err
		}
		result.Updated = true
	}
	if c.JSON {
		return output.JSON(c.Stdout, result)
	}
	switch {
	case result.Updated:
		fmt.Fprintf(c.Stdout, "updated agentbutler %s to %s\n", Version, latest)
	case !result.Available:
		fmt.Fprintf(c.Stdout, "agentbutler %s is the newest release\n", Version)
	case how != "":
		fmt.Fprintf(c.Stdout, "version %s is out, this is %s; %s\n", latest, Version, how)
	default:
		fmt.Fprintf(c.Stdout, "version %s is out, this is %s; install it with `agentbutler self-update`\n", latest, Version)
	}
	return nil
}

// releaseHint is the line about a newer release. The desktop app tells its users
// itself.
func releaseHint() string {
	exe, err := executable()
	if err != nil {
		return ""
	}
	by := selfupdate.Manager(exe)
	if by == selfupdate.Desktop {
		return ""
	}
	latest := selfupdate.News(Version)
	if latest == "" {
		return ""
	}
	if by == selfupdate.Homebrew {
		return "version " + latest + " of agentbutler is out. Update: " + brewUpgrade
	}
	return hintLine("release", "name", latest)
}
