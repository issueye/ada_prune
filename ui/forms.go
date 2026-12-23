package ui

import (
	"context"
	gui "github.com/egoist/mygo/ui"
)

// fieldWith renders a label, its hint and the control they describe as one
// group, so a control is never mistaken for the next field's. The hint stays
// out of the layout: an info icon by the label shows it as a tooltip.
func fieldWith(c *gui.Context, label, hint string, build func()) {
	gui.Column(c).Gap(spXS).Children(func() {
		gui.Row(c).Gap(spXS).AlignItems(gui.Center).Children(func() {
			gui.Text(c, label).FontSize(fsLabel).Bold()
			if hint != "" {
				hintIcon(c, label, hint)
			}
		})
		build()
	})
}

// secretField is a single-line field for secret-bearing text (an upstream
// key, a proxy URL with credentials): masked by default, revealed only by
// the explicit 显示 toggle beside it, and masked again by 隐藏. The toggle
// state lives with the caller so opening a form can reset it.
func secretField(c *gui.Context, value *string, show *bool, placeholder string) {
	gui.Row(c).FillWidth().Gap(spS).AlignItems(gui.Center).Children(func() {
		gui.Column(c).Grow(1).Children(func() {
			field := textField(c, value).FillWidth().Placeholder(placeholder)
			if !*show {
				field.Password()
			}
		})
		label := "显示"
		if *show {
			label = "隐藏"
		}
		if secondaryButton(c, label).FontSize(fsLabel).Clicked() {
			*show = !*show
		}
	})
}

// ctx returns a request context for UI-triggered actions.
func (s *uiState) ctx() context.Context { return context.Background() }
