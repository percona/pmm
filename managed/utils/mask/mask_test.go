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
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newMasker(tb testing.TB, cfg Config) *Masker {
	tb.Helper()

	m, err := New(cfg)
	require.NoError(tb, err)
	return m
}

const (
	letters  = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz"
	alphanum = letters + "0123456789"
	// What a password can hold too. Each of these ends a value in some notation.
	punctuation = ` "'\,;:&@/#%$()[]{}<>=|!?*+~^` + "`"
)

func random(charset string, n int) string {
	b := make([]byte, n)
	for i := range b {
		b[i] = charset[rand.IntN(len(charset))]
	}
	return string(b)
}

// randomSecret returns a password with quotes, blanks and punctuation in it.
func randomSecret() string {
	return random(letters, 1) + random(alphanum+punctuation+punctuation, 18) + random(alphanum, 5)
}

// requireMasked fails when 4 characters in a row of the secret are left, that aren't part of the text around it.
func requireMasked(t *testing.T, m *Masker, text, around, secret string) {
	t.Helper()

	masked := m.Text(text)
	require.Contains(t, masked, Mark, text)
	readable := strings.ReplaceAll(masked, Mark, "\n")
	for i := range len(secret) - 3 {
		part := secret[i : i+4]
		if !strings.Contains(around, part) {
			require.NotContains(t, readable, part, "%s\nis stored as\n%s", text, masked)
		}
	}
	require.Equal(t, masked, m.Text(masked), "masking twice, of %s", text)
	require.True(t, utf8.ValidString(masked))
}

func lines(tb testing.TB, name string) []string {
	tb.Helper()

	b, err := os.ReadFile(filepath.Join("testdata", name))
	require.NoError(tb, err)
	res := strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")
	require.NotEmpty(tb, res)
	return res
}

func asJSON(tb testing.TB, v any) string {
	tb.Helper()

	b, err := json.Marshal(v)
	require.NoError(tb, err)
	return string(b)
}

// wrappings are the ways in which a text gets into a log line.
func wrappings(tb testing.TB, text string) []string {
	tb.Helper()

	inner := asJSON(tb, map[string]any{"msg": text, "user": "bob"})
	return []string{
		text,
		"2026-12-31T10:00:00Z INFO db1 " + text,
		"first line\n" + text,
		"first line\r\n" + text + "\nlast line",
		inner,
		asJSON(tb, []any{"ok", text}),
		asJSON(tb, map[string]any{"line": inner}),
		"payload " + inner,
		asJSON(tb, map[string]any{"line": "first line\n" + text}),
		"sent " + asJSON(tb, map[string]any{"line": "first line\n" + text}),
		// JSON that was cut.
		strings.TrimSuffix(inner, "}"),
	}
}

