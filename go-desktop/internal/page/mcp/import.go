package mcp

// components/import-mcp-panel.tsx.

import (
	"bytes"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"math"
	"slices"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/audichuang/agentbutler/go-desktop/internal/api"
	"github.com/audichuang/agentbutler/go-desktop/internal/kit"
	"github.com/audichuang/agentbutler/go-desktop/internal/logic"
)

// parseImport reads the servers of text in its order, ready to send, or returns
// the key of why not.
func parseImport(text string) ([]api.CreateMcpRequest, string) {
	dup := jsontext.AllowDuplicateNames(true)
	raw := jsontext.Value(text)
	if !raw.IsValid(dup) {
		return nil, "invalidJson"
	}
	var top struct {
		McpServers jsontext.Value `json:"mcpServers"`
	}
	if json.Unmarshal(raw, &top, dup) != nil || top.McpServers.Kind() != '{' {
		return nil, "parseError"
	}
	// A map would lose their order.
	d := jsontext.NewDecoder(bytes.NewReader(top.McpServers), dup)
	if _, err := d.ReadToken(); err != nil {
		return nil, "parseError"
	}
	var servers []api.CreateMcpRequest
	for d.PeekKind() != '}' {
		token, err := d.ReadToken()
		if err != nil {
			return nil, "parseError"
		}
		name := token.String()
		var c logic.McpImportConfig
		if err := json.UnmarshalDecode(d, &c); err != nil {
			return nil, "parseError"
		}
		server, ok := importedServer(name, c)
		if !ok {
			return nil, "parseError"
		}
		// Of a name given twice the last one counts, as in JavaScript.
		if i := slices.IndexFunc(servers, func(s api.CreateMcpRequest) bool { return s.Name == name }); i >= 0 {
			servers[i] = server
		} else {
			servers = append(servers, server)
		}
	}
	if len(servers) == 0 {
		return nil, "parseError"
	}
	return servers, ""
}

func importedServer(name string, c logic.McpImportConfig) (server api.CreateMcpRequest, ok bool) {
	kind := logic.ImportedTransportType(c)
	if kind == "" {
		return server, false
	}
	var timeout *int64
	if c.Timeout != nil {
		if *c.Timeout != math.Trunc(*c.Timeout) {
			return server, false
		}
		n := int64(*c.Timeout)
		timeout = &n
	}
	t := api.TransportDto{Type: kind, Timeout: timeout}
	if kind == "stdio" {
		t.Command, t.Args, t.Env = c.Command, c.Args, c.Env
		if t.Args == nil {
			t.Args = []string{}
		}
	} else {
		t.URL, t.Headers = c.URL, c.Headers
	}
	return api.CreateMcpRequest{Name: name, Transport: t, Timeout: timeout}, true
}

