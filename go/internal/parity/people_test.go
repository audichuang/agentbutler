package parity

import (
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"runtime"
	"strings"
	"testing"
)

// The one deliberate difference in what is printed, and only on Windows: a path
// in text for people is C:\…, or ~\… for a skill, where Rust prints what it was
// joined from (~/.claude/skills, C:\Users\x\.claude/skills, \\?\C:\…). forPeople
// rewrites the oracle's text to that form. A --json field that is a real path
// stays as it is, and so do files; everything else must still be equal.

// And on every system: this build's program is agentbutler, the oracle's aghub-cli.
// Only the oracle's text is rewritten, so a message of ours that kept the old name fails.
var oracleStore = regexp.MustCompile(`\.aghub([^a-zA-Z0-9_-]|$)`)
var oracleProgram = regexp.MustCompile(`\baghub-cli\b`)

func ownName(out string) string { return ownNameScope(out, "") }

func ownNameScope(out, scope string) string {
	out = oracleStore.ReplaceAllString(out, ".agentbutler$1")
	out = ownAdvice.Replace(oracleProgram.ReplaceAllString(out, "agentbutler"))
	if scope != "" {
		out = repairNoScope.ReplaceAllString(out, "`agentbutler "+scope+" repair ")
		out = notADirAdvice.ReplaceAllString(out, "$1. An agent whose file you moved gets the skill back with "+
			"`agentbutler "+scope+" -a <agent> source sync <source> --skill <name> --install-missing --yes` (or `agentbutler "+scope+" -a <agent> add skills --from <dir>`)")
	}
	out = untrack.ReplaceAllString(out, "`git -C $1 rm -r --cached $1$2$3`")
	out = consolidate.ReplaceAllString(out, "$1. An agent whose copy you moved gets the skill back with "+
		"`agentbutler <-g|-p> -a <agent> source sync <source> --skill <name> --install-missing --yes`")
	out = forkedAdvice.ReplaceAllString(out, "$1, or delete both copies for every agent (--all-agents).")
	out = strings.ReplaceAll(out, "repair a missing or dangling link with:", "repair a missing link with:")
	return inspectThose.ReplaceAllString(out, "$1 $2 -a$3 Sync leaves a slot alone that holds a link, a dangling one too, or a real directory: preview `agentbutler $2 repair <name>`, then add --yes.")
}

// Advice of the oracle's that does not work when it is followed, in this build's words.
var (
	ownAdvice = strings.NewReplacer(
		// Here a delete does not ask git: TestDeleteTakesWhatGitTracks.
		"skills root), a symlink from an agent outside the request still points at it, or git tracks the real directory in the shared slot "+
			"(untrack it first with `git rm -r --cached <path>`; `--all-agents` refuses it too, and so does a directory git cannot be asked about).",
		"skills root), or a symlink from an agent outside the request still points at it.",
		" A real directory in a shared slot that git tracks (or cannot be asked about) is also kept; untrack it first with "+
			"`git rm -r --cached <path>` (--all-agents refuses it too).", "",
		" (use `aghub update` to refresh content)", "",
		"run `agentbutler prune-lock` to clear", "get a skill back with `agentbutler <-g|-p> source sync <source> --skill <name> --install-missing --yes`, "+
			"or run `agentbutler prune-lock` to forget it; agents' links to it then stay, to be removed by hand",
		"`agentbutler source sync <source> --skill <name> --install-missing`", "`agentbutler <-g|-p> source sync <source> --skill <name> --install-missing --yes`",
		"`agentbutler source sync <owner/repo> -a <agent>` (or `agentbutler -a <agent> add skill --from <dir>`)", "`agentbutler <-g|-p> -a <agent> source sync <owner/repo> "+
			"--skill <name> --install-missing --yes` (or `agentbutler <-g|-p> -a <agent> add skill --from <dir>`)")
	untrack       = regexp.MustCompile("`git rm -r --cached ([^ `<]*[^ `</\\\\])([/\\\\]+[^ /\\\\`]+)([^`]*)`") // it works in its repository only; JSON doubles a backslash
	inspectThose  = regexp.MustCompile("(agentbutler) (\\S+) -a( <agent> source sync <source> [^\\n]*\\n\\(<source> [^\\n]*?) Foreign links and real-path conflicts are not repaired by sync — inspect those\\.")
	repairNoScope = regexp.MustCompile("`agentbutler repair ")
	notADirAdvice = regexp.MustCompile("(move [^`]*? aside yourself, then re-run `agentbutler (?:-g|-p) repair [^`]*`)")
	forkedAdvice  = regexp.MustCompile("(its content may exist nowhere else\\. Run `agentbutler (?:(?:-g|-p) )?repair [^`]*` first); deleting now could destroy content aghub cannot recover\\.") // repair refuses one that git tracks
	consolidate   = regexp.MustCompile("(move the copy you do not want aside and re-run `agentbutler (?:(?:-g|-p) )?repair [^`]*`)")
)

