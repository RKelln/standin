package scan

import (
	"regexp"
	"sort"
	"strings"
	"unicode"
)

// These are context rules, not a general secret detector. They deliberately
// recognize labelled values rather than guessing from a string's randomness.
var credentialAssignment = regexp.MustCompile(`(?i)([a-z][a-z0-9_-]{0,95}|api key)(?:\\?["'])?[ \t]*(?:[:=]|\bis\b)[ \t]*`)
var authorizationPrefix = regexp.MustCompile(`(?i)\bauthorization(?:\\?["'])?[ \t]*[:=][ \t]*(?:\\?["'])?(?:bearer|basic)[ \t]+`)
var passwordURL = regexp.MustCompile(`[A-Za-z][A-Za-z0-9+.-]*://[^\s/@:"'<>]+:([^\s/@"'<>]+)@`)
var shellReference = regexp.MustCompile(`^(?:\$[A-Za-z_][A-Za-z0-9_]*|\$\{[A-Za-z_][A-Za-z0-9_]*\}|\$\([^\r\n]*\)|%[A-Za-z_][A-Za-z0-9_]*%)$`)
var helpValue = regexp.MustCompile(`^(?:<[A-Za-z_][A-Za-z0-9_-]*>|\[[A-Z_]+\])$`)

// KindCredential is a labelled password, token or key. Files give it a VALUE
// stand-in; live text gives it a KEY one.
const KindCredential = "password or key"

func credentialField(s string) bool {
	s = strings.ToLower(s)
	switch s {
	case "password", "passwd", "passcode", "pin", "api key", "api-key", "apikey", "api_key", "access_token", "refresh_token", "auth_token", "client_secret", "secret", "token", "login":
		return true
	}
	for _, suffix := range []string{"_password", "_passwd", "_passcode", "_api_key", "_apikey", "_access_token", "_refresh_token", "_auth_token", "_client_secret", "_secret"} {
		if strings.HasSuffix(s, suffix) {
			return true
		}
	}
	return false
}

// credentialValue reads a single quoted string or unquoted token. The surrounding
// field and quotes stay readable. Literal shell references and help placeholders
// hold no credential value and are left alone. Escaped outer quotes support a
// simple JSON object shown inside another string; this is not recursive decoding.
func credentialValue(s string, start int) (int, int, bool) {
	if start >= len(s) {
		return 0, 0, false
	}
	// A log or paged read may end before the closing quote. Cover the
	// remaining value conservatively, but never consume the next line.
	if lineEnd := strings.IndexAny(s[start:], "\r\n"); lineEnd >= 0 {
		s = s[:start+lineEnd]
	}
	if start == len(s) {
		return 0, 0, false
	}
	a, b := start, start
	quoted := s[a] == '"' || s[a] == '\''
	escapedQuote := strings.HasPrefix(s[a:], `\"`) || strings.HasPrefix(s[a:], `\'`)
	if escapedQuote {
		quoted = true
		quote := s[a+1]
		a += 2
		b = a
		for b < len(s) {
			if s[b] == '\\' {
				end := b
				for end < len(s) && s[end] == '\\' {
					end++
				}
				// One outer JSON escape introduces the delimiter; three
				// encode a quote inside the credential. Four more slashes
				// encode an additional pair of literal backslashes.
				if end < len(s) && s[end] == quote && (end-b)%4 == 1 {
					b = end - 1
					break
				}
				b = end
			}
			b++
		}
		if b > len(s) {
			b = len(s)
		}
	} else if s[a] == '"' || s[a] == '\'' {
		quote := s[a]
		a++
		b = a
		for b < len(s) && s[b] != quote && s[b] != '\n' && s[b] != '\r' {
			if s[b] == '\\' && b+1 < len(s) {
				b++
			}
			b++
		}
	} else {
		for b < len(s) && !strings.ContainsRune(" \t\r\n\"'`}", rune(s[b])) {
			b++
		}
	}
	v := s[a:b]
	if v == "" || shellReference.MatchString(v) || (!quoted && helpValue.MatchString(v)) || HasStandin(v) {
		return 0, 0, false
	}
	return a, b, true
}

func credentialHits(s string) []Hit {
	var hits []Hit
	add := func(a, b int) {
		if !insideStandin(s, a, b) {
			hits = append(hits, Hit{Start: a, End: b, Kind: KindCredential, Category: "VALUE"})
		}
	}
	for _, loc := range passwordURL.FindAllStringSubmatchIndex(s, -1) {
		if a, b, ok := credentialValue(s[:loc[3]], loc[2]); ok && b == loc[3] {
			add(a, b)
		}
	}
	urlHits := append([]Hit(nil), hits...)
	for _, loc := range credentialAssignment.FindAllStringSubmatchIndex(s, -1) {
		nestedURL := false
		for _, h := range urlHits {
			if loc[0] >= h.Start && loc[0] < h.End {
				nestedURL = true
				break
			}
		}
		if nestedURL {
			continue // The URL bounds its password; an inner '=' is data.
		}
		if loc[0] > 0 {
			before, _ := runeBefore(s, loc[0])
			if unicode.IsLetter(before) || unicode.IsDigit(before) || strings.ContainsRune("_.-", before) {
				continue
			}
		}
		if !credentialField(s[loc[2]:loc[3]]) {
			continue
		}
		if a, b, ok := credentialValue(s, loc[1]); ok {
			if a == loc[1] && strings.EqualFold(s[a:b], s[loc[2]:loc[3]]) {
				continue // api_key=api_key is a variable, not a supplied value.
			}
			add(a, b)
		}
	}
	for _, loc := range authorizationPrefix.FindAllStringIndex(s, -1) {
		if a, b, ok := credentialValue(s, loc[1]); ok {
			add(a, b)
		}
	}
	// Nested labels can occur inside a URL password. Mask the union rather
	// than let the first rule's shorter match leave a credential tail visible.
	sort.Slice(hits, func(i, j int) bool { return hits[i].Start < hits[j].Start })
	merged := hits[:0]
	for _, h := range hits {
		if len(merged) > 0 && h.Start < merged[len(merged)-1].End {
			if h.End > merged[len(merged)-1].End {
				merged[len(merged)-1].End = h.End
			}
		} else {
			merged = append(merged, h)
		}
	}
	return merged
}
