package kit

import (
	"sync"
	"time"
	"unicode"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/audichuang/agentbutler/go-desktop/internal/assets"
)

var icons sync.Map

// SVG returns an embedded icon by the name gen.mjs gave it.
func SVG(name string) *ui.SVG {
	if v, ok := icons.Load(name); ok {
		return v.(*ui.SVG)
	}
	b, err := assets.FS.ReadFile("icons/" + name + ".svg")
	if err != nil {
		panic(err) // embedded at build time
	}
	v := ui.MustParseSVG(b)
	icons.Store(name, v)
	return v
}

// Icon draws an icon size DIPs square.
func Icon(name string, size float32, color s.Color) ui.Element {
	return ui.Icon(SVG(name)).Style(s.Width(size), s.Height(size), s.TextColor(color), s.NoShrink(true))
}

// Monogram is a HueTile with the first letter of a name, which tells the rows of
// one kind apart.
func Monogram(h Hue, name string, size float32) ui.Element {
	first := ""
	for _, r := range name {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			first = string(unicode.ToUpper(r))
			break
		}
	}
	return hueTile(h, size, func() {
		if size > Control {
			Line(first, TextXl, LineXl, h.Ink).Style(s.FontWeight(s.Semibold)).AccessHidden(true)
		} else {
			Line(first, TextSm, LineSm, h.Ink).Style(s.FontWeight(s.Semibold)).AccessHidden(true)
		}
	})
}

// HueTile is an icon on a tile of its hue, 32 or 48 DIPs square.
func HueTile(h Hue, icon string, size float32) ui.Element {
	return hueTile(h, size, func() { Icon(icon, size/2, h.Ink) })
}

func hueTile(h Hue, size float32, body func()) ui.Element {
	tile := ui.Box().Style(
		s.Width(size), s.Height(size), s.Radius(size/4), s.Background(h.Soft), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center),
	)
	tile.Children(body)
	return tile
}

// Text is one size of the type scale.
func Text(text string, size, line float32, color s.Color) ui.Element {
	return ui.Text(text).Style(s.FontSize(size), s.FixedLineHeight(line), s.TextColor(color))
}

// Line is Text kept on one line, cut with an ellipsis.
func Line(text string, size, line float32, color s.Color) ui.Element {
	return Text(text, size, line, color).Style(s.SingleLine(true))
}

// Button variants of HeroUI.
type Variant int

const (
	Primary Variant = iota
	Secondary
	Ghost
	Tertiary
	Outline
	Destructive // HeroUI's "danger"
	DangerSoftButton
)

// Button heights: in a dense row, on a card, beside fields, and on a page of its own.
const (
	ButtonXS = 24
	ButtonSm = 28
	ButtonMd = Control
	ButtonLg = 36
)

// colors of a variant: background, hovered background and content.
func (v Variant) colors() (bg, hover, fg s.Color) {
	switch v {
	case Primary:
		return Accent, AccentHover, AccentForeground
	case Secondary:
		return Surface, SurfaceSecondary, Foreground
	case Tertiary:
		return Default, DefaultHover, DefaultForeground
	case Outline:
		return Surface, SurfaceSecondary, Foreground
	case Destructive:
		return Danger, DangerHover, DangerForeground
	case DangerSoftButton:
		return DangerSoft, DangerSoftHover, DangerSoftForeground
	}
	return s.Transparent, Default, DefaultForeground
}

// Button is a button holding an optional icon and a label. A
// nil click leaves it showing and doing nothing. Disabled on the result fades
// it.
func Button(v Variant, height float32, icon, label string, click func()) ui.Element {
	b := buttonShell(v, height).Label(label)
	if click != nil {
		b.OnClick(click)
	}
	if v == Primary {
		b.Style(primaryOff)
	}
	b.Children(func() { buttonContent(v, height, icon, label) })
	return b
}

// primaryOff is a primary button that cannot be pressed: grey, as half an
// orange reads as a lighter one that can. buttonContent greys what it holds.
var primaryOff = s.Disabled(s.Background(Default), s.Opacity(1))

