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

// rule hides a part of a line. Each rule reads the original line and all parts are joined, so a rule can't undo another one.
type rule struct {
	name string
	// One of them is in each line that the rule matches, in lower case. The expression runs only on such a line.
	words []string
	// The hidden part is the first group that matches, or the whole match without a group.
	re *regexp.Regexp
	// rest hides also everything behind the part, because nobody knows where the secret ends.
	rest bool
}

// rest returns a rule that hides everything behind a marker, such as "password=". The expression has here where the secret starts.
func rest(name, words, re string) rule {
	return rule{name, strings.Split(words, "|"), regexp.MustCompile(re), true}
}

// part returns a rule that hides only a complete secret, such as a token.
func part(name, words, re string) rule {
	return rule{name, strings.Split(words, "|"), regexp.MustCompile(re), false}
}

const (
	here = `()`

	// A blank or a line break, which a text inside another one has as an escape.
	space = `(?:\s|\\+[nrt\s])`
	// A color of a terminal.
	color = `(?:\x1b|\\+u001[bB]|\\+x1[bB]|\\+033|\\+e)\[[0-9;]*m`
	// The colon in front of a password in an address. Behind a name in quotes, it's one of JSON.
	behindUser   = `[^\s"'\\=(,\[]:`
	behindNoUser = `(?:^|[\s"'\\=(,\[]):`

	// The start of a word, also behind an escape such as \n, \u0026 or %3D, or behind a color.
	start = `(?:^|[^A-Za-z]|\\[nrt]|[0-9][a-fA-F]|[0-9;\[]m)`
	// What stands in front of a whole name.
	before = `(?:^|\W|\\[nrt]|[%u0-9][0-9a-fA-F]{2}|[0-9;\[]m)`
	// What stands in front of an argument.
	front = `(?:^|[\s"'` + "`" + `\[,(={]|\\[nrt]|[0-9;\[]m)`
	// The end of a word and what stands between it and the next one, also in a list such as ["requirepass", "x"].
	next = `\\*["']?(?:` + space + `|,)+`
	// What stands between a name and its value: closing quotes and brackets, colors, blanks and a sign.
	closing = `(?:\\*["'` + "`" + `*]|\[\d*\]|[\]()]|` + color + `){0,4}` + space + `*`
	equals  = `=>|->|:=|=|>|-?\\+u003[aAdDeE]|%3[aAdD]`
	blanks  = `(?:\s|` + color + `)*`

	// A word that makes the name around it the name of a secret.
	longWord = `(?i:password|passwd|passphrase|passcode|secret|token|credential|authorization|cookie|signature|requirepass|masterauth|primaryauth|` +
		`(?:api|access|private|encrypt|encryption|account|signing|shared|master)[._ -]?key)`
	// A short word must end the name or a part of it: dbpass, passHash, DB_PASS_2, but not passenger.
	shortWord = `(?:(?i:pass|pwd|pw)(?:[_.\d-][\w.-]*)?|(?:(?i:pas)s|(?i:pw)d|(?i:p)w)[A-Z][\w.-]*|` + start + `(?i:sig)(?:[_.\d-][\w.-]*)?)`
	// The last word of an environment variable, such as TLS_KEY.
	variable = `[A-Z0-9]_(?:KEY|AUTH)`

	longWords  = "passw|passp|passc|secret|token|credential|authorization|cookie|signature|requirepass|masterauth|primaryauth|key"
	shortWords = "pass|pwd|pw|sig"
)

// secretField matches the name of a field whose whole value is a secret, such as password, user[pwd] or TLS_KEY.
var secretField = part("field", longWords+"|"+shortWords+"|auth", longWord+`|`+shortWord+`(?:[^A-Za-z]|$)|`+variable+`(?:[^\w-]|$)|(?:^|["'])(?i:auth)(?:["'\\]|$)`)

