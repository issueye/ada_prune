package ui

import (
	"fmt"

	gui "github.com/egoist/mygo/ui"
)

// endpointsPage lists data-plane entry points: the built-in three on top, then
// the custom ones, each as a labelled row on one surface.
func (s *uiState) endpointsPage(c *gui.Context) {
	t := c.Theme()
	s.pageScroll(c, func() {
		s.errorLine(c)

		rows := s.endpoints
		builtin, custom := 0, 0
		for _, e := range rows {
			if e.Builtin {
				builtin++
			} else {
				custom++
			}
		}
		kpiStrip(c, []kpiCell{
			{Label: "入口", Value: fmtInt(int64(len(rows))), Hint: "内置与自定义"},
			{Label: "内置", Value: fmtInt(int64(builtin)), Hint: "始终可用，只读"},
			{Label: "自定义", Value: fmtInt(int64(custom)), Hint: "由管理 API 创建"},
		})

		surface(c, func() {
			panelHeader(c, "数据面入口", "客户端请求进来的路径与协议", func() {
				countBadge(c, fmt.Sprintf("%d", len(rows)))
			})
			if len(rows) == 0 {
				panelBody(c, func() {
					emptyPanel(c, iconEndpoints(), "没有端点", "内置的三条端点始终可用", nil)
				})
				return
			}
			gui.Column(c).FillWidth().Children(func() {
				for i, e := range rows {
					last := i == len(rows)-1
					row := dataRow(c, func() {
						gui.Text(c, e.Path).FontSize(fsBody).Font(monoFamily).
							Width(232).SingleLine().TextColor(t.Text)
						outlineTag(c, e.InboundProtocol, t.TextMuted)
						gui.Spacer(c)
						if e.AuthRequired {
							tag(c, "需鉴权", t.TextMuted, t.SurfaceHover)
						} else {
							tag(c, "匿名可调", t.Warning, washTone(t.Warning))
						}
						if e.Builtin {
							tag(c, "内置", accentInk(t), accentWash(t))
						} else {
							tag(c, "自定义", t.TextMuted, t.SurfaceHover)
						}
						statusPill(c, e.Enabled, "启用", "停用", false)
					})
					if last {
						row.BorderWidth(0)
					}
				}
			})
			panelFooter(c, "自定义端点当前通过管理 API 创建（见 docs/05 契约）。", nil)
		})
	})
}