// PendingButton is a Button that shows a spinner in place of its content and
// takes no presses while pending is true. Like React Aria's it keeps the
// focus, which a disabled element would lose.
func PendingButton(v Variant, height float32, icon, label string, pending func() bool, click func()) ui.Element {
	b := buttonShell(v, height).Label(label)
	b.AccessDisabled(pending).Style(s.When(pending, s.Opacity(.5)))
	if v == Primary {
		b.Style(s.When(func() bool { return !pending() }, primaryOff))
	}
	b.OnClick(func() {
		if !pending() && click != nil {
			click()
		}
	})
	b.Children(func() {
		ui.Show(pending, func() {
			_, _, fg := v.colors()
			SpinnerColor(16, fg)
		}, func() { buttonContent(v, height, icon, label) })
	})
	return b
}

// IconOnly is a square button of one icon, as wide as height, named by
// label.
func IconOnly(v Variant, height float32, icon, label string, click func()) ui.Element {
	_, _, fg := v.colors()
	b := buttonShellPressed(v, height, .95).Label(label).Style(s.Width(height), s.PaddingX(0))
	if click != nil {
		b.OnClick(click)
	}
	b.Children(func() { Icon(icon, 16, fg) })
	return b
}

func buttonShell(v Variant, height float32) ui.Element { return buttonShellPressed(v, height, .97) }

func buttonShellPressed(v Variant, height, scale float32) ui.Element {
	bg, hover, _ := v.colors()
	pad := float32(Space3)
	if height == ButtonXS {
		pad = Space2
	}
	b := ui.ButtonBase().Style(
		s.Height(height), s.PaddingX(pad), s.Gap(Space2), s.Radius(RadiusField), s.NoShrink(true),
		s.Background(bg), s.Hover(s.Background(hover)), pressed(scale, s.Background(hover)),
		s.Cursor(s.CursorPointer), faded,
	)
	if height == ButtonXS {
		b.Style(s.Gap(Space1), s.Radius(RadiusSm))
	}
	if v == Secondary || v == Outline {
		b.Style(s.Shadow(SurfaceShadow))
	}
	return b
}

func buttonContent(v Variant, height float32, icon, label string) {
	_, _, fg := v.colors()
	size, line, mark := float32(TextSm), float32(LineSm), float32(16)
	switch height {
	case ButtonXS:
		size, line, mark = TextXS, LineXS, 14
	}
	var off s.Attr
	if v == Primary {
		off = s.Disabled(s.TextColor(Muted))
	}
	if icon != "" {
		Icon(icon, mark, fg).Style(off)
	}
	Line(label, size, line, fg).Style(s.FontWeight(s.Medium), off)
}

// CloseButton is the 24px X of what closes.
func CloseButton(label string, click func()) ui.Element {
	b := ui.ButtonBase().Style(
		s.Width(Space6), s.Height(Space6), s.Radius(RadiusSm), s.NoShrink(true),
		s.Hover(s.Background(Default)), pressed(.95), s.Cursor(s.CursorPointer),
	).Label(label)
	if click != nil {
		b.OnClick(click)
	}
	b.Children(func() { Icon("Close", 16, Muted) })
	return b
}

// IconButton is a ghost button holding one icon, named and tipped by label.
func IconButton(icon string, mark, box float32, color s.Color, label string, click func()) ui.Element {
	b := iconShell(box, label)
	if click != nil {
		b.OnClick(click)
	}
	b.Children(func() { Icon(icon, mark, color) })
	return b
}

// IconButtonBusy is IconButton whose icon turns while busy, when it takes no
// presses. The button stays, and with it focus and tooltip.
func IconButtonBusy(icon string, mark, box float32, color s.Color, label string, busy func() bool, click func()) ui.Element {
	b := iconShell(box, label).AccessDisabled(busy).OnClick(func() {
		if !busy() {
			click()
		}
	})
	b.Children(func() { busyIcon(icon, mark, color, busy) })
	return b
}

// IconToggle is IconButton whose icon and label follow what it switches.
func IconToggle(icon func() string, mark, box float32, color s.Color, label func() string, click func()) ui.Element {
	b := iconShell(box, label).OnClick(click)
	b.Children(func() {
		ui.Icon(func() *ui.SVG { return SVG(icon()) }).Style(s.Width(mark), s.Height(mark), s.TextColor(color), s.NoShrink(true))
	})
	return b
}