// fixedTexts are complete texts without a place for a secret, which the rules don't read. Each one can show a secret that a rule
// would hide, so it has to be a whole phrase of a known program.
var fixedTexts = []rule{
	part("place in source code", ".go:|.cc:|.cpp:|.c:|.h:|.py:|.rs:|.js:|.ts:|.java:|.rb:", `([\w/-]+\.(?:go|cc|cpp|c|h|py|rs|js|ts|java|rb):\d{1,6})(?:[\])\s,:]|$)`),
	// The colons of a time don't stand behind the user of an address.
	part("time", "@tcp|@udp|@unix|@cloudsql|@(|@/", `(?:^|[\s"'=(\[]|\\[nrt]|\dT)(\d\d:\d\d(?::\d\d)?(?:[.,]\d+)?(?:Z|[+-]\d\d:?\d\d)?)(?:[\s"'\]),;|\\]|$)`),
	part("type of C++", "::", `(?:Pass|Pwd|Sig)(?:[A-Z]\w*)?::[A-Za-z_]\w*`),
	part("error of MySQL", "(using password: ", `\(using password: (?:YES|NO)\)`),
	part("replication of Valkey", "auth failed: |unable to auth to ", `\b(?:MASTER|PRIMARY) AUTH failed: |Unable to AUTH to (?:MASTER|PRIMARY): (?:-WRONGPASS )?`),
	part("start of a sudo line", " ; pwd=/", `TTY=\S+ ; PWD=/[^\s;]* ; (?:OLDPWD=/[^\s;]* ; )?USER=`),
}

// namedRules returns the rules for a name without a sign between it and its value.
func namedRules(words, name string) []rule {
	return []rule{
		rest("item behind a name", words, `["']`+name+`\\*["']\s*,\s*`+here),
		rest("field behind a name", "value", `(?i:name|key)\\*["']?\s*[:=]\s*\\*["']?`+name+`[\s\S]{0,300}?(?i:value)\\*["']?\s*[:=]\s*`+here),
		rest("option", words, before+`--?`+name+`(?:=|`+next+`)`+here),
	}
}

// adminRules returns the rules for the names of an admin: badge_no also finds user.badge_no, but not badge_no2.
func adminRules(words, name string) []rule {
	const behind = `(?:\.[\w.-]*)?`
	value := rest("name of the admin", words, before+name+behind+closing+`(?:`+equals+`|:)`+blanks+here)
	return append(namedRules(words, `(?:[\w.-]*\W)?`+name+behind), value)
}