// printed is normalize for what a run printed or a route answered.
func (s *sandbox) printed(out string) string { return s.normalize(s.forPeople(out)) }

func (s *sandbox) forPeople(out string) string {
	if !s.oracle {
		return out
	}
	scope := "-g"
	if s.projectScope || s.Project != "" && (strings.Contains(out, s.Project) || strings.Contains(out, strings.ReplaceAll(s.Project, `\`, `\\`))) {
		scope = "-p"
	}
	prune := scope + " prune-lock"
	if s.bothScopes {
		prune = "prune-lock --all"
	}
	out = strings.ReplaceAll(ownNameScope(out, scope), "or run `agentbutler prune-lock` to forget", "or run `agentbutler "+prune+"` to forget")
	if runtime.GOOS == "windows" {
		return forPeople(out, s.Home, s.Root)
	}
	return out
}

// filePeople rewrites a file of oracle output, for the PowerShell checks
// (windows-shell.ps1, windows-console.ps1); args are the home and other roots.
const filePeople = "AGHUB_PARITY_FOR_PEOPLE"

func rewriteForPeople(file string, args []string) int {
	text, err := os.ReadFile(file)
	if err == nil {
		err = os.WriteFile(file, []byte(forPeople(ownName(string(text)), args[0], args[1:]...)), 0o644)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return 0
}

var (
	stringLiteral = regexp.MustCompile("\"(?:[^\"\\\\]|\\\\.)*\"(\\s*:)?")
	shownSkill    = regexp.MustCompile("~/[^'\"\x60\\n]*?SKILL\\.md")
	// A local source as typed, and a table cell that goes on with a path of more
	// than one line.
	loosePath = regexp.MustCompile("'local:[^']*'|^│ +│ +│ /[^│]*")
	canonical = regexp.MustCompile("(?m)^(canonical_path:?\\s+)(\\S.*)$")
)

// people rewrites text for one home and the pattern of its paths.
type people struct {
	home string
	path *regexp.Regexp
}

// forPeople is out as the Go build prints it. roots may hold spaces, which end
// any other path.
func forPeople(out, home string, roots ...string) string {
	var known []string
	for _, root := range append(roots, home) {
		for _, spelled := range []string{root, strings.ReplaceAll(root, "\\", "\\\\"), strings.ReplaceAll(root, "\\", "/")} {
			known = append(known, regexp.QuoteMeta(spelled))
		}
	}
	// A verbatim, drive or share path, its separators single or as quoted text
	// doubles them.
	p := people{home, regexp.MustCompile("(?:[?&]\\w+=)?(?:\\\\{2,4}\\?\\\\{1,2})?(?:" + strings.Join(known, "|") +
		"|(?:\\\\{2,4}\\?\\\\{1,2}|\\b[A-Za-z]:[\\\\/]|\\\\{2,4}[\\w.$-]+\\\\))[^\\s'\"\x60,()│]*")}
	return p.text(out)
}

func (p people) text(out string) string {
	if json.Valid([]byte(out)) {
		return p.json(out)
	}
	lines := strings.SplitAfter(out, "\n")
	for i, line := range lines {
		if strings.HasPrefix(line, "{") && json.Valid([]byte(line)) {
			lines[i] = p.json(line)
		} else {
			lines[i] = p.prose(line)
		}
	}
	return strings.Join(lines, "")
}

func (p people) prose(text string) string {
	text = canonical.ReplaceAllStringFunc(text, func(line string) string {
		m := canonical.FindStringSubmatch(line)
		return m[1] + p.shown(m[2])
	})
	text = shownSkill.ReplaceAllStringFunc(text, backslashes)
	text = loosePath.ReplaceAllStringFunc(text, backslashes)
	return p.path.ReplaceAllStringFunc(text, func(path string) string {
		if path[0] == '?' || path[0] == '&' { // in a URL
			return path
		}
		if strings.HasPrefix(path, "\\\\\\\\") || strings.Contains(path, ":\\\\") { // quoted, as {:?} writes it
			return strings.ReplaceAll(nativePath(strings.ReplaceAll(path, "\\\\", "\\")), "\\", "\\\\")
		}
		return nativePath(path)
	})
}

func backslashes(path string) string { return strings.ReplaceAll(path, "/", "\\") }

func nativePath(path string) string {
	if share, ok := strings.CutPrefix(path, "\\\\?\\UNC\\"); ok {
		path = "\\\\" + share
	}
	return backslashes(strings.TrimPrefix(path, "\\\\?\\"))
}

// shown is a skill's location: Rust shortens a home path, except the \\?\
// one it gets by following a link.
func (p people) shown(path string) string {
	native := nativePath(path)
	if native != path && strings.HasPrefix(path, "\\\\?\\") {
		if rest, ok := strings.CutPrefix(native, p.home+"\\"); ok {
			return "~\\" + rest
		}
	}
	return native
}

// json rewrites the strings of a JSON text and nothing between them.
func (p people) json(text string) string {
	key := ""
	return stringLiteral.ReplaceAllStringFunc(text, func(literal string) string {
		if strings.HasSuffix(literal, ":") {
			key = literal[1:strings.LastIndexByte(literal, '"')]
			return literal
		}
		var value string
		if json.Unmarshal([]byte(literal), &value) != nil {
			return literal
		}
		shown := value
		switch key {
		case "source_path", "canonical_path":
			if strings.HasSuffix(value, "SKILL.md") { // a sub-agent's is a real path
				shown = p.shown(value)
			}
		case "global_read", "global_write", "project_read", "project_write", "folder_path":
			shown = nativePath(value)
		case "error", "message", "reason", "fix", "detail", "warning":
			shown = p.prose(value)
		default:
			if at := p.path.FindStringIndex(value); at == nil || at[0] > 0 {
				shown = p.prose(value)
			}
		}
		if shown == value {
			return literal
		}
		var b strings.Builder
		e := json.NewEncoder(&b)
		e.SetEscapeHTML(false)
		_ = e.Encode(shown)
		return strings.TrimSuffix(b.String(), "\n")
	})
}

func TestForPeople(t *testing.T) {
	const home = "C:\\Users\\al"
	for in, want := range map[string]string{
		"at C:\\Users\\al\\.claude/skills\\x, see ~/x": "at C:\\Users\\al\\.claude\\skills\\x, see ~/x",
		"in \"\\\\\\\\?\\\\D:\\\\p\\\\.a/b\"":          "in \"D:\\\\p\\\\.a\\\\b\"",
		"see D:\\a b\\.x/y or {D:\\\\a b\\\\.x/y}":     "see D:\\a b\\.x\\y or {D:\\\\a b\\\\.x\\\\y}",
		"│ /abs │ a/b │":                               "│ /abs │ a/b │",
		"│    │   │ /z\\s │ a/b │":                     "│    │   │ \\z\\s │ a/b │",
		"'local:./a' or a/b":                           "'local:.\\a' or a/b",
		"no /a?root=D:/x/y&b=1":                        "no /a?root=D:/x/y&b=1",
		"https://h/a/b and -a/-b":                      "https://h/a/b and -a/-b",
		"source_path     ~/.claude/skills/a\\SKILL.md\ncanonical_path  \\\\?\\C:\\Users\\al\\.agentbutler\\a\\SKILL.md": "source_path     ~\\.claude\\skills\\a\\SKILL.md\ncanonical_path  ~\\.agentbutler\\a\\SKILL.md",
		"canonical_path  \\\\?\\C:\\Users\\alice\\SKILL.md":                                                             "canonical_path  C:\\Users\\alice\\SKILL.md",
		"{\"source_path\": \"~/.claude/skills\\\\a\\\\SKILL.md\"}":                                                      "{\"source_path\": \"~\\\\.claude\\\\skills\\\\a\\\\SKILL.md\"}",
		"{\"source_path\": \"C:\\\\x\\\\.claude/agents\\\\a.md\"}":                                                      "{\"source_path\": \"C:\\\\x\\\\.claude/agents\\\\a.md\"}",
		"{\"paths\": [\"\\\\\\\\?\\\\C:\\\\x/y\"], \"error\": \"no C:\\\\x/y\"}":                                        "{\"paths\": [\"\\\\\\\\?\\\\C:\\\\x/y\"], \"error\": \"no C:\\\\x\\\\y\"}",
	} {
		if got := forPeople(in, home, "D:\\a b"); got != want {
			t.Errorf("%s\n got %s\nwant %s", in, got, want)
		}
	}
}
