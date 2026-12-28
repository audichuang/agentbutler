package format

// A TOML document with the place of every key and value in its source, so that
// keep_toml.go can edit one and leave the rest as it was read. Inline tables and
// arrays are edited here and written back as the Rust crate toml_edit does.

import (
	"errors"
	"math"
	"slices"
	"strconv"
	"strings"
)

// tomlDecor is the text around a key, value or table header; nil is the default,
// which depends on where it is printed.
type tomlDecor struct{ prefix, suffix *string }

type tomlEditKey struct {
	name      string
	repr      *string
	leaf, dot tomlDecor
	at        tomlSpan // the whole line, on the last key of a key = value line
}

// tomlSpan is where something stands in the source: [from, to), and lo is where
// the blanks and comments before it begin. A line or header includes its line
// break. to is 0 for what was not read from a source.
type tomlSpan struct{ lo, from, to int }

type tomlPair struct {
	key  tomlEditKey
	item any // *TOMLTable, *tomlTableList, *tomlEditValue
}

// TOMLTable is a [header], dotted or inline table.
type TOMLTable struct {
	pairs    []*tomlPair
	implicit bool // never written as a header of its own
	dotted   bool
	inline   bool
	decor    tomlDecor
	at       tomlSpan // the header line, or the inline table
	// Only inline tables:
	trailing      string
	trailingComma bool
}

type tomlTableList struct{ tables []*TOMLTable }

// tomlEditValue is a scalar, or an array if isArray.
type tomlEditValue struct {
	decor         tomlDecor
	at            tomlSpan
	repr          string
	scalar        any // string; nil for the other kinds
	isArray       bool
	elements      []any // *tomlEditValue or *TOMLTable
	trailing      string
	trailingComma bool
}

// TOMLDocument is a parsed file; Root is its top-level table.
type TOMLDocument struct {
	Root *TOMLTable
	keys []tomlKeyPlace
}

// tomlKeyPlace is one key as written, which may be a part of a dotted one: the
// full path it names and its [from, to) in the source.
type tomlKeyPlace struct {
	path     []string
	from, to int
}

func (t *TOMLTable) index(key string) int {
	return slices.IndexFunc(t.pairs, func(p *tomlPair) bool { return p.key.name == key })
}

func (t *TOMLTable) item(key string) any {
	if i := t.index(key); i >= 0 {
		return t.pairs[i].item
	}
	return nil
}

// Has reports whether key holds anything.
func (t *TOMLTable) Has(key string) bool { return t.index(key) >= 0 }

// IsEmpty reports whether the table has no keys.
func (t *TOMLTable) IsEmpty() bool { return len(t.pairs) == 0 }

// String is the value of key if it is a string.
func (t *TOMLTable) String(key string) (string, bool) {
	v, ok := t.item(key).(*tomlEditValue)
	if !ok {
		return "", false
	}
	s, ok := v.scalar.(string)
	return s, ok
}

// Remove drops key with the comments above it.
func (t *TOMLTable) Remove(key string) {
	if i := t.index(key); i >= 0 {
		t.pairs = slices.Delete(t.pairs, i, i+1)
	}
}

func parseTOMLDocument(content string) (doc *TOMLDocument, err error) {
	defer func() {
		if r := recover(); r != nil {
			e, ok := r.(tomlError)
			if !ok {
				panic(r)
			}
			err = errors.New(e.render(content))
		}
	}()
	check := &tomlParser{src: content, toks: lexTOML(content)}
	check.document()
	check.build()
	// The document is valid from here on.
	w := &tomlWalker{src: content, toks: check.toks}
	return w.document(), nil
}

type tomlWalker struct {
	src    string
	toks   []tomlToken
	i      int
	path   []string // of the table being read
	places []tomlKeyPlace
}

func (w *tomlWalker) text(from, to int) *string {
	s := w.src[from:to]
	return &s
}

