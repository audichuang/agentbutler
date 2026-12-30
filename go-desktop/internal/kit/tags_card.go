package kit

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// CardTagGroup is the TagGroup of any number of choices that a dialog lays on
// its card. A chosen tag is filled and, with mark, shows a check in space kept
// beforehand so toggling never rewraps the row.
func CardTagGroup(label string, options []Option, selected *ui.Signal[[]string], mark bool) ui.Element {
	g := ui.Row().Style(s.Wrap(true), s.Gap(Space2), s.Align(s.Center)).Role(ui.RoleList).Label(label).Multiselectable(true)
	g.Children(func() {
		prev, next := []ui.Key{ui.KeyLeft, ui.KeyUp}, []ui.Key{ui.KeyRight, ui.KeyDown}
		choices(options, selected, pickMany, prev, next, func(el ui.Element, on func() bool) {
			el.Style(
				s.PaddingX(Space2), s.PaddingY(Space1), s.Gap(Space2), s.Radius(RadiusField), s.Cursor(s.CursorPointer),
				s.MaxWidth(s.Percent(100)), s.MinWidth(s.Px(0)),
				s.Background(Default), s.When(on, s.Background(Accent)),
			)
		}, func(o Option, on func() bool) {
			Line(o.Label, TextXS, LineXS, Foreground).Style(
				s.FontWeight(s.Medium), s.Shrink(1), s.MinWidth(s.Px(0)),
				s.TextColor(func() s.Color {
					if on() {
						return AccentForeground
					}
					return Foreground
				}),
			).Tooltip(o.Label)
			if mark {
				PickMark(on)
			}
		})
	})
	return g
}

// PickMark ends a tag that can be chosen: a plus until it is, then a check in
// the same space, so that choosing never wraps the tags anew.
func PickMark(on func() bool) {
	ui.Box().Style(s.Width(Space3), s.Height(Space3), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
		ui.DynamicOn(on, func(chosen bool) {
			if chosen {
				Icon("Check", Space3, AccentForeground).Style(CheckMotion)
				return
			}
			Icon("Plus", Space3, Muted)
		})
	})
}
