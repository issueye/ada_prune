package ui

import (
	"fmt"
	"time"

	gui "github.com/egoist/mygo/ui"
	"github.com/learningdog1/ada_prune/internal/admin"
	"github.com/learningdog1/ada_prune/internal/store"
	components "github.com/oneo-me/onevra/source/components"
)

// credentialsPage lists upstream keys: one surface, one row per credential,
// and the selected one's identity under the list.
func (s *uiState) credentialsPage(c *gui.Context) {
	t := c.Theme()
	s.pageScroll(c, func() {
		s.errorLine(c)

		rows := s.credentials
		if len(rows) == 0 {
			surface(c, func() {
				panelHeader(c, "凭据", "上游密钥池与额度状态", nil)
				panelBody(c, func() {
					emptyPanel(c, iconCredentials(), "还没有凭据",
						"在供应商页添加上游密钥，或从 CLI 登录导入", func() {
							if iconButton(c, iconProviders(), "前往供应商页").Clicked() {
								s.navigate("/providers")
							}
						})
				})
			})
			return
		}

		active, exhausted, pinned, cooling := 0, 0, 0, 0
		for _, c0 := range rows {
			if !c0.Enabled || c0.Status == store.CredentialDisabled {
				continue
			}
			if c0.Status == store.CredentialExhausted {
				exhausted++
				continue
			}
			if cooldownRemaining(c0) > 0 {
				cooling++
				continue
			}
			active++
			if c0.Pinned {
				pinned++
			}
		}
		kpiStrip(c, []kpiCell{
			{Label: "凭据", Value: fmtInt(int64(len(rows))), Hint: "全部上游密钥"},
			{Label: "可用", Value: fmtInt(int64(active)), Hint: "参与轮换"},
			{Label: "冷却中", Value: fmtInt(int64(cooling)), Hint: "限速/网络错误后短暂跳过"},
			{Label: "额度耗尽", Value: fmtInt(int64(exhausted)), Hint: "等待重置"},
			{Label: "已固定", Value: fmtInt(int64(pinned)), Hint: "路由首选项"},
		})

		s.credTable.Selected = &s.credSel
		s.credTable.Key = func(i int) any {
			if i >= 0 && i < len(rows) {
				return rows[i].ID
			}
			return i
		}
		compact := false
		if w, _ := c.Size(); w < 1256 {
			// The full seven-column set needs ~944 DIPs of table; below
			// this width it would clip the fixed action column, so the
			// mask and the pin flag move out (both live in the detail
			// panel below).
			compact = true
		}
		surface(c, func() {
			panelHeader(c, "凭据", "按供应商分组的密钥池", func() {
				countBadge(c, fmt.Sprintf("%d", len(rows)))
			})
			cols := []gui.TableColumn{
				{Title: "名称", Width: 196},
				{Title: "供应商", Width: 184},
				{Title: "密钥", Width: 204},
				{Title: "状态", Width: 116},
				{Title: "固定", Width: 76},
				{Title: "最近使用"},
				{Title: "操作", Width: 80, Fixed: true, Align: gui.Center},
			}
			if compact {
				cols = []gui.TableColumn{
					{Title: "名称"},
					{Title: "供应商", Width: 148},
					{Title: "状态", Width: 108},
					{Title: "最近使用"},
					{Title: "操作", Width: 80, Fixed: true, Align: gui.Center},
				}
			}
			gui.Table(c, &s.credTable, cols, len(rows), func(row, col int) {
				if row < 0 || row >= len(rows) {
					return
				}
				entry := rows[row]
				selected := row == s.credSel
				primary, secondary := rowColors(c, selected)
				data := col
				if compact {
					data = []int{0, 1, 3, 5, 6}[col]
				}
				switch data {
				case 0:
					gui.Text(c, entry.Name).FontSize(fsBody).TextColor(primary).SingleLine()
				case 1:
					gui.Text(c, entry.ProviderName).FontSize(fsBody).TextColor(secondary).SingleLine()
				case 2:
					gui.Text(c, entry.SecretMask).FontSize(fsBody).Font(monoFamily).
						TextColor(secondary).SingleLine()
				case 3:
					credentialPill(c, entry, selected)
				case 4:
					if entry.Pinned {
						fg, bg := pillTone(c, selected, accentInk(t))
						pill(c, "已固定", fg, bg)
					} else {
						gui.Text(c, "—").FontSize(fsBody).TextColor(secondary)
					}
				case 5:
					last := "—"
					if entry.LastUsedAt != nil {
						last = relativeTime(*entry.LastUsedAt)
					}
					gui.Text(c, last).FontSize(fsMicro).TextColor(secondary).SingleLine()
				case 6:
					s.credentialRowActions(c, row, entry)
				}
			})
		})

		if s.credSel >= 0 && s.credSel < len(rows) {
			s.credentialDetail(c, rows[s.credSel])
		}
	})
}

