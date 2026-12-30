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

// LinkNode is one outer tile of LinksSides. A zero Hue draws a neutral agent
// tile; a set Hue draws a tinted resource tile with its own line color.
type LinkNode struct {
	SVG *ui.SVG
	Hue Hue
}

// Links pictures one thing going to several agents: a tile with icon, joined by
// lines to a tile for each of marks, six at most. The lines are drawn once, from
// *began on, which the first painting sets: a picture made anew with the same
// began goes on where the last one was.
func Links(h Hue, icon string, marks []*ui.SVG, began *time.Time) ui.Element {
	marks = marks[:min(6, len(marks))]
	var left, right []LinkNode
	for i, svg := range marks {
		if i%2 == 0 {
			left = append(left, LinkNode{SVG: svg})
		} else {
			right = append(right, LinkNode{SVG: svg})
		}
	}
	return LinksSides(h, icon, left, right, began)
}

// LinksSides is Links with explicit tiles on the left and right of the center
// tile, up to three per side, using the same staggered line motion.
func LinksSides(h Hue, icon string, left, right []LinkNode, began *time.Time) ui.Element {
	const (
		width              = 360
		center, tile, mark = 64, 44, 24
		row                = 60
	)
	left = left[:min(3, len(left))]
	right = right[:min(3, len(right))]
	total := len(left) + len(right)
	height := max(center+Space2, float32(max(len(left), len(right)))*row)
	return ui.Box().Style(s.Width(width), s.Height(height), s.NoShrink(true)).AccessHidden(true).Draw(func(p *ui.Painter, r ui.Rect) {
		if began.IsZero() {
			*began = p.Now()
		}
		passed := p.Now().Sub(*began)
		if p.ReduceMotion() {
			passed = time.Hour
		}
		if passed < linkTime+time.Duration(total)*linkStep {
			p.AnimationFrame()
		}
		square := func(cx, cy, size float32) ui.Rect { return ui.Rect{X: cx - size/2, Y: cy - size/2, W: size, H: size} }
		cx, cy, reach := r.X+r.W/2, r.Y+r.H/2, float32(width-tile)/2-Space1
		if total == 1 { // a pair, centered
			reach = 140
			if len(left) == 1 {
				cx += reach / 2
			} else {
				cx -= reach / 2
			}
		}
		drawNode := func(order int, side float32, rows, at int, node LinkNode) {
			x, y := cx+side*reach, cy+(float32(at)-float32(rows-1)/2)*row
			from, to := cx+side*center/2, x-side*tile/2
			line := func() *ui.Path {
				return new(ui.Path).MoveTo(from, cy).CubeTo((from+to)/2, cy, (from+to)/2, y, to, y)
			}
			done := ui.EaseOut(min(1, max(0, float32(passed-time.Duration(order)*linkStep)/float32(linkTime))))
			p.StrokePath(line(), 1.5, Border)
			ink := h.Ink
			if node.Hue.Ink.IsSet() {
				ink = node.Hue.Ink
			}
			if done > 0 {
				p.StrokePath(line().Trim(0, done), 1.5, ink)
			}
			box := square(x, y, tile)
			if node.Hue.Soft.IsSet() {
				p.Fill(box, node.Hue.Soft, RadiusField)
				p.Icon(node.SVG, square(x, y, mark), node.Hue.Ink.Alpha(.3+.7*done))
			} else {
				p.Fill(box, SurfaceSecondary, RadiusField)
				p.Border(box, Border, 1, RadiusField)
				p.Icon(node.SVG, square(x, y, mark), Foreground.Alpha(.3+.7*done))
			}
		}
		order := 0
		for at := range max(len(left), len(right)) {
			if at < len(left) {
				drawNode(order, -1, len(left), at, left[at])
				order++
			}
			if at < len(right) {
				drawNode(order, 1, len(right), at, right[at])
				order++
			}
		}
		p.Fill(square(cx, cy, center), h.Soft, center/4)
		p.Icon(SVG(icon), square(cx, cy, center/2), h.Ink)
	})
}
