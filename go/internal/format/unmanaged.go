package format

import (
	"maps"
	"slices"
	"strconv"

	"github.com/audichuang/agentbutler/go/internal/agents"
	"github.com/audichuang/agentbutler/go/internal/jsonc"
	"github.com/audichuang/agentbutler/go/internal/model"
	"github.com/audichuang/agentbutler/go/internal/serdeyaml"
)

// UnmanagedSourceFields reports whether a server's entry in original carries
// native fields that model.McpServer cannot copy. Transfer and update refuse on
// it.
func UnmanagedSourceFields(d *agents.Dialect, server model.McpServer, original string) (bool, error) {
	_, original = cutMark(d, original)
	only := []model.McpServer{server}
	clean, err := Serialize(d, only, "")
	if err != nil {
		return false, err
	}
	canonical, err := sourceDocument(d, clean)
	if err != nil {
		return false, err
	}
	want, ok := serverEntry(d, canonical, server.Name)
	if !ok {
		return false, invalid("cannot locate native MCP server")
	}
	raw, err := sourceDocument(d, original)
	if err != nil {
		return false, err
	}
	rewritten, err := rewrite(d, only, original)
	if err != nil {
		return false, err
	}
	preserved, err := sourceDocument(d, rewritten)
	if err != nil {
		return false, err
	}
	got, ok := serverEntry(d, raw, server.Name)
	if !ok {
		return false, invalid("cannot verify native MCP server fields")
	}
	kept, ok := serverEntry(d, preserved, server.Name)
	if !ok {
		return false, invalid("cannot verify native MCP server fields")
	}
	if !jsonc.Equal(kept, want) {
		return true, nil
	}
	return slices.ContainsFunc(got.Keys(), func(key string) bool {
		value, _ := got.Get(key)
		if known, ok := want.Get(key); ok {
			return hasUnrepresentedShape(value, known)
		}
		// What the Codex writer leaves out for an enabled server.
		if d.Format == agents.CodexTOML && key == "enabled" && value == true {
			return false
		}
		// A key the canonical entry does not spell carries nothing new when it
		// is empty, or was renamed on rewrite (Windsurf's "url" -> "serverUrl").
		switch x := value.(type) {
		case nil:
			return false
		case []any:
			return len(x) > 0
		case *jsonc.Object:
			return x.Len() > 0
		}
		_, stays := kept.Get(key)
		return stays || !slices.ContainsFunc(want.Keys(), func(k string) bool {
			v, _ := want.Get(k)
			return jsonc.Equal(v, value)
		})
	}), nil
}

func hasUnrepresentedShape(raw, canonical any) bool {
	switch x := raw.(type) {
	case *jsonc.Object:
		known, ok := canonical.(*jsonc.Object)
		return !ok || slices.ContainsFunc(x.Keys(), func(key string) bool {
			value, _ := x.Get(key)
			other, ok := known.Get(key)
			return !ok || hasUnrepresentedShape(value, other)
		})
	case []any:
		known, ok := canonical.([]any)
		if !ok || len(x) > len(known) {
			return true
		}
		for i, value := range x {
			if hasUnrepresentedShape(value, known[i]) {
				return true
			}
		}
	}
	return false
}

// serverEntry locates the named server directly under the dialect's server
// container instead of searching the whole document, so a server named after a
// nested map (env, headers, ...) or container key resolves to its own entry.
func serverEntry(d *agents.Dialect, document any, name string) (*jsonc.Object, bool) {
	container := jsonPath(d)
	switch d.Format {
	case agents.CodexTOML, agents.GrokTOML, agents.MistralTOML, agents.HermesYAML:
		container = []string{"mcp_servers"}
	}
	cur := document
	for _, k := range container {
		o, ok := cur.(*jsonc.Object)
		if !ok {
			return nil, false
		}
		cur, ok = o.Get(k)
		if !ok {
			return nil, false
		}
	}
	if d.Format == agents.MistralTOML {
		list, ok := cur.([]any)
		if !ok {
			return nil, false
		}
		for _, item := range list {
			if o, ok := item.(*jsonc.Object); ok {
				if n, _ := o.Get("name"); n == name {
					return o, true
				}
			}
		}
		return nil, false
	}
	o, ok := cur.(*jsonc.Object)
	if !ok {
		return nil, false
	}
	entry, ok := o.Get(name)
	if !ok {
		return nil, false
	}
	obj, ok := entry.(*jsonc.Object)
	return obj, ok
}

// sourceDocument reads a config of the dialect as plain JSON values.
func sourceDocument(d *agents.Dialect, content string) (any, error) {
	switch d.Format {
	case agents.CodexTOML, agents.GrokTOML, agents.MistralTOML:
		table, err := DecodeTOML(content)
		if err != nil {
			return nil, invalid("%v", err)
		}
		return tomlAsJSON(table), nil
	case agents.HermesYAML:
		node, err := serdeyaml.Parse(content)
		if err != nil {
			return nil, invalid("%v", err)
		}
		return yamlAsJSON(node)
	}
	document, err := jsonc.Parse(content)
	if err != nil {
		return nil, invalid("%v", err)
	}
	if document == nil {
		return nil, invalid("empty MCP document")
	}
	return document, nil
}

func tomlAsJSON(v any) any {
	switch x := v.(type) {
	case map[string]any:
		o := jsonc.NewObject()
		for _, k := range slices.Sorted(maps.Keys(x)) {
			o.Set(k, tomlAsJSON(x[k]))
		}
		return o
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = tomlAsJSON(e)
		}
		return out
	case int64:
		return jsonc.Number(strconv.FormatInt(x, 10))
	case float64:
		return jsonc.Number(jsonc.FormatFloat(x))
	case tomlDatetime:
		return jsonc.NewObject("$__toml_private_datetime", string(x))
	}
	return v
}

func yamlAsJSON(n *serdeyaml.Node) (any, error) {
	switch {
	case n == nil:
		return nil, nil
	case n.Custom != "":
		return nil, invalid("unsupported YAML tag %s", n.Custom)
	case n.Kind == serdeyaml.Mapping:
		o := jsonc.NewObject()
		for i := 0; i+1 < len(n.Content); i += 2 {
			value, err := yamlAsJSON(n.Content[i+1])
			if err != nil {
				return nil, err
			}
			o.Set(n.Content[i].Value, value)
		}
		return o, nil
	case n.Kind == serdeyaml.Sequence:
		out := make([]any, len(n.Content))
		for i, e := range n.Content {
			value, err := yamlAsJSON(e)
			if err != nil {
				return nil, err
			}
			out[i] = value
		}
		return out, nil
	case n.Tag == serdeyaml.Int || n.Tag == serdeyaml.Float:
		return jsonc.Number(n.Value), nil
	case n.Tag == serdeyaml.Bool:
		return n.Value == "true", nil
	case n.Tag == serdeyaml.Null:
		return nil, nil
	}
	return n.Value, nil
}