func iconShell[L ui.StringValue](box float32, label L) ui.Element {
	return ui.ButtonBase().Style(
		s.Width(box), s.Height(box), s.Radius(RadiusSm), s.NoShrink(true),
		s.Hover(s.Background(Default)), pressed(.95), s.Cursor(s.CursorPointer), faded,
	).Label(label).Tooltip(label).TooltipPlacement(ui.Placement{Side: ui.SideTop, Offset: 3})
}

// Chip is HeroUI's small chip; background and foreground say the variant.
func Chip(bg s.Color, height float32) ui.Element {
	return ui.Row().Style(
		s.Height(height), s.PaddingX(Space2), s.Radius(RadiusField), s.Align(s.Center),
		s.Justify(s.Center), s.Gap(Space1), s.Background(bg), s.NoShrink(true),
	)
}

// TextChip is a chip holding just text.
func TextChip(bg s.Color, label string) ui.Element {
	c := Chip(bg, 20)
	c.Children(func() {
		Line(label, TextXS, LineSm, DefaultForeground).Style(s.FontWeight(s.Medium))
	})
	return c
}

// Spinner is HeroUI's turning arc, 16 (sm), 24 (md) or 32 (lg) DIPs.
func Spinner(size float32) ui.Element { return SpinnerColor(size, Accent) }

// SpinnerColor is a Spinner in the color of the text around it.
func SpinnerColor(size float32, color s.Color) ui.Element {
	el := Spin(ui.Box(), 750*time.Millisecond)
	el.Style(s.Width(size), s.Height(size), s.NoShrink(true))
	el.Label("Loading").Children(func() { Icon("Spinner", size, color) })
	return el
}

// Spin turns el one round every period for as long as it is drawn.
func Spin(el ui.Element, period time.Duration) ui.Element {
	spin := ui.Loop(period, ui.Linear)
	return el.Style(s.Rotate(func() float32 { return 360 * spin.Get() }))
}

// Centered fills its parent and centers what it holds in a column.
func Centered() ui.Element {
	return ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Gap(Space4))
}

// Section is a titled block of a card.
func Section(title string, body func()) {
	ui.Column().Style(s.Gap(Space3), s.Align(s.Stretch)).Children(func() {
		Text(title, TextSm, LineSm, Foreground).Role(ui.RoleHeading).Level(3).Style(s.FontWeight(s.Semibold))
		body()
	})
}

// Well is a filled row inside a card.
func Well() ui.Element {
	return ui.Row().Style(
		s.Align(s.Center), s.Gap(Space3), s.Padding(Space2, Space3), s.Radius(RadiusField), s.Background(SurfaceSecondary),
	)
}

// Accordion is a card that opens and closes under its title. An empty subtitle
// leaves the title alone.
func Accordion(title, subtitle string, open *ui.Signal[bool], body func()) {
	ui.Column().Style(
		s.Background(Surface), s.Radius(RadiusCard), s.Shadow(SurfaceShadow), s.NoShrink(true), s.Align(s.Stretch), s.Overflow(s.Clip),
	).Children(func() {
		head := ui.ButtonBase().Style(
			s.Padding(Space4), s.Gap(Space2), s.Align(s.Center), s.Justify(s.Start), s.Cursor(s.CursorPointer),
			s.Radius(RadiusCard),
			// Inside the title: the card clips what is outside it.
		).Label(title).FocusRingOffset(-2).OnClick(func() { open.Set(!open.Peek()) })
		head.Children(func() {
			ui.Column().Style(s.Grow(1), s.Align(s.Start)).Children(func() {
				Line(title, TextSm, LineSm, Foreground).Style(s.FontWeight(s.Medium))
				if subtitle != "" {
					Line(subtitle, TextXS, LineXS, Muted)
				}
			})
			Chevron(open.Get, false, 16, Muted)
		})
		ui.Show(open.Get, func() {
			ui.Column().Style(s.Padding(0, Space4, Space4, Space4), s.Align(s.Stretch), s.NoShrink(true), FoldMotion).Children(body)
		})
	})
}

