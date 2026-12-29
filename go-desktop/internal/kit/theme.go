// Package kit is the look shared by the ported screens: the theme's tokens in
// this file, the components in the others.
package kit

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The palette, light then dark: DESIGN.md says what each is for. It is neutral
// gray, and a hue means a status or a brand, never decoration.
var (
	Background = pair(gray(255), gray(15)) // the page
	Sidebar    = pair(gray(250), gray(10))
	Surface    = pair(gray(255), gray(20)) // cards
	Overlay    = pair(gray(255), gray(24)) // menus, dialogs, toasts

	// Fills on any of the above: a well, a control or what is chosen, hovered.
	SurfaceSecondary = pair(gray(247), gray(28))
	SurfaceTertiary  = pair(gray(242), gray(34))
	Default          = pair(gray(243), gray(35))
	DefaultHover     = pair(gray(235), gray(44))
	Segment          = pair(gray(255), gray(52)) // the chosen tab

	Foreground = pair(gray(38), gray(245))
	Muted      = pair(gray(103), gray(150))
	Border     = pair(gray(232), gray(40))
	Separator  = pair(gray(238), gray(34))
	Scrollbar  = pair(gray(212), gray(82))
	Focus      = pair(gray(115), gray(150))

	// The one strong color is the ink itself.
	Accent               = pair(gray(38), gray(245))
	AccentForeground     = pair(gray(255), gray(15))
	AccentSoftForeground = pair(gray(38), gray(245))
	DefaultForeground    = pair(gray(38), gray(245))

	Danger  = pair(s.RGB(220, 38, 38), s.RGB(239, 68, 68))
	Success = pair(s.RGB(16, 185, 129), s.RGB(16, 185, 129))
	Warning = pair(s.RGB(217, 119, 6), s.RGB(245, 158, 11))

	DangerForeground = pair(gray(255), gray(255))
	OnStatus         = pair(gray(15), gray(15)) // on solid success and warning

	// Text in a status color.
	DangerSoftForeground  = pair(s.RGB(185, 28, 28), s.RGB(248, 113, 113))
	SuccessSoftForeground = pair(s.RGB(4, 120, 87), s.RGB(52, 211, 153))
	WarningSoftForeground = pair(s.RGB(180, 83, 9), s.RGB(251, 191, 36))

	AccentHover  = hover(Accent, AccentForeground)
	DangerHover  = hover(Danger, DangerForeground)
	SuccessHover = hover(Success, OnStatus)
	WarningHover = hover(Warning, OnStatus)

	AccentSoft      = soft(Accent, .08, .12)
	AccentSoftHover = soft(Accent, .12, .16)
	DangerSoft      = soft(Danger, .08, .14)
	DangerSoftHover = soft(Danger, .13, .20)
	SuccessSoft     = soft(Success, .10, .12)
	WarningSoft     = soft(Warning, .10, .12)
	DefaultSoft     = soft(Default, .80, .80)

	FieldHover = pair(gray(252), gray(24))
)

// Backdrop dims the window behind a dialog.
var Backdrop = pair(s.RGBA(0, 0, 0, .32), s.RGBA(0, 0, 0, .6))

// edge is the hairline round everything raised. It is a shadow, so that it takes
// no room and shows in dark, where a drop shadow does not.
var edge = s.BoxShadow{Spread: 1, Color: pair(s.RGBA(0, 0, 0, .08), s.RGBA(255, 255, 255, .09))}

// OverlayShadow lifts popovers, menus, dialogs and toasts.
var OverlayShadow = []s.BoxShadow{
	{Y: 4, Blur: 10, Spread: -4, Color: pair(s.RGBA(0, 0, 0, .06), s.RGBA(0, 0, 0, .4))},
	{Y: 12, Blur: 28, Spread: -6, Color: pair(s.RGBA(0, 0, 0, .12), s.RGBA(0, 0, 0, .5))},
	edge,
}

// InvalidShadow is the 1px outline of a field with an error.
var InvalidShadow = []s.BoxShadow{{Spread: 1, Color: Danger}}

// hover is a tenth of the way to the foreground.
func hover(base, on s.Color) s.Color {
	l, d := sides(base)
	ol, od := sides(on)
	return pair(l.MixOklab(ol, .1), d.MixOklab(od, .1))
}

// sides returns a color's two themes. LightDark gives a plain color when
// they are the same, as the accent's are.
func sides(c s.Color) (light, dark s.Color) {
	if l, d, ok := c.Pair(); ok {
		return l, d
	}
	return c, c
}

// soft is color-mix(in oklab, c share%, transparent).
func soft(c s.Color, light, dark float32) s.Color {
	l, d := sides(c)
	return pair(l.Alpha(light), d.Alpha(dark))
}

// Corner radii in DIPs. What sits in a corner has the outer radius less the
// padding between them.
const (
	RadiusCheck   = 5  // the 16px check box
	RadiusSm      = 8  // small buttons, menu items, tabs inside their list
	Radius        = 10 // wells, notices
	RadiusField   = 10 // buttons, inputs, select triggers
	RadiusItem    = 10 // list rows, navigation, chips
	RadiusPopover = 12 // menus and popovers
	RadiusCard    = 16 // cards, dialogs
)

