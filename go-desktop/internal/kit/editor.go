package kit

import (
	"regexp"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Pair is one row of a KeyValueEditor, as an environment variable.
type Pair struct{ Key, Value string }

// KeyValues is what a KeyValueEditor edits.
type KeyValues struct {
	rows  *ui.Signal[[]*pairRow]
	spare *pairRow // the empty row shown while there are none
	ids   int
}

type pairRow struct {
	id         int
	key, value *ui.Signal[string]
}

// NewKeyValues returns an editor's value holding pairs.
func NewKeyValues(pairs ...Pair) *KeyValues {
	m := &KeyValues{rows: ui.NewSignalFunc[[]*pairRow](nil, nil)}
	m.Set(pairs...)
	return m
}

func (m *KeyValues) row(p Pair) *pairRow {
	m.ids++
	return &pairRow{id: m.ids, key: ui.NewSignal(p.Key), value: ui.NewSignal(p.Value)}
}

// Set replaces the pairs, as pasting a .env file does.
func (m *KeyValues) Set(pairs ...Pair) {
	rows := make([]*pairRow, len(pairs))
	for i, p := range pairs {
		rows[i] = m.row(p)
	}
	m.spare = m.row(Pair{})
	m.rows.Set(rows)
}

// Pairs returns the rows, empty ones included, as the React editor's value
// holds them.
func (m *KeyValues) Pairs() []Pair {
	var out []Pair
	for _, r := range m.rows.Get() {
		out = append(out, Pair{r.key.Get(), r.value.Get()})
	}
	return out
}

func (m *KeyValues) shown() []*pairRow {
	if rows := m.rows.Get(); len(rows) > 0 {
		return rows
	}
	return []*pairRow{m.spare}
}

// keep makes the spare row, once typed in or added after, the first of the
// pairs.
func (m *KeyValues) keep() {
	if len(m.rows.Peek()) == 0 {
		first := m.spare
		m.spare = m.row(Pair{})
		m.rows.Set([]*pairRow{first})
	}
}

// KeyValueOptions are the texts and the variant of a KeyValueEditor.
type KeyValueOptions struct {
	// Key and Value are the placeholders and the names of the inputs.
	Key, Value, Remove, Add string
	// Error shows under the editor while it returns one; may be nil.
	Error     func() string
	Secondary bool
}

// KeyValueEditor is components/key-pair-editor.tsx.
func KeyValueEditor(m *KeyValues, o KeyValueOptions) ui.Element {
	col := ui.Column().Style(s.Gap(Space2), s.Align(s.Stretch))
	col.Children(func() {
		ui.For(m.shown, func(r *pairRow) int { return r.id }, func(r *pairRow) {
			ui.Row().Style(s.Gap(Space2), s.Align(s.Start)).Children(func() {
				for _, cell := range []struct {
					value *ui.Signal[string]
					name  string
				}{{r.key, o.Key}, {r.value, o.Value}} {
					in := Input(cell.value, o.Secondary).Placeholder(cell.name)
					in.Label(cell.name).Style(s.Grow(1), s.Basis(s.Px(0)))
					in.OnChange(m.keep)
				}
				remove := IconOnly(Ghost, ButtonSm, "XMark", o.Remove, func() {
					var rows []*pairRow
					for _, other := range m.rows.Peek() {
						if other != r {
							rows = append(rows, other)
						}
					}
					m.rows.Set(rows)
				})
				remove.Style(s.MarginTop(Space1)).Disabled(func() bool { return len(m.rows.Get()) == 0 })
			})
		})
		Button(Secondary, ButtonSm, "Plus", o.Add, func() {
			// Adding while only the spare shows gives one row, as there.
			if len(m.rows.Peek()) == 0 {
				m.keep()
				return
			}
			m.rows.Set(append(append([]*pairRow{}, m.rows.Peek()...), m.row(Pair{})))
		}).Style(s.AlignSelf(s.Start))
		if o.Error != nil {
			ui.Show(func() bool { return o.Error() != "" }, func() {
				ui.Text(o.Error).Style(s.FontSize(TextXS), s.FixedLineHeight(LineXS), s.TextColor(Danger))
			})
		}
	})
	return col
}

var twoDigits = regexp.MustCompile("^[^0-9]*[0-9][0-9]")

// FloatingBar is the bar of actions on a multiple selection: a count and what
// body adds. It comes last in the column of the list, which gives way to it, so
// that it covers no row.
func FloatingBar(count func() string, body func()) {
	rise := s.Of(
		ui.Animate(&ui.Transition{Opacity: true, Pose: true, Animation: lasting(baseTime)}),
		s.Enter(s.Opacity(0), s.Y(Space3)), s.Exit(s.Opacity(0), s.Y(Space3)),
	)
	// The row only centers the bar and takes no pointer. It reaches well past
	// its parent on both sides, so that a column too narrow for the bar neither
	// squeezes it nor moves it off center, as React's does.
	const past = 512
	ui.Row().Style(s.Margin(Space2, -past, Space6), s.NoShrink(true), s.Justify(s.Center), rise).PassThrough(true).Children(func() {
		bar := ui.Row().Style(
			s.Padding(Space2, Space2, Space2, Space4), s.GapX(Space4), s.GapY(Space1), s.Align(s.Center), s.Radius(RadiusCard), s.Background(Overlay),
			// What is too long for one line goes on the next, inside the list.
			s.Shadow(OverlayShadow), s.Wrap(true), s.MaxWidth(320-2*Space2),
		).Role(ui.RoleToolbar)
		bar.Children(func() {
			ui.Row().Style(s.NoShrink(true)).Children(func() {
				ui.Text(count).Style(s.FontSize(TextSm), s.FixedLineHeight(LineSm), s.FontWeight(s.Medium), s.TextColor(Foreground), s.NoWrap(true), s.FontFeatures("tnum"))
				// The room of a second digit, so that the bar stays as the count grows.
				ui.Show(func() bool { return !twoDigits.MatchString(count()) }, func() { ui.Box().Style(s.Width(Space2)) })
			})
			ui.Row().Style(s.Gap(Space2), s.Wrap(true), s.NoShrink(true), s.MaxWidth(s.Percent(100))).Children(body)
		})
	})
}
