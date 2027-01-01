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
	maxDSNLength  = 512
	// How far an expression looks. A regular expression takes longer for a long text, also when it matches only the start.
	maxExpressionLength = 1024

	// A blank or a line break, which a text inside another one has as an escape.
	space = `(?:\s|\\+[nrt\s])`
	// What stands between a word and the next one, also in a list such as ["requirepass", "x"].
	between = `(?:\\*["']?` + space + `+|\\*["']` + space + `*,` + space + `*)`
	// A color of a terminal.
	color = `(?:\x1b|\\+u001[bB]|\\+x1[bB]|\\+033|\\+e)\[[0-9;]*m`
	mark  = `\[REDACTED\]`
	// Values that aren't a secret.
	noSecret = `(?i:true|false|null|nil|none|\*{3,}|` + mark + `)`
)

var (
	// In quotes, the word must be the whole value, which can also be empty.
	kept = regexp.MustCompile(`^(?:\s*(?:\\*"` + noSecret + `?\\*"|\\*'` + noSecret + `?\\*'|` + noSecret + `\\*["']?)(?:` + space + `|` + color + `|[,;)}\]&<]|$))`)
	// MySQL writes "(using password: YES)".
	usingPassword = regexp.MustCompile(`using password:\s*$`)
	yesOrNo       = regexp.MustCompile(`^\s*(?:YES|NO)\)`)

	// What stands between a name and its value: closing quotes and brackets, colors, blanks and a sign.
	sign = regexp.MustCompile("^(?:\\\\*[\"'`*]|\\[\\d*\\]|[\\])]|" + color + "){0,4}" + space + `*(?:=>|->|:=|==|[:=>]|-?\\+u003[aAdDeE]|%3[aAdD])(?:\s|` + color + `)*`)
	// The end of an item and the next one, as in "DB_PASSWORD", "x".
	nextItem = regexp.MustCompile(`^(\\*["']\s*,\s*)\\*["']`)
	blanks   = regexp.MustCompile(`^` + space + `+`)
	// A name of C++ or Rust, such as Pass::run.
	scope = regexp.MustCompile(`^::[A-Za-z_]\w*(?:[(:<.,;)\s]|$)`)

	namedValue = regexp.MustCompile(`^(?:name|key)\\*["']?\s*[:=]\s*\\*["']?`)
	valueSign  = regexp.MustCompile(`^value\\*["']?\s*[:=]\s*`)

	setBefore     = regexp.MustCompile(`(?i:set)` + space + `+$`)
	passwordFor   = regexp.MustCompile(`^(?i:password` + space + `+for` + space + `)`)
	aclBefore     = regexp.MustCompile(`(?i:acl)` + between + `\\*["']?$`)
	helloBefore   = regexp.MustCompile(`(?i:hello)\s+\d\s+$`)
	port          = regexp.MustCompile(`^\d{1,5}(?:[/?#\s"'),;\]}\\]|\.\s|\.?$)`)
	escapeBefore  = regexp.MustCompile(`(?:\\[nrt]|\\u[0-9a-fA-F]{4}|%[0-9a-fA-F]{2}|(?:\x1b|\\u001[bB]|\\x1b|\\033|\\e)\[[0-9;]*m)$`)
	slashes       = regexp.MustCompile(`^:(?:\\*/){2}`)
	behindCommand = regexp.MustCompile(`^\\*["']?\s`)
	behindItem    = regexp.MustCompile(`^\\*["']?,`)
	// What stands between the command and its arguments in the next field, such as "],"args": in JSON.
	argumentsField = regexp.MustCompile(`^\\*["']?\s*\]?(?:,|` + space + `)*\\*["']?(?:[A-Za-z][\w.-]{0,40})?` +
		`(?i:args|argv|arguments|(command|cmd)|params|parameters|options)\\*["']?\s*[:=]`)
	// A field that can have the name of something else than a command.
	titleBefore = regexp.MustCompile(`(?i:path|name|file)\\*["']?\s*[:=][\s"'\\]*[\w./-]*$`)
	optionFirst = regexp.MustCompile(`^[\s\["'\\]*-`)

	// The commands of Percona Toolkit that connect to a database.
	toolkitName = regexp.MustCompile(`^pt-(?:archiver|config-diff|deadlock-logger|duplicate-key-checker|find|fk-error-logger|heartbeat|index-usage|kill|` +
		`mongodb-[a-z-]+|mysql-summary|online-schema-change|pg-summary|query-digest|(?:replica|slave)-[a-z]+|show-grants|stalk|summary|table-[a-z]+|` +
		`upgrade|variable-advisor|visual-explain)\b`)
	ipv6 = regexp.MustCompile(`^\[[0-9a-fA-F:.]{2,45}(?:%[\w.-]{1,16})?\]`)
	// A number that can be a measurement or a process ID, as in p=99 or p=12ms.
	measurement = regexp.MustCompile(`^\d{1,7}(?:\.\d{1,9})?(?:%|[a-zA-Z]{1,2})?$`)

	// A time: its hour with a date, and the rest behind it.
	hour  = regexp.MustCompile(`^(?:\d{4}-\d\d-\d\dT)?\d{1,2}$`)
	clock = regexp.MustCompile(`^\d\d(?::\d\d)?(?:[.,]\d{1,9})?(?:Z|[+-]\d\d:?\d\d)?\\*[\s"',;)\]]`)
	// The words in front of an account such as backup@localhost, and the ends of the names of its field.
	accountWords  = []string{"for", "of", "by", "from", "as", "to", "with", "user", "account"}
	accountFields = []string{"user", "account", "name", "login", "owner", "client", "host", "from", "by", "address", "email"}
)