// builtInRules find secrets in a free text.
var builtInRules = slices.Concat(namedRules(longWords+"|"+shortWords+"|auth",
	`[\w.-]*(?:`+longWord+`[\w.-]*|`+shortWord+`|`+variable+`|(?i:auth|sig(?:[_.\d-][\w.-]*)?))`), []rule{
	// Names with a value behind them.
	rest("name", longWords, longWord+`[\w.-]*`+closing+`(?:`+equals+`|:)`+blanks+here),
	rest("short name", shortWords, shortWord+closing+`(?:`+equals+`|:)`+blanks+here),
	rest("variable", "_key|_auth|\"auth|'auth", `(?:`+variable+`|["'](?i:auth))`+closing+`(?:`+equals+`|:)`+blanks+here),

	// SQL.
	rest("SQL password", "password", `(?i:password)(?:`+space+`+|`+space+`*\(`+space+`*)[Ee]?`+here+`\\*["'$]`),
	rest("SQL password without a blank", "password", `(?:^|[^"'])(?i:password)`+here+`\\*["'$][^\s,.;:)\]}]`),
	rest("SQL set password", "password", `(?i:set`+space+`+password`+space+`+for`+space+`)[^=]*=[ \t]*`+here),
	rest("SQL identified", "identified", `(?:`+
		`(?i:identified`+space+`+(?:(?:with|via)`+space+`+\S+`+space+`+)?(?:by|as|using)`+space+`*)`+here+`(?:\\*["'`+"`"+`$]|0x|(?i:password))|`+
		`IDENTIFIED`+space+`+(?:(?:WITH|VIA)`+space+`+\S+`+space+`+)?(?:BY|AS|USING)`+space+`+`+here+`)`),
	rest("generated password", "password", `password is generated for \S+: `+here),

	// Commands and settings of Valkey, Redis and other servers.
	rest("setting", "requirepass|masterauth|primaryauth|auth-pass|sentinel-pass|key-file-pass",
		`(?:(?i:requirepass|masterauth|primaryauth)\\*["']?`+space+`+|(?i:auth-pass|sentinel-pass|key-file-pass)`+next+`)`+here),
	rest("AUTH", "auth", `(?:`+start+`AUTH2?`+next+`|"(?i:auth)\\*"(?:`+space+`|,)+|`+
		`\.(?i:auth)\(|(?:>|\\+u003[eE])\s*(?i:auth)\s+|(?i:hello)\s+\d\s+(?i:auth)\s+|(?m:^)[ \t]*auth[ \t]+)`+here),
	rest("ACL SETUSER", "setuser", `(?is:acl\W.{0,40}?setuser)`+next+here),

	// Addresses.
	rest("DSN", "@tcp|@udp|@unix|@cloudsql|@(|@/", `(?:`+behindUser+here+`(?:[^\s/]|/[^\s/])|`+behindNoUser+here+`(?:[^\s/"'\\]|/[^\s/]))`+
		`[^\n]*@(?:(?i:tcp[46]?|udp|unix|cloudsql)?\(|/)`),
	rest("DSN behind a scheme", "@tcp|@udp|@unix|@cloudsql", `:\\*/\\*/`+here+`[^\s/][^\n]*@(?i:tcp[46]?|udp|unix|cloudsql)\(`),
	rest("DSN of Percona Toolkit", "p=", `(?:^|[\s"'=,:({\[])p=`+here+`[^\s,]`),
	// Without the "@" of an address, what stands behind the colon is a port.
	rest("URL with an open password", "//|/\\", `:\\*/\\*/`+here+`(?:[^\s/:\["'][^\s/:"']*(?:@["'][^\s"']*["'])?)?:`+
		`(?:(?:(?:[^\s\d"]|\d{1,5}(?:[^\d/?#\s"'),;:\]}\\.]|\.\S)|\d{6})[^\s"]*(?:[^\S\n]|")|[^\S\n]|\d*(?:"|['<>{}]\S))[^\n]*@|\d+ [^\s@]+@)`),
	part("URL", "//|/\\", `:\\*/\\*/([^\s"]*)@`),

	// Tokens and hashes that show by themselves what they are. The secret key stands behind the ID of an AWS key.
	rest("AWS", "akia|asia", here+`(?:AKIA|ASIA)[A-Z0-9]{16}`),
	rest("bearer", "bearer", `(?i:bearer)\s+`+here+`[^\s"']{6}`),
	rest("caching_sha2_password", "$a$", here+`\$A\$\d{3}\$`),
	part("GitHub", "ghp_|gho_|ghu_|ghs_|ghr_|github_pat_", `(?:gh[pousr]|github_pat)_[A-Za-z0-9_]{16,}`),
	part("GitLab", "glpat-|gldt-|glrt-|glcbt-|glptt-|glft-|glsoat-|glimt-|glagent-", `gl(?:pat|dt|rt|cbt|ptt|ft|soat|imt|agent)-[A-Za-z0-9_.-]{16,}`),
	part("Slack", "xox|xapp-|hooks.slack.com", `(?:xox[a-z][.-]|xapp-)[A-Za-z0-9%/+.-]{6,}|hooks\.slack\.com\\*/(\S+)`),
	part("Grafana and PMM", "glsa_|glc_|pmmat_", `(?:glsa|glc|pmmat)_[A-Za-z0-9_=+/-]+`),
	part("JWT", "eyj|eya|ew0|ewo", `(?:ey[JA]|ew[0o])[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]*\.[A-Za-z0-9_-]*`),
	part("private key", "-----begin ", `-----BEGIN [A-Z0-9 ]{0,40}PRIVATE KEY(?s:.*?)(?:-----END[^-]*-----|\z)`),
	part("Stripe", "sk_live_|sk_test_", `sk_(?:live|test)_[A-Za-z0-9]{16,}`),
	part("Stripe, restricted", "rk_live_|rk_test_", `rk_(?:live|test)_[A-Za-z0-9]{16,}`),
	part("OpenAI and others", "sk-", start+`(sk-[A-Za-z0-9_.-]{20,})`),
	part("Google", "aiza", `AIza[A-Za-z0-9_-]{30,}`),
	part("Google OAuth client", "gocspx-", `GOCSPX-[A-Za-z0-9_-]{20,}`),
	part("Google OAuth", "ya29.", `ya29\.[A-Za-z0-9_-]{20,}`),
	part("npm", "npm_", `npm_[A-Za-z0-9]{30,}`),
	part("Vault", "hvs.|hvb.|hvr.", `hv[sbr]\.[A-Za-z0-9_-]{20,}`),
	part("Vault, older", "s.", `s\.[A-Za-z0-9]{24}\b`),
	part("SendGrid", "sg.", `SG\.[A-Za-z0-9_-]{16,}[A-Za-z0-9_.-]*`),
	part("bcrypt and argon2", "$2|$argon2", `\$2[abxy]?\$\d\d\$\S+|\$argon2(?:id|i|d)\$\S+`),
	part("crypt", "$1$|$5$|$6$|$y$|$apr1$", `\$(?:1|5|6|y|apr1)\$[^\s$]+\$\S*`),
	part("mysql_native_password", "*", `\*[0-9A-F]{40}\b`),
	part("PostgreSQL", "scram-sha-", `SCRAM-SHA-(?:256|1)\$\d+:\S+`),
	part("PostgreSQL MD5", "md5", start+`(md5[0-9a-f]{32})\b`),
})

