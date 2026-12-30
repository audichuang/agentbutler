package kit

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// TwoLineTip gives anchor a tooltip of a label over a fainter detail, centered
// above it.
func TwoLineTip(anchor ui.Element, label string, detail func() string) {
	ui.TooltipBase(anchor, func() string { return label + "\n" + detail() }, func(tip ui.Element) {
		tip.Style(
			s.Direction(s.Vertical), s.Gap(Space1), s.Padding(Space2), s.Radius(RadiusField), s.MaxWidth(320),
			s.Background(Overlay), s.Shadow(OverlayShadow), s.Align(s.Start),
		)
		Text(label, TextXS, LineXS, Foreground)
		ui.Text(detail).Style(s.FontSize(TextXS), s.FixedLineHeight(LineXS), s.TextColor(Foreground), s.Opacity(.7))
	})
	anchor.TooltipPlacement(ui.Placement{Side: ui.SideTop, Align: s.Center, Offset: 3})
}
