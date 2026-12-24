package ui

import (
	"fmt"
	"sort"

	gui "github.com/egoist/mygo/ui"
	"github.com/learningdog1/ada_prune/internal/store"
)

// usageShare is one slice of a share chart: a model or provider, its token
// volume in the window and that volume's share of the window total.
type usageShare struct {
	Label    string
	Tokens   int64
	Requests int64
	Cost     float64
	// Share is Tokens over the window's total tokens, 0–1. The merged
	// 其他 slice carries the same口径, so the shares sum to 1.
	Share float64
	// Other marks the merged tail slice, drawn muted.
	Other bool
}

// usageShareTopN is how many named slices a share card lists before the
// tail merges into 其他.
const usageShareTopN = 8

// usageShares ranks aggregated rows by total tokens (input+output) and cuts
// them to the top topN plus one merged 其他 slice. Rows with no tokens
// cannot take a share of a token chart and are dropped; an all-zero window
// yields no slices, which the card renders as its empty state. The label
// function names each row (model name, provider name), so the same ranking
// serves both cards.
func usageShares(rows []store.UsageRow, label func(store.UsageRow) string, topN int) []usageShare {
	var total int64
	slices := make([]usageShare, 0, len(rows))
	for _, row := range rows {
		tokens := row.InputTokens + row.OutputTokens
		if tokens <= 0 {
			continue
		}
		total += tokens
		slices = append(slices, usageShare{
			Label:    label(row),
			Tokens:   tokens,
			Requests: row.Requests,
			Cost:     row.Cost,
		})
	}
	if total <= 0 || len(slices) == 0 {
		return nil
	}
	sort.Slice(slices, func(i, j int) bool {
		if slices[i].Tokens != slices[j].Tokens {
			return slices[i].Tokens > slices[j].Tokens
		}
		if slices[i].Requests != slices[j].Requests {
			return slices[i].Requests > slices[j].Requests
		}
		return slices[i].Label < slices[j].Label
	})
	if topN > 0 && len(slices) > topN {
		other := usageShare{Label: "其他", Other: true}
		for _, slice := range slices[topN:] {
			other.Tokens += slice.Tokens
			other.Requests += slice.Requests
			other.Cost += slice.Cost
		}
		slices = append(slices[:topN], other)
	}
	for i := range slices {
		slices[i].Share = float64(slices[i].Tokens) / float64(total)
	}
	return slices
}

// formatShare renders a 0–1 share as a percentage with enough precision for
// small slices: 100% stays whole, a 0.4% slice does not read as zero.
func formatShare(share float64) string {
	switch {
	case share >= 0.9995:
		return "100%"
	case share >= 0.10:
		return fmt.Sprintf("%.0f%%", share*100)
	default:
		return fmt.Sprintf("%.1f%%", share*100)
	}
}

// providerShareLabel names a by-provider row. The aggregation carries only
// the provider id (the fetch fills ProviderName from the catalogue); a
// provider deleted since its usage was recorded keeps an honest fallback
// instead of a blank slice.
func providerShareLabel(row store.UsageRow) string {
	if name := usageLabel("provider", row); name != "" {
		return name
	}
	if row.ProviderID > 0 {
		return fmt.Sprintf("供应商 #%d", row.ProviderID)
	}
	return "未知供应商"
}

// usageShareCards lays the model and provider share cards side by side on a
// wide window and stacked at the 720 minimum, where two half cards would
// squeeze the labels and bars into each other.
func (s *uiState) usageShareCards(c *gui.Context) {
	t := c.Theme()
	modelCard := func() {
		s.usageShareCard(c, "模型用量占比", t.Accent,
			usageShares(s.usageByModel.Rows, func(row store.UsageRow) string {
				return usageLabel("model", row)
			}, usageShareTopN),
			"这个区间没有模型用量")
	}
	providerCard := func() {
		s.usageShareCard(c, "供应商用量占比", t.Warning,
			usageShares(s.usageByProvider.Rows, providerShareLabel, usageShareTopN),
			"这个区间没有供应商用量")
	}
	if s.twoColumn(c) {
		gui.Row(c).FillWidth().Gap(spM).AlignItems(gui.Stretch).Children(func() {
			gui.Column(c).Grow(1).Children(modelCard)
			gui.Column(c).Grow(1).Children(providerCard)
		})
		return
	}
	gui.Column(c).FillWidth().Gap(spM).Children(func() {
		modelCard()
		providerCard()
	})
}

// usageShareCard is one horizontal-bar share chart: label, bar scaled to
// the largest slice, token volume with its share, and the request count.
// The full reading (cost included) rides the row tooltip.
func (s *uiState) usageShareCard(c *gui.Context, title string, tone gui.Color, shares []usageShare, emptyText string) {
	t := c.Theme()
	surface(c, func() {
		panelHeader(c, title, usageRangeLabel(s.usageRange)+" · 按 Token 占比 Top 8", nil)
		panelBody(c, func() {
			if len(shares) == 0 {
				emptyState(c, emptyText, "发起调用后这里会按 Token 显示占比")
				return
			}
			maxTokens := shares[0].Tokens
			for _, share := range shares {
				if share.Tokens > maxTokens {
					maxTokens = share.Tokens
				}
			}
			gui.Column(c).FillWidth().Gap(2).Children(func() {
				for _, share := range shares {
					s.usageShareRow(c, t, tone, share, maxTokens)
				}
			})
		})
	})
}

// usageShareRow is one slice's line. The label truncates with a tooltip
// rather than pushing the bar out; the bar keeps a visible sliver for a
// tiny slice instead of vanishing.
func (s *uiState) usageShareRow(c *gui.Context, t *gui.Theme, tone gui.Color, share usageShare, maxTokens int64) {
	barTone := tone
	if share.Other {
		barTone = t.TextMuted.Alpha(0.55)
	}
	percentWidth := float32(0)
	if maxTokens > 0 {
		percentWidth = float32(share.Tokens) / float32(maxTokens) * 100
	}
	if percentWidth > 0 && percentWidth < 1.5 {
		percentWidth = 1.5
	}
	row := gui.Row(c).FillWidth().Height(22).Gap(spS).AlignItems(gui.Center)
	row.Children(func() {
		gui.Text(c, share.Label).FontSize(fsLabel).TextColor(textSecondary(t)).
			SingleLine().Width(148).Tooltip(share.Label)
		gui.Row(c).Grow(1).Height(10).Radius(5).Clip().
			Background(t.Text.Alpha(0.08)).Children(func() {
			gui.Box(c).Height(10).Radius(5).BasisPercent(percentWidth).
				Background(barTone)
		})
		gui.Text(c, fmtTokens(share.Tokens)+" · "+formatShare(share.Share)).
			FontSize(fsLabel).Font(monoFamily).TextColor(t.Text).
			Width(104).TextAlign(gui.End).SingleLine()
		gui.Text(c, fmtInt(share.Requests)+" 次").FontSize(fsMicro).
			Font(monoFamily).TextColor(t.TextMuted).
			Width(60).TextAlign(gui.End).SingleLine()
	})
	row.Tooltip(fmt.Sprintf("%s · Token %s · 请求 %s 次 · 费用 $%s · 占比 %s",
		share.Label, fmtInt(share.Tokens), fmtInt(share.Requests),
		fmtMoney(share.Cost), formatShare(share.Share)))
}