func (w *tomlWalker) kind() tomlKind { return w.toks[w.i].kind }

func (w *tomlWalker) take() tomlToken {
	w.i++
	return w.toks[w.i-1]
}

// space skips blanks, and line breaks and comments if lines is set.
func (w *tomlWalker) space(lines bool) {
	for k := w.kind(); k == tkWhitespace || lines && (k == tkNewline || k == tkComment); k = w.kind() {
		w.i++
	}
}

// endLine skips the blanks and comment here and returns where the next line
// starts.
func (w *tomlWalker) endLine() int {
	for w.kind() == tkWhitespace || w.kind() == tkComment {
		w.i++
	}
	t := w.toks[w.i]
	next := t.start
	if t.kind == tkNewline {
		next = t.end
		w.i++
	}
	return next
}

// keys reads a dotted key, with the blanks around its dots, and adds it to path.
func (w *tomlWalker) keys() (keys []tomlEditKey, end int) {
	before := ""
	for {
		t := w.take()
		raw := w.src[t.start:t.end]
		empty := ""
		key := tomlEditKey{name: decodeTOMLKey(tomlKeySpan{t.kind, t.start, t.end}, raw), repr: &raw}
		prefix := before
		key.dot = tomlDecor{&prefix, &empty}
		keys = append(keys, key)
		w.path = append(slices.Clip(w.path), key.name)
		w.places = append(w.places, tomlKeyPlace{w.path, t.start, t.end})
		mark := w.i
		w.space(false)
		if w.kind() != tkDot {
			w.i = mark
			return keys, t.end
		}
		keys[len(keys)-1].dot.suffix = w.text(t.end, w.toks[w.i].start)
		dot := w.take()
		w.space(false)
		before = *w.text(dot.end, w.toks[w.i].start)
	}
}

func (w *tomlWalker) document() *TOMLDocument {
	root := &TOMLTable{}
	current, header, array := root, []tomlEditKey(nil), false
	finish := func() {
		if header == nil {
			return
		}
		parent := descendEdit(root, header[:len(header)-1], false)
		key := header[len(header)-1]
		if !array {
			parent.pairs = append(parent.pairs, &tomlPair{key, current})
			return
		}
		list, ok := parent.item(key.name).(*tomlTableList)
		if !ok {
			list = &tomlTableList{}
			parent.pairs = append(parent.pairs, &tomlPair{key, list})
		}
		list.tables = append(list.tables, current)
	}
	next := 0
	if strings.HasPrefix(w.src, "\ufeff") {
		next = 3
	}
	for {
		w.space(true)
		t := w.toks[w.i]
		switch t.kind {
		case tkEOF:
			finish()
			return &TOMLDocument{Root: root, keys: w.places}
		case tkLBracket:
			finish()
			w.i++
			if array = w.kind() == tkLBracket; array {
				w.i++
			}
			w.space(false)
			w.path = nil
			keys, _ := w.keys()
			w.space(false)
			w.take()
			if array {
				w.take()
			}
			table := &TOMLTable{}
			if !array {
				parent := descendEdit(root, keys[:len(keys)-1], false)
				name := keys[len(keys)-1].name
				if old, ok := parent.item(name).(*TOMLTable); ok {
					table = old
					parent.Remove(name)
				}
			}
			table.at = tomlSpan{lo: next, from: t.start}
			next = w.endLine()
			table.at.to = next
			table.implicit, table.dotted = false, false
			current, header = table, keys
		default:
			table := w.path
			keys, _ := w.keys()
			w.space(false)
			equals := w.take()
			w.space(false)
			value, _ := w.value(equals.end)
			w.path = table
			at := tomlSpan{lo: next, from: t.start}
			next = w.endLine()
			at.to = next
			keys[len(keys)-1].at = at
			parent := descendEdit(current, keys[:len(keys)-1], true)
			parent.pairs = append(parent.pairs, &tomlPair{keys[len(keys)-1], value})
		}
	}
}

