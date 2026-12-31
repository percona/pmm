// Copyright (C) 2023 Percona LLC
//
// This program is free software: you can redistribute it and/or modify
// it under the terms of the GNU Affero General Public License as published by
// the Free Software Foundation, either version 3 of the License, or
// (at your option) any later version.
//
// This program is distributed in the hope that it will be useful,
// but WITHOUT ANY WARRANTY; without even the implied warranty of
// MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
// GNU Affero General Public License for more details.
//
// You should have received a copy of the GNU Affero General Public License
// along with this program. If not, see <https://www.gnu.org/licenses/>.

package mask

import (
	"regexp"
	"slices"
	"strings"
)

// finder looks at a trigger word at i and returns where the secret starts, or -1, and where to look for the next word.
// It gets the text also in lower case. Its time must not grow with the length of the text for each word.
type finder func(s, low string, i int) (int, int)

// rule finds one kind of secrets. Words are in lower case, with 2 characters or more. Each secret of
// the kind has one of them in front or in it.
type rule struct {
	words []string
	find  finder
	// inFront is true if the secret stands in front of the word.
	inFront bool
}

const (
	maxNameLength = 80

	// A blank or a line break, which a text inside another one has as an escape.
	space = `(?:\s|\\+[nrt\s])`
	mark  = `\[REDACTED\]`
	// Values that aren't a secret.
	noSecret = `(?i:true|false|null|nil|none|\*{3,}|` + mark + `)`
)

var (
	// MySQL writes "(using password: YES)". In quotes, the word must be the whole value, which can also be empty.
	kept = regexp.MustCompile(`^(?:\s*(?:YES|NO)\)|\s*(?:\\*"` + noSecret + `?\\*"|\\*'` + noSecret + `?\\*'|` + noSecret + `\\*["']?)(?:` + space + `|[,;)}\]&<]|$))`)

	// What stands between a name and its value: closing quotes and brackets, blanks and a sign.
	sign = regexp.MustCompile("^(?:\\\\*[\"'`*]|\\[\\d*\\]|[\\])]){0,3}" + space + `*(?:=>|->|:=|==|[:=>]|-?\\+u003[aAdDeE]|%3[aAdD])\s*`)
	// The end of an item and the next one, as in "DB_PASSWORD", "x".
	nextItem = regexp.MustCompile(`^(\\*["']\s*,\s*)\\*["']`)
	blanks   = regexp.MustCompile(`^` + space + `+`)
	// A name of C++ or Rust, such as Pass::run.
	scope = regexp.MustCompile(`^::[A-Za-z_]\w*(?:[(:<.,;)\s]|$)`)

	namedValue = regexp.MustCompile(`^(?:name|key)\\*["']?\s*[:=]\s*\\*["']?`)
	valueSign  = regexp.MustCompile(`^value\\*["']?\s*[:=]\s*`)

	setBefore     = regexp.MustCompile(`(?i:set)` + space + `+$`)
	passwordFor   = regexp.MustCompile(`^(?i:password` + space + `+for` + space + `)`)
	aclBefore     = regexp.MustCompile(`(?i:acl)\\*["']?` + space + `+\\*["']?$`)
	helloBefore   = regexp.MustCompile(`(?i:hello)\s+\d\s+$`)
	port          = regexp.MustCompile(`^\d{1,5}(?:[/?#\s"'),;\]}\\]|\.\s|\.?$)`)
	escapeBefore  = regexp.MustCompile(`(?:\\[nrt]|\\u[0-9a-fA-F]{4}|%[0-9a-fA-F]{2}|(?:\x1b|\\u001[bB]|\\x1b|\\033|\\e)\[[0-9;]*m)$`)
	slashes       = regexp.MustCompile(`^:(?:\\*/){2}`)
	restOfCommand = regexp.MustCompile(`^[a-z_-]*(?:\.exe)?\\*["']?\s`)
)