func (v *view) importPanel() {
	t := v.e.T
	text := ui.NewSignal("")
	submitted, problem := ui.NewSignal(false), ui.NewSignal("")
	open, pending := ui.NewSignal(false), ui.NewSignal(false)
	agents := v.defaultAgents()
	refused := ui.NewSignal("")
	var parsed []api.CreateMcpRequest
	// made is what was created, so trying again must not create it again.
	made := map[[2]string]bool{}

	message := func() string {
		if submitted.Get() && strings.TrimSpace(text.Get()) == "" {
			return t.T("validationJsonRequired")
		}
		return problem.Get()
	}
	parse := func() {
		submitted.Set(true)
		problem.Set("")
		if strings.TrimSpace(text.Peek()) == "" {
			return
		}
		servers, key := parseImport(text.Peek())
		if key != "" {
			problem.Set(t.T(key)) //keys: invalidJson parseError
			return
		}
		parsed = servers
		clear(made)
		refused.Set("")
		open.Set(true)
	}
	confirm := func() {
		if pending.Peek() {
			return
		}
		chosen := agents.Peek()
		if len(chosen) == 0 {
			refused.Set(t.T("validationAgentsRequired"))
			return
		}
		refused.Set("")
		pending.Set(true)
		results := make([]api.AgentOpResultResponse, len(chosen))
		servers, client := parsed, v.e.API
		v.run(func(ctx context.Context) {
			// One at a time, so a refusal is put down to its agent.
			for i, agent := range chosen {
				results[i] = api.AgentOpResultResponse{Agent: agent, Ok: true}
				var refusals []string
				for _, server := range servers {
					if made[[2]string{agent, server.Name}] {
						continue
					}
					_, err := client.CreateMcp(ctx, agent, v.scope, server, v.root)
					switch {
					case err == nil:
						made[[2]string{agent, server.Name}] = true
					case len(servers) == 1:
						refusals = append(refusals, v.why(err))
					default:
						refusals = append(refusals, server.Name+": "+v.why(err))
					}
				}
				if len(refusals) > 0 {
					why := strings.Join(refusals, "; ")
					results[i].Ok, results[i].Error = false, &why
				}
			}
		}, func() {
			pending.Set(false)
			message, failed := v.failures(results)
			switch {
			case len(failed) == 0:
				open.Set(false)
				if v.panel.Peek().kind == "import" {
					v.done("")
				}
				return
			case len(failed) == len(results):
				why := make([]string, len(results))
				for i, r := range results {
					why[i] = *r.Error
				}
				message = strings.Join(slices.Compact(why), "; ")
			}
			agents.Set(failed)
			refused.Set(message)
		})
	}

	column(func() {
		kit.Card().Children(func() {
			title(t.T("importFromJson"))
			kit.Form(func() {
				kit.Field(t.T("jsonConfig"), kit.FieldOptions{Required: true, Error: message, Description: t.T("jsonConfigHelp")}, func() ui.Element {
					in := kit.TextArea(text, 3, true).Placeholder(t.T("jsonConfigPlaceholder"))
					in.Style(s.Height(300), s.Font("monospace"))
					in.OnChange(func() { problem.Set("") })
					return in.Element
				})
				ui.Row().Style(s.MarginTop(kit.Space2), s.Gap(kit.Space2), s.Justify(s.End)).Children(func() {
					kit.Button(kit.Secondary, kit.ButtonMd, "", t.T("cancel"), func() { v.done("") })
					kit.Button(kit.Primary, kit.ButtonMd, "", t.T("parseAndImport"), parse)
				})
			}, parse)
		})
	})

	kit.Modal(open, kit.ModalOptions{Title: t.T("confirmImport"), Close: t.T("menu.close")}, func() {
		padded(kit.Space4, func() {
			kit.DynamicOn(func() string {
				if len(agents.Get()) == 0 {
					return ""
				}
				return refused.Get()
			}, func(why string) {
				if why != "" {
					kit.Notice(kit.NoticeOptions{Status: kit.StatusDanger, Description: why})
				}
			})
			field := func(label string, values ...string) {
				ui.Column().Style(s.Gap(kit.Space1)).Children(func() {
					kit.Text(strings.ToUpper(label), kit.TextXS, kit.LineXS, kit.Muted).Style(s.LetterSpacing(0.3))
					for _, value := range values {
						kit.Text(value, kit.TextSm, kit.LineSm, kit.Foreground)
					}
				})
			}
			target := func(server api.CreateMcpRequest) (string, string) {
				if server.Transport.Type == "stdio" {
					return t.T("command"), server.Transport.Command
				}
				return "URL", server.Transport.URL
			}
			if len(parsed) == 1 {
				field(t.T("serverName"), parsed[0].Name)
				field(t.T("transportType"), parsed[0].Transport.Type)
				field(target(parsed[0]))
			} else {
				var lines []string
				for _, server := range parsed {
					_, at := target(server)
					lines = append(lines, server.Name+" ("+server.Transport.Type+"): "+at)
				}
				field(t.T("mcpServers")+" ("+strconv.Itoa(len(parsed))+")", lines...)
			}
			v.agentPicker(t.T("selectAgentsForMcp"), agents, func() string {
				if len(agents.Get()) == 0 {
					return refused.Get()
				}
				return ""
			})
		})
	}, func() {
		kit.Button(kit.Secondary, kit.ButtonMd, "", t.T("cancel"), func() { open.Set(false) })
		kit.DynamicOn(pending.Get, func(on bool) {
			label := t.T("confirm")
			if on {
				label = t.T("importing")
			}
			kit.Button(kit.Primary, kit.ButtonMd, "", label, confirm).Disabled(pending.Get)
		})
	})
}