// command hides everything behind an option of a command. They can also be in different fields.
type command struct {
	words        []string
	name, option *regexp.Regexp
}

func options(words, name, option string) command {
	return command{
		strings.Split(words, "|"),
		// In front of a comma, the name is a command in a list, in JSON and with a field for arguments, but not in service_name="mysql".
		regexp.MustCompile(before + `(?i:` + name + `)[\w.-]*` + here + `(?:\\*["']?(?:` + space + `|` + color + `|[\]>]|\\+u003[eE])|$|` +
			`\\*["']?,[^\n]*?` + argumentName + `\\*["']?\s*[:=])|` +
			`(?:^|[\[({,:])` + space + `*\\*["']?[\w./-]*?(?i:` + name + `)[\w.-]*` + here + `\\*["']?,`),
		regexp.MustCompile(front + `(?:` + option + `)`),
	}
}

const (
	// What can stand between an option and its value. Behind the letter of a short option, nothing has to.
	behindShort = `(?:\\*["'](?:` + space + `|,)+|(?:` + space + `|[=,])*)` + here
	behindLong  = `(?:` + next + `|\\*["']?\]|=)` + here
)

// argumentName is the end of the name of a field with arguments, such as command_line and commandLine.
const argumentName = `(?i:args?|argv|arguments?|(?:cmd|command)[_-]?line|command|cmd|params|parameters|options|opts|flags)`

var commands = []command{
	options("curl|wget", `curl|wget`, `-[a-zA-Z]{0,6}[ubU]`+behindShort+`|--(?:user|proxy-user|cookie|oauth2-bearer)`+behindLong),
	options("redis|valkey", `(?:redis|valkey)-(?:cli|benchmark)`, `(?:-a|(?i:auth))`+next+here),
	options("mysql|mariadb|mongo|sshpass|backup|login", `mysql|mariadb|mongo|sshpass|xtrabackup|mariabackup|login`, `-p`+behindShort),
	options("pt-", `pt-[a-z]`, `(?:-p|(?:[^\s]*,)?p=)`+behindShort),
	// MySQL Shell takes an account without a scheme, such as root:x@db1.
	options("mysqlsh", `mysqlsh`, `(?:--?[\w-]+=)?\\*["']?[\w.%+=-]*[A-Za-z][\w.%+-]*:`+here+`[^\n]*@`),
}