// isKept returns true if what starts at i isn't a secret.
func isKept(s string, i int) bool {
	if strings.TrimLeft(s[i:], " \t\r\n\"'})]\\") == "" {
		return true
	}
	loc := kept.FindStringIndex(s[i:])
	if loc == nil {
		return false
	}
	// A plan or diff has the new value behind the old one: password = null -> "x"
	rest := strings.TrimLeft(s[i+loc[1]:], " ")
	return !strings.HasPrefix(rest, "->") && !strings.HasPrefix(rest, "=>") && !strings.HasPrefix(rest, `-\u003e`) && !strings.HasPrefix(rest, `=\u003e`)
}

func isLetter(c byte) bool {
	return isLower(c) || isUpper(c)
}

func isLower(c byte) bool {
	return c >= 'a' && c <= 'z'
}

func isUpper(c byte) bool {
	return c >= 'A' && c <= 'Z'
}

func isDigit(c byte) bool {
	return c >= '0' && c <= '9'
}

func isWord(c byte) bool {
	return isLetter(c) || isDigit(c) || c == '_'
}

func isNameChar(c byte) bool {
	return isWord(c) || c == '.' || c == '-'
}

// startsWord returns true if a word starts at i. An escape such as \n, \u0026 or %3D isn't a part of it, and no color either.
func startsWord(s string, i int) bool {
	return i == 0 || !isWord(s[i-1]) || escapeBefore.MatchString(before(s, i))
}

// name is a word that makes the name around it the name of a secret.
type name struct {
	word string
	// matches returns true if the word from i to end is what it seems to be.
	matches func(s, low string, i, end int) bool
}

// builtInNames is the only list of names, for fields and for text.
var builtInNames = []name{
	{"password", notBefore("less")},
	{"passwd", notBefore()},
	{"passphrase", notBefore()},
	{"passcode", notBefore()},
	{"secret", notBefore("ar", "ion", "iv", "ly")},
	{"token", notBefore("iz", "is")},
	{"credential", notBefore()},
	{"authorization", notBefore()},
	{"cookie", notBefore("cutter")},
	{"signature", notBefore()},
	{"requirepass", notBefore()},
	{"masterauth", notBefore()},
	{"key", isSecretKey},
	{"auth", isAuth},
	{"pass", isShortName},
	{"pwd", isShortName},
	{"pw", isShortName},
	{"sig", isSig},
}

// notBefore returns a check that the word isn't the start of a longer one, such as "tokenizer".
func notBefore(suffixes ...string) func(s, low string, i, end int) bool {
	return func(_, low string, _, end int) bool {
		return !slices.ContainsFunc(suffixes, func(suffix string) bool { return strings.HasPrefix(low[end:], suffix) })
	}
}

// isSecretKey finds api_key, privateKey and the like, but not "primary key".
func isSecretKey(s, low string, i, end int) bool {
	before := low[:i]
	if before != "" && strings.IndexByte("._- ", before[len(before)-1]) >= 0 {
		before = before[:len(before)-1]
	}
	for _, kind := range []string{"api", "access", "private", "encryption", "account", "signing", "shared", "master"} {
		if strings.HasSuffix(before, kind) {
			return true
		}
	}
	return endsVariable(s, i, end)
}

// endsVariable returns true for the last word of an environment variable, such as TLS_KEY.
func endsVariable(s string, i, end int) bool {
	return i > 1 && s[i-1] == '_' && (isUpper(s[i-2]) || isDigit(s[i-2])) && isUpper(s[i]) && isUpper(s[end-1]) && (end == len(s) || !isNameChar(s[end]))
}