func setSuffix(value any, suffix *string) {
	switch v := value.(type) {
	case *tomlEditValue:
		v.decor.suffix = suffix
	case *TOMLTable:
		v.decor.suffix = suffix
	}
}

func setPrefix(value any, prefix *string) {
	switch v := value.(type) {
	case *tomlEditValue:
		v.decor.prefix = prefix
	case *TOMLTable:
		v.decor.prefix = prefix
	}
}

// value reads one value; before is where its leading blanks start.
func (w *tomlWalker) value(before int) (value any, end int) {
	t := w.take()
	prefix := w.text(before, t.start)
	switch t.kind {
	case tkLBracket:
		list, to := w.array(t)
		list.at = tomlSpan{from: t.start, to: to}
		value, end = list, to
	case tkLCurly:
		table, to := w.inlineTable(t)
		table.at = tomlSpan{from: t.start, to: to}
		value, end = table, to
	default:
		end = t.end
		if t.kind == tkAtom || t.kind == tkDot {
			// As scalarNode: atoms, dots and the "date time" form.
			for {
				switch k := w.kind(); {
				case k == tkDot || k == tkAtom:
					end = w.take().end
					continue
				case k == tkWhitespace && w.toks[w.i+1].kind == tkAtom:
					w.i++
					end = w.take().end
					continue
				}
				break
			}
			t.kind = tkAtom
		}
		raw := w.src[t.start:end]
		v := &tomlEditValue{repr: raw, at: tomlSpan{from: t.start, to: end}}
		switch x := decodeTOMLScalar(t.kind, raw, t.start).(type) {
		case string:
			v.scalar = x
		case tomlInteger:
			if _, err := strconv.ParseInt(x.text, x.radix, 64); err != nil {
				failTOML("integer number overflowed", t.start, end)
			}
		case tomlFloatText:
			if f, err := strconv.ParseFloat(x.text, 64); err != nil && math.IsInf(f, 0) {
				failTOML("floating-point number overflowed", t.start, end)
			}
		}
		value = v
	}
	setPrefix(value, prefix)
	return value, end
}

func (w *tomlWalker) array(open tomlToken) (*tomlEditValue, int) {
	list := &tomlEditValue{isArray: true}
	after, valueEnd := open.end, -1 // valueEnd: a value waits for "," or "]"
	for {
		w.space(true)
		switch t := w.toks[w.i]; t.kind {
		case tkRBracket, tkComma:
			w.i++
			if valueEnd >= 0 {
				setSuffix(list.elements[len(list.elements)-1], w.text(valueEnd, t.start))
			}
			if t.kind == tkComma {
				after, valueEnd = t.end, -1
				continue
			}
			if valueEnd < 0 {
				list.trailing = *w.text(after, t.start)
				list.trailingComma = len(list.elements) > 0
			}
			return list, t.end
		default:
			value, end := w.value(after)
			list.elements = append(list.elements, value)
			valueEnd = end
		}
	}
}

func (w *tomlWalker) inlineTable(open tomlToken) (*TOMLTable, int) {
	table, path := &TOMLTable{inline: true}, w.path
	after, valueEnd := open.end, -1
	var last any
	for {
		w.space(true)
		switch t := w.toks[w.i]; t.kind {
		case tkRCurly, tkComma:
			w.i++
			if valueEnd >= 0 {
				setSuffix(last, w.text(valueEnd, t.start))
			}
			if t.kind == tkComma {
				after, valueEnd = t.end, -1
				continue
			}
			if valueEnd < 0 {
				table.trailing = *w.text(after, t.start)
				table.trailingComma = len(table.pairs) > 0
			}
			return table, t.end
		default:
			prefix := w.text(after, t.start)
			keys, end := w.keys()
			w.space(true)
			equals := w.take()
			keys[len(keys)-1].leaf = tomlDecor{prefix, w.text(end, equals.start)}
			w.space(true)
			last, valueEnd = w.value(equals.end)
			w.path = path
			parent := table
			for _, key := range keys[:len(keys)-1] {
				child, ok := parent.item(key.name).(*TOMLTable)
				if !ok {
					child = &TOMLTable{inline: true, implicit: true, dotted: true}
					parent.pairs = append(parent.pairs, &tomlPair{key, child})
				}
				parent = child
			}
			parent.pairs = append(parent.pairs, &tomlPair{keys[len(keys)-1], last})
		}
	}
}