// samples are texts of each kind that must be masked. SECRET stands for the secret.
var samples = []string{
	// Commands.
	"curl -u bob:SECRET http://app/", "curl -sSu bob:SECRET http://app/", "curl -ubob:SECRET http://app/", "curl --user bob:SECRET http://app/",
	"curl http://app/ --proxy-user bob:SECRET", "curl -b sid=SECRET http://app/", "curl --cookie sid=SECRET http://app/",
	"curl --oauth2-bearer SECRET http://app/", "curl -s \\\n  -u bob:SECRET http://app/", "curl --user=bob:SECRET http://app/",
	"wget -u SECRET http://app/", "wget --user bob --password SECRET http://app/", "/usr/bin/curl -k -U bob:SECRET http://app/",
	"redis-cli -h db1 -a SECRET ping", "valkey-cli -a SECRET ping", "redis-cli --pass SECRET ping",
	"mysql -u root -pSECRET", "mysql -uroot -h db1 -p SECRET app", "mysqldump -uroot -pSECRET app", "mysqladmin -pSECRET status",
	"mariadb -pSECRET", "mongo -u admin -p SECRET", "mongosh db1 -u admin -p SECRET", "mongodump -p SECRET", "mongorestore -p SECRET",
	"sshpass -p SECRET ssh db1", "sshpass -pSECRET ssh db1", "xtrabackup --backup -u root -pSECRET", "xtrabackup --backup --password=SECRET",
	"docker login -u bob -p SECRET registry", "podman login -p SECRET registry", "helm registry login -u bob -p SECRET registry",
	"AUTH SECRET", "AUTH default SECRET", `"AUTH" "default" "SECRET"`, "ACL SETUSER bob on >SECRET ~* +@all", "HELLO 3 AUTH default SECRET",
	`"ACL" "SETUSER" "bob" "on" ">SECRET"`,
	`db.auth("bob", "SECRET")`, `db.auth({user: "bob", pwd: "SECRET"})`, "requirepass SECRET", "masterauth SECRET", "CONFIG SET requirepass SECRET",
	"sentinel auth-pass mymaster SECRET",
	"curl -d '{\n\"a\": 1\n}' -u bob:SECRET http://app/", "curl -H \"X: 1\n2\" -u bob:SECRET http://app/",
	// Commands as a list.
	`argv: ["curl", "-u", "bob:SECRET"] failed`, `"Cmd": ["redis-cli", "-a", "SECRET"], "Tty": false`, `["mysql","-uroot","-pSECRET"] failed`,
	`exec {"args":["mysql","-uroot","-pSECRET"]} (pid 4)`, `{"args":["redis-cli","-a","SECRET"]} done`, `cmd=['redis-cli', '-a', 'SECRET'] failed`,
	`argv: [curl, -s, -u, bob:SECRET] failed`, `argv: ["curl" "-u" "bob:SECRET"] failed`, "argv: [\n  \"mysql\",\n  \"-u\",\n  \"root\",\n  \"-pSECRET\"\n] failed",
	`argv: ["mysql", "-e", "select a[1]", "-pSECRET"] failed`, `["/usr/bin/mysql","-uroot -pSECRET"] failed`, `[docker, exec, db1, mysql, -pSECRET] failed`,
	"exec mysql [-pSECRET -uroot]", "mysqlsh [root:SECRETTOKEN@db1]", "mysqldump (-pSECRET)", "docker login [-p SECRET -u bob]",
	`{"path":"/usr/bin/mysql","command":["-pSECRET"]}`, `{"name":"mysql","command":["-uroot","-pSECRET"]}`,
	`level=error path=/usr/bin/mysql command="-uroot -pSECRET"`,
	`run('mysql', '-uroot', '-pSECRET')`, `argv: [redis-cli,-a,SECRET] failed`, `["docker","login","-u","bob","-p","SECRET","registry"] failed`,
	`argv: ["mysqldump", "--password", "SECRET"] failed`, `argv: ["ACL", "SETUSER", "bob", "on", ">SECRET"] failed`, `argv: ["SENTINEL", "SET", "db1", "auth-pass", "SECRET"] failed`,
	// The name of the command and its arguments in two fields. TestSplitCommands has them as JSON.
	`run {"command":["mysql"],"args":["-uroot","-pSECRET"]} failed`, `run {"cmd":"redis-cli","args":["-a","SECRET"]} failed`,
	`run {"cmd":"curl","args":"-u bob:SECRET http://a"} failed`, `run {"Path":"/usr/bin/mysql", "Args":["-pSECRET"]} failed`,
	`{\"command\":[\"mysql\"],\"args\":[\"-pSECRET\"]} failed`, `command=["mysql","-h","db1"] args=["-uroot","-pSECRET"]`,
	`cmd=curl args="-u bob:SECRET http://a"`, "Entrypoint:[mysql] Cmd:[-pSECRET]", "command: [mysql]\nargs: [-uroot, -pSECRET]",
	// Percona Toolkit.
	"pt-table-checksum h=db1,P=3306,u=root,p=SECRET", "pt-online-schema-change --execute D=a,t=b,h=db1,u=root,p=SECRET", "pt-table-sync --execute h=db1 h=db2,p=SECRET",
	"pt-table-checksum --recursion-method dsn=h=db1,D=percona,t=dsns,p=SECRET", "pt-archiver --source h=db1,D=a,t=b --dest p=SECRET", "pt-query-digest -pSECRET slow.log",
	"pt-query-digest --user root -p SECRET", `["pt-table-sync","--execute","h=db1,u=root,p=SECRET"] failed`, "[pt-table-sync, h=db1, -pSECRET] failed",
	"pt-table-checksum h=[fd00::5],P=3306,p=SECRET", "Cannot connect to h=[fd00::5],P=3306,p=SECRET", "[pt-table-sync,h=db1,p=SECRET] failed",
	"DSN:h=db1,u=root,p=SECRET", "map[dsn:h=db1,u=root,p=SECRET]", "{DSN:h=db1,u=root,p=SECRET Timeout:5s}", "source:h=db1,p=SECRET",
	"h=db1,port=3306,u=root,p=SECRET", "h=db1,u=root,mysql_read_default_file=/x,p=SECRET", "D=shop,p=SECRET",
	"Cannot connect to P=3306,h=db1,p=SECRET", "DBI connect(h=db1,u=root,p=SECRET) failed",
	// MySQL Shell takes an address without a scheme.
	"mysql -pargs=SECRET", "mysqlsh root:SECRETTOKEN@localhost", "mysqlsh --uri root:SECRETTOKEN@localhost:3306", "mysqlsh --uri=root:SECRETTOKEN@localhost",
	"/usr/bin/mysqlsh --js 'root:SECRETTOKEN@db1:3306/app'", "mysqlsh root:'SECRET!x'@db1:3306", `mysqlsh --uri=root:"SECRET"@db1`, "mysqlsh 'root:SECRET'@db1",
	`sh -c "mysqlsh root:'SECRET'@db1"`, `sh -c "mysqlsh root:\"SECRET\"@db1"`, "mysqlsh --uri='root:SECRET'@db1", "mysqlsh root:'for user SECRET'@db1",
	`["mysqlsh","root:for user SECRETTOKEN@db1"] failed`, `["mysqlsh","--js","root:for user SECRETTOKEN@db1"]`, "exec mysqlsh root:SECRETTOKEN x@db1", "mysqlsh '--uri=root:SECRETTOKEN x@db1'",
	`mysqlsh -e "shell.connect('root:SECRETTOKEN@db1')"`, `["mysqlsh","root:SECRETTOKEN@localhost"] failed`, "[mysqlsh, root:SECRETTOKEN@localhost] failed",
	`{"cmd":"mysqlsh","args":["root:SECRETTOKEN@localhost"]} failed`, "mysqlsh -u root -pSECRET", "mysqlsh -- util dump-instance x --uri app%40a:SECRETTOKEN@db1",
	// SQL.
	"CREATE USER a IDENTIFIED BY 'SECRET'", `create user a identified by "SECRET"`, "ALTER USER a IDENTIFIED WITH caching_sha2_password BY 'SECRET'",
	"CREATE USER a IDENTIFIED WITH mysql_native_password AS 'SECRET'", "CREATE USER a IDENTIFIED VIA ed25519 USING PASSWORD('SECRET')",
	"IDENTIFIED BY PASSWORD 'SECRET'", "IDENTIFIED BY SECRET",
	"ALTER ROLE a PASSWORD 'SECRET'", "ALTER ROLE a WITH ENCRYPTED PASSWORD E'SECRET'", "ALTER ROLE a PASSWORD $$SECRET$$", "alter role a password 'SECRET'",
	"SET PASSWORD = 'SECRET'", "SET PASSWORD FOR 'a'@'h' = 'SECRET'", "SET PASSWORD FOR a = PASSWORD('SECRET')", "SELECT PASSWORD('SECRET')",
	"CHANGE REPLICATION SOURCE TO SOURCE_PASSWORD='SECRET'", "CREATE USER MAPPING FOR a SERVER s OPTIONS (user 'a', password 'SECRET')",
	"[Note] [MY-010454] [Server] A temporary password is generated for root@localhost: SECRET",
	// Addresses.
	"postgres://bob:SECRET@db1:5432/app", "mongodb+srv://bob:SECRET@db1/app", "postgres://bob@server1:SECRET@db1/app", "dial http://:SECRET@db1/",
	`postgres:\/\/bob:SECRET@db1\/app`, "https://SECRETTOKEN@github.com/percona/pmm",
	"bob:SECRET@tcp(db1:3306)/app", "dsn=bob:SECRET@tcp(db1:3306)/app", "connect to bob:SECRET@unix(/tmp/mysql.sock)/app", "bob:SECRET@udp(db1:3306)/",
	"app-01:12SECRET@tcp(db1:3306)/app", "dsn=db-01:99SECRET@tcp(db1)/", "app-01:12 SECRET@tcp(db1:3306)/app", ":SECRET@tcp(db1:3306)/", "dsn=:SECRET@tcp(db1:3306)/",
	"2026-12-31 10:00:01.123 root:SECRET@tcp(db1:3306)/app", "bob:SECRET@/app", "dsn=bob:SECRET@/", "bob:SECRET@(db1:3306)/app", "bob:SECRET@tcp4(db1:3306)/app", "bob:SECRET@tcp6([::1]:3306)/app", "bob:SECRET@cloudsql(app:eu:db1)/app",
	"mysql://bob:SECRET@tcp(db1:3306)/app", "root://SECRET@tcp(db1:3306)/app", "root:/SECRET@tcp(db1:3306)/app", `root:\/SECRET@tcp(db1:3306)/app`, `root:\/\/SECRET@tcp(db1:3306)/app`,
	"ok:true, dsn bob:SECRET@tcp(db1:3306)/app", "a:none b@tcp(db1)/ bob:SECRET@tcp(db1:3306)/app", "root@/app, bob:SECRET@/app",
	"DefaultEndpointsProtocol=https;AccountKey=SECRET;EndpointSuffix=x", "https://blob/x?sv=1&sig=SECRET", "GET /cb?access_token=SECRET&state=1",
	// A name and its value side by side.
	`("DB_PASSWORD", "SECRET")`, "- name: DB_PASSWORD\n  value: SECRET", "{Name:DB_PASSWORD Value:SECRET}", `<property name="password" value="SECRET"/>`,
	`<entry key="password">SECRET</entry>`, "<password>SECRET</password>", `name: "API_TOKEN", value: "SECRET"`,
	`SHOW: Variable_name=requirepass Value=SECRET`,
	// Names of environment variables.
	"TLS_KEY=SECRET", "REGISTRY_AUTH=SECRET", `"auth": "SECRET`, "SSH_KEY: SECRET", "bindpw: SECRET", "dbpass=SECRET", "Proxy-Authorization: SECRET",
	"Authorization: Basic SECRET", "sent Bearer aaaaaaSECRET", "token -> SECRET", "password%3DSECRET", "password[0]=SECRET", "user[password]=SECRET",
	`{"a":"password\u003dSECRET"`,
	`~ password = null -> "SECRET"`, `~ password = "" -> "SECRET"`, `~ password = "[REDACTED]" => "SECRET"`, "key AKIA" + "ABCDEFGHIJKLMNOPSECRET",
	"\x1b[36mpassword\x1b[0m=SECRET", `\u001b[36mpassword\u001b[0m=SECRET`, `\x1b[36mpassword\x1b[0m=SECRET`, "\x1b[1;36mtoken\x1b[0m: \x1b[32mSECRET\x1b[0m",
	`\033[36mpassword\033[0m=SECRET`, "password: NO)SECRET", "password=YES)SECRET", "password: NO) SECRET",
}