// credentialRowActions is the dropdown of one credential row.
func (s *uiState) credentialRowActions(c *gui.Context, index int, entry store.Credential) {
	rowActions(c, func(m *components.Menu) {
		if m.Item("固定到路由首选项").Chosen() {
			s.pinCredential(index)
		}
		if entry.Status == store.CredentialExhausted {
			if m.Item("重置为可用").Chosen() {
				s.setCredentialStatus(index, store.CredentialActive)
			}
		} else if m.Item("停用").Chosen() {
			s.setCredentialStatus(index, store.CredentialDisabled)
		}
		m.Separator()
		if m.Item("删除").Chosen() {
			s.deleteCredential(index)
		}
	})
}

// credentialDetail is the selected credential's identity: what it belongs to,
// its mask, and the flags that decide whether it routes.
func (s *uiState) credentialDetail(c *gui.Context, entry store.Credential) {
	surface(c, func() {
		panelHeader(c, "凭据 · "+entry.Name, "", func() {
			credentialPill(c, entry, false)
		})
		panelBody(c, func() {
			s.infoRow(c, "供应商", entry.ProviderName)
			s.infoRow(c, "密钥", entry.SecretMask+"（明文只存在服务端）")
			if remaining := cooldownRemaining(entry); remaining > 0 {
				s.infoRow(c, "冷却", fmt.Sprintf("剩余 %s（期间路由优先其他凭据）", fmtCooldown(remaining)))
			}
			if entry.Priority != 0 {
				s.infoRow(c, "优先级", fmt.Sprintf("%d", entry.Priority))
			}
			if entry.ExpiresAt != nil {
				s.infoRow(c, "过期时间", formatTime(*entry.ExpiresAt))
			}
			if entry.Remark != "" {
				s.infoRow(c, "备注", entry.Remark)
			}
		})
	})
}

// credentialPill renders the routing state of a credential.
func credentialPill(c *gui.Context, entry store.Credential, selected bool) {
	t := c.Theme()
	tone, text := t.TextMuted, entry.Status
	if !entry.Enabled {
		text = "已停用"
	} else {
		switch entry.Status {
		case store.CredentialActive:
			if remaining := cooldownRemaining(entry); remaining > 0 {
				tone, text = t.Warning, "冷却 "+fmtCooldown(remaining)
			} else {
				tone, text = t.Success, "可用"
			}
		case store.CredentialExhausted:
			tone, text = t.Warning, "额度耗尽"
		case store.CredentialDisabled:
			text = "已停用"
		}
	}
	fg, bg := pillTone(c, selected, tone)
	pill(c, text, fg, bg)
}

// cooldownRemaining is how long a credential stays benched, 0 when it
// is not cooling. The page polls, so the reading ages by at most one
// poll interval.
func cooldownRemaining(entry store.Credential) time.Duration {
	if entry.CooldownUntil == nil {
		return 0
	}
	remaining := time.Until(time.UnixMilli(*entry.CooldownUntil))
	if remaining < 0 {
		return 0
	}
	return remaining
}

// fmtCooldown renders a cooldown remainder compactly: seconds under a
// minute, then minutes and seconds.
func fmtCooldown(d time.Duration) string {
	seconds := int((d + time.Second - 1) / time.Second)
	if seconds < 60 {
		return fmt.Sprintf("%ds", seconds)
	}
	return fmt.Sprintf("%dm%02ds", seconds/60, seconds%60)
}

// credentialCounts summarizes the pool for a caption.
func credentialCounts(rows []store.Credential) (active, exhausted int) {
	for _, c := range rows {
		if !c.Enabled {
			continue
		}
		if c.Status == store.CredentialExhausted {
			exhausted++
			continue
		}
		active++
	}
	return active, exhausted
}

// providerListNames lists every provider's name, for a select.
func providerListNames(providers []admin.ProviderView) []string {
	out := make([]string, 0, len(providers))
	for _, p := range providers {
		out = append(out, p.Name)
	}
	return out
}