// isAuth finds only the field "auth" of a Docker config and variables such as REGISTRY_AUTH.
func isAuth(s, _ string, i, end int) bool {
	whole := (i == 0 || strings.IndexByte(`"'`, s[i-1]) >= 0) && (end == len(s) || strings.IndexByte(`"'\`, s[end]) >= 0)
	return whole || endsVariable(s, i, end)
}

// isShortName finds pass, dbPass and DB_PASS, but not "passenger" or "bypass".
func isShortName(s, low string, i, end int) bool {
	if end < len(s) && (isLower(s[end]) || isUpper(s[end]) && isUpper(s[end-1])) {
		return false
	}
	for _, word := range []string{"by", "com", "tres", "over", "under", "sur", "multi", "low", "high", "band"} {
		if s[end-1]|0x20 == 's' && strings.HasSuffix(low[:i], word) {
			return false
		}
	}
	return true
}

func isSig(s, _ string, i, end int) bool {
	return (startsWord(s, i) || s[i-1] == '_') && (end == len(s) || !isLetter(s[end]))
}

// isWholeName finds the names of the admin: badge_no and user.badge_no, but not badge_no2.
func isWholeName(s, _ string, i, end int) bool {
	return startsWord(s, i) && (end == len(s) || !isWord(s[end]) && s[end] != '-')
}

// find finds a name with its value behind it.
func (n name) find(s, low string, i int) (int, int) {
	end := i + len(n.word)
	if !n.matches(s, low, i, end) {
		return -1, end
	}
	last := nameEnd(s, end)
	rest := s[last:]
	if isUpper(s[i]) && scope.MatchString(rest) {
		return -1, end
	}
	loc := sign.FindStringIndex(rest)
	if loc != nil {
		return last + loc[1], end
	}
	start := nameStart(s, i)
	loc = nextItem.FindStringSubmatchIndex(rest)
	if loc != nil && !isUnquoted(s, start) {
		return last + loc[3], end
	}
	loc = blanks.FindStringIndex(rest)
	if loc != nil && s[start] == '-' && start < i && startsWord(s, start) {
		return last + loc[1], end
	}
	return -1, end
}

// nameEnd returns the end of a name that goes on at i.
func nameEnd(s string, i int) int {
	end := i
	for end < len(s) && end-i < maxNameLength && isNameChar(s[end]) {
		end++
	}
	return end
}

// nameStart returns the start of the name around i. It has the dashes of an option such as --password.
func nameStart(s string, i int) int {
	start := i
	for start > 0 && i-start < maxNameLength && isNameChar(s[start-1]) {
		start--
	}
	// The letter of an escape in front of a dash isn't a part of the name.
	if start > 0 && start+1 < i && s[start-1] == '\\' && s[start+1] == '-' {
		start++
	}
	return start
}

// findNamedValue finds a value next to its name, as in "name: DB_PASSWORD, value: x", also a few lines below.
func (m *Masker) findNamedValue(s, low string, i int) (int, int) {
	const maxDistance, maxLines = 300, 3

	loc := namedValue.FindStringIndex(low[i:])
	if loc == nil {
		return -1, i + 1
	}
	end := nameEnd(s, i+loc[1])
	if !m.IsSecretName(s[i+loc[1] : end]) {
		return -1, end
	}
	near := low[end:min(end+maxDistance, len(low))]
	for from := 0; ; {
		j := strings.Index(near[from:], "value")
		if j < 0 || strings.Count(near[:from+j], "\n") > maxLines {
			return -1, end
		}
		from += j
		value := valueSign.FindStringIndex(low[end+from:])
		if value != nil {
			return end + from + value[1], end
		}
		from++
	}
}

// builtInRules find secrets that have no name with a sign in front of them.
var builtInRules = []rule{
	// SQL.
	expression("password", nil, `((?i:password)`+space+`+[Ee]?)\\*["'$]`),
	expression("password", nil, `((?i:password)`+space+`*\(`+space+`*[Ee]?)\\*["'$]`),
	expression("password", isUnquoted, `((?i:password))\\*["'$][^\s,.;:)\]}]`),
	{words: []string{"password"}, find: findSetPassword},
	expression("password", nil, `(password is generated for \S+: )`),
	expression("identified", nil, `((?i:identified`+space+`+(?:(?:with|via)`+space+`+\S{1,64}`+space+`+)?(?:by|as|using)`+space+"*))(?:\\\\*[\"'`$]|0x|(?i:password))"),
	expression("identified", nil, `(IDENTIFIED`+space+`+(?:(?:WITH|VIA)`+space+`+\S{1,64}`+space+`+)?(?:BY|AS|USING)`+space+`+)`),

	// Commands.
	expression("requirepass|masterauth|auth-pass|sentinel-pass|key-file-pass", nil, `([A-Za-z-]+\\*["']?`+space+`+)`),
	{words: []string{"auth"}, find: findAuth},
	expression(".auth(", nil, `(\.(?i:auth)\()`),
	expression("setuser", func(s string, i int) bool { return aclBefore.MatchString(before(s, i)) }, `((?i:setuser)\\*["']?`+space+`+)`),
	command("curl|wget", `(?:-[a-zA-Z]{0,6}[ubU]|--user|--proxy-user|--cookie|--oauth2-bearer)\\*["']?[ =]?\s*`),
	command("redis-cli|valkey-cli|redis-benchmark|valkey-benchmark", `-a\\*["']?\s+`),
	command("mysql|mariadb|mongo|sshpass|xtrabackup|mariabackup|login", `-p\\*["']?\s*`),

	// Addresses.
	{words: []string{"://", `:\`}, find: findURL},
	{words: []string{"@tcp(", "@udp(", "@unix("}, find: findDSN, inFront: true},

	// Hashes of passwords.
	expression("$2", nil, `\$2[abxy]?\$\d\d\$`),
	expression("$argon2", nil, `\$argon2(?:id|i|d)\$`),
	expression("$1$|$5$|$6$|$y$|$apr1$", nil, `\$(?:1|5|6|y|apr1)\$[^\s$]+\$`),
	expression("$a$", nil, `\$A\$\d{3}\$`),
	expression("*0|*1|*2|*3|*4|*5|*6|*7|*8|*9|*a|*b|*c|*d|*e|*f", startsWord, `\*[0-9A-F]{40}(?:[^0-9A-Za-z]|$)`),
	expression("scram-sha-256$|scram-sha-1$", nil, `SCRAM-SHA-(?:256|1)\$\d+:`),
	expression("md5", startsWord, `md5[0-9a-f]{32}(?:[^0-9A-Za-z]|$)`),

	// Tokens that show by themselves what they are.
	expression("bearer", startsWord, `((?i:bearer)\s+)[A-Za-z0-9+/_.~=-]{6}`),
	expression("akia|asia", nil, `(?:AKIA|ASIA)[A-Z0-9]{16}`),
	expression("ghp_|gho_|ghu_|ghs_|ghr_|github_pat_", nil, `(?:gh[pousr]|github_pat)_[A-Za-z0-9_]{16}`),
	expression("glpat-|gldt-|glrt-|glcbt-|glptt-|glft-|glsoat-|glimt-|glagent-", nil, `gl[a-z]+-[A-Za-z0-9_-]{16}`),
	expression("xoxa-|xoxb-|xoxc-|xoxd-|xoxe-|xoxe.|xoxo-|xoxp-|xoxr-|xoxs-|xapp-", nil, `x[a-z]+[.-][A-Za-z0-9%/+-]{6}`),
	expression("hooks.slack.com", nil, `hooks\.slack\.com\\*/(?:services|workflows|triggers)\\*/`),
	expression("glsa_|glc_|pmmat_", nil, `(?:glsa|glc|pmmat)_[A-Za-z0-9]`),
	{words: []string{"eyj", "eya", "ew0", "ewo"}, find: findJWT},
	expression("-----begin ", nil, `-----BEGIN [A-Z0-9 ]{0,40}PRIVATE KEY`),
	expression("sk_live_|sk_test_|rk_live_|rk_test_", startsWord, `[sr]k_(?:live|test)_[A-Za-z0-9]{16}`),
	expression("sk-", startsWord, `sk-[A-Za-z0-9_-]{20}`),
	expression("aiza", startsWord, `AIza[A-Za-z0-9_-]{30}`),
	expression("gocspx-", startsWord, `GOCSPX-[A-Za-z0-9_-]{20}`),
	expression("ya29.", startsWord, `ya29\.[A-Za-z0-9_-]{20}`),
	expression("npm_", startsWord, `npm_[A-Za-z0-9]{30}`),
	expression("hvs.|hvb.|hvr.", startsWord, `hv[sbr]\.[A-Za-z0-9_-]{20}`),
	expression("s.", startsWord, `s\.[A-Za-z0-9]{24}(?:[^A-Za-z0-9]|$)`),
	expression("sg.", startsWord, `SG\.[A-Za-z0-9_-]{16}`),
}

// expression returns a rule that matches a pattern at the trigger words. The secret starts behind its group, or with the match
// when it has none. The function, if any, looks at the text in front.
func expression(words string, starts func(s string, i int) bool, pattern string) rule {
	re := regexp.MustCompile(`^(?:` + pattern + `)`)
	return rule{words: strings.Split(words, "|"), find: func(s, _ string, i int) (int, int) {
		if starts != nil && !starts(s, i) {
			return -1, i + 1
		}
		loc := re.FindStringSubmatchIndex(s[i:])
		switch {
		case loc == nil:
			return -1, i + 1
		case re.NumSubexp() == 0:
			return i, i + 1
		default:
			return i + loc[3], i + 1
		}
	}}
}

// before returns the text in front of i, as far as a rule needs it.
func before(s string, i int) string {
	const length = 40

	return s[max(0, i-length):i]
}

func isUnquoted(s string, i int) bool {
	return i == 0 || strings.IndexByte(`"'`, s[i-1]) < 0
}

// findSetPassword finds SET PASSWORD FOR 'a'@'h' = 'x'.
func findSetPassword(s, _ string, i int) (int, int) {
	loc := passwordFor.FindStringIndex(s[i:])
	if loc == nil || !setBefore.MatchString(before(s, i)) {
		return -1, i + 1
	}
	equals := strings.IndexByte(s[i+loc[1]:], '=')
	if equals < 0 {
		return -1, len(s)
	}
	at := i + loc[1] + equals + 1
	return at + len(s[at:]) - len(strings.TrimLeft(s[at:], " \t")), at
}

var (
	authUpper  = regexp.MustCompile(`^(AUTH2?\\*["']?(?:` + space + `+|\s*,\s*))`)
	authQuoted = regexp.MustCompile(`^((?i:auth)\\*"(?:` + space + `+|\s*,\s*))`)
	authHello  = regexp.MustCompile(`^((?i:auth)\s+)`)
	// The whole line is the command, because a sentence can start with this word too.
	authLine = regexp.MustCompile(`^((?i:auth)[ \t]+)\S+(?:[ \t]+\S+)?[ \t\r]*(?:\n|$)`)
)

// findAuth finds the command of Valkey and Redis, and AUTH of other protocols.
func findAuth(s, _ string, i int) (int, int) {
	var re *regexp.Regexp
	line := strings.TrimRight(before(s, i), " \t")
	switch {
	case s[i] == 'A' && s[i+1] == 'U' && startsWord(s, i):
		re = authUpper
	case i > 0 && s[i-1] == '"':
		re = authQuoted
	case line == "" || line[len(line)-1] == '\n':
		re = authLine
	case helloBefore.MatchString(before(s, i)):
		re = authHello
	default:
		return -1, i + 1
	}
	loc := re.FindStringSubmatchIndex(s[i:])
	// A masked sentence such as "auth service password=[REDACTED]" can be as short as the command.
	if loc == nil || re == authLine && strings.HasSuffix(s[i:i+loc[1]], Mark) {
		return -1, i + 1
	}
	return i + loc[3], i + 1
}

// command returns a rule for commands that take a secret in a short option anywhere behind them.
func command(words, option string) rule {
	re := regexp.MustCompile(`^(?:` + option + `)`)
	return rule{words: strings.Split(words, "|"), find: func(s, low string, i int) (int, int) {
		loc := restOfCommand.FindStringIndex(low[i:])
		if loc == nil || !startsWord(s, i) {
			return -1, i + 1
		}
		from := i + loc[1]
		end := commandEnd(s, from)
		for from < end {
			dash := strings.IndexByte(s[from:end], '-')
			if dash < 0 {
				break
			}
			from += dash
			loc = re.FindStringIndex(s[from:])
			if loc != nil && strings.IndexByte(" \t\r\n\"'", s[from-1]) >= 0 && !isKept(s, from+loc[1]) {
				return from + loc[1], end
			}
			from++
		}
		return -1, end
	}}
}

// commandEnd returns the end of a command, which goes on behind a line that ends with a backslash.
func commandEnd(s string, i int) int {
	for {
		j := strings.IndexByte(s[i:], '\n')
		if j < 0 {
			return len(s)
		}
		if !strings.HasSuffix(strings.TrimSuffix(s[i:i+j], "\r"), `\`) {
			return i + j
		}
		i += j + 1
	}
}

// findURL finds scheme://user:x@host and scheme://x@host. A password that isn't encoded can hold any character.
func findURL(s, _ string, i int) (int, int) {
	loc := slashes.FindStringIndex(s[i:])
	if loc == nil {
		return -1, i + 1
	}
	start := i + loc[1]
	end, colon := start, -1
	for end < len(s) && strings.IndexByte("/?# \t\r\n\"'\\", s[end]) < 0 {
		switch s[end] {
		case '@':
			return start, end
		case ':':
			if colon < 0 {
				colon = end
			}
		}
		end++
	}
	// An IPv6 address has colons too.
	if colon < 0 || s[start] == '[' {
		return -1, end
	}

	rest := s[colon+1:]
	stop := "\n"
	if port.MatchString(rest) {
		stop = " \t\r\n\"'"
	}
	last := strings.IndexAny(rest, stop)
	if last < 0 {
		last = len(rest)
	}
	if strings.IndexByte(rest[:last], '@') >= 0 {
		return start, end
	}
	return -1, colon + 1 + last
}

// findDSN finds user:x@tcp(host), from the first name with a colon on that line on.
func findDSN(s, _ string, i int) (int, int) {
	const maxLength = 512

	start := max(0, i-maxLength)
	start += strings.LastIndexByte(s[start:i], '\n') + 1
	for c := start + 1; c < i-1; c++ {
		if s[c] == ':' && strings.IndexByte(" \t\"'=(,[\\", s[c-1]) < 0 && strings.IndexByte(" \t", s[c+1]) < 0 && !isTime(s, c) {
			return c + 1, i + 1
		}
	}
	return -1, i + 1
}

// isTime returns true if the colon at c is the one of a time such as 10:00.
func isTime(s string, c int) bool {
	return c > 1 && c+2 < len(s) && isDigit(s[c-1]) && isDigit(s[c-2]) && isDigit(s[c+1]) && isDigit(s[c+2]) &&
		(c == 2 || !isWord(s[c-3]) || s[c-3] == 'T')
}

// findJWT finds a JSON Web Token: three parts with dots between them, of which the first is a JSON text:
// it starts with a brace and a quote, a blank or a line break, in base64.
func findJWT(s, _ string, i int) (int, int) {
	const minHeader = 11

	part := func(i int) int {
		for i < len(s) && (isWord(s[i]) || s[i] == '-') {
			i++
		}
		return i
	}
	header := part(i)
	if header == len(s) || s[header] != '.' || header-i < minHeader || !isLower(s[i]) || !isLower(s[i+1]) {
		return -1, header
	}
	payload := part(header + 1)
	if payload == len(s) || s[payload] != '.' {
		return -1, header
	}
	return i, payload
}