// tokens returns one token of each format that shows by itself what it is.
func tokens() map[string]string {
	hexadecimal := "0123456789abcdef"
	base64 := alphanum + "_-"
	jwt := "ey" + "J" + random(alphanum, 20) + "." + random(base64, 40) + "." + random(base64, 43)
	return map[string]string{
		"AWS key id":            "AK" + "IA" + random("ABCDEFGHIJKLMNOPQRSTUVWXYZ234567", 16),
		"AWS temporary key id":  "AS" + "IA" + random("ABCDEFGHIJKLMNOPQRSTUVWXYZ234567", 16),
		"GitHub":                "gh" + "p_" + random(alphanum, 36),
		"GitHub OAuth":          "gh" + "o_" + random(alphanum, 36),
		"GitHub user":           "gh" + "u_" + random(alphanum, 36),
		"GitHub server":         "gh" + "s_" + random(alphanum, 36),
		"GitHub refresh":        "gh" + "r_" + random(alphanum, 36),
		"GitHub fine-grained":   "github" + "_pat_" + random(alphanum, 22) + "_" + random(alphanum, 59),
		"GitLab":                "gl" + "pat-" + random(base64, 20),
		"GitLab runner":         "gl" + "rt-" + random(base64, 20),
		"GitLab deploy":         "gl" + "dt-" + random(base64, 20),
		"Slack bot":             "xo" + "xb-" + random("0123456789", 12) + "-" + random(alphanum, 24),
		"Slack user":            "xo" + "xp-" + random("0123456789", 12) + "-" + random(alphanum, 24),
		"Slack client":          "xo" + "xc-" + random("0123456789", 12) + "-" + random(hexadecimal, 32),
		"Slack cookie":          "xo" + "xd-" + random(alphanum+"%/+", 60),
		"Google OAuth client":   "GOC" + "SPX-" + random(base64, 28),
		"Google OAuth":          "ya" + "29." + random(base64, 60),
		"Vault, older":          "s" + "." + random(alphanum, 24),
		"JWT with blanks":       "ey" + "Ai" + random(alphanum, 20) + "." + random(base64, 40) + "." + random(base64, 43),
		"JWT with a line break": "ew" + "og" + random(alphanum, 20) + "." + random(base64, 40) + "." + random(base64, 43),
		"JWT with CRLF":         "ew" + "0K" + random(alphanum, 20) + "." + random(base64, 40) + "." + random(base64, 43),
		"Slack app":             "xa" + "pp-1-" + random(alphanum, 11) + "-" + random(hexadecimal, 40),
		"Slack hook":            "https://hooks.slack" + ".com/services/T" + random(alphanum, 8) + "/B" + random(alphanum, 8) + "/" + random(alphanum, 24),
		"JWT":                   jwt,
		"Grafana":               "gl" + "sa_" + random(alphanum, 32) + "_" + random(hexadecimal, 8),
		"Grafana Cloud":         "gl" + "c_" + random(alphanum, 40),
		"PMM":                   "pm" + "mat_" + random(alphanum, 32),
		"Stripe":                "sk" + "_live_" + random(alphanum, 24),
		"Stripe restricted":     "rk" + "_test_" + random(alphanum, 24),
		"Google":                "AI" + "za" + random(base64, 35),
		"npm":                   "np" + "m_" + random(alphanum, 36),
		"Vault":                 "hv" + "s." + random(alphanum, 24),
		"SendGrid":              "S" + "G." + random(base64, 22) + "." + random(base64, 43),
		"sk":                    "s" + "k-proj-" + random(base64, 40),
		"private key":           "-----BEGIN RSA PRIVATE" + " KEY-----\n" + random(alphanum+"+/", 64) + "\n-----END",
		"OpenSSH key":           "-----BEGIN OPENSSH PRIVATE" + " KEY-----\n" + random(alphanum+"+/", 64),
		"key without a type":    "-----BEGIN PRIVATE" + " KEY-----\n" + random(alphanum+"+/", 64),
		"bcrypt":                "$2y$10$" + random(alphanum+"./", 53),
		"argon2":                "$argon2id$v=19$m=65536,t=3,p=4$" + random(alphanum, 22) + "$" + random(alphanum, 43),
		"sha512crypt":           "$6$" + random(alphanum, 16) + "$" + random(alphanum+"./", 86),
		"sha256crypt":           "$5$" + random(alphanum, 16) + "$" + random(alphanum+"./", 43),
		"yescrypt":              "$y$j9T$" + random(alphanum, 22) + "$" + random(alphanum, 43),
		"apr1":                  "$apr1$" + random(alphanum, 8) + "$" + random(alphanum, 22),
		"caching_sha2_password": "$A$005$" + random(alphanum, 63),
		"mysql_native_password": "*" + random("0123456789ABCDEF", 40),
		"SCRAM":                 "SCRAM-SHA-256$4096:" + random(alphanum, 24) + "$" + random(alphanum, 44) + ":" + random(alphanum, 44),
		"PostgreSQL MD5":        "md5" + random(hexadecimal, 32),
	}
}

func TestSamples(t *testing.T) {
	t.Parallel()

	m := newMasker(t, Config{})
	for _, sample := range samples {
		t.Run(sample, func(t *testing.T) {
			t.Parallel()

			for range rounds {
				secret := randomSecret()
				if strings.Contains(sample, "TOKEN@") {
					secret = random(alphanum, 24)
				}
				text := strings.ReplaceAll(sample, "SECRET", secret)
				for _, wrapped := range wrappings(t, text) {
					requireMasked(t, m, wrapped, strings.Join(wrappings(t, sample), " "), secret)
				}
			}
		})
	}
}

func TestTokens(t *testing.T) {
	t.Parallel()

	m := newMasker(t, Config{})
	for range rounds {
		for kind, token := range tokens() {
			for _, text := range []string{token, "used " + token + " ok", "(" + token + ")", `"` + token + `"`, "x=" + token, "a\t" + token + ", b", "x%3D" + token, "\x1b[1;31m" + token + "\x1b[0m"} {
				for _, wrapped := range wrappings(t, text) {
					masked := m.Text(wrapped)
					// The start of a token is the same for all of its kind.
					rest := token[min(len(token)-16, 20):]
					for i := range len(rest) - 5 {
						require.NotContains(t, masked, rest[i:i+6], "%s in %s is stored as %s", kind, wrapped, masked)
					}
					require.Equal(t, masked, m.Text(masked))
				}
			}
		}
	}
	assert.Equal(t, "push "+Mark+" ok", m.Text("push gh"+"p_abcdefghijklmnopqrstuvwxyz0123456789 ok"))
}

// secretNames are names in the notations that logs have, for the table in the documentation.
func secretNames() []string {
	res := []string{ //nolint:prealloc
		"password", "passwd", "passphrase", "passcode", "pass", "pwd", "secret", "token", "credential", "credentials", "authorization", "cookie", "signature",
		"sig", "requirepass", "masterauth", "db_password", "PGPASSWORD", "MYSQL_ROOT_PASSWORD", "dbPassword", "passwordHash", "smtp_pass", "DB_PASS", "dbPass",
		"TLS_KEY", "REGISTRY_AUTH", "client.secret", "client-secret", "clientSecret", "SECRET_KEY_BASE", "Set-Cookie", "X-Auth-Token", "accessToken", "refresh_token",
	}
	for _, kind := range []string{"api", "access", "private", "encryption", "account", "signing", "shared", "master"} {
		title := strings.ToUpper(kind[:1]) + kind[1:]
		res = append(res, kind+"_key", kind+"-key", kind+".key", kind+"key", kind+"Key", title+"Key", "x_"+kind+"_key", strings.ToUpper(kind)+"_KEY", "X-"+title+"-Key")
	}
	return res
}

