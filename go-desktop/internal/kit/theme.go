// Package kit is the look shared by the ported screens: the theme's tokens in
// this file, the components in the others.
package kit

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The palette, light then dark: DESIGN.md says what each is for. The grays are
// a little warm, to sit with the orange of the app's icon.
var (
	Sidebar    = pair(s.RGB(244, 242, 239), s.RGB(14, 13, 12)) // the window, under the panel
	Background = pair(gray(255), s.RGB(24, 23, 22))            // the panel holding the page
	Surface    = pair(gray(255), s.RGB(31, 30, 28))            // cards, controls
	Overlay    = pair(gray(255), s.RGB(37, 35, 33))            // menus, dialogs, toasts

	// Fills on any of the above: a well, a control or what is chosen, hovered.
	SurfaceSecondary = pair(s.RGB(249, 247, 245), s.RGB(33, 31, 29))
	SurfaceTertiary  = pair(s.RGB(244, 242, 239), s.RGB(41, 39, 36))
	Default          = pair(s.RGB(243, 240, 237), s.RGB(43, 41, 38))
	DefaultHover     = pair(s.RGB(235, 231, 227), s.RGB(53, 50, 47))
	Segment          = pair(gray(255), s.RGB(64, 60, 56)) // the chosen tab

	Foreground = pair(s.RGB(33, 29, 26), s.RGB(245, 243, 240))
	Muted      = pair(s.RGB(108, 101, 95), s.RGB(163, 156, 149))
	Border     = pair(s.RGB(234, 230, 226), s.RGB(47, 44, 41))
	Separator  = pair(s.RGB(240, 237, 233), s.RGB(41, 38, 36))
	Scrollbar  = pair(s.RGB(212, 206, 200), s.RGB(88, 83, 78))

	// The icon's orange, dark enough under white words and light enough under dark ones.
	Accent               = pair(s.RGB(200, 72, 10), s.RGB(255, 132, 61))
	AccentForeground     = pair(gray(255), s.RGB(35, 15, 4))
	AccentSoftForeground = pair(s.RGB(176, 60, 6), s.RGB(255, 160, 104))
	DefaultForeground    = pair(s.RGB(33, 29, 26), s.RGB(245, 243, 240))
	Focus                = pair(s.RGB(226, 104, 42), s.RGB(255, 132, 61))

	Danger  = pair(s.RGB(220, 38, 38), s.RGB(239, 68, 68))
	Success = pair(s.RGB(16, 185, 129), s.RGB(16, 185, 129))
	Warning = pair(s.RGB(202, 138, 4), s.RGB(250, 204, 21))

	DangerForeground = pair(gray(255), gray(255))
	OnStatus         = pair(gray(15), gray(15)) // on solid success and warning

	// Text in a status color.
	DangerSoftForeground  = pair(s.RGB(185, 28, 28), s.RGB(248, 113, 113))
	SuccessSoftForeground = pair(s.RGB(4, 120, 87), s.RGB(52, 211, 153))
	WarningSoftForeground = pair(s.RGB(146, 90, 6), s.RGB(250, 204, 21))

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

	FieldHover = pair(s.RGB(252, 251, 250), s.RGB(35, 33, 31))
)

// Hue is the color of one kind of thing wherever it shows: its glyph, and the
// tile behind that.
type Hue struct{ Ink, Soft s.Color }

func hue(light, dark s.Color) Hue {
	ink := pair(light, dark)
	return Hue{ink, soft(ink, .10, .16)}
}

var (
	HueSkill    = hue(s.RGB(200, 72, 10), s.RGB(255, 140, 74))
	HueMCP      = hue(s.RGB(37, 99, 235), s.RGB(110, 160, 255))
	HueSubAgent = hue(s.RGB(124, 58, 237), s.RGB(176, 140, 255))
	HuePlugin   = hue(s.RGB(4, 120, 87), s.RGB(62, 207, 155))
	HueCoverage = hue(s.RGB(14, 116, 144), s.RGB(74, 200, 226))
	HueMarket   = hue(s.RGB(190, 24, 93), s.RGB(250, 125, 175))
	HuePlain    = hue(s.RGB(108, 101, 95), s.RGB(163, 156, 149))

	hues = []*Hue{&HueSkill, &HueMCP, &HueSubAgent, &HuePlugin, &HueCoverage, &HueMarket, &HuePlain}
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
	RadiusField   = 10 // buttons, inputs, list rows, wells, notices
	RadiusPopover = 12 // menus and popovers
	RadiusCard    = 16 // cards, dialogs
)

// Control is the height of an input, a select and a normal button in a row.
const Control = 32

// Row is the height of a list row with a line under its name.
const Row = 52

// The spacing scale, for every gap, padding and margin.
const (
	Space1  = 4
	Space2  = 8
	Space3  = 12
	Space4  = 16
	Space6  = 24
	Space8  = 32
	Space12 = 48
)

// What lines up things of unequal size, computed and not chosen.
const (
	Nudge      = (LineSm - 16) / 2        // centers a 16px icon on the first line of text
	TrackInset = (Control - ButtonSm) / 2 // round the buttons of a segmented control
)

// Icon sizes besides the usual 16, and the tile a dialog or an empty state
// puts one in.
const (
	IconLg = 20
	Tile   = 40
)

// Text sizes and their line heights (text-xs, text-sm, text-base, text-xl).
const (
	TextXS, LineXS     = 12, 16
	TextSm, LineSm     = 14, 20
	TextBase, LineBase = 16, 24
	TextXl, LineXl     = 20, 28
	TextHero, LineHero = 24, 32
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
		s.Padding(Space1, Space2), s.Radius(RadiusSm), s.Background(Overlay), s.TextColor(Foreground),
		s.FontSize(TextXS), s.FixedLineHeight(LineXS), s.MaxWidth(320), s.BorderWidth(0), s.Shadow(OverlayShadow),
	))
}
