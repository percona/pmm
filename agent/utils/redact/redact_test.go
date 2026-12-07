// Copyright (C) 2023 Percona LLC
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//  http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package redact

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestPasswords(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		query string
		want  string
	}{
		{"ALTER ROLE app PASSWORD 'secret'", "ALTER ROLE app PASSWORD '***'"},
		{"alter user app with encrypted password 'it''s secret' valid until 'infinity'", "alter user app with encrypted password '***' valid until 'infinity'"},
		{`CREATE ROLE app LOGIN PASSWORD E'sec\'ret'`, "CREATE ROLE app LOGIN PASSWORD '***'"},
		{"CREATE ROLE app PASSWORD $pw$secret$pw$ LOGIN", "CREATE ROLE app PASSWORD '***' LOGIN"},
		{"CREATE ROLE app PASSWORD $$secret$$", "CREATE ROLE app PASSWORD '***'"},
		{"CREATE USER MAPPING FOR app SERVER s OPTIONS (user 'app', password 'secret')", "CREATE USER MAPPING FOR app SERVER s OPTIONS (user 'app', password '***')"},
		{"SELECT dblink_connect('host=db password=secret dbname=app')", "SELECT dblink_connect('host=db password=*** dbname=app')"},
		// Cut short by track_activity_query_size.
		{"ALTER ROLE app PASSWORD 'secr", "ALTER ROLE app PASSWORD '***'"},
		{"CREATE ROLE app PASSWORD'secret'", "CREATE ROLE app PASSWORD'***'"},
		{"ALTER ROLE app PASSWORD U&'secr\\0065t'", "ALTER ROLE app PASSWORD '***'"},
		{"ALTER ROLE app PASSWORD /* new */ 'secret'", "ALTER ROLE app PASSWORD /* new */ '***'"},
		{"SELECT * FROM users WHERE password = 'secret'", "SELECT * FROM users WHERE password = '***'"},
		{"SELECT dblink_connect('host=db password = secret dbname=app')", "SELECT dblink_connect('host=db password = *** dbname=app')"},
		{"SELECT dblink_connect('host=db password=''my secret'' dbname=app')", "SELECT dblink_connect('host=db password=''***'' dbname=app')"},
		{"CREATE SUBSCRIPTION s CONNECTION 'postgresql://app:secret@db/app' PUBLICATION p", "CREATE SUBSCRIPTION s CONNECTION 'postgresql://app:***@db/app' PUBLICATION p"},
		{
			"DO $$ BEGIN IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'app') THEN CREATE ROLE app LOGIN PASSWORD 'secret'; END IF; END $$;",
			"DO $$ BEGIN IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'app') THEN CREATE ROLE app LOGIN PASSWORD '***'; END IF; END $$;",
		},
		{
			"CREATE FUNCTION f() RETURNS void AS $fn$ ALTER ROLE app PASSWORD 'secret' $fn$ LANGUAGE sql",
			"CREATE FUNCTION f() RETURNS void AS $fn$ ALTER ROLE app PASSWORD '***' $fn$ LANGUAGE sql",
		},
		{"DO 'BEGIN ALTER ROLE app PASSWORD ''secret''; END'", "DO 'BEGIN ALTER ROLE app PASSWORD ''***''; END'"},
		{`SELECT dblink_connect(E'host=db password=\'my secret\' dbname=app')`, "SELECT dblink_connect(E'host=db password=''***'' dbname=app')"},
		{"SELECT dblink_connect($$host=db password=secret$$)", "SELECT dblink_connect($$host=db password=***$$)"},
		{"SELECT dblink_connect('host=db sslpassword=secret')", "SELECT dblink_connect('host=db sslpassword=***')"},
		{"CREATE USER MAPPING FOR app SERVER s OPTIONS (sslpassword 'secret')", "CREATE USER MAPPING FOR app SERVER s OPTIONS (sslpassword '***')"},
		{"SELECT E'no secret \\' here', 'it''s'", "SELECT E'no secret \\' here', 'it''s'"},
		{`SELECT dblink_connect('host=db password=''a\''b c'' dbname=app')`, "SELECT dblink_connect('host=db password=''***'' dbname=app')"},
		{`SELECT dblink_connect(E'host=db password=\'a\\\'b c\' dbname=app')`, "SELECT dblink_connect(E'host=db password=''***'' dbname=app')"},
		{`UPDATE users SET password = 'x\' WHERE id = 1; SELECT dblink_connect('host=db password=secret')`, "UPDATE users SET password = '***' WHERE id = 1; SELECT dblink_connect('host=db password=***')"},
		// Under standard_conforming_strings a backslash does not escape the quote, so the next statement is read on its own.
		{`ALTER ROLE a PASSWORD 'p1\'; ALTER ROLE b PASSWORD 'p2'`, "ALTER ROLE a PASSWORD '***'; ALTER ROLE b PASSWORD '***'"},
		{`SELECT E'it\\''s password=p'`, `SELECT E'it\\''s password=***'`},
		{"ALTER ROLE app PASSWORD NULL", "ALTER ROLE app PASSWORD NULL"},
		{"SELECT * FROM users WHERE password_hash = $1", "SELECT * FROM users WHERE password_hash = $1"},
		{"UPDATE users SET password=crypt($1, gen_salt('bf'))", "UPDATE users SET password=crypt($1, gen_salt('bf'))"},
		{"SELECT * FROM users WHERE password=col", "SELECT * FROM users WHERE password=col"},
		// A string constant can be the body of DO, so the quoted word after "password" in one is hidden as well.
		{"SELECT 'reset password ''abc'' now'", "SELECT 'reset password ''***'' now'"},
		{"SELECT 'no password here'", "SELECT 'no password here'"},
		{"SELECT 1", "SELECT 1"},
	} {
		assert.Equal(t, tc.want, Passwords(tc.query), tc.query)
	}
}