func TestNamesInText(t *testing.T) {
	t.Parallel()

	m := newMasker(t, Config{Names: []string{"badge_no"}})
	forms := []string{
		"%s=%s", "%s = %s", "%s: %s", "%s:%s", "%s => %s", "%s:=%s", "%s='%s'", `%s="%s"`, `"%s":"%s"`, `"%s" : "%s"`, `'%s': '%s'`, `"%s" => "%s"`, `\"%s\":\"%s\"`,
		`\\\"%s\\\": \\\"%s\\\"`, `%s=\"%s\"`, "--%s %s", "--%s=%s", "-%s '%s'", "map[%s:%s]", "map[%s:[%s]]", "{%s:%s}", "`%s`=%s", "<%s>%s", "%s\t=\t%s", "%s:\n  %s",
	}
	for _, name := range append(secretNames(), "badge_no", "BADGE_NO", "user.badge_no") {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			for _, form := range forms {
				for range min(2, rounds) {
					secret := randomSecret()
					for _, wrapped := range wrappings(t, fmt.Sprintf(form, name, secret)) {
						requireMasked(t, m, wrapped, strings.Join(wrappings(t, fmt.Sprintf(form, name, "")), " "), secret)
					}
				}
			}
		})
	}
}

func TestMustMask(t *testing.T) {
	t.Parallel()

	m := newMasker(t, Config{})
	complete := lines(t, "tokens.txt")
	for _, line := range append(lines(t, "must-mask.txt"), complete...) {
		require.Contains(t, line, "hunter2")
		for range rounds {
			secret := random(letters, 1) + random(alphanum, 23)
			// A token has no other signs.
			if !json.Valid([]byte(line)) && !slices.Contains(complete, line) {
				secret = randomSecret()
			}
			text := strings.ReplaceAll(line, "hunter2", secret)
			for _, wrapped := range wrappings(t, text) {
				requireMasked(t, m, wrapped, line+strings.Join(wrappings(t, ""), " "), secret)
			}
		}
	}
}

func TestMustKeep(t *testing.T) {
	t.Parallel()

	m := newMasker(t, Config{})
	for _, line := range append(lines(t, "must-keep.txt"), lines(t, "known-gaps.txt")...) {
		for _, wrapped := range wrappings(t, line) {
			assert.Equal(t, wrapped, m.Text(wrapped))
		}
	}
	assert.Equal(t, "\xff\xfe binary", m.Text("\xff\xfe binary"))
	assert.Empty(t, m.Text(""))
}

// TestCutAnyway has ordinary lines that lose their end, because a secret can look the same.
func TestCutAnyway(t *testing.T) {
	t.Parallel()

	m := newMasker(t, Config{})
	for _, line := range lines(t, "cut-anyway.txt") {
		assert.True(t, slices.ContainsFunc(wrappings(t, line), func(text string) bool { return m.Text(text) != text }), "the line is stored whole: %s", line)
	}
}

func TestText(t *testing.T) {
	t.Parallel()

	m := newMasker(t, Config{})
	for text, want := range map[string]string{
		"user=bob password=a b token=c":                          "user=bob password=[REDACTED]",
		"password: abc":                                          "password: [REDACTED]",
		`password = "abc"`:                                       "password = [REDACTED]",
		"Authorization: Bearer abc":                              "Authorization: [REDACTED]",
		"root:dbpw=abc@tcp(db1:3306)/app":                        "root:[REDACTED]",
		"root:abc@tcp(db1:3306)/app":                             "root:[REDACTED]",
		"to postgres://u:abc@h/db":                               "to postgres://[REDACTED]@h/db",
		"password=true user=bob token=abc":                       "password=[REDACTED]",
		"(using password: YES) password=abc":                     "(using password: YES) password=[REDACTED]",
		"password=[REDACTED] user=bob":                           "password=[REDACTED]",
		"password: YES) token=abc":                               "password: [REDACTED]",
		"\x1b[36mpassword\x1b[0m=abc \x1b[36muser\x1b[0m=bob":    "\x1b[36mpassword\x1b[0m=[REDACTED]",
		"\x1b[36mpassword\x1b[0m=\x1b[1mnone\x1b[0m user=bob":    "\x1b[36mpassword\x1b[0m=\x1b[1m[REDACTED]",
		`argv: ["curl", "-u", "bob:x"] failed`:                   `argv: ["curl", "-u", [REDACTED]`,
		`argv: ["redis-cli","-h","db1"] failed`:                  `argv: ["redis-cli","-h","db1"] failed`,
		"at 10:00 root:abc@tcp(db1:3306)/app":                    "at 10:00 root:[REDACTED]",
		"at 2026-12-31T10:00:01.123Z root:abc@tcp(db1:3306)/app": "at 2026-12-31T10:00:01.123Z root:[REDACTED]",
		"mysql://root:abc@tcp(db1:3306)/app":                     "mysql://[REDACTED]",
		"curl -d '{\n\"a\": 1\n}' -u bob:x\nnext":                "curl -d '{\n\"a\": 1\n}' -u [REDACTED]",
		"password=[REDACTED]abc":                                 "password=[REDACTED]",
		"password=[REDACTED] token=abc":                          "password=[REDACTED]",
		"password='none' user=bob":                               "password=[REDACTED]",
		"Password: ":                                             "Password: ",
		`msg="wrong password:"`:                                  `msg="wrong password:"`,
		"PASSWORD=\"\"":                                          "PASSWORD=\"\"",
		"mysql -u root -px -h db":                                "mysql -u root -p[REDACTED]",
		"auth service password=abc at start":                     "auth [REDACTED]",
		"mysqlsh 'root:pa ss,\"x@h' --js":                        "mysqlsh 'root:[REDACTED]",
		`mysqlsh root:pa\ ss@h --js`:                             "mysqlsh root:[REDACTED]",
		"dsn:p=abc,h=db1":                                        "dsn:p=[REDACTED]",
		// A password of digits.
		"h=db1,u=root,p=812":                                     "h=db1,u=root,p=[REDACTED]",
		"h=db1,port=3306,p=812":                                  "h=db1,port=3306,p=[REDACTED]",
		"DSN:P=3306,h=1,p=812":                                   "DSN:P=3306,h=1,p=[REDACTED]",
		"DSN p=abc,h=[fe80::1%eth0]":                             "DSN p=[REDACTED]",
		"D=a,t=b,p=abc":                                          "D=a,t=b,p=[REDACTED]",
		"auth service abc":                                       "auth [REDACTED]",
		"token=abc\nnext line":                                   "token=[REDACTED]",
		`{"password":"abc","user":"bob"}`:                        `{"password":"[REDACTED]","user":"bob"}`,
		`{ "b": 1.50, "password" : [1, 2], "a" : "x" }`:          `{ "b": 1.50, "password" : "[REDACTED]", "a" : "x" }`,
		`{"a":{"DB_PASS":{"x":"y"}},"n":123456789012345678901}`:  `{"a":{"DB_PASS":"[REDACTED]"},"n":123456789012345678901}`,
		`{"a":"password=x","a":"ok"}`:                            `{"a":"password=[REDACTED]","a":"ok"}`,
		`{"password":"x","password":"y"}`:                        `{"password":"[REDACTED]","password":"[REDACTED]"}`,
		`{"p\u0061ssword":"x"}`:                                  `{"p\u0061ssword":"[REDACTED]"}`,
		`{"password":12,"token":true,"secret":"","pwd":null}`:    `{"password":"[REDACTED]","token":"[REDACTED]","secret":"","pwd":null}`,
		`{"a":"<b> & password=x"}`:                               `{"a":"<b> & password=[REDACTED]"}`,
		`{"line":"{\"token\":\"x\",\"user\":\"bob\"}"}`:          `{"line":"{\"token\":\"[REDACTED]\",\"user\":\"bob\"}"}`,
		`{"env":[{"name":"DB_PASSWORD","value":"x"}],"b":1}`:     `{"env":[{"name":"DB_PASSWORD","value":"[REDACTED]"}],"b":1}`,
		`{"env":[{"value":"x","name":"DB_HOST"}]}`:               `{"env":[{"value":"x","name":"DB_HOST"}]}`,
		`{"args":["mysql","--password","x","-h","db"],"b":1}`:    `{"args":["mysql","--password","[REDACTED]"],"b":1}`,
		`{"args":["mysql","-uroot","-px","db"],"b":1}`:           `{"args":["mysql","-uroot","-p[REDACTED]"],"b":1}`,
		`["curl","-s","-u","bob:x","http://app"]`:                `["curl","-s","-u","[REDACTED]"]`,
		`["redis-cli","-a",12345]`:                               `["redis-cli","-a","[REDACTED]"]`,
		`["Authorization: Bearer abc","ok"]`:                     `["Authorization: [REDACTED]","ok"]`,
		`["a",["token","x"],"b"]`:                                `["a",["token","[REDACTED]"],"b"]`,
		`{"auths":{"registry":{"auth":"eDp5"}}}`:                 `{"auths":{"registry":{"auth":"[REDACTED]"}}}`,
		"{\"a\":1}\n{\"password\":\"x\"}":                        "{\"a\":1}\n{\"password\":[REDACTED]",
		`log {"password":"x","user":"bob"}`:                      `log {"password":"[REDACTED]","user":"bob"}`,
		`log {"password":"x","user":"bob"} done`:                 `log {"password":[REDACTED]`,
		`token=x {"password":"x","user":"bob"}`:                  `token=[REDACTED]`,
		`password={"a":"x","user":"bob"}`:                        `password=[REDACTED]`,
		`{"value":"x","name":"PGPASSWORD"}`:                      `{"value":"[REDACTED]","name":"PGPASSWORD"}`,
		`log {"value":"x","name":"PGPASSWORD"}`:                  `log {"value":"[REDACTED]","name":"PGPASSWORD"}`,
		"checked Pass::run and Token::Parse(x)":                  "checked Pass::run and Token:[REDACTED]",
		"password::abc def":                                      "password:[REDACTED]",
		"żółć İK password=abc":                                   "żółć İK password=[REDACTED]",
		"sent https://registry:4873/percona to bob@example.com.": "sent https://registry:4873/percona to bob@example.com.",
	} {
		assert.Equal(t, want, m.Text(text), text)
		assert.Equal(t, want, m.Text(want), text)
	}
}