// isKept returns true if what starts at i isn't a secret.
func isKept(s string, i int) bool {
	if strings.TrimLeft(s[i:], " \t\r\n\"'})]\\") == "" || yesOrNo.MatchString(s[i:]) && usingPassword.MatchString(before(s, i)) {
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
	if i == 0 || !isWord(s[i-1]) {
		return true
	}
	front := before(s, i)
	// Only a color is longer than \u0026.
	if s[i-1] != 'm' {
		front = front[max(0, len(front)-len(`\u0026`)):]
	}
	return strings.ContainsAny(front, "\\%\x1b") && escapeBefore.MatchString(front)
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
	for _, word := range []string{"by", "com", "tres", "over", "under", "sur", "multi", "low", "high", "band", "wrong"} {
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

// commandRules find secrets that only the name of a command marks.
var commandRules = []rule{
	command("curl|wget", option(`(?:-[a-zA-Z]{0,6}[ubU]|--user|--proxy-user|--cookie|--oauth2-bearer)`, `[ =]?\s*`)),
	command("redis-cli|valkey-cli|redis-benchmark|valkey-benchmark", option(`-a`, `\s+`)),
	command("mysql|mariadb|mongo|sshpass|xtrabackup|mariabackup|login", option(`-p`, `\s*`)),
	toolkit(command("pt-", option(`-p`, `\s*`), findDSNPassword)),
	command("mysqlsh", findUserInfo),
}

// commandMasker looks only for the secrets of commands.
var commandMasker = &Masker{triggers: newTriggers(commandRules)}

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
	expression("requirepass|masterauth", nil, `((?i:requirepass|masterauth)\\*["']?`+space+`+)`),
	expression("auth-pass|sentinel-pass|key-file-pass", nil, `((?i:auth-pass|sentinel-pass|key-file-pass)`+between+`)`),
	{words: []string{"auth"}, find: findAuth},
	expression(".auth(", nil, `(\.(?i:auth)\()`),
	expression("setuser", func(s string, i int) bool { return aclBefore.MatchString(before(s, i)) }, `((?i:setuser)`+between+`)`),
	{words: []string{"p="}, find: findToolkitDSN},

	// Addresses.
	{words: []string{"://", `:\`}, find: findURL},
	dsn(false, "@tcp(", "@tcp4(", "@tcp6(", "@udp(", "@unix(", "@cloudsql("),
	// These signs also stand in paths, so the name must not be a part of one.
	dsn(true, "@/", "@("),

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
		loc := re.FindStringSubmatchIndex(s[i:min(len(s), i+maxExpressionLength)])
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
	if isReplicationError(s, i) {
		return -1, i + 1
	}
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

// isReplicationError returns true for the AUTH in "MASTER AUTH failed: ERR ..." and "Unable to AUTH to MASTER: ..." of
// Valkey and Redis, which have the reason of an error behind them.
func isReplicationError(s string, i int) bool {
	for _, primary := range []string{"MASTER", "PRIMARY"} {
		if strings.HasPrefix(s[i:], "AUTH failed: ") && strings.HasSuffix(s[:i], primary+" ") ||
			strings.HasPrefix(s[i:], "AUTH to "+primary+": ") && strings.HasSuffix(s[:i], "Unable to ") {
			return true
		}
	}
	return false
}

// argumentFinder returns where the secret of the argument at i starts, or -1.
type argumentFinder func(s string, i int) int

// option finds the secret of a short option, also in a list of words. What can stand between them is the last parameter.
func option(pattern, behind string) argumentFinder {
	re := regexp.MustCompile(`^(?:` + pattern + `)(?:\\*["']` + space + `*,` + space + `*|,` + space + `*|\\*["']?` + behind + `)`)
	return func(s string, i int) int {
		if s[i] != '-' {
			return -1
		}
		loc := re.FindStringIndex(s[i:])
		if loc == nil {
			return -1
		}
		return i + loc[1]
	}
}

// command returns a rule for commands with a secret in an argument anywhere behind them, also as a list of words.
func command(words string, finders ...argumentFinder) rule {
	return rule{words: strings.Split(words, "|"), find: func(s, low string, i int) (int, int) {
		from := i
		for from < len(low) && from-i < maxNameLength && (isLower(low[from]) || low[from] == '_' || low[from] == '-') {
			from++
		}
		if strings.HasPrefix(low[from:], ".exe") {
			from += len(".exe")
		}
		if from == len(s) || strings.IndexByte(" \t\r\n\v\f\"'\\],", s[from]) < 0 || !startsWord(s, i) {
			return -1, i + 1
		}
		secretAt := func(i int) int {
			for _, find := range finders {
				at := find(s, i)
				if at >= 0 && !isKept(s, at) {
					return at
				}
			}
			return -1
		}
		if behindItem.MatchString(s[from:]) && startsItem(s, i) {
			return findInList(s, from, secretAt)
		}
		field := findArgumentsField(s, i, from)
		if field > 0 {
			end := commandEnd(s, field)
			return findArgument(s, field, end, frontInList, secretAt), end
		}
		loc := behindCommand.FindStringIndex(s[from:])
		if loc == nil {
			return -1, i + 1
		}
		from += loc[1]
		end := commandEnd(s, from)
		front := frontInList
		if strings.HasPrefix(low[i:], "login") {
			front = frontInLogin
		}
		return findArgument(s, from, end, front, secretAt), end
	}}
}

// toolkit limits a rule for "pt-" to the commands of Percona Toolkit.
func toolkit(r rule) rule {
	find := r.find
	r.find = func(s, low string, i int) (int, int) {
		if !toolkitName.MatchString(low[i:min(len(low), i+maxNameLength)]) {
			return -1, i + 1
		}
		return find(s, low, i)
	}
	return r
}

// findArgumentsField returns where the value of the field with the arguments starts, for a command from i to end, or 0.
func findArgumentsField(s string, i, end int) int {
	const maxDistance = 200

	loc := argumentsField.FindStringSubmatchIndex(s[end:min(len(s), end+maxDistance)])
	if loc == nil {
		return 0
	}
	value := end + loc[1]
	front := before(s, i)
	if loc[2] >= 0 && titleBefore.MatchString(front) &&
		!optionFirst.MatchString(s[value:min(len(s), value+maxDistance)]) {
		return 0
	}
	return value
}

// What stands in front of an argument. In "login ok (-provisioned)", the command is an ordinary word.
const (
	frontInText  = " \t\r\n\"'"
	frontInLogin = frontInText + ",["
	frontInList  = frontInLogin + "("
)

// findArgument returns where the first secret in an argument between from and end starts, or -1.
func findArgument(s string, from, end int, front string, secretAt func(i int) int) int {
	for from < end {
		if strings.IndexByte(front, s[from-1]) >= 0 {
			at := secretAt(from)
			if at >= 0 {
				return at
			}
		}
		next := strings.IndexAny(s[from:end], front)
		if next < 0 {
			break
		}
		from += next + 1
	}
	return -1
}

// findDSNPassword finds the password in a DSN of Percona Toolkit that starts at i, also behind an option with an equals sign.
func findDSNPassword(s string, i int) int {
	if s[i-1] == ',' {
		// Only a list without quotes comes here with a part of a DSN that isn't the first.
		return partValue(s, i)
	}
	end := dsnEnd(s, i)
	for k := i; k < end; k++ {
		if k > i && s[k-1] != ',' && s[k-1] != '=' {
			continue
		}
		at := partValue(s, k)
		if at >= 0 {
			return at
		}
	}
	return -1
}

// partValue returns where the password of p=x starts, or -1.
func partValue(s string, i int) int {
	const length = len("p=")

	if !strings.HasPrefix(s[i:], "p=") || i+length == len(s) || strings.IndexByte(" \t\r\n,", s[i+length]) >= 0 {
		return -1
	}
	return i + length
}

const dsnStops = " \t\r\n\"'()[]{}"

// dsnEnd returns the end of a DSN that goes on at i. A host can be an IPv6 address in brackets.
func dsnEnd(s string, i int) int {
	for i < len(s) {
		if s[i] == '[' && i > 0 && s[i-1] == '=' {
			loc := ipv6.FindStringIndex(s[i:min(len(s), i+maxNameLength)])
			if loc != nil {
				i += loc[1]
				continue
			}
		}
		if strings.IndexByte(dsnStops, s[i]) >= 0 {
			break
		}
		i++
	}
	return i
}

// dsnStart returns the start of the DSN in front of i.
func dsnStart(s string, i int) int {
	for i > 0 {
		if s[i-1] == ']' {
			from := max(0, i-maxNameLength)
			open := from + strings.LastIndexByte(s[from:i], '[')
			if open > from && s[open-1] == '=' && len(ipv6.FindString(s[open:i])) == i-open {
				i = open
				continue
			}
		}
		if strings.IndexByte(dsnStops, s[i-1]) >= 0 {
			break
		}
		i--
	}
	return i
}

// findUserInfo finds the password in user:x@host, also behind an option with an equals sign.
func findUserInfo(s string, i int) int {
	start, user := i, i
	for ; i < len(s) && i-user < maxNameLength && (isNameChar(s[i]) || strings.IndexByte("%+=", s[i]) >= 0); i++ {
		if s[i] == '=' {
			user = i + 1
		}
	}
	if i == user || i+1 >= len(s) || s[i] != ':' {
		return -1
	}
	name := s[user:i]
	i++
	rest := s[i:min(len(s), i+maxDSNLength)]
	quote := quoteAt(rest)
	if quote == "" && strings.IndexByte(" \t\r\n/\\", rest[0]) >= 0 || hour.MatchString(name) && clock.MatchString(rest) {
		return -1
	}
	end := strings.IndexAny(rest, "@\n")
	if end < 0 || rest[end] != '@' {
		return -1
	}
	text := rest[:end]
	switch {
	case quote != "" && (strings.Count(text, quote) == 1 || strings.HasSuffix(text, quote)):
		return i
	case port.MatchString(rest) && strings.ContainsAny(text, frontInText) && (!isArgument(s, start, text) || endsWithAccount(text)):
		return -1
	case isArgument(s, start, text) || isBehindURI(s, user) || !endsWithAccount(text):
		return i
	default:
		// Another account follows, as in "util:dump finished for backup@localhost".
		return -1
	}
}

// quoteAt returns the quote that the text starts with, and the backslashes in front of it.
func quoteAt(text string) string {
	quote := strings.TrimLeft(text, `\`)
	if quote == "" || quote[0] != '"' && quote[0] != '\'' {
		return ""
	}
	return text[:len(text)-len(quote)+1]
}

// isBehindURI returns true for the value of an option that is always an address.
func isBehindURI(s string, i int) bool {
	front := before(s, i)
	option := strings.TrimRight(front, ` ="'\`)
	return option != front && (strings.HasSuffix(option, "--uri") || strings.HasSuffix(option, "connect"))
}

// endsWithAccount returns true if the text ends with the user of another account, as in "finished for backup" or "a user=backup".
func endsWithAccount(text string) bool {
	const blank, quotes = " \t\r\n", "\"'\\"

	user := len(text)
	for user > 0 && (isNameChar(text[user-1]) || strings.IndexByte("%+", text[user-1]) >= 0) {
		user--
	}
	front := strings.TrimRight(before(text, user), quotes)
	rest := strings.TrimRight(front, blank)
	words, isField := accountWords, strings.HasSuffix(rest, "=") || strings.HasSuffix(rest, ":")
	switch {
	case isField:
		words = accountFields
		rest = strings.TrimRight(rest[:len(rest)-1], blank+quotes)
	case rest == front:
		return false
	}
	start := len(rest)
	for start > 0 && isNameChar(rest[start-1]) {
		start--
	}
	// The first word is a part of the password.
	if start == 0 {
		return false
	}
	word := lower(rest[start:])
	return slices.ContainsFunc(words, func(w string) bool { return word == w || isField && strings.HasSuffix(word, w) })
}

// isArgument returns true if the argument at start is in quotes that don't end in the text between its ":" and "@".
func isArgument(s string, start int, text string) bool {
	if s[start-1] != '"' && s[start-1] != '\'' {
		return false
	}
	front := before(s, start-1)
	quote := s[start-1-len(front)+len(strings.TrimRight(front, `\`)) : start]
	end := strings.Index(text, quote)
	for end > 0 && text[end-1] == '\\' {
		next := strings.Index(text[end+len(quote):], quote)
		if next < 0 {
			return true
		}
		end += len(quote) + next
	}
	return end < 0 || end+len(quote) == len(text)
}

// findToolkitDSN finds the password in a DSN of Percona Toolkit such as h=db1,u=root,p=x without the name of a command. The
// names of its parts have one letter. A label such as "DSN:" or an option can stand in front.
func findToolkitDSN(s, _ string, i int) (int, int) {
	const names = "AabDFhiLmpPsStu"

	start, end := dsnStart(s, i), dsnEnd(s, i)
	at := -1
	// Which names the parts have, if one has a name that isn't from a DSN, and if a value is more than a number.
	var found [256]bool
	var letter, word, text bool
	named := true
	for k := start; k < end; k++ {
		if k == start || s[k-1] == ',' {
			word = word || !named
			named = false
		}
		if k+1 >= end || s[k+1] != '=' || !isLetter(s[k]) || k > start && strings.IndexByte("=,:>", s[k-1]) < 0 {
			continue
		}
		named = true
		found[s[k]] = true
		letter = letter || strings.IndexByte(names, s[k]) < 0
		switch s[k] {
		case 'p':
			if at < 0 {
				at = partValue(s, k)
			}
		case 'h', 'u', 'S', 'F', 'D':
			text = text || !measurement.MatchString(part(s, k, end))
		}
	}
	word = word || !named
	host := found['h'] || found['u'] || found['S'] || found['F']
	if at < 0 || !host && !found['D'] {
		return -1, end
	}
	// In "p=99,D=120ms,qps=500" and "u=app,d=shop,p=812", p isn't a password.
	isDSN := !letter && (text || !word && (host || found['t']))
	if !isDSN && measurement.MatchString(part(s, at-len("p="), end)) {
		return -1, end
	}
	return at, end
}

// part returns the value of the part x=value at i in a DSN that ends at end.
func part(s string, i, end int) string {
	value, _, _ := strings.Cut(s[i+len("x="):end], ",")
	return value
}

// startsItem returns true if the word at i starts an item in a list of words. It can have a path and a quote in front.
func startsItem(s string, i int) bool {
	s = s[max(0, i-maxNameLength):i]
	if strings.HasSuffix(s, "/") {
		for s != "" && (isNameChar(s[len(s)-1]) || s[len(s)-1] == '/') {
			s = s[:len(s)-1]
		}
	}
	if strings.HasSuffix(s, `"`) || strings.HasSuffix(s, "'") {
		s = strings.TrimRight(s[:len(s)-1], `\`)
	}
	for {
		s = strings.TrimRight(s, " \t\r\n")
		escape := strings.TrimRight(s, "nrt")
		if len(s)-len(escape) != 1 || !strings.HasSuffix(escape, `\`) {
			break
		}
		s = strings.TrimRight(escape, `\`)
	}
	return s != "" && strings.IndexByte("[({,", s[len(s)-1]) >= 0
}

// findInList finds the secret of an option in a list of words such as ["mysql", "-px"], and returns also where the list ends.
// Behind i, the list goes on with the end of an item. Without quotes, only a whole item is an option.
func findInList(s string, i int, secretAt func(i int) int) (int, int) {
	starts := false
	for i < len(s) {
		next := i
		for next < len(s) && s[next] == '\\' {
			next++
		}
		if next == len(s) {
			break
		}
		escaped := next > i
		c := s[next]
		switch {
		case c == ']' || c == '\n' && !starts:
			field := findArgumentsField(s, next, next)
			if field == 0 {
				return -1, next
			}
			end := commandEnd(s, field)
			return findArgument(s, field, end, frontInList, secretAt), end
		case strings.IndexByte(",[({", c) >= 0:
			starts = true
		case strings.IndexByte(" \t\r\n", c) >= 0 || escaped && strings.IndexByte("nrt", c) >= 0:
		case starts && (c == '"' || c == '\''):
			end := itemEnd(s, next+1, s[i:next+1])
			at := findArgument(s, next+1, end, frontInText, secretAt)
			if at >= 0 {
				return at, end
			}
			starts = false
			next = end - 1
		case starts:
			at := secretAt(next)
			if at >= 0 {
				return at, next
			}
			starts = false
		default:
			starts = false
		}
		i = next + 1
	}
	return -1, len(s)
}

// itemEnd returns the end of an item from i on whose quote can have backslashes in front. Without one, the item ends with the line.
func itemEnd(s string, i int, quote string) int {
	for from := i; ; {
		j := strings.Index(s[from:], quote)
		if j < 0 {
			break
		}
		from += j + len(quote)
		if s[from-len(quote)-1] != '\\' {
			return from
		}
	}
	j := strings.IndexByte(s[i:], '\n')
	if j < 0 {
		return len(s)
	}
	return i + j
}

// commandEnd returns the end of a command. It goes on behind a line break in quotes, and behind a line that ends with a backslash.
func commandEnd(s string, i int) int {
	for {
		j := strings.IndexAny(s[i:], "\n\"'")
		if j < 0 {
			return len(s)
		}
		i += j
		switch {
		case s[i] == '\n':
			if !strings.HasSuffix(strings.TrimSuffix(s[:i], "\r"), `\`) {
				return i
			}
		case strings.IndexByte(" \t\n=", s[i-1]) >= 0:
			i = quoteEnd(s, i)
		}
		i++
	}
}

// quoteEnd returns where the quote that opens at i closes, or i when it doesn't.
func quoteEnd(s string, i int) int {
	for j := i + 1; j < len(s); j++ {
		switch {
		case s[j] == s[i]:
			return j
		case s[j] == '\\' && s[i] == '"':
			j++
		}
	}
	return i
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

// dsn returns a rule for user:x@tcp(host), user:x@/db and the like. The secret starts behind the first name with a colon on
// the line, up to 512 characters in front of the sign. It reads a line once for all signs on it.
func dsn(noPath bool, signs ...string) rule {
	return rule{words: signs, inFront: true, find: func(s, low string, i int) (int, int) {
		start := strings.LastIndexByte(s[:i], '\n') + 1
		end := strings.IndexByte(s[i:], '\n')
		if end < 0 {
			end = len(s)
		} else {
			end += i
		}
		at := nextPassword(s, low, start, start, end, noPath)
		for at >= 0 {
			if at < i && (at < i-maxDSNLength || isKept(s, at)) {
				at = nextPassword(s, low, start, at, end, noPath)
				continue
			}
			if at < i {
				return at, end
			}
			i = nextSign(low, i+1, end, signs)
			if i < 0 {
				break
			}
		}
		return -1, end
	}}
}

// nextSign returns where the next sign between i and end starts, or -1.
func nextSign(low string, i, end int, signs []string) int {
	for {
		j := strings.IndexByte(low[i:end], '@')
		if j < 0 {
			return -1
		}
		i += j
		if slices.ContainsFunc(signs, func(sign string) bool { return strings.HasPrefix(low[i:end], sign) }) {
			return i
		}
		i++
	}
}

// nextPassword returns what follows the next colon from i on that can stand between a user and a password, or -1. The line is
// from start to end.
func nextPassword(s, low string, start, i, end int, noPath bool) int {
	for c := i; ; c++ {
		j := strings.IndexByte(s[c:end], ':')
		if j < 0 || c+j+1 == end {
			return -1
		}
		c += j
		if s[c+1] == '/' || s[c+1] == '\\' {
			loc := slashes.FindStringIndex(s[c:end])
			if loc != nil {
				at := c + loc[1]
				isURL := noPath || strings.HasSuffix(low[:c], "http") || strings.HasSuffix(low[:c], "https")
				if !isURL && at < end && strings.IndexByte(" \t", s[at]) < 0 {
					return at
				}
				c = at - 1
				continue
			}
		}
		behindTime := timeEnd(s, c)
		if behindTime > 0 {
			c = behindTime - 1
			continue
		}
		if strings.IndexByte(" \t", s[c+1]) < 0 && isBehindUser(s, start, c, noPath) {
			return c + 1
		}
	}
}

// isBehindUser returns true if the colon at c can stand behind the user of a DSN. The user can be empty.
func isBehindUser(s string, start, c int, noPath bool) bool {
	if c == start || strings.IndexByte(" \t\"'=(,[\\", s[c-1]) >= 0 {
		// A colon behind a name in quotes is one of JSON.
		name := strings.TrimRight(s[start:c], `\"'`)
		return strings.IndexByte("\"'\\", s[c+1]) < 0 && (len(name) == c-start || name == "" || !isWord(name[len(name)-1]))
	}
	user := c
	for user > start && (isNameChar(s[user-1]) || s[user-1] == '@') {
		user--
	}
	return !noPath || user < c && (user == start || s[user-1] != '/')
}

// timeEnd returns the end of a time such as 10:00 or 10:00:01.123Z whose first colon is at c, or 0 when there is none.
func timeEnd(s string, c int) int {
	const (
		pair  = len("00")
		group = len(":00")
	)

	digits := func(i int) bool {
		return i >= 0 && i+1 < len(s) && isDigit(s[i]) && isDigit(s[i+1])
	}
	if !digits(c-pair) || !digits(c+1) {
		return 0
	}
	if c >= group && strings.IndexByte("-./@:+", s[c-group]) >= 0 {
		return 0
	}
	end := c + group
	if end < len(s) && s[end] == ':' && digits(end+1) {
		end += group
	}
	if end < len(s) && (s[end] == '.' || s[end] == ',') {
		end++
		for end < len(s) && isDigit(s[end]) {
			end++
		}
	}
	switch {
	case end < len(s) && s[end] == 'Z':
		end++
	case end < len(s) && (s[end] == '+' || s[end] == '-') && digits(end+1):
		end += group
		if end < len(s) && s[end] == ':' {
			end++
		}
		if digits(end) {
			end += pair
		}
	}
	if end < len(s) && strings.IndexByte(" \t\r\"'`])},;|\\", s[end]) < 0 || c >= group && s[c-group] != 'T' && !startsWord(s, c-pair) {
		return 0
	}
	return end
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
