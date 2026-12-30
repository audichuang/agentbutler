package kit

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// How long things move, all easing out. DESIGN.md says what moves and what
// does not.
const (
	hoverTime  = 80 * time.Millisecond
	fastTime   = 120 * time.Millisecond
	baseTime   = 180 * time.Millisecond
	dialogTime = 200 * time.Millisecond
	toastTime  = 220 * time.Millisecond
	toastLeave = 150 * time.Millisecond
	leaveTime  = 100 * time.Millisecond
)

func lasting(d time.Duration) ui.Animation { return ui.Animation{Duration: d} }

// Made once and shared: to MyGo each new Transition is a new style, which its
// table keeps until a sweep.
var (
	// HoverMotion fades the color of what is under the pointer.
	HoverMotion = ui.Animate(&ui.Transition{Colors: true, Animation: lasting(hoverTime)})

	turnMotion   = ui.Animate(&ui.Transition{Pose: true, Animation: lasting(baseTime)})
	switchMotion = ui.Animate(&ui.Transition{Pose: true, Colors: true, Animation: lasting(baseTime)})

	giveBack = ui.Animate(&ui.Transition{Colors: true, Pose: true, Animation: lasting(fastTime)})
	atOnce   = ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: -1}})

	// popoverMotion grows from the trigger: MyGo sets the origin by the side
	// the panel ends up on.
	popoverMotion = s.Of(
		ui.Animate(&ui.Transition{Opacity: true, Pose: true, Animation: lasting(150 * time.Millisecond), ExitDuration: leaveTime}),
		s.Enter(s.Opacity(0), s.Scale(.97)), s.Exit(s.Opacity(0)),
	)

	// The backdrop of ui.DialogBase fades with its panel.
	dialogMotion = s.Of(
		ui.Animate(&ui.Transition{Opacity: true, Pose: true, Animation: lasting(dialogTime), ExitDuration: leaveTime}),
		s.Enter(s.Opacity(0), s.Scale(.97)), s.Exit(s.Opacity(0)),
	)
	// A panel about as large as the window only fades.
	sheetMotion = s.Of(
		ui.Animate(&ui.Transition{Opacity: true, Animation: lasting(150 * time.Millisecond), ExitDuration: leaveTime}),
		s.Enter(s.Opacity(0)), s.Exit(s.Opacity(0)),
	)

	// FoldMotion opens and closes the height of what a title folds. The element
	// must be made by the fold alone: one made again as its data changes would
	// open again.
	FoldMotion = s.Of(
		ui.Animate(&ui.Transition{Opacity: true, Animation: lasting(baseTime), ExitDuration: 140 * time.Millisecond}),
		s.Enter(s.Opacity(0), s.Collapse(true)), s.Exit(s.Opacity(0), s.Collapse(true)),
	)

	// MoveMotion glides a row of a ui.For to its new place.
	MoveMotion = ui.Animate(&ui.Transition{Position: true, Animation: lasting(baseTime)})

	// CheckMotion is a mark appearing where something was just done: a box
	// checked, a plugin installed. It plays nothing on what is made with its
	// surroundings.
	CheckMotion = s.Of(
		ui.Animate(&ui.Transition{Opacity: true, Pose: true, Animation: lasting(fastTime)}),
		s.Enter(s.Opacity(0), s.Scale(.8)),
	)
)

// pressed takes the scale of a press, and look, at once and gives them back over
// a moment. An element gets it once and no other s.Pressed: MyGo keeps what it
// makes of two for every element ever made, until a sweep.
func pressed(scale float32, look ...s.Attr) s.Attr {
	return s.Of(giveBack, s.Pressed(atOnce, s.Scale(scale), s.Of(look...)))
}

// Slide is the identity of one group of items among which the raised highlight
// slides: a new one for each group.
type Slide struct{ _ byte }

// Raise draws the highlight of item, one of the group's, while on: look, over the
// whole of item and under what it and the others hold. Call it first inside
// item's Children. A choice by the keyboard has it there at once.
func (g *Slide) Raise(item ui.Element, on func() bool, look ...s.Attr) {
	item.Style(s.ZIndex(func() int {
		if on() {
			return -1
		}
		return 0
	}))
	ui.Show(on, func() {
		d := baseTime
		if ui.Untrack(item.FocusVisible) {
			d = time.Millisecond // 0 is a spring, and with none the next slide has no start
		}
		ui.Box().Style(s.Position(s.Absolute), s.Insets(0)).Style(look...).
			Style(ui.Animate(&ui.Transition{Match: g, Position: true, Size: true, Animation: lasting(d)}))
	})
}