func TestTwoSecrets(t *testing.T) {
	t.Parallel()

	m := newMasker(t, Config{})
	const other = "Zq9vXyW7"
	for _, first := range samples {
		first = strings.ReplaceAll(first, "SECRET", other)
		for _, second := range samples {
			if strings.HasPrefix(second, `"auth"`) || strings.HasPrefix(second, "IDENTIFIED BY P") {
				continue
			}
			secret := random(letters, 1) + random(alphanum, 23)
			sep := []string{" ", "\n", "; "}[rand.IntN(3)]
			masked := m.Text(first + sep + strings.ReplaceAll(second, "SECRET", secret))
			require.NotContains(t, masked, other, first)
			require.NotContains(t, masked, secret, first+sep+second)
		}
	}
}

func TestNesting(t *testing.T) {
	t.Parallel()

	m := newMasker(t, Config{})
	nested := func(levels int, inner string) string {
		return strings.Repeat(`{"a":[`, levels) + inner + strings.Repeat(`]}`, levels)
	}
	assert.Equal(t, nested(15, `{"password":"[REDACTED]"}`), m.Text(nested(15, `{"password":"x"}`)))
	assert.Equal(t, nested(15, `"password=[REDACTED]"`), m.Text(nested(15, `"password=x"`)))
	masked := m.Text(nested(1000, `"password=hunter2"`))
	assert.NotContains(t, masked, "hunter2")
	assert.True(t, json.Valid([]byte(masked)))
	assert.NotContains(t, m.Text(nested(20000, `"password=hunter2"`)), "hunter2")
	assert.Equal(t, nested(16, `[]`), m.Text(nested(16, `[]`)))
}

// TestSplitCommands has commands whose name and arguments are in two fields of a JSON text, in any order.
func TestSplitCommands(t *testing.T) {
	t.Parallel()

	m := newMasker(t, Config{})
	type fields map[string]any
	for name, tc := range map[string]struct {
		command, args, want any
	}{
		"list":            {[]string{"mysql"}, []string{"-uroot", "-phunter2", "app"}, []string{"-uroot", "-p" + Mark}},
		"next item":       {"redis-cli", []string{"-a", "hunter2", "ping"}, []string{"-a", Mark}},
		"text":            {"curl", "-s -u bob:hunter2 http://a", "-s -u " + Mark},
		"path":            {"/usr/bin/curl", []string{"-u", "bob:hunter2", "http://a"}, []string{"-u", Mark}},
		"list and text":   {[]string{"mysql", "-h", "db1"}, "-phunter2", "-p" + Mark},
		"option in front": {"mysql --password", []string{"hunter2"}, []string{Mark}},
		"address":         {"mysqlsh", []string{"root:hunter2@localhost"}, []string{"root:" + Mark}},
		"AUTH":            {"AUTH", []string{"hunter2"}, []string{Mark}},
		"toolkit":         {"pt-query-digest", []string{"--source", "p=hunter2"}, []string{"--source", "p=" + Mark}},
		"both":            {"mysql -phunter2", []string{"-phunter2"}, []string{"-p" + Mark}},
		"other command":   {"mysqld", []string{"--port", "3306"}, []string{"--port", "3306"}},
		"no option":       {"mysql", []string{"-uroot", "-h", "db1"}, []string{"-uroot", "-h", "db1"}},
		"no command":      {"mkdir", []string{"-p", "/srv/a"}, []string{"-p", "/srv/a"}},
		"resource":        {"token-cleaner", []string{"-v", "2"}, []string{"-v", "2"}},
		"own secret":      {"run", []string{"--token", "hunter2"}, []string{"--token", Mark}},
		"JSON in a text":  {"mysql", `{"password":"hunter2","a":1}`, `{"password":"[REDACTED]","a":1}`},
		"two secrets":     {[]string{"curl"}, []string{"-H", "Authorization: Bearer hunter2", "-u", "bob:hunter2", "http://a"}, []string{"-H", "Authorization: " + Mark, "-u", Mark}},
		"two passwords":   {"mysql", []string{"--password=hunter2", "-phunter2"}, []string{"--password=" + Mark, "-p" + Mark}},
		"two in a text":   {"curl", "-H 'Cookie: hunter2' -u bob:hunter2", "-H 'Cookie: " + Mark},
		"nested":          {"mysql", []any{map[string]any{"password": "hunter2"}, "-h"}, []any{map[string]any{"password": Mark}, "-h"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			command := tc.command
			if name == "both" {
				command = "mysql -p" + Mark
			}
			for _, names := range [][2]string{
				{"command", "args"},
				{"cmd", "arguments"},
				{"Path", "Args"},
				{"Entrypoint", "Cmd"},
				{"executable", "argv"},
				{"z.cmd", "a.command_args"},
				{"process.executable.path", "process.command_args"},
				{"process.executable.name", "commandArgs"},
			} {
				text := asJSON(t, fields{names[0]: tc.command, names[1]: tc.args, "n": 1})
				want := asJSON(t, fields{names[0]: command, names[1]: tc.want, "n": 1})
				assert.JSONEq(t, want, m.Text(text))
				assert.JSONEq(t, want, m.Text(want))
				assert.JSONEq(t, asJSON(t, fields{"a": want}), m.Text(asJSON(t, fields{"a": text})))
			}
		})
	}
	assert.JSONEq(t, `{"cmd":"mysql","params":"-p`+Mark+`","args":["-p`+Mark+`"]}`, m.Text(`{"cmd":"mysql","params":"-phunter2","args":["-phunter2"]}`))
}

