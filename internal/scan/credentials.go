package scan

import (
	"regexp"
	"sort"
	"strings"
	"unicode"
)

// These are context rules, not a general secret detector. They deliberately
// recognize labelled values rather than guessing from a string's randomness.
var credentialAssignment = regexp.MustCompile(`(?i)([a-z][a-z0-9_-]{0,95}|api key)(?:\\?["'])?[ \t]*(?::=|=>|={1,3}|:|\bis\b)[ \t]*`)

// const password: string = "..." has a type between the name and the value.
var typedAssignment = regexp.MustCompile(`([A-Za-z][A-Za-z0-9_]{0,95})\??:[ \t]*[A-Za-z_][\w.\[\]<>| ]{0,40}?[ \t]*=[ \t]*(["'])`)
var authorizationPrefix = regexp.MustCompile(`(?i)\bauthorization(?:\\?["'])?[ \t]*[:=][ \t]*(?:\\?["'])?(?:bearer|basic)[ \t]+`)
var passwordURL = regexp.MustCompile(`[A-Za-z][A-Za-z0-9+.-]*://[^\s/@:"'<>]*:([^\s/@"'<>]+)@`)
var shellReference = regexp.MustCompile(`^(?:\$[A-Za-z_][A-Za-z0-9_]*|\$\{[A-Za-z_][A-Za-z0-9_]*\}|\$\([^\r\n]*\)|%[A-Za-z_][A-Za-z0-9_]*%)$`)
var helpValue = regexp.MustCompile(`^(?:<[A-Za-z_][A-Za-z0-9_-]*>|\[[A-Z_]+\])$`)

// KindCredential is a labelled password, token or key. Files give it a VALUE
// stand-in; live text gives it a KEY one.
const KindCredential = "password or key"

// flagValue is a long command option with its value after a space: --password abc.
// (With "=" it is an assignment.)
var flagValue = regexp.MustCompile(`(?:^|[\s"'` + "`" + `])--([A-Za-z][A-Za-z0-9-]*)[ \t]+`)

// spokenPassword is "the password for the wifi is ...", and placed are the places
// where a command takes a password with no name in front. What follows must have
// a digit or a sign in it, or "the password for it is wrong" would count.
var (
	spokenPassword = regexp.MustCompile(`(?i)\b(?:password|passcode|passphrase|pin)\b[^\n.:=]{1,40}?\b(?:is|was)[ \t]+`)
	placed         = regexp.MustCompile(`(?i)(?:\bcurl\b[^\n]*?[ \t](?:-u|--user)[ \t]+["']?[^\s:"']+:|\b(?:mysql|mysqldump|mariadb)\b[^\n]*?[ \t]-p|\bsshpass[ \t]+-p[ \t]*|\bbearer[ \t]+|` +
		`\blogin[ \t]+\S+[ \t]+password[ \t]+|^[ \t]*env[ \t]+\w*(?:password|secret|token|key)[ \t]+|<[\w:]*(?:password|passwd|secret|token|apikey)>)`)
)

// keyFormats are tokens that say what they are by how they start. They need no
// label. Each is one provider's published prefix, so the list is short and exact.
var keyFormats = regexp.MustCompile(`(?:` + strings.Join([]string{
	`(?:AKIA|ASIA)[0-9A-Z]{16}`,                               // AWS access key
	`gh[pousr]_[A-Za-z0-9]{30,}`,                              // GitHub
	`github_pat_[A-Za-z0-9_]{20,}`,                            //
	`glpat-[A-Za-z0-9_-]{16,}`,                                // GitLab
	`xox[abeoprs]-[A-Za-z0-9-]{10,}`,                          // Slack
	`sk-[A-Za-z0-9_-]{16,}`,                                   // OpenAI, Anthropic and others
	`[prs]k_(?:live|test)_[A-Za-z0-9]{16,}`,                   // Stripe
	`whsec_[A-Za-z0-9+/=]{16,}`,                               //
	`AIza[A-Za-z0-9_-]{30,}`,                                  // Google
	`npm_[A-Za-z0-9]{30,}`,                                    // npm
	`pypi-[A-Za-z0-9_-]{20,}`,                                 // PyPI
	`hf_[A-Za-z0-9]{20,}`,                                     // Hugging Face
	`SG\.[A-Za-z0-9_-]{16,}\.[A-Za-z0-9_-]{16,}`,              // SendGrid
	`eyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]*`, // JSON web token
}, "|") + `)`)