// Select is HeroUI's select trigger, showing value and opening menu. It takes
// grow parts of the width its row leaves. An empty icon shows none.
func Select(icon, value, label string, grow float32, menu func(*ui.Menu)) {
	ui.ButtonBase().Style(
		s.Grow(grow), s.Basis(s.Px(0)), s.MinWidth(s.Px(0)), s.Height(Control),
		s.PaddingLeft(Space3), s.PaddingRight(Space2), s.Radius(RadiusField), s.Background(Surface),
		s.Shadow(SurfaceShadow), s.Hover(s.Background(FieldHover)),
		s.Align(s.Center), s.Justify(s.Start), s.Cursor(s.CursorPointer),
	).Label(label).Value(value).PopoverMenuButton(menu).Children(func() {
		if icon != "" {
			Icon(icon, 16, Muted).Style(s.MarginRight(Space2))
		}
		Line(value, TextSm, LineSm, Foreground).Style(s.Grow(1), s.Basis(s.Px(0)))
		Icon("SelectChevron", 16, Muted)
	})
}

// SearchField is HeroUI's search field, bound to query, with label as its name
// and its placeholder. It fills its row, and returns the group, which takes
// Disabled, and the input, which takes the rest: a name of its own, OnSubmit.
func SearchField(query *ui.Signal[string], label string) (ui.Element, *ui.TextInputElement) {
	return search(query, label, false)
}

// SearchFieldSecondary is the flat SearchField used on cards.
func SearchFieldSecondary(query *ui.Signal[string], label string) (ui.Element, *ui.TextInputElement) {
	return search(query, label, true)
}

func search(query *ui.Signal[string], label string, secondary bool) (ui.Element, *ui.TextInputElement) {
	field := ui.Row().Style(
		s.Grow(1), s.Basis(s.Px(0)), s.Height(Control), s.Align(s.Center), s.PaddingLeft(Space3), s.PaddingRight(Space1),
		s.Radius(RadiusField), s.Background(Surface), s.Shadow(SurfaceShadow),
		s.FocusWithin(s.Shadow(FocusShadow)), s.Overflow(s.Clip), faded,
	)
	if secondary {
		field.Style(s.Shadow(edge), s.FocusWithin(s.Shadow(FocusShadow)))
	}
	var in *ui.TextInputElement
	field.Children(func() {
		Icon("Search", 16, Muted)
		in = ui.TextInputBase(query).Search().Placeholder(label)
		in.Label(label).FocusRing(false).Style(
			s.Grow(1), s.Basis(s.Px(0)), s.PaddingX(Space2), s.Height(20), s.SingleLine(true),
			s.FontSize(TextSm), s.FixedLineHeight(LineSm), s.PlaceholderColor(Muted),
		)
		submits(in)
		// HeroUI's SearchField clears on Escape; an empty one leaves the key
		// to the dialog or popup around it.
		in.OnKey(func(k ui.KeyEvent) bool {
			if k.Key != ui.KeyEscape || k.Mods != 0 || query.Peek() == "" {
				return false
			}
			query.Set("")
			return true
		})
		ui.Show(func() bool { return query.Get() != "" }, func() {
			clear := ui.ButtonBase().Style(
				s.Width(20), s.Height(20), s.MarginRight(Space1), s.Radius(RadiusSm), s.NoShrink(true),
				s.Background(Default), s.Cursor(s.CursorPointer),
			).Label("Clear search").TabStop(false).OnClick(func() {
				query.Set("")
				in.Focus()
			})
			clear.Children(func() { Icon("Close", 12, Muted) })
		})
	})
	return field, in
}

// Alert is HeroUI's alert with one action below the text.
func Alert(text, action string, click func()) {
	ui.Row().Role(ui.RoleStatus).Style(
		s.Background(Surface), s.Radius(RadiusCard), s.Shadow(SurfaceShadow),
		s.Padding(Space3, Space4), s.Gap(Space4), s.Align(s.Start),
	).Children(func() {
		Icon("Info", 16, AccentSoftForeground).Style(s.MarginTop(Space1), s.AlignSelf(s.Start))
		ui.Column().Style(s.Gap(Space2), s.Align(s.Start)).Children(func() {
			Text(text, TextSm, LineSm, Muted)
			Button(Secondary, ButtonSm, "", action, click)
		})
	})
}