// raisedTab is the look of the chosen one of Tabs and ToggleGroup.
var raisedTab = s.Of(s.Radius(RadiusSm), s.Background(Segment), s.Shadow(ShadowSm))

// Chevron is the one arrow of what folds, size DIPs square: leading a title it
// turns from the right to down, at its end from down to up.
func Chevron(open func() bool, leading bool, size float32, color s.Color) ui.Element {
	icon, turn := "SelectChevron", float32(180)
	if leading {
		icon, turn = "ChevronRight", 90
	}
	return Icon(icon, size, color).Style(s.Rotate(func() float32 {
		if open() {
			return turn
		}
		return 0
	}), turnMotion)
}

// Pop grows what it is put on, and has it come back, once for each Play: a star
// just set. It is made with the view and outlives what it is on being made again.
type Pop struct{ size *ui.Animated }

func NewPop() Pop { return Pop{ui.NewAnimated(1, lasting(baseTime))} }

func (p Pop) On(el ui.Element) ui.Element { return el.Style(s.Scale(p.size.Get)) }

func (p Pop) Play() {
	p.size.Play([]ui.Keyframe{{Value: 1}, {At: baseTime / 2, Value: 1.1, Ease: ui.EaseOut}, {At: baseTime, Value: 1, Ease: ui.EaseOut}})
}

// busyIcon is an icon that turns while busy; what holds it stays still.
func busyIcon(icon string, size float32, color s.Color, busy func() bool) {
	ui.DynamicOn(busy, func(busy bool) {
		mark := Icon(icon, size, color)
		if busy {
			Spin(mark, time.Second)
		}
	})
}

// skeleton shows what body makes, named "Loading", once the wait is worth
// showing, all of it breathing together.
func skeleton(body func(bar func(w, h float32) ui.Element)) ui.Element {
	const wait, breath = 250 * time.Millisecond, 1400 * time.Millisecond
	late := ui.NewSignal(false)
	ui.OnCleanup(ui.Current().After(wait, func() { late.Set(true) }))
	el := ui.Column().Role(ui.RoleStatus).Label("Loading").Style(s.Align(s.Stretch))
	el.Children(func() {
		ui.Show(late.Get, func() {
			glow := ui.NewAnimated(.55, ui.Animation{NonMotion: true})
			glow.Play([]ui.Keyframe{{Value: .55}, {At: breath / 2, Value: .9, Ease: ui.EaseInOut}, {At: breath, Value: .55, Ease: ui.EaseInOut}},
				ui.KeyframeOptions{Repeat: ui.RepeatForever, NonMotion: true})
			ui.Column().Style(s.Align(s.Stretch), s.Opacity(glow.Get)).Children(func() {
				body(func(w, h float32) ui.Element {
					return ui.Box().Style(s.Width(w), s.Height(h), s.MaxWidth(s.Percent(100)), s.Radius(min(h/2, RadiusSm)), s.Background(Default), s.NoShrink(true))
				})
			})
		})
	})
	return el
}

// SkeletonRows stands in for a list of rows of two lines while it loads.
func SkeletonRows() ui.Element {
	return skeleton(func(bar func(w, h float32) ui.Element) {
		ui.Column().Style(s.PaddingX(Space3), s.Gap(Space1), s.Align(s.Stretch)).Children(func() {
			for i := range 8 {
				ui.Row().Style(s.Height(Row), s.PaddingX(Space2), s.Gap(Space3), s.Align(s.Center), s.NoShrink(true)).Children(func() {
					bar(Control, Control).Style(s.Radius(Control / 4))
					ui.Column().Style(s.Gap(Space2)).Children(func() {
						bar([]float32{120, 88, 144}[i%3], Space3)
						bar([]float32{176, 200, 152}[i%3], Space2)
					})
				})
			}
		})
	}).Style(s.Grow(1), s.Basis(s.Px(0)), s.Overflow(s.Clip))
}

// SkeletonDetail stands in for what a list's row opens while it loads: a tile,
// a name and a card.
func SkeletonDetail() ui.Element {
	return skeleton(func(bar func(w, h float32) ui.Element) {
		ui.Column().Style(s.Padding(Space6), s.Gap(Space6), s.Align(s.Stretch)).Children(func() {
			ui.Row().Style(s.Gap(Space4), s.Align(s.Center)).Children(func() {
				bar(48, 48).Style(s.Radius(RadiusPopover))
				ui.Column().Style(s.Gap(Space2)).Children(func() {
					bar(200, LineSm)
					bar(280, Space3)
				})
			})
			bar(0, 160).Style(s.Width(s.Fill), s.Radius(RadiusCard))
		})
	}).Style(s.Grow(1), s.Basis(s.Px(0)), s.Overflow(s.Clip))
}