// Control is the height of an input, a select and a normal button in a row.
const Control = 32

// Tailwind's 4px spacing scale, for gaps, paddings and margins: Space1_5 is the
// 1.5 of gap-1.5.
const (
	Space0_5 = 2
	Space1   = 4
	Space1_5 = 6
	Space2   = 8
	Space2_5 = 10
	Space3   = 12
	Space3_5 = 14
	Space4   = 16
	Space5   = 20
	Space6   = 24
	Space10  = 40
	Space12  = 48
)

// Text sizes and their line heights (text-xs, text-sm, text-lg, text-xl).
const (
	TextXS, LineXS     = 12, 16
	TextSm, LineSm     = 14, 20
	TextBase, LineBase = 16, 24
	TextLg, LineLg     = 18, 28
	TextXl, LineXl     = 20, 28
)

// faded is HeroUI's look of what is disabled. An opacity of its own fades an
// element as one group, as CSS does; MyGo's own dimming fades each thing it
// draws, so that a button's color shows through its text.
var faded = s.Disabled(s.Opacity(.5))

// SurfaceShadow is the edge of a card or a control, just off the page.
var SurfaceShadow = []s.BoxShadow{{Y: 1, Blur: 2, Color: shade(.04)}, edge}

// FocusShadow is the ring around a focused field. The ring comes last: MyGo
// paints the last shadow on top, CSS the first.
var FocusShadow = append(SurfaceShadow[:len(SurfaceShadow):len(SurfaceShadow)], s.BoxShadow{Spread: 1.5, Color: Focus})

// ShadowSm is Tailwind's shadow-sm, the same in dark.
var ShadowSm = []s.BoxShadow{
	{Y: 1, Blur: 3, Color: s.RGBA(0, 0, 0, .1)},
	{Y: 1, Blur: 2, Spread: -1, Color: s.RGBA(0, 0, 0, .1)},
}

func shade(a float32) s.Color { return pair(s.RGBA(0, 0, 0, a), s.Transparent) }

func gray(v uint8) s.Color { return s.RGB(v, v, v) }

// pair is a token with an entry of its own in MyGo's table, even with one color
// for both themes, so that a contrast theme can replace it (recolor).
func pair(light, dark s.Color) s.Color {
	if light != dark {
		return s.LightDark(light, dark)
	}
	// LightDark gives back a plain color for equal sides: make the entry with a
	// stand-in no other has, then give it the color.
	standIns++
	c := s.LightDark(light, s.RGBA(standIns, 1, 2, 0))
	adaptive.Lock()
	defer adaptive.Unlock()
	adaptive.pairs[slot(c)] = [2]s.Color{light, dark}
	return c
}

var standIns uint8

// Themes gives MyGo's own drawing (tooltips, menus, carets, focus rings,
// scroll bars) the same colors. It goes on every window.
func Themes(c *ui.Context) {
	// The two Windows settings the web view of the Tauri build follows by
	// itself. Text size scales everything there, so it zooms here; a theme the
	// app sets gets neither from MyGo.
	ui.Watch(func() float32 { return c.Preferences().TextScale }, func(z, _ float32) { c.SetZoom(z) })
	theme := func(base *ui.Theme) *ui.Theme {
		t := *base
		side := func(col s.Color) s.Color { return base.Resolve(col) }
		t.Background = side(Background)
		t.Surface = side(Overlay)
		t.SurfaceHover = side(Default)
		t.Border = side(Border)
		t.Text = side(Foreground)
		t.TextMuted = side(Muted)
		t.Accent = side(Accent)
		t.AccentText = side(AccentForeground)
		t.Danger = side(Danger)
		t.Warning = side(Warning)
		t.Success = side(Success)
		t.Focus = side(Focus)
		t.Scrollbar = side(Scrollbar)
		t.FontSize = TextSm
		// HeroUI's ring is 2px, 2px outside the control; its disabled controls
		// are at half opacity, which is MyGo's own.
		t.FocusRingWidth, t.FocusRingOffset = 2, 2
		// Nearly every Tooltip of the app has delay={0}.
		t.TooltipDelay = -1
		return &t
	}
	ui.Watch(func() bool { return c.Preferences().HighContrast }, func(on, _ bool) {
		if on {
			recolor(systemContrast())
		} else {
			recolor(nil)
		}
		// MyGo's theme holds what the tokens show at the time.
		c.SetThemes(theme(ui.LightTheme()), theme(ui.DarkTheme()))
	})
	c.SetTooltipStyle(s.Of(
		s.Padding(Space1_5, Space2), s.Radius(RadiusSm), s.Background(Overlay), s.TextColor(Foreground),
		s.FontSize(TextXS), s.FixedLineHeight(LineXS), s.MaxWidth(320), s.BorderWidth(0), s.Shadow(OverlayShadow),
	))
}