// A name or a file can be the command too.
func TestCommandsWithANameOnly(t *testing.T) {
	t.Parallel()

	m := newMasker(t, Config{})
	for text, want := range map[string]string{
		`{"name":"mysql","args":["-uroot","-phunter2"]}`:                        `{"name":"mysql","args":["-uroot","-p[REDACTED]"]}`,
		`{"args":"-phunter2","name":"mysql"}`:                                   `{"args":"-p[REDACTED]","name":"mysql"}`,
		`{"name":"app","command":["mysql"],"args":["app","-phunter2"]}`:         `{"name":"app","command":["mysql"],"args":["app","-p[REDACTED]"]}`,
		`{"Name":"/db1","Path":"/usr/bin/mysql","Args":["app","-phunter2"]}`:    `{"Name":"/db1","Path":"/usr/bin/mysql","Args":["app","-p[REDACTED]"]}`,
		`{"name":"mysql","command":["mkdir","-p","/var/lib/mysql/conf.d"]}`:     `{"name":"mysql","command":["mkdir","-p","[REDACTED]"]}`,
		`{"command":["mysqlsh"],"args":["root:for user hunter2@db1"]}`:          `{"command":["mysqlsh"],"args":["root:[REDACTED]"]}`,
		`{"name":"mysqlsh","args":["root:hunter2@db1"]}`:                        `{"name":"mysqlsh","args":["root:[REDACTED]"]}`,
		`{"name":"curl","args":["https://h/x","-u","bob:hunter2"]}`:             `{"name":"curl","args":["https://h/x","-u","[REDACTED]"]}`,
		`{"path":"/var/lib/mysql","cmd":"mkdir -p /srv/a"}`:                     `{"path":"/var/lib/mysql","cmd":"mkdir -p [REDACTED]"}`,
		`{"path":"/var/lib/mysql","cmd":"mkdir /srv/a"}`:                        "",
		`{"path":"/srv/a","cmd":"mkdir -p /var/lib/mysql"}`:                     "",
		`run {"name":"mysql","command":["mkdir","-p","/srv/a"]} failed`:         `run {"name":"mysql","command":["mkdir","-p",[REDACTED]`,
		`run {"name":"mysql","args":["app","-phunter2"]} failed`:                `run {"name":"mysql","args":["app","-p[REDACTED]`,
		`run {"name":"mysql","args":["-phunter2"]} failed`:                      `run {"name":"mysql","args":["-p[REDACTED]`,
		`{\"name\":\"mysql\",\"command\":[\"mkdir\",\"-p\",\"/srv/a\"]} failed`: `{\"name\":\"mysql\",\"command\":[\"mkdir\",\"-p\",[REDACTED]`,
	} {
		if want == "" {
			want = text
		}
		assert.Equal(t, want, m.Text(text))
	}
}

func TestIsSecretName(t *testing.T) {
	t.Parallel()

	m := newMasker(t, Config{Names: []string{"badge_no", "X-Internal"}})
	for _, name := range append(secretNames(),
		"db.password", "dbpassword", "password2", "sslPassphrase", "userPassHash", "MYSQL_PWD", "secrets", "client.secret.id", "secretkey",
		"aws_secret_access_key", "awsSecretAccessKey", "AWS_ACCESS_KEY_ID", "private.key", "SSL_PRIVATE_KEY", "tokens", "token_count", "accesstoken",
		"redis.requirepass", "http.request.header.authorization", "cookies", "gcpCredentials", "passwordhash", "dbpass", "rootpwd", "bindpw", "DBPASS", "auth",
		"TLS_KEY", "REGISTRY_AUTH", "x-sig", "API key", "badge_no", "Badge_No", "user.badge_no", "x-internal",
		// A longer word that has a secret name in it counts too.
		"bypass", "compass", "BYPASS", "Compass", "secretary", "tokenizer", "tokenized", "cookiecutter", "passwordless",
		"pass2", "Pass", "PASS", "DB.PASS", "db2pass", "dbPassKey", "PwdID", "PASS_HASH", "pwd-x",
	) {
		assert.True(t, m.IsSecretName(name), name)
	}
	for _, name := range []string{
		"ByPassed", "passive", "Passive", "passport", "PASSPORT", "passenger", "Passenger2", "dbpasscount", "cpwdx",
		"key", "primary_key", "keyboard", "access", "author", "db.name", "private", "encryption", "auth.method",
		"signal", "sigterm", "design", "mybadge_no", "badge_no2", "badge", "internal", "", "k", "PRIMARY KEY", "TLS_KEY_PATH",
	} {
		assert.False(t, m.IsSecretName(name), name)
	}
}

func TestConfig(t *testing.T) {
	t.Parallel()

	m := newMasker(t, Config{
		Names:    []string{"Badge_No"},
		Patterns: []string{`ACME-\d+`, `(?i)wallet \w+`, `\Qa.b$c`, `^start`},
	})
	for text, want := range map[string]string{
		"badge_no=4711 ok":                      "badge_no=[REDACTED]",
		"BADGE_NO: 4711":                        "BADGE_NO: [REDACTED]",
		`{"badge_no":[4711],"n":1}`:             `{"badge_no":"[REDACTED]","n":1}`,
		`{"name":"badge_no","value":4711}`:      `{"name":"badge_no","value":"[REDACTED]"}`,
		"used ACME-123 twice":                   "used [REDACTED] twice",
		"token=abc ACME-123":                    "token=[REDACTED]",
		"ACME-123 token=abc":                    "[REDACTED] token=[REDACTED]",
		`{"a":"used ACME-123 twice","b":"ok"}`:  `{"a":"used [REDACTED] twice","b":"ok"}`,
		"my WALLET 9f8e":                        "my [REDACTED]",
		"x a.b$c y":                             "x [REDACTED] y",
		"started, not at the start":             "[REDACTED]ed, not at the start",
		"not the start, no badge, no aXb$c, ok": "not the start, no badge, no aXb$c, ok",
	} {
		assert.Equal(t, want, m.Text(text), text)
	}

	m = newMasker(t, Config{Patterns: []string{`EMP-[0-9]{6}`, `(a)(b)+`, `\b`}})
	for text, want := range map[string]string{
		"checked in EMP-123456 at gate 4":  "checked in [REDACTED] at gate 4",
		"EMP-123456EMP-654321, EMP-000001": "[REDACTED], [REDACTED]",
		// The groups of a pattern don't change what is hidden, and an empty match hides nothing.
		"x abbb y": "x [REDACTED] y",
	} {
		assert.Equal(t, want, m.Text(text))
	}

	assert.Empty(t, m.Text(""))

	// A pattern never shows what another one hides.
	m = newMasker(t, Config{Patterns: []string{`EMP`, `EMP-[0-9]{6}`, `3456 at`}})
	assert.Equal(t, "checked in [REDACTED] gate 4", m.Text("checked in EMP-123456 at gate 4"))

	m = newMasker(t, Config{Patterns: []string{`4111\d{12}`}})
	for text, want := range map[string]string{
		`{"card":4111111111111111,"n":4}`: `{"card":"[REDACTED]","n":4}`,
		`[4111111111111111,5]`:            `["[REDACTED]",5]`,
	} {
		assert.Equal(t, want, m.Text(text))
	}
}

