package privacy

import (
	"net"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

// match is one detected value: the span to replace, its kind, and how to
// build its placeholder from a salted hash. The span may be narrower than
// the pattern that found it (an assignment's value, a path's username), so
// surrounding structure survives redaction.
type match struct {
	kind        Kind
	start, end  int
	value       string
	priority    int
	placeholder func(hash string) string
	// noCount marks a continuation span of one logical hit (the second
	// and later segments of a path), so audit counts stay per hit, not
	// per span.
	noCount bool
}

// detect finds every enabled-kind hit in text, resolving overlaps by
// priority (a secret assignment beats the token inside it, a card number
// beats the phone-shaped substring of it).
func detect(text string, policy Policy) []match {
	var all []match
	add := func(kind Kind, found []match) {
		if policy.kindOn(kind) {
			all = append(all, found...)
		}
	}
	add(KindCommonSec, detectSecrets(text))
	add(KindEmail, detectEmails(text))
	add(KindCNIDCard, detectCNIDs(text))
	add(KindPaymentCard, detectCards(text))
	add(KindLocalPath, detectPaths(text))
	add(KindPhone, detectPhones(text))
	add(KindIPAddress, detectIPs(text))

	sort.Slice(all, func(i, j int) bool {
		if all[i].start != all[j].start {
			return all[i].start < all[j].start
		}
		if all[i].priority != all[j].priority {
			return all[i].priority > all[j].priority
		}
		return all[i].end > all[j].end
	})
	out := all[:0]
	lastEnd := -1
	for _, m := range all {
		if m.start < lastEnd {
			continue
		}
		out = append(out, m)
		lastEnd = m.end
	}
	return out
}

// numericSuffix derives n decimal digits from a hex hash. It reads from
// the tail so a longer hash (the collision path) yields different digits.
func numericSuffix(hash string, n int) string {
	digits := make([]byte, 0, len(hash))
	for i := 0; i < len(hash); i++ {
		c := hash[i]
		switch {
		case c >= '0' && c <= '9':
			digits = append(digits, c)
		case c >= 'a' && c <= 'f':
			digits = append(digits, '0'+(c-'a')%10)
		default:
			digits = append(digits, '0')
		}
	}
	if len(digits) >= n {
		return string(digits[len(digits)-n:])
	}
	return strings.Repeat("0", n-len(digits)) + string(digits)
}

func isDigit(b byte) bool { return b >= '0' && b <= '9' }

// digitBoundary reports whether the span is not glued to more digits, so a
// phone number inside a longer digit string is not a phone number.
func digitBoundary(text string, start, end int) bool {
	if start > 0 && isDigit(text[start-1]) {
		return false
	}
	if end < len(text) && isDigit(text[end]) {
		return false
	}
	return true
}

// ---- common_secret ----

var (
	rePrivateKey = regexp.MustCompile(`-----BEGIN (?:RSA |EC |OPENSSH |PGP )?PRIVATE KEY-----[\s\S]*?-----END (?:RSA |EC |OPENSSH |PGP )?PRIVATE KEY-----`)
	reAssignment = regexp.MustCompile("(?i)\\b(api[_-]?key|secret|password|passwd|access[_-]?token|auth[_-]?token)\\b(\\s*[:=]\\s*)([\"']?)([^\\s\"',;\\])}]{4,})")
	reBearer     = regexp.MustCompile(`(?i)\bBearer\s+([A-Za-z0-9._~+/=-]{16,})`)
	reSK         = regexp.MustCompile(`\bsk-(ant-|proj-)?[A-Za-z0-9_-]{16,}`)
	reAKIA       = regexp.MustCompile(`\bAKIA[0-9A-Z]{16}\b`)
	reGitHub     = regexp.MustCompile(`\b(?:ghp_[A-Za-z0-9]{20,}|github_pat_[A-Za-z0-9_]{20,})`)
	reSlack      = regexp.MustCompile(`\bxox[baprs]-[A-Za-z0-9-]{10,}`)
)

// placeholderValue reports whether a value is already a redaction
// placeholder or an obvious non-secret, so re-scanning redacted text (or
// documentation examples) stays quiet.
func placeholderValue(v string) bool {
	lower := strings.ToLower(v)
	switch {
	case strings.HasPrefix(lower, "redacted-"), strings.Contains(lower, "-redacted-"),
		strings.HasPrefix(lower, "ghp_redacted"), strings.HasPrefix(lower, "github_pat_redacted"),
		strings.HasPrefix(lower, "xox") && strings.Contains(lower, "-redacted-"),
		strings.HasPrefix(v, "AKIAREDACTED"):
		return true
	case strings.HasPrefix(lower, "your-"), strings.HasPrefix(lower, "your_"),
		strings.Contains(lower, "example"), strings.Contains(lower, "changeme"),
		strings.HasPrefix(v, "<"), strings.HasPrefix(v, "${"), strings.HasPrefix(v, "{{"),
		strings.HasPrefix(lower, "process."), strings.HasPrefix(lower, "os.environ"),
		lower == "null", lower == "true", lower == "false",
		strings.Trim(v, "xX*") == "":
		return true
	}
	return false
}

func detectSecrets(text string) []match {
	var out []match
	secretPlace := func(prefix string) func(string) string {
		return func(hash string) string { return prefix + "redacted-" + hash }
	}

	for _, loc := range rePrivateKey.FindAllStringIndex(text, -1) {
		if strings.Contains(text[loc[0]:loc[1]], "\nredacted-") {
			continue // already a placeholder block
		}
		header := text[loc[0]:]
		end := strings.Index(header, "-----")
		kind := "PRIVATE KEY"
		if end > 0 {
			kind = strings.TrimSpace(header[len("-----BEGIN "):end])
		}
		out = append(out, match{
			kind: KindCommonSec, start: loc[0], end: loc[1],
			value: text[loc[0]:loc[1]], priority: 100,
			placeholder: func(hash string) string {
				return "-----BEGIN " + kind + "-----\nredacted-" + hash +
					"\n-----END " + kind + "-----"
			},
		})
	}
	for _, loc := range reAssignment.FindAllStringSubmatchIndex(text, -1) {
		value := text[loc[8]:loc[9]]
		if placeholderValue(value) {
			continue
		}
		out = append(out, match{
			kind: KindCommonSec, start: loc[8], end: loc[9],
			value: value, priority: 90, placeholder: secretPlace(""),
		})
	}
	for _, loc := range reBearer.FindAllStringSubmatchIndex(text, -1) {
		value := text[loc[2]:loc[3]]
		if placeholderValue(value) {
			continue
		}
		out = append(out, match{
			kind: KindCommonSec, start: loc[2], end: loc[3],
			value: value, priority: 85, placeholder: secretPlace(""),
		})
	}
	for _, loc := range reSK.FindAllStringSubmatchIndex(text, -1) {
		value := text[loc[0]:loc[1]]
		if placeholderValue(value) {
			continue
		}
		prefix := "sk-"
		if loc[2] >= 0 {
			prefix = "sk-" + text[loc[2]:loc[3]]
		}
		out = append(out, match{
			kind: KindCommonSec, start: loc[0], end: loc[1],
			value: value, priority: 80, placeholder: secretPlace(prefix),
		})
	}
	for _, loc := range reAKIA.FindAllStringIndex(text, -1) {
		value := text[loc[0]:loc[1]]
		if placeholderValue(value) || value == "AKIAIOSFODNN7EXAMPLE" {
			continue
		}
		out = append(out, match{
			kind: KindCommonSec, start: loc[0], end: loc[1],
			value: value, priority: 80,
			placeholder: func(hash string) string {
				// 20 chars at base length, like a real access key id;
				// a longer hash (collision path) lengthens the suffix
				// instead of truncating back to the same placeholder.
				n := len(hash) - 4
				if n < 8 {
					n = 8
				}
				return "AKIAREDACTED" + strings.ToUpper(hash[:n])
			},
		})
	}
	for _, loc := range reGitHub.FindAllStringIndex(text, -1) {
		value := text[loc[0]:loc[1]]
		if placeholderValue(value) {
			continue
		}
		prefix := "ghp_"
		if strings.HasPrefix(value, "github_pat_") {
			prefix = "github_pat_"
		}
		out = append(out, match{
			kind: KindCommonSec, start: loc[0], end: loc[1],
			value: value, priority: 80,
			placeholder: func(hash string) string { return prefix + "redacted_" + hash },
		})
	}
	for _, loc := range reSlack.FindAllStringIndex(text, -1) {
		value := text[loc[0]:loc[1]]
		if placeholderValue(value) {
			continue
		}
		prefix := value[:5] // xoxb- and friends
		out = append(out, match{
			kind: KindCommonSec, start: loc[0], end: loc[1],
			value: value, priority: 80, placeholder: secretPlace(prefix),
		})
	}
	return out
}

// ---- email ----

var reEmail = regexp.MustCompile(`[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}`)

func detectEmails(text string) []match {
	var out []match
	for _, loc := range reEmail.FindAllStringIndex(text, -1) {
		value := text[loc[0]:loc[1]]
		domain := strings.ToLower(value[strings.LastIndex(value, "@")+1:])
		if domain == "example.com" || domain == "example.org" || domain == "example.net" ||
			domain == "private.invalid" || domain == "localhost" ||
			strings.HasSuffix(domain, ".example.com") {
			continue
		}
		out = append(out, match{
			kind: KindEmail, start: loc[0], end: loc[1], value: value, priority: 70,
			placeholder: func(hash string) string {
				return "redacted-" + hash + "@private.invalid"
			},
		})
	}
	return out
}

// ---- cn_id_card ----

var reCNID = regexp.MustCompile(`\d{17}[\dXx]`)

// cnIDValid checks the region, birthdate and GB 11643 check digit.
func cnIDValid(v string) bool {
	if len(v) != 18 || v[0] == '0' {
		return false
	}
	year, _ := strconv.Atoi(v[6:10])
	month, _ := strconv.Atoi(v[10:12])
	day, _ := strconv.Atoi(v[12:14])
	if year < 1900 || year > 2099 || month < 1 || month > 12 || day < 1 || day > 31 {
		return false
	}
	weights := []int{7, 9, 10, 5, 8, 4, 2, 1, 6, 3, 7, 9, 10, 5, 8, 4, 2}
	sum := 0
	for i, w := range weights {
		sum += int(v[i]-'0') * w
	}
	check := "10X98765432"[sum%11]
	return check == v[17] || (check == 'X' && v[17] == 'x')
}

func cnIDCheckDigit(body17 string) byte {
	weights := []int{7, 9, 10, 5, 8, 4, 2, 1, 6, 3, 7, 9, 10, 5, 8, 4, 2}
	sum := 0
	for i, w := range weights {
		sum += int(body17[i]-'0') * w
	}
	return "10X98765432"[sum%11]
}

func detectCNIDs(text string) []match {
	var out []match
	for _, loc := range reCNID.FindAllStringIndex(text, -1) {
		value := text[loc[0]:loc[1]]
		if !digitBoundary(text, loc[0], loc[1]) || !cnIDValid(value) {
			continue
		}
		out = append(out, match{
			kind: KindCNIDCard, start: loc[0], end: loc[1], value: value, priority: 65,
			placeholder: func(hash string) string {
				// Region 000000 is not a real region, so the placeholder
				// is never re-detected; the check digit stays valid.
				body := "00000019900101" + numericSuffix(hash, 3)
				return body + string(cnIDCheckDigit(body))
			},
		})
	}
	return out
}

// ---- payment_card ----

var reCardCandidate = regexp.MustCompile(`\d(?:[ -]?\d){12,18}`)

// testCards are the well-known processor test numbers; flagging them would
// make documentation and fixtures unusable.
var testCards = map[string]bool{
	"4242424242424242": true, "4000056655665556": true,
	"5555555555554444": true, "378282246310005": true,
	"371449635398431": true, "6011111111111117": true,
	"6011000990139424": true, "3530111333300000": true,
	"3566002020360505": true, "6759649826438453": true,
}

func luhnValid(digits string) bool {
	sum := 0
	double := false
	for i := len(digits) - 1; i >= 0; i-- {
		d := int(digits[i] - '0')
		if double {
			d *= 2
			if d > 9 {
				d -= 9
			}
		}
		sum += d
		double = !double
	}
	return sum%10 == 0
}

func luhnCheckDigit(body string) byte {
	for c := byte('0'); c <= '9'; c++ {
		if luhnValid(body + string(c)) {
			return c
		}
	}
	return '0'
}

func detectCards(text string) []match {
	var out []match
	for _, loc := range reCardCandidate.FindAllStringIndex(text, -1) {
		raw := text[loc[0]:loc[1]]
		digits := strings.NewReplacer(" ", "", "-", "").Replace(raw)
		if len(digits) < 13 || len(digits) > 19 ||
			!digitBoundary(text, loc[0], loc[1]) ||
			digits[0] < '2' || digits[0] > '6' ||
			testCards[digits] || strings.HasPrefix(digits, "4000000000") ||
			!luhnValid(digits) {
			continue
		}
		out = append(out, match{
			kind: KindPaymentCard, start: loc[0], end: loc[1], value: raw, priority: 60,
			placeholder: func(hash string) string {
				body := "4000000000" + numericSuffix(hash, 5)
				return body + string(luhnCheckDigit(body))
			},
		})
	}
	return out
}

// ---- local_path ----

var (
	reWinUserPath = regexp.MustCompile(`[A-Za-z]:\\Users\\([^\\\s"']+)`)
	reWinPath     = regexp.MustCompile(`[A-Za-z]:\\[^\s\\"'<>|]+(?:\\[^\s\\"'<>|]+)*`)
	// The JSON-escaped form ("E:\\codes\\...") is how paths appear inside
	// tool-call arguments and replayed history; the separators stay
	// untouched and only the segments are replaced, so the escaped shape
	// survives redaction and restoration alike.
	reWinPathEscaped = regexp.MustCompile(`[A-Za-z]:\\\\[^\s\\"'<>|]+(?:\\\\[^\s\\"'<>|]+)*`)
	reUnixHome       = regexp.MustCompile(`/(?:home|Users)/([^/\s"']+)`)
)

// pathSegment is one component of a Windows path, as a span in the text.
type pathSegment struct{ start, end int }

// winPathSegments splits a matched Windows path into segment spans. sep is
// the separator as it appears in the text: `\` plain, `\\` JSON-escaped.
func winPathSegments(text string, loc []int, sep string) []pathSegment {
	var segs []pathSegment
	start := loc[0] + 2 + len(sep) // past "E:" and the first separator
	for {
		idx := strings.Index(text[start:loc[1]], sep)
		if idx < 0 {
			return append(segs, pathSegment{start, loc[1]})
		}
		segs = append(segs, pathSegment{start, start + idx})
		start += idx + len(sep)
	}
}

func detectPaths(text string) []match {
	var out []match
	// Full hash, like segPlace: truncating would defeat the collision
	// lengthening in placeholderFor and make distinct users collide.
	userPlace := func(hash string) string { return "redacted-" + hash }
	segPlace := func(hash string) string { return "redacted-" + hash }
	skipUser := func(user string) bool {
		return strings.HasPrefix(user, "redacted-") ||
			user == "Public" || user == "Default" || user == "Default User"
	}
	for _, loc := range reWinUserPath.FindAllStringSubmatchIndex(text, -1) {
		user := text[loc[2]:loc[3]]
		if skipUser(user) {
			continue
		}
		out = append(out, match{
			kind: KindLocalPath, start: loc[2], end: loc[3], value: user,
			priority: 55, placeholder: userPlace,
		})
	}
	for _, loc := range reUnixHome.FindAllStringSubmatchIndex(text, -1) {
		user := text[loc[2]:loc[3]]
		if skipUser(user) {
			continue
		}
		out = append(out, match{
			kind: KindLocalPath, start: loc[2], end: loc[3], value: user,
			priority: 55, placeholder: userPlace,
		})
	}

	// A generic drive path is redacted segment by segment, preserving the
	// drive, separators, depth and the final extension:
	// E:\codes\app\main.go -> E:\redacted-<h>\redacted-<h>\redacted-<h>.go
	// Collapsing the whole path into one opaque placeholder destroyed the
	// structure a coding agent reasons with (which file, under which
	// directory) and stalled it. Each segment placeholder maps back to
	// that segment alone, so a whole path, a parent sub-path, or a
	// relative join onto a placeholder directory all restore correctly.
	// The same segment name maps to the same placeholder within a session
	// (the mapping is keyed by value), wherever it appears.
	emitPath := func(segs []pathSegment, escaped bool) {
		// The escaped Users form gets the same treatment as the plain
		// one: only the username segment is sensitive.
		if escaped && len(segs) >= 2 && text[segs[0].start:segs[0].end] == "Users" {
			user := text[segs[1].start:segs[1].end]
			if !skipUser(user) {
				out = append(out, match{
					kind: KindLocalPath, start: segs[1].start, end: segs[1].end,
					value: user, priority: 55, placeholder: userPlace,
				})
			}
			return
		}
		counted := false
		for i, seg := range segs {
			start, end := seg.start, seg.end
			if i == len(segs)-1 {
				// Trailing sentence punctuation glued to the path is
				// not part of the final segment.
				for end > start {
					r, size := utf8.DecodeLastRuneInString(text[start:end])
					if !strings.ContainsRune(".,;:!?)]}`*。，；：！？）】》」』、”’", r) {
						break
					}
					end -= size
				}
			}
			if end <= start {
				continue
			}
			value := text[start:end]
			if value == "." || value == ".." || strings.ContainsAny(value, "*?") {
				continue // navigation and globs stay usable as-is
			}
			stemStart, stemEnd := start, end
			if value[0] == '.' && len(value) > 1 {
				stemStart++ // dotfile/dotdir: keep the leading dot
			}
			if i == len(segs)-1 {
				// Keep the final extension (only the last one:
				// archive.tar.gz -> redacted-<h>.gz).
				if dot := strings.LastIndex(value, "."); dot > 0 {
					ext := value[dot+1:]
					if len(ext) >= 1 && len(ext) <= 10 && isAlnum(ext) {
						stemEnd = start + dot
					}
				}
			}
			if stemEnd <= stemStart {
				continue
			}
			stem := text[stemStart:stemEnd]
			if strings.HasPrefix(stem, "redacted-") {
				continue // already a placeholder segment
			}
			out = append(out, match{
				kind: KindLocalPath, start: stemStart, end: stemEnd,
				value: stem, priority: 30, placeholder: segPlace,
				noCount: counted,
			})
			counted = true
		}
	}

	scan := func(re *regexp.Regexp, sep string, escaped bool) {
		for _, loc := range re.FindAllStringIndex(text, -1) {
			// A drive letter glued to a word is not a path ("aC:\x").
			if loc[0] > 0 {
				prev := text[loc[0]-1]
				if prev >= 'a' && prev <= 'z' || prev >= 'A' && prev <= 'Z' {
					continue
				}
			}
			// The plain Users form is handled above, username only.
			if !escaped && strings.Contains(text[loc[0]:loc[1]], `\Users\`) {
				continue
			}
			emitPath(winPathSegments(text, loc, sep), escaped)
		}
	}
	scan(reWinPath, `\`, false)
	scan(reWinPathEscaped, `\\`, true)
	return out
}

func isAlnum(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' {
			continue
		}
		return false
	}
	return len(s) > 0
}

// ---- phone ----

var (
	reCNPhone   = regexp.MustCompile(`(?:\+86[\s-]?)?1[3-9]\d{9}|1[3-9]\d[\s-]\d{4}[\s-]\d{4}`)
	reIntlPhone = regexp.MustCompile(`\+\d{1,3}(?:[\s-]\(?\d{2,4}\)?){2,4}`)
)

func detectPhones(text string) []match {
	var out []match
	for _, loc := range reCNPhone.FindAllStringIndex(text, -1) {
		value := text[loc[0]:loc[1]]
		digits := strings.NewReplacer(" ", "", "-", "", "+", "").Replace(value)
		digits = strings.TrimPrefix(digits, "86")
		if !digitBoundary(text, loc[0], loc[1]) ||
			digits == "13800138000" || strings.HasPrefix(digits, "1990000") {
			continue
		}
		prefix := ""
		if strings.HasPrefix(value, "+86") {
			prefix = "+86 "
		}
		out = append(out, match{
			kind: KindPhone, start: loc[0], end: loc[1], value: value, priority: 50,
			placeholder: func(hash string) string {
				return prefix + "1990000" + numericSuffix(hash, 4)
			},
		})
	}
	for _, loc := range reIntlPhone.FindAllStringIndex(text, -1) {
		value := text[loc[0]:loc[1]]
		digits := 0
		for i := 0; i < len(value); i++ {
			if isDigit(value[i]) {
				digits++
			}
		}
		if digits < 8 || digits > 15 || !digitBoundary(text, loc[0], loc[1]) ||
			strings.HasPrefix(value, "+86") || strings.Contains(value, "555-0100") {
			continue
		}
		out = append(out, match{
			kind: KindPhone, start: loc[0], end: loc[1], value: value, priority: 50,
			placeholder: func(hash string) string {
				// 555-0100 is the fictional-use range; the extension
				// keeps placeholders distinct per original.
				return "+1-555-0100 x" + numericSuffix(hash, 4)
			},
		})
	}
	return out
}

// ---- ip_address ----

var (
	reIPv4 = regexp.MustCompile(`\d{1,3}(?:\.\d{1,3}){3}`)
	reIPv6 = regexp.MustCompile(`[0-9a-fA-F:]*::[0-9a-fA-F:]*|(?:[0-9a-fA-F]{1,4}:){4,7}[0-9a-fA-F]{1,4}`)
)

func detectIPs(text string) []match {
	var out []match
	for _, loc := range reIPv4.FindAllStringIndex(text, -1) {
		value := text[loc[0]:loc[1]]
		ip := net.ParseIP(value)
		if ip == nil || ip.To4() == nil {
			continue
		}
		// Not glued to a longer dotted/digit run (version strings with
		// five parts, decimals).
		if loc[0] > 0 && (isDigit(text[loc[0]-1]) || text[loc[0]-1] == '.') {
			continue
		}
		if loc[1] < len(text) && (isDigit(text[loc[1]]) ||
			text[loc[1]] == '.' && loc[1]+1 < len(text) && isDigit(text[loc[1]+1])) {
			continue
		}
		if ip.IsLoopback() || ip.IsUnspecified() || value == "255.255.255.255" ||
			strings.HasPrefix(value, "192.0.2.") ||
			strings.HasPrefix(value, "198.51.100.") ||
			strings.HasPrefix(value, "203.0.113.") {
			continue
		}
		out = append(out, match{
			kind: KindIPAddress, start: loc[0], end: loc[1], value: value, priority: 40,
			placeholder: func(hash string) string {
				n, _ := strconv.Atoi(numericSuffix(hash, 3))
				return "192.0.2." + strconv.Itoa(1+n%254)
			},
		})
	}
	for _, loc := range reIPv6.FindAllStringIndex(text, -1) {
		value := text[loc[0]:loc[1]]
		// Trailing colons are usually sentence punctuation, not address.
		for strings.HasSuffix(value, ":") && !strings.HasSuffix(value, "::") {
			value = value[:len(value)-1]
			loc[1]--
		}
		ip := net.ParseIP(value)
		if ip == nil || ip.To4() != nil {
			continue
		}
		if !strings.Contains(value, "::") && strings.Count(value, ":") < 4 {
			continue
		}
		lower := strings.ToLower(value)
		if ip.IsLoopback() || ip.IsUnspecified() || strings.HasPrefix(lower, "2001:db8") {
			continue
		}
		out = append(out, match{
			kind: KindIPAddress, start: loc[0], end: loc[1], value: value, priority: 40,
			placeholder: func(hash string) string {
				// Documentation prefix plus the hash in 4-digit
				// groups; a longer hash (collision path) adds
				// groups instead of truncating to the same address.
				var b strings.Builder
				b.WriteString("2001:db8::")
				for i := 0; i+4 <= len(hash); i += 4 {
					if i > 0 {
						b.WriteByte(':')
					}
					b.WriteString(hash[i : i+4])
				}
				return b.String()
			},
		})
	}
	return out
}
