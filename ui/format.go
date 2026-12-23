package ui

import (
	"fmt"
	"net/url"
	"strconv"
	"strings"
)

// fmtInt renders an integer with thousands separators.
func fmtInt(v int64) string {
	negative := v < 0
	if negative {
		v = -v
	}
	raw := fmt.Sprintf("%d", v)
	out := make([]byte, 0, len(raw)+len(raw)/3)
	for i, digit := range []byte(raw) {
		if i > 0 && (len(raw)-i)%3 == 0 {
			out = append(out, ',')
		}
		out = append(out, digit)
	}
	if negative {
		return "-" + string(out)
	}
	return string(out)
}

// fmtMoney renders a cost with enough precision for small amounts.
func fmtMoney(v float64) string {
	if v == 0 {
		return "0"
	}
	if v < 0.01 {
		return fmt.Sprintf("%.4f", v)
	}
	return fmt.Sprintf("%.2f", v)
}

// fmtDuration renders a millisecond duration compactly.
func fmtDuration(ms int64) string {
	switch {
	case ms <= 0:
		return "-"
	case ms < 1000:
		return fmt.Sprintf("%dms", ms)
	case ms < 60_000:
		return fmt.Sprintf("%.1fs", float64(ms)/1000)
	default:
		return fmt.Sprintf("%dm%02ds", ms/60000, (ms%60000)/1000)
	}
}

// fmtTokensPerSecond renders a generation speed; zero means unmeasured
// (no output or no duration), shown as a dash rather than a fake rate.
func fmtTokensPerSecond(v float64) string {
	switch {
	case v <= 0:
		return "-"
	case v < 10:
		return fmt.Sprintf("%.1f", v)
	case v < 1000:
		return fmt.Sprintf("%.0f", v)
	default:
		// A batched flush can make the measured window milliseconds
		// wide; keep the column readable instead of printing five digits.
		return fmt.Sprintf("%.1fK", v/1000)
	}
}

// fmtTokens renders a token count compactly.
func fmtTokens(v int64) string {
	value, unit := fmtTokensParts(v)
	return value + unit
}

// fmtTokensParts splits a token count into numeral and unit, the way the KPI
// band renders 8.72 with a small M beside it.
func fmtTokensParts(v int64) (string, string) {
	switch {
	case v >= 1_000_000:
		return strconv.FormatFloat(float64(v)/1_000_000, 'f', 1, 64), "M"
	case v >= 1_000:
		return strconv.FormatFloat(float64(v)/1_000, 'f', 1, 64), "K"
	default:
		return strconv.FormatInt(v, 10), ""
	}
}

// fmtCompact renders a count the way the navigation rail shows it: exact under
// a thousand, one decimal of k or M above, never a comma.
func fmtCompact(v int64) string {
	switch {
	case v < 1000:
		return strconv.FormatInt(v, 10)
	case v < 1_000_000:
		return strconv.FormatFloat(float64(v)/1000, 'f', 1, 64) + "k"
	default:
		return strconv.FormatFloat(float64(v)/1_000_000, 'f', 1, 64) + "M"
	}
}

// mask renders a secret the way the store does, for display only.
func mask(secret string) string {
	runes := []rune(secret)
	switch {
	case len(runes) == 0:
		return ""
	case len(runes) <= 4:
		return "…"
	case len(runes) <= 14:
		return string(runes[:4]) + "…"
	default:
		return string(runes[:8]) + "…" + string(runes[len(runes)-4:])
	}
}

// redactProxyURL renders a proxy URL for display with any password in its
// userinfo replaced by ***: the detail panel may sit open on screen, and
// the credential half of user:pass@host is a secret like any other. A value
// that does not parse but still looks like it carries userinfo is hidden
// whole rather than shown raw.
func redactProxyURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		if strings.Contains(raw, "@") {
			return "已配置（凭据已隐藏）"
		}
		return raw
	}
	if u.User != nil {
		if _, hasPassword := u.User.Password(); hasPassword {
			u.User = url.UserPassword(u.User.Username(), "***")
		}
	}
	return u.String()
}