func TestConfigErrors(t *testing.T) {
	t.Parallel()

	many := make([]string, 26)
	for i := range many {
		many[i] = fmt.Sprintf("name%d", i)
	}
	for _, tc := range []struct {
		cfg  Config
		want string
	}{
		{Config{Names: []string{"a"}}, "name 'a': should be 2 to 64 letters, digits, '_', '-' or '.'"},
		{Config{Names: []string{"a b"}}, "name 'a b': should be 2 to 64 letters, digits, '_', '-' or '.'"},
		{Config{Names: []string{""}}, "name '': should be 2 to 64 letters, digits, '_', '-' or '.'"},
		{Config{Names: []string{strings.Repeat("a", 65)}}, "name '" + strings.Repeat("a", 50) + "...': should be 2 to 64 letters, digits, '_', '-' or '.'"},
		{Config{Patterns: []string{"ok", "a("}}, "pattern 'a(': missing closing )"},
		{Config{Patterns: []string{"(?=a)"}}, "pattern '(?=a)': invalid or unsupported Perl syntax: `(?=`"},
		{Config{Patterns: []string{"x*"}}, "pattern 'x*': should not match an empty text"},
		{Config{Patterns: []string{""}}, "pattern '': should not match an empty text"},
		{Config{Patterns: []string{strings.Repeat("a", 501)}}, "pattern '" + strings.Repeat("a", 50) + "...': should be up to 500 characters"},
		{Config{Names: many, Patterns: many[:25]}, "should be at most 50 names and patterns together"},
	} {
		_, err := New(tc.cfg)
		require.EqualError(t, err, tc.want)
	}
	newMasker(t, Config{Names: many[:25], Patterns: many[:25]})
	newMasker(t, Config{Patterns: []string{strings.Repeat("ż", 500), "(?P<a>x)", "(?P<a>y)"}})
}

func TestSecretFields(t *testing.T) {
	t.Parallel()

	m := newMasker(t, Config{})
	assert.Equal(t, []bool{true, false}, m.SecretFields([]string{"password", "user"}, []string{"x", "bob"}))
	assert.Equal(t, []bool{false, true, false}, m.SecretFields([]string{"Name", "Value", "n"}, []string{"DB_PASSWORD", "x", "1"}))
	assert.Equal(t, []bool{true, false}, m.SecretFields([]string{"v", "k"}, []string{"x", "token"}))
	assert.Equal(t, []bool{false, false}, m.SecretFields([]string{"name", "value"}, []string{"bob", "x"}))
}

func TestArguments(t *testing.T) {
	t.Parallel()

	m := newMasker(t, Config{})
	words := [][]string{{"-uroot", "-phunter2", "-v"}, {"mysql"}, nil}
	arguments := func(names ...string) map[int][]string {
		return m.Arguments(names, func(i int) []string { return words[i] })
	}
	assert.Equal(t, map[int][]string{0: {"-uroot", "-p" + Mark}}, arguments("args", "command", "n"))
	assert.Empty(t, arguments("args", "user", "command"))
	assert.Empty(t, arguments("n", "command", "args"))
	assert.Equal(t, []string{"-uroot", "-phunter2", "-v"}, words[0])

	// A secret in front of the one of an option doesn't hide it, and a command with a secret of its own hides its arguments.
	words = [][]string{{"token=hunter2", "-phunter2"}, {"mysql"}}
	assert.Equal(t, map[int][]string{0: {"token=hunter2", "-p" + Mark}}, arguments("args", "command"))
	words = [][]string{{"on", ">hunter2"}, {"ACL", "SETUSER", "app"}}
	assert.Equal(t, map[int][]string{0: {Mark}}, arguments("args", "command"))

	// The arguments of too many commands are hidden, so that the time stays short.
	names := make([]string, 202)
	words = make([][]string, len(names))
	for i := range names {
		names[i], words[i] = "name", []string{"a"}
	}
	names[0] = "args"
	assert.Equal(t, map[int][]string{0: {Mark}}, arguments(names...))
	assert.Empty(t, arguments(names[:201]...))

	// So are more than a few arguments of a long command.
	names = []string{"name", "a_args", "b_args", "c_args", "d_args", "e_args"}
	words = [][]string{{strings.Repeat("a", 401)}, {"a"}, {"b"}, {"c"}, {"d"}, {"e"}}
	assert.Equal(t, map[int][]string{1: {Mark}, 2: {Mark}, 3: {Mark}, 4: {Mark}, 5: {Mark}}, arguments(names...))
	assert.Empty(t, arguments(names[:5]...))
	words[5] = nil
	assert.Empty(t, arguments(names...))
	words[0], words[5] = []string{strings.Repeat("a", 400)}, []string{"e"}
	assert.Empty(t, arguments(names...))
	// A command that can be arguments too isn't read with itself.
	names[0], words[0] = "command", []string{strings.Repeat("a", 3000)}
	assert.Empty(t, arguments(names[:5]...))
	assert.Len(t, arguments(names...), 6)
}

// The rules read a command together with each field of its arguments, which must not cost more for each one.
func TestLongArguments(t *testing.T) {
	t.Parallel()

	const lineLength, limit = longLine / 4, 5 * time.Second
	m := newMasker(t, Config{})
	// Many short objects, and one that is as long as the line.
	for _, length := range []int{100, 400, 1000, 4000, lineLength} {
		for _, fields := range []int{4, 5, 20, 200} {
			for _, word := range []string{"password ", "a:b@tcp secret ", "mysql -x "} {
				t.Run(fmt.Sprintf("%s%d %d", word, length, fields), func(t *testing.T) {
					t.Parallel()

					command := strings.Repeat(word, min(length, lineLength)/len(word))
					for _, object := range []string{
						`{"name":"` + command + `"` + strings.Repeat(`,"k_options":"x"`, fields) + `},`,
						`{"n":1` + strings.Repeat(`,"cmd":"`+command[:len(command)/fields]+`"`, fields) + `},`,
					} {
						text := "[" + strings.TrimSuffix(strings.Repeat(object, max(lineLength/len(object), 1)), ",") + "]"
						start := time.Now()
						m.Text(text)
						assert.Less(t, time.Since(start), limit)
					}
				})
			}
		}
	}
	start := time.Now()
	m.Text(`{"n":1` + strings.Repeat(`,"cmd":"a"`, longLine/10) + `}`)
	assert.Less(t, time.Since(start), limit)
}

func TestList(t *testing.T) {
	t.Parallel()

	m := newMasker(t, Config{})
	assert.Equal(t, []string{"--password", Mark}, m.List([]string{"--password", "x", "-h"}))
	assert.Equal(t, []string{"a", "token=" + Mark, "", "b"}, m.List([]string{"a", "token=x", "", "b"}))
	assert.Empty(t, m.List(nil))
}