// descendEdit walks path, creating the implicit tables it names.
func descendEdit(table *TOMLTable, path []tomlEditKey, dotted bool) *TOMLTable {
	for _, key := range path {
		switch child := table.item(key.name).(type) {
		case *tomlTableList:
			table = child.tables[len(child.tables)-1]
		case *TOMLTable:
			if dotted && child.implicit {
				child.dotted = true
			}
			table = child
		default:
			next := &TOMLTable{implicit: true, dotted: dotted}
			table.pairs = append(table.pairs, &tomlPair{key, next})
			table = next
		}
	}
	return table
}

// Writing.

type tomlLine struct {
	keys  []*tomlEditKey
	value any
}

// lines lists the key = value pairs written inside t, dotted keys included.
func (t *TOMLTable) lines(path []*tomlEditKey, out []tomlLine) []tomlLine {
	for _, p := range t.pairs {
		keys := append(slices.Clip(path), &p.key)
		switch x := p.item.(type) {
		case *TOMLTable:
			if x.dotted {
				out = x.lines(keys, out)
			} else if x.inline {
				out = append(out, tomlLine{keys, x})
			}
		case *tomlEditValue:
			out = append(out, tomlLine{keys, x})
		}
	}
	return out
}

func decorated(b *strings.Builder, text *string, fallback string) {
	if text == nil {
		b.WriteString(fallback)
		return
	}
	b.WriteString(*text)
}

func writeKeys(b *strings.Builder, keys []*tomlEditKey, leaf tomlDecor, before, after string) {
	for i, key := range keys {
		if i == 0 {
			decorated(b, leaf.prefix, before)
		} else {
			b.WriteByte('.')
			decorated(b, key.dot.prefix, "")
		}
		if key.repr != nil {
			b.WriteString(*key.repr)
		} else {
			b.WriteString(tomlKey(key.name))
		}
		if i == len(keys)-1 {
			decorated(b, leaf.suffix, after)
		} else {
			decorated(b, key.dot.suffix, "")
		}
	}
}

func writeValue(b *strings.Builder, value any, before, after string) {
	switch v := value.(type) {
	case *tomlEditValue:
		decorated(b, v.decor.prefix, before)
		if v.isArray {
			b.WriteByte('[')
			for i, element := range v.elements {
				if i == 0 {
					writeValue(b, element, "", "")
				} else {
					b.WriteByte(',')
					writeValue(b, element, " ", "")
				}
			}
			if v.trailingComma && len(v.elements) > 0 {
				b.WriteByte(',')
			}
			b.WriteString(v.trailing)
			b.WriteByte(']')
		} else {
			b.WriteString(v.repr)
		}
		decorated(b, v.decor.suffix, after)
	case *TOMLTable:
		decorated(b, v.decor.prefix, before)
		b.WriteByte('{')
		lines := v.lines(nil, nil)
		for i, line := range lines {
			if i > 0 {
				b.WriteByte(',')
			}
			writeKeys(b, line.keys, line.keys[len(line.keys)-1].leaf, " ", " ")
			b.WriteByte('=')
			end := ""
			if i == len(lines)-1 {
				end = " "
			}
			writeValue(b, line.value, " ", end)
		}
		if v.trailingComma && !v.IsEmpty() {
			b.WriteByte(',')
		}
		b.WriteString(v.trailing)
		b.WriteByte('}')
		decorated(b, v.decor.suffix, after)
	}
}