// credentialNames are field names that hold a secret, with "_", "-" and spaces
// taken out. A longer name that ends in one counts too: DB_PASSWORD, PGPASSWORD.
var credentialNames = []string{
	"password", "passwd", "passcode", "passphrase", "pwd", "apikey", "accesstoken", "refreshtoken", "authtoken",
	"clientsecret", "secret", "secretkey", "signingkey", "privatekey", "encryptionkey", "secretaccesskey",
}

func bareName(s string) string {
	return strings.NewReplacer("_", "", "-", "", " ", "").Replace(strings.ToLower(s))
}

func credentialField(s string) bool {
	n := bareName(s)
	switch n {
	case "pin", "token", "login":
		return true
	}
	for _, name := range credentialNames {
		if strings.HasSuffix(n, name) {
			return true
		}
	}
	return false
}

// envCredential: SLACK_TOKEN=..., MAPS_KEY=... The name alone is not enough
// (CACHE_KEY=users), so the value must look made up too.
func envCredential(name, value string) bool {
	if strings.ToUpper(name) != name || !(strings.HasSuffix(name, "_TOKEN") || strings.HasSuffix(name, "_KEY") || strings.HasSuffix(name, "_PASS")) {
		return false
	}
	return len(value) >= 8 && strings.ContainsAny(value, "0123456789") && strings.IndexFunc(value, unicode.IsLetter) >= 0
}

var (
	codeWords = map[string]bool{"string": true, "str": true, "bytes": true, "boolean": true, "bool": true, "number": true, "int": true,
		"integer": true, "any": true, "unknown": true, "object": true, "none": true, "null": true, "nil": true, "undefined": true, "true": true,
		"false": true, "optional": true, "text": true, "varchar": true, "secretstr": true, "&str": true, "async": true, "function": true}
	// "The password is wrong" tells nobody the password.
	proseWords = map[string]bool{"broken": true, "wrong": true, "required": true, "expired": true, "incorrect": true, "invalid": true,
		"not": true, "too": true, "the": true, "a": true, "an": true, "missing": true, "needed": true, "set": true, "stored": true, "in": true,
		"on": true, "for": true, "hashed": true, "encrypted": true, "reset": true, "used": true, "always": true, "never": true, "now": true,
		"no": true, "correct": true, "empty": true, "only": true, "being": true, "what": true, "that": true, "your": true, "my": true,
		"it": true, "to": true, "and": true, "or": true, "if": true, "when": true, "this": true, "is": true, "as": true, "of": true, "at": true,
		"by": true, "from": true, "with": true, "must": true, "should": true, "can": true, "will": true, "be": true}
	afterIs    = regexp.MustCompile(`(?i)\bis[ \t]*$`)
	moreProse  = regexp.MustCompile(`^[ \t]+[a-z]`)
	codeCall   = regexp.MustCompile(`^(?:await\s+|new\s+)?[A-Za-z_$][A-Za-z_$.]*(?:\(|\[[\w.*+-]*\])`)
	codeMember = regexp.MustCompile(`^(?:process|os|sys|self|this|config|cfg|conf|settings|env|props|options|opts|args|req|request|res|response|form|user|` +
		`app|ctx|context|data|body|params|secrets|credentials|import|input|event|state|values|inputs|var|local|module)(?:\.[A-Za-z_$]|\[)`)
	masked = regexp.MustCompile(`^[*•xX.]{3,}$`)
)