// Each word of a rule must lead to a secret, so a rule never misses a text because of a wrong trigger word.
func TestTriggerWords(t *testing.T) {
	t.Parallel()

	// The check against the base branch sees only the golden file, so it has a line for each word.
	stored := readGolden(t, "testdata")
	texts := make([]string, len(stored))
	for i, g := range stored {
		texts[i] = g.Line
	}
	others := slices.Clone(samples)
	for _, token := range tokens() {
		others = append(others, token)
	}
	check := func(words []string, re *regexp.Regexp) {
		for _, word := range words {
			assert.Equal(t, strings.ToLower(word), word)
			assert.True(t, slices.ContainsFunc(texts, func(text string) bool { return has(lower(text), []string{word}) && re.MatchString(text) }),
				"no text for the trigger word '%s' of '%s'", word, re)
		}
		for _, text := range append(others, texts...) {
			assert.True(t, has(lower(text), words) || !re.MatchString(text), "no trigger word of '%s' in: %s", re, text)
		}
	}
	for _, r := range builtInRules {
		check(r.words, r.re)
	}
	for _, c := range commands {
		check(c.words, c.name)
	}
}

func FuzzMask(f *testing.F) {
	for _, name := range []string{"must-mask.txt", "tokens.txt", "must-keep.txt", "cut-anyway.txt"} {
		for _, line := range lines(f, name) {
			f.Add(line, "a b")
		}
	}
	for _, sample := range samples {
		f.Add(sample, "x")
	}
	m := newMasker(f, Config{Names: []string{"badge_no"}, Patterns: []string{`ACME-\w+`}})
	f.Fuzz(func(t *testing.T, before, after string) {
		const secret = "Zq9vXyW7kP"
		if strings.Contains(before+after, secret[:4]) {
			t.Skip()
		}
		masked := m.Text(before)
		require.Equal(t, masked, m.Text(masked), "masking twice")
		if utf8.ValidString(before) {
			require.True(t, utf8.ValidString(masked))
		}
		for _, text := range []string{
			before + " password=" + secret + after,
			before + " AKIA" + "ABCDEFGHIJKLMNOP " + secret + after,
			before + "\nbadge_no: " + secret + after,
			asJSON(t, map[string]any{"a": before, "token": []any{after, secret}}),
			asJSON(t, map[string]any{"a": before + "\tACME-1" + secret, "b": after}),
			asJSON(t, []any{before, after, "--password", secret}),
		} {
			require.NotContains(t, m.Text(text), secret, text)
		}
	})
}

// longLines returns the texts that cost the most: a trigger word of a rule everywhere, and no secret.
func longLines(tb testing.TB, m *Masker) map[string]string {
	tb.Helper()

	res := map[string]string{
		"places in source code": "secret.go:1 ", "addresses": "http://db1:8080/x ", "addresses with a user": "a: http://b ", "no blanks": "a:b://", "JWT": "eyJ",
		"JWT with dashes": "-eyJ", "accounts": "a: @tcp(", "backslashes": `\`, "keys": "-----BEGIN ", "names with a value": "name=token ", "options": "--token-",
		"commands": "curl mysql login redis-cli ", "SET PASSWORD": "set password for ", "identified": `identified\nwith\n`, "brackets": "[", "JSON": `{"a":`,
		"names": "token", "JSON lists": `["a"],`, "braces": "{", "commands in two fields": `"mysql"],"args":[`, "lists of commands in two fields": `["mysql"],"args":["a"],`,
		"arguments": "pt-archiver mysqlsh a:b a,b:", "parts of a DSN": "h=1,", "users without a host": "mysqlsh a:b for ", "fields of commands": `{"cmd":"mysql","args":["-h"]},`,
	}
	var all strings.Builder
	for _, r := range m.rules {
		for _, word := range r.words {
			// A blank can make the next word a secret, as in "requirepass x", and so can the word itself.
			for _, behind := range []string{" ", ", ", "true "} {
				part := word + behind
				if m.Text(part+part+part) == part+part+part {
					res["word "+word] = part
					all.WriteString(part)
					break
				}
			}
			require.Contains(tb, res, "word "+word)
		}
	}
	res["all words"] = all.String()
	return res
}

func TestLongLines(t *testing.T) {
	t.Parallel()

	m := newMasker(t, Config{})
	measure := func(part string, size int) time.Duration {
		text := strings.Repeat(part, size/len(part))
		start := time.Now()
		masked := m.Text(text)
		res := time.Since(start)
		assert.Len(t, masked, len(text), "%s is masked", part)
		return res
	}
	parts := longLines(t, m)
	for name, part := range parts {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// A time that grows with the square of the length would take minutes here.
			assert.Less(t, measure(part, longLine), 10*time.Second)
		})
	}

	t.Run("4 times as long", func(t *testing.T) { //nolint:paralleltest
		all := parts["all words"]
		short, long := time.Hour, time.Hour
		for range 3 {
			short = min(short, measure(all, longLine))
			long = min(long, measure(all, 4*longLine))
		}
		// It is about 4 times the time, and 16 times if it grows with the square. The other tests run at the same time.
		assert.Less(t, long, 10*short)
		assert.Less(t, long, 10*time.Second)
	})
}

// The start of a DSN is behind all its addresses.
func TestAddressesInADSN(t *testing.T) {
	t.Parallel()

	m := newMasker(t, Config{})
	for _, part := range []string{"h=[::],", "h=[::", "h=::],", "]", "=[", "h=[::]", "p=,h=[::],"} {
		text := strings.Repeat(part, longLine/len(part)) + ",h=db1,p="
		start := time.Now()
		masked := m.Text(text + "abc")
		assert.Less(t, time.Since(start), 5*time.Second, part)
		assert.Equal(t, text+Mark, masked)
	}
}

// A word that repeats without a blank must not cost more for each one, however long the run is.
func TestRepeatedWords(t *testing.T) {
	t.Parallel()

	const length = longLine / 4
	m := newMasker(t, Config{Names: []string{"badge_no"}})
	for _, r := range m.rules {
		for _, word := range r.words {
			t.Run(word, func(t *testing.T) {
				t.Parallel()

				for _, behind := range []string{"", "-", "_", ".", ":", "/", "@", "=", "\"", " '", "\\", "\n", "1", "a:", "\":\""} {
					part := word + behind
					text := strings.Repeat(part, length/len(part))
					start := time.Now()
					m.Text(text)
					assert.Less(t, time.Since(start), 2*time.Second, "'%s' repeated", part)
				}
			})
		}
	}
}

// The signs of a DSN must not cost more for each one on the line, whatever stands between them.
func TestRepeatedAddresses(t *testing.T) {
	t.Parallel()

	m := newMasker(t, Config{})
	for _, sign := range []string{"@(", "@/", "@tcp(", "@unix("} {
		for _, front := range []string{"%2010:00 ", `\n10:00 `, "\x1b[1m10:00:01.123Z ", "a: ", "a:true, ", `"a":`, `":`, "::", "://", `\"`, "a/b:c", ""} {
			t.Run(front+sign, func(t *testing.T) {
				t.Parallel()

				part := front + sign
				text := strings.Repeat(part, longLine/len(part))
				start := time.Now()
				m.Text(text)
				assert.Less(t, time.Since(start), 5*time.Second)
			})
		}
	}
}

func BenchmarkText(b *testing.B) {
	m := newMasker(b, Config{})
	ordinary := lines(b, "must-keep.txt")
	b.Run("ordinary lines", func(b *testing.B) {
		b.SetBytes(int64(len(strings.Join(ordinary, ""))))
		for b.Loop() {
			for _, line := range ordinary {
				m.Text(line)
			}
		}
	})
	text := strings.Repeat(longLines(b, m)["all words"], 1000)
	b.Run("all trigger words", func(b *testing.B) {
		b.SetBytes(int64(len(text)))
		for b.Loop() {
			m.Text(text)
		}
	})
}
