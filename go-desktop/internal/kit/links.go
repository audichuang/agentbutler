package kit

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Times of Links: each line leaves a little after the one before.
const (
	linkTime = 420 * time.Millisecond
	linkStep = 70 * time.Millisecond
)

// Links pictures one thing going to several agents: a tile with icon, joined by
// lines to a tile for each of marks, six at most. The lines are drawn once, from
// *began on, which the first painting sets: a picture made anew with the same
// began goes on where the last one was.
func Links(h Hue, icon string, marks []*ui.SVG, began *time.Time) ui.Element {
	const (
		width              = 360
		center, tile, mark = 64, 44, 24
		row                = 60
	)
	marks = marks[:min(6, len(marks))]
	height := max(center+Space2, float32((len(marks)+1)/2)*row)
	return ui.Box().Style(s.Width(width), s.Height(height), s.NoShrink(true)).AccessHidden(true).Draw(func(p *ui.Painter, r ui.Rect) {
		if began.IsZero() {
			*began = p.Now()
		}
		passed := p.Now().Sub(*began)
		if p.ReduceMotion() {
			passed = time.Hour
		}
		if passed < linkTime+time.Duration(len(marks))*linkStep {
			p.AnimationFrame()
		}
		square := func(cx, cy, size float32) ui.Rect { return ui.Rect{X: cx - size/2, Y: cy - size/2, W: size, H: size} }
		cx, cy, reach := r.X+r.W/2, r.Y+r.H/2, float32(width-tile)/2-Space1
		if len(marks) == 1 { // a pair, centered
			reach = 140
			cx += reach / 2
		}
		for i, svg := range marks {
			side, rows, at := float32(-1), (len(marks)+1)/2, i/2
			if i%2 == 1 {
				side, rows = 1, len(marks)/2
			}
			x, y := cx+side*reach, cy+(float32(at)-float32(rows-1)/2)*row
			from, to := cx+side*center/2, x-side*tile/2
			line := func() *ui.Path {
				return new(ui.Path).MoveTo(from, cy).CubeTo((from+to)/2, cy, (from+to)/2, y, to, y)
			}
			done := ui.EaseOut(min(1, max(0, float32(passed-time.Duration(i)*linkStep)/float32(linkTime))))
			p.StrokePath(line(), 1.5, Border)
			if done > 0 {
				p.StrokePath(line().Trim(0, done), 1.5, h.Ink)
			}
			box := square(x, y, tile)
			p.Fill(box, SurfaceSecondary, RadiusField)
			p.Border(box, Border, 1, RadiusField)
			p.Icon(svg, square(x, y, mark), Foreground.Alpha(.3+.7*done))
		}
		p.Fill(square(cx, cy, center), h.Soft, center/4)
		p.Icon(SVG(icon), square(cx, cy, center/2), h.Ink)
	})
}