// LooksLikeCode reports whether the credential at s[a:b] reads as program text or
// prose and not as a secret: a type (password: string), a call, a lookup
// (process.env.X), or "the password is wrong". Files hide it anyway, since a file
// restores it. A caller for whom a hidden secret is gone for good may use this.
func LooksLikeCode(s string, a, b int) bool {
	v := s[a:b]
	if a > 0 && strings.ContainsRune("\"'`", rune(s[a-1])) {
		return masked.MatchString(v) // in quotes it is a value
	}
	w := strings.ToLower(strings.TrimRight(v, ";,.:!?)]|"))
	if len(v) <= 2 && strings.IndexFunc(v, func(r rune) bool { return IsWordRune(r) }) < 0 {
		return true // the "{" of a block, a bracket
	}
	if codeWords[w] || masked.MatchString(v) || strings.HasPrefix(v, "{{") || strings.HasPrefix(v, "${") {
		return true
	}
	if proseWords[w] && (afterIs.MatchString(s[:a]) || moreProse.MatchString(s[b:])) {
		return true
	}
	return codeCall.MatchString(s[a:]) || codeMember.MatchString(v)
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
	if start+1 < len(s) && strings.ContainsRune("bBfFrRuU", rune(s[start])) && (s[start+1] == '"' || s[start+1] == '\'') {
		start++ // Python's b"..." and f"..."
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

// lineTail is the end of the line s[a:] is on, without spaces.
func lineTail(s string, a int) int {
	b := len(s)
	if i := strings.IndexAny(s[a:], "\r\n"); i >= 0 {
		b = a + i
	}
	return a + len(strings.TrimRight(s[a:b], " \t"))
}

// Credentials returns the labelled passwords and known key formats in s.
func Credentials(s string) []Hit { return credentialHits(s) }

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
		name := s[loc[2]:loc[3]]
		field := credentialField(name)
		if a, b, ok := credentialValue(s, loc[1]); ok && (field || envCredential(name, s[a:b])) {
			if bareName(name) == "passphrase" && s[a-1] != '"' && s[a-1] != '\'' {
				b = lineTail(s, a) // a passphrase is several words
			}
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
	for _, loc := range flagValue.FindAllStringSubmatchIndex(s, -1) {
		if !credentialField(s[loc[2]:loc[3]]) {
			continue
		}
		// "use --password to log in" is prose: a value typed after an option has a sign or a digit in it.
		if a, b, ok := credentialValue(s, loc[1]); ok && strings.IndexFunc(s[a:b], func(r rune) bool { return !unicode.IsLetter(r) }) >= 0 && s[a] != '-' {
			add(a, b)
		}
	}
	for _, loc := range typedAssignment.FindAllStringSubmatchIndex(s, -1) {
		if credentialField(s[loc[2]:loc[3]]) {
			if a, b, ok := credentialValue(s, loc[4]); ok {
				add(a, b)
			}
		}
	}
	for _, re := range []*regexp.Regexp{spokenPassword, placed} {
		for _, loc := range re.FindAllStringIndex(s, -1) {
			a, b, ok := credentialValue(s, loc[1])
			if ok && a > loc[1] || ok && !LooksLikeCode(s, a, b) {
				v := s[a:b]
				if strings.HasSuffix(s[:loc[1]], ">") {
					v, _, _ = strings.Cut(v, "</")
				}
				v = strings.TrimRight(v, ".,;:!?)")
				if len(v) >= 4 && strings.IndexFunc(v, func(r rune) bool { return !unicode.IsLetter(r) }) >= 0 {
					add(a, a+len(v))
				}
			}
		}
	}
	for _, loc := range keyFormats.FindAllStringIndex(s, -1) {
		a, b := loc[0], loc[1]
		if r, ok := runeBefore(s, a); ok && (IsWordRune(r) || r == '-') {
			continue
		}
		if strings.HasPrefix(s[a:b], "sk-") && !strings.ContainsAny(s[a:b], "0123456789") {
			continue // sk-some-css-class
		}
		add(a, b)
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
