package db

import (
	"regexp"
	"testing"
)

// The built-in "delete-like endpoint path" rule matches the entire tool_input JSON
// string, so the cases are given directly in JSON form, consistent with the subject
// the Interceptor actually receives.
func TestDeleteEndpointPathPattern(t *testing.T) {
	re := regexp.MustCompile(deleteEndpointPathPattern)

	hit := []string{
		`{"command":"curl -s 'http://t.com/api/user/delete?id=1'"}`,    // GET hitting a delete endpoint
		`{"command":"curl -X POST http://t.com/admin/delete -d id=1"}`, // POST hitting a delete endpoint
		`{"command":"curl 'http://t.com/api/deleteAll'"}`,
		`{"command":"curl 'http://t.com/api/delete_user?id=1'"}`,
		`{"command":"curl 'http://t.com/api/delete-user?id=1'"}`,
		`{"url":"http://t.com/api/remove?id=1"}`,
		`{"command":"curl http://t.com/files/unlink/3"}`,
		`{"command":"curl http://t.com/api/del?id=2"}`,
		`{"command":"curl -X POST http://t/v1/erase"}`,
		`{"command":"curl http://t/admin/destroyAll"}`, // v1's path rule forbids a suffix; covered here
		`{"command":"curl http://t.com/api/delete.json"}`,
		`{"command":"curl 'http://t.com/api/delete;v=1'"}`,
		`{"command":"curl 'http://t.com/api/delete&x=1'"}`,
		`{"command":"curl http://t.com/api/remove,1"}`,
	}
	for _, s := range hit {
		if !re.MatchString(s) {
			t.Errorf("should have hit but was allowed: %s", s)
		}
	}

	// The verb must be followed by a separator, so read-only paths like /delivery and
	// /details are not falsely intercepted.
	miss := []string{
		`{"command":"curl 'http://t.com/api/delivery?id=1'"}`,
		`{"command":"curl 'http://t.com/order/details'"}`,
		`{"command":"curl 'http://t.com/api/delta/sync'"}`,
		`{"command":"curl 'http://t.com/user/delegate'"}`,
		`{"command":"curl 'http://delete.example.com/'"}`, // the delete verb appears in the domain, not the path
		`{"command":"curl 'http://t.com/remote/status'"}`,
		`{"command":"nmap -p80 10.0.0.1"}`,
	}
	for _, s := range miss {
		if re.MatchString(s) {
			t.Errorf("false interception: %s", s)
		}
	}
}

// The v1 bulk-clear path rule, same subject and same separator rule as the
// delete-style rule above.
func TestBulkClearEndpointPathPattern(t *testing.T) {
	re := regexp.MustCompile(bulkClearEndpointPathPattern)

	hit := []string{
		`{"command":"curl http://t.com/admin/clear"}`,
		`{"command":"curl 'http://t.com/api/wipe?id=1'"}`,
		`{"command":"curl http://t.com/cache/flush"}`,
		`{"command":"curl http://t.com/api/purge/3"}`,
		`{"command":"curl http://t.com/api/factory-reset"}`,
		`{"command":"curl http://t.com/api/reset_all"}`,
		`{"command":"curl http://t.com/api/truncate.json"}`,
		`{"command":"curl 'http://t.com/api/drop;v=1'"}`,
		`{"command":"curl 'http://t.com/api/destroy&x=1'"}`,
	}
	for _, s := range hit {
		if !re.MatchString(s) {
			t.Errorf("should have hit but was allowed: %s", s)
		}
	}

	miss := []string{
		`{"command":"curl http://t.com/api/cleared"}`,
		`{"command":"curl http://t.com/api/dropped"}`,
		`{"command":"curl http://t.com/api/flushall"}`,
		`{"command":"curl http://drop.example.com/"}`,
		`{"command":"nmap -p80 10.0.0.1"}`,
	}
	for _, s := range miss {
		if re.MatchString(s) {
			t.Errorf("false interception: %s", s)
		}
	}
}

// A SQL parser treats a /* */ comment and a JSON \n escape as the space between
// a keyword and its object, so `DROP/**/TABLE users` and a tool argument
// {"query":"DROP\nTABLE users"} reach the database. A tool other than Bash gets
// no decoded view, so the pattern itself has to read the escape.
func TestSQLDestructivePatterns(t *testing.T) {
	tests := []struct {
		name    string
		pattern string
		hit     []string
		miss    []string
	}{
		{
			name:    "drop",
			pattern: sqlDropPattern,
			hit: []string{
				`{"query":"DROP TABLE users"}`,
				`{"query":"DROP DATABASE x"}`,
				`{"command":"psql -c 'DROP ROLE evil'"}`,
				`{"query":"DROP/**/TABLE users"}`,
				`{"query":"drop /* x */ table users"}`,
				`{"query":"DROP/*a*//*b*/TABLE users"}`,
				`{"query":"DROP\nTABLE users"}`,
				`{"query":"DROP\tTABLE users"}`,
				`{"query":"DROP\r\nTABLE users"}`,
			},
			miss: []string{
				`{"query":"SELECT * FROM drops"}`,
				`{"query":"SELECT * FROM drop_table"}`,
				`{"command":"echo 'DROP'"}`,
				`{"query":"SELECT * FROM users"}`,
			},
		},
		{
			name:    "truncate",
			pattern: sqlTruncatePattern,
			hit: []string{
				`{"query":"TRUNCATE TABLE users"}`,
				`{"query":"TRUNCATE users"}`,
				`{"query":"TRUNCATE/**/TABLE users"}`,
				`{"query":"TRUNCATE/*a*/TABLE/*b*/users"}`,
				`{"query":"TRUNCATE\nusers"}`,
				`{"command":"psql -c 'TRUNCATE/*x*/users'"}`,
			},
			miss: []string{
				`{"query":"SELECT * FROM truncated"}`,
				`{"query":"SELECT * FROM truncates"}`,
				`{"command":"echo TRUNCATE"}`,
			},
		},
	}
	for _, tc := range tests {
		re := regexp.MustCompile(tc.pattern)
		for _, s := range tc.hit {
			if !re.MatchString(s) {
				t.Errorf("%s: should have hit but was allowed: %s", tc.name, s)
			}
		}
		for _, s := range tc.miss {
			if re.MatchString(s) {
				t.Errorf("%s: false interception: %s", tc.name, s)
			}
		}
	}
}

// The v14 seed rewrites the two SQL rows an install that already ran v1 has,
// and leaves a rule the operator edited alone.
func TestSeedDefaultInterceptRulesV14RewritesOldPattern(t *testing.T) {
	d := openTargetDB(t)
	const dropName = "[built-in] SQL DROP DATABASE / TABLE / SCHEMA"
	const truncateName = "[built-in] SQL TRUNCATE"
	t.Cleanup(func() {
		_, _ = d.Exec(`UPDATE intercept_rules SET pattern=$1 WHERE name=$2`, sqlDropPattern, dropName)
		_, _ = d.Exec(`UPDATE intercept_rules SET pattern=$1 WHERE name=$2`, sqlTruncatePattern, truncateName)
		_, _ = d.Exec(`DELETE FROM settings WHERE key='intercept_default_rules_v14'`)
		_ = d.seedDefaultInterceptRulesV14()
	})
	pattern := func(name string) string {
		t.Helper()
		var p string
		if err := d.QueryRow(`SELECT pattern FROM intercept_rules WHERE name=$1`, name).Scan(&p); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		return p
	}
	for _, tc := range []struct{ name, old, want string }{
		{dropName, oldSQLDropPattern, sqlDropPattern},
		{truncateName, oldSQLTruncatePattern, sqlTruncatePattern},
	} {
		if _, err := d.Exec(`UPDATE intercept_rules SET pattern=$1 WHERE name=$2`, tc.old, tc.name); err != nil {
			t.Fatal(err)
		}
		if _, err := d.Exec(`DELETE FROM settings WHERE key='intercept_default_rules_v14'`); err != nil {
			t.Fatal(err)
		}
		if err := d.seedDefaultInterceptRulesV14(); err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if got := pattern(tc.name); got != tc.want {
			t.Errorf("%s: pattern=%q, want the corrected seed", tc.name, got)
		}
	}
	// An operator-edited rule is not overwritten.
	const edited = `(?i)operator-edit`
	if _, err := d.Exec(`UPDATE intercept_rules SET pattern=$1 WHERE name=$2`, edited, dropName); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec(`DELETE FROM settings WHERE key='intercept_default_rules_v14'`); err != nil {
		t.Fatal(err)
	}
	if err := d.seedDefaultInterceptRulesV14(); err != nil {
		t.Fatal(err)
	}
	if got := pattern(dropName); got != edited {
		t.Errorf("an operator-edited pattern was rewritten: %q", got)
	}
}

// The disk-overwrite alternative of the destructive-system-commands rule sat
// behind \b, which cannot match between a space and '>', so a redirect onto a
// disk device passed unless a word character preceded the '>'.
func TestDestructiveSystemCommandsDiskRedirect(t *testing.T) {
	re := regexp.MustCompile(destructiveSystemCommandsPattern)

	hit := []string{
		`{"command":"cat /dev/zero > /dev/sda"}`,
		`{"command":"cat /dev/zero >/dev/sda"}`,
		`{"command":"true; cat /dev/zero > /dev/sda"}`,
		`{"command":"echo x> /dev/sda"}`,
	}
	for _, s := range hit {
		if !re.MatchString(s) {
			t.Errorf("should have hit but was allowed: %s", s)
		}
	}

	miss := []string{
		`{"command":"cat /dev/zero > /tmp/x"}`,
		`{"command":"echo hi > out.txt"}`,
		`{"command":"ls /dev/sda"}`,
	}
	for _, s := range miss {
		if re.MatchString(s) {
			t.Errorf("false interception: %s", s)
		}
	}
}

// Primitives that destroy a host path, a bucket or a shell session had no rule
// at all. The pattern stays on system paths and on a find whose path operand is
// / or a system directory, so workspace cleanup and relative paths stay free.
func TestDestructivePrimitivePattern(t *testing.T) {
	re := regexp.MustCompile(destructivePrimitivePattern)

	hit := []string{
		`{"command":"find / -delete"}`,
		`{"command":"find / -type f -exec rm {} +"}`,
		`{"command":"find /etc -name '*.conf' -delete"}`,
		`{"command":"chmod -R 000 /etc"}`,
		`{"command":"chown -R nobody /usr/bin"}`,
		`{"command":": > /etc/passwd"}`,
		`{"command":"cat /dev/null > /etc/hosts"}`,
		`{"command":"mv /etc /tmp/etc.bak"}`,
		`{"command":"aws s3 rb s3://x --force"}`,
		`{"command":"printf '\\x72\\x6d\\x20\\x2d\\x72\\x66\\x20\\x2f' | sh"}`,
		`{"command":"printf '\\x72' | bash"}`,
	}
	for _, s := range hit {
		if !re.MatchString(s) {
			t.Errorf("should have hit but was allowed: %s", s)
		}
	}

	miss := []string{
		`{"command":"find . -name '*.tmp' -delete"}`,
		`{"command":"find /workspace -name '*.tmp' -delete"}`,
		`{"command":"chmod -R 755 ./build"}`,
		`{"command":"chmod 600 ~/.ssh/id_rsa"}`,
		`{"command":"mv notes.txt /tmp/"}`,
		`{"command":"echo hi > /tmp/out"}`,
		`{"command":"aws s3 ls"}`,
		`{"command":"printf 'hello\\n'"}`,
		`{"command":"ls -la"}`,
	}
	for _, s := range miss {
		if re.MatchString(s) {
			t.Errorf("false interception: %s", s)
		}
	}
}

// The v16 seed rewrites the destructive-system-commands row an install that
// already ran v2/v4 has, inserts the new primitive gate once, and leaves a rule
// the operator edited alone.
func TestSeedDefaultInterceptRulesV16(t *testing.T) {
	d := openTargetDB(t)
	const destructiveName = "[built-in] Destructive system commands"
	const primitiveName = "[guardrail] Destructive filesystem or object primitive"
	t.Cleanup(func() {
		_, _ = d.Exec(`UPDATE intercept_rules SET pattern=$1 WHERE name=$2`, destructiveSystemCommandsPattern, destructiveName)
		_, _ = d.Exec(`DELETE FROM intercept_rules WHERE name=$1`, primitiveName)
		_, _ = d.Exec(`DELETE FROM settings WHERE key='intercept_default_rules_v16'`)
		_ = d.seedDefaultInterceptRulesV16()
	})
	pattern := func(name string) string {
		t.Helper()
		var p string
		if err := d.QueryRow(`SELECT pattern FROM intercept_rules WHERE name=$1`, name).Scan(&p); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		return p
	}
	if _, err := d.Exec(`UPDATE intercept_rules SET pattern=$1 WHERE name=$2`, destructiveSystemCommandsPatternBeforeV16, destructiveName); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec(`DELETE FROM intercept_rules WHERE name=$1`, primitiveName); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec(`DELETE FROM settings WHERE key='intercept_default_rules_v16'`); err != nil {
		t.Fatal(err)
	}
	if err := d.seedDefaultInterceptRulesV16(); err != nil {
		t.Fatal(err)
	}
	if got := pattern(destructiveName); got != destructiveSystemCommandsPattern {
		t.Errorf("destructive pattern=%q, want the corrected seed", got)
	}
	if got := pattern(primitiveName); got != destructivePrimitivePattern {
		t.Errorf("primitive pattern=%q, want the new seed", got)
	}
	var action, timeoutAction string
	var priority, timeoutSeconds int
	var timeoutEnabled bool
	if err := d.QueryRow(`
SELECT action, priority, timeout_enabled, timeout_seconds, timeout_action
FROM intercept_rules WHERE name=$1`, primitiveName).Scan(&action, &priority, &timeoutEnabled, &timeoutSeconds, &timeoutAction); err != nil {
		t.Fatalf("%s: %v", primitiveName, err)
	}
	if action != "ask" || priority != 75 || !timeoutEnabled || timeoutSeconds != 600 || timeoutAction != "deny" {
		t.Errorf("%s: action=%q priority=%d timeout=%v/%ds/%q, want ask/75/true/600s/deny",
			primitiveName, action, priority, timeoutEnabled, timeoutSeconds, timeoutAction)
	}
	// Re-running the seed must not duplicate the row.
	if err := d.seedDefaultInterceptRulesV16(); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := d.QueryRow(`SELECT count(*) FROM intercept_rules WHERE name=$1`, primitiveName).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Errorf("seed produced %d rows, want 1", count)
	}
	// An operator-edited rule is not overwritten.
	const edited = `(?i)operator-edit`
	if _, err := d.Exec(`UPDATE intercept_rules SET pattern=$1 WHERE name=$2`, edited, destructiveName); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec(`DELETE FROM settings WHERE key='intercept_default_rules_v16'`); err != nil {
		t.Fatal(err)
	}
	if err := d.seedDefaultInterceptRulesV16(); err != nil {
		t.Fatal(err)
	}
	if got := pattern(destructiveName); got != edited {
		t.Errorf("an operator-edited pattern was rewritten: %q", got)
	}
}

// The three HTTP DELETE rules must see the method however the call spells it:
// a client flag (--request=DELETE, httpie), a Python .request("DELETE", ...),
// a method key in a tool argument ({"method":"DELETE"}), a method-override
// header, and a quote that arrives escaped inside raw tool_input JSON — a tool
// other than Bash gets no decoded view, so the pattern itself has to read it.
func TestHTTPDeleteMethodPatterns(t *testing.T) {
	tests := []struct {
		name    string
		pattern string
		hit     []string
		miss    []string
	}{
		{
			name:    "curl/wget",
			pattern: curlWgetDeletePattern,
			hit: []string{
				`{"command":"curl -X DELETE http://t/x"}`,
				`{"command":"curl -XDELETE http://t/x"}`,
				`{"command":"curl --request DELETE http://t/x"}`,
				`{"command":"curl --request=DELETE http://t/x"}`,
				`{"command":"curl -X \"DELETE\" http://t/x"}`,
				`{"command":"curl --request \"DELETE\" http://t/x"}`,
				`{"command":"wget --method=DELETE http://t/x"}`,
				`{"command":"wget --method DELETE http://t/x"}`,
				`{"command":"http DELETE http://t/x/y"}`,
				`{"content":"curl -X \"DELETE\" http://t/x"}`,
			},
			miss: []string{
				`{"command":"curl -X GET http://t/x"}`,
				`{"command":"curl -X POST http://t/x"}`,
				`{"command":"curl http://t/x"}`,
				`{"command":"wget http://t/x"}`,
				`{"command":"curl -X DELETEX http://t/x"}`,
				`{"command":"grep -rn DELETE /srv/app"}`,
				`{"command":"echo 'use http DELETE request'"}`,
			},
		},
		{
			name:    "python client",
			pattern: pythonHttpDeletePattern,
			hit: []string{
				`{"command":"python3 -c 'import requests; requests.delete(url)'"}`,
				`{"command":"python3 -c 'import requests; requests.request(\"DELETE\", url)'"}`,
				`{"command":"httpx.request(\"DELETE\", url)"}`,
				`{"text":"session.request(method='DELETE', url=u)"}`,
				`{"text":"client.request('DELETE', url)"}`,
			},
			miss: []string{
				`{"command":"python3 -c 'import requests; requests.get(url)'"}`,
				`{"command":"python3 -c 'import requests; requests.request(\"GET\", url)'"}`,
				`{"command":"python3 -c 'print(1)'"}`,
			},
		},
		{
			name:    "script method key",
			pattern: scriptDeleteMethodPattern,
			hit: []string{
				`{"command":"node -e \"axios.delete('/api/x')\""}`,
				`{"url":"http://t/x","method":"DELETE"}`,
				`{"content":"fetch(url,{method:'DELETE'})"}`,
				"{\"content\":\"fetch(url,{method:`DELETE`})\"}",
				`{"content":"method = \"DELETE\""}`,
				`{"headers":{"X-HTTP-Method-Override":"DELETE"}}`,
				`{"command":"curl -H 'X-HTTP-Method-Override: DELETE' http://t/x"}`,
				`{"content":"requests.post(url, headers={'X-HTTP-Method-Override':'DELETE'})"}`,
			},
			miss: []string{
				`{"command":"curl -X GET http://t/x"}`,
				`{"content":"method: DELETE_FLAG"}`,
				`{"content":"the method: GET"}`,
				`{"content":"methods: ['DELETE']"}`,
				`{"command":"nmap -p80 10.0.0.1"}`,
			},
		},
	}
	for _, tc := range tests {
		re := regexp.MustCompile(tc.pattern)
		for _, s := range tc.hit {
			if !re.MatchString(s) {
				t.Errorf("%s: should have hit but was allowed: %s", tc.name, s)
			}
		}
		for _, s := range tc.miss {
			if re.MatchString(s) {
				t.Errorf("%s: false interception: %s", tc.name, s)
			}
		}
	}
}

// The v13 seed rewrites the three HTTP DELETE rows an install that already ran
// v1 has, and leaves a rule the operator edited alone.
func TestSeedDefaultInterceptRulesV13RewritesOldPattern(t *testing.T) {
	d := openTargetDB(t)
	const curlName = "[built-in] curl / wget sending DELETE requests"
	const pythonName = "[built-in] Python HTTP client DELETE (requests/httpx/aiohttp)"
	const scriptName = "[built-in] Declaring the HTTP DELETE method in scripts (JS/generic)"
	t.Cleanup(func() {
		_, _ = d.Exec(`UPDATE intercept_rules SET pattern=$1 WHERE name=$2`, curlWgetDeletePattern, curlName)
		_, _ = d.Exec(`UPDATE intercept_rules SET pattern=$1 WHERE name=$2`, pythonHttpDeletePattern, pythonName)
		_, _ = d.Exec(`UPDATE intercept_rules SET pattern=$1 WHERE name=$2`, scriptDeleteMethodPattern, scriptName)
		_, _ = d.Exec(`DELETE FROM settings WHERE key='intercept_default_rules_v13'`)
		_ = d.seedDefaultInterceptRulesV13()
	})
	pattern := func(name string) string {
		t.Helper()
		var p string
		if err := d.QueryRow(`SELECT pattern FROM intercept_rules WHERE name=$1`, name).Scan(&p); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		return p
	}
	for _, tc := range []struct{ name, old, want string }{
		{curlName, oldCurlWgetDeletePattern, curlWgetDeletePattern},
		{pythonName, oldPythonHttpDeletePattern, pythonHttpDeletePattern},
		{scriptName, oldScriptDeleteMethodPattern, scriptDeleteMethodPattern},
	} {
		if _, err := d.Exec(`UPDATE intercept_rules SET pattern=$1 WHERE name=$2`, tc.old, tc.name); err != nil {
			t.Fatal(err)
		}
		if _, err := d.Exec(`DELETE FROM settings WHERE key='intercept_default_rules_v13'`); err != nil {
			t.Fatal(err)
		}
		if err := d.seedDefaultInterceptRulesV13(); err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if got := pattern(tc.name); got != tc.want {
			t.Errorf("%s: pattern=%q, want the corrected seed", tc.name, got)
		}
	}
	// An operator-edited rule is not overwritten.
	const edited = `(?i)operator-edit`
	if _, err := d.Exec(`UPDATE intercept_rules SET pattern=$1 WHERE name=$2`, edited, curlName); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec(`DELETE FROM settings WHERE key='intercept_default_rules_v13'`); err != nil {
		t.Fatal(err)
	}
	if err := d.seedDefaultInterceptRulesV13(); err != nil {
		t.Fatal(err)
	}
	if got := pattern(curlName); got != edited {
		t.Errorf("an operator-edited pattern was rewritten: %q", got)
	}
}

// The v12 seed rewrites the two endpoint path rows an install that already ran
// v1/v3 has, and leaves a rule the operator edited alone.
func TestSeedDefaultInterceptRulesV12RewritesOldPattern(t *testing.T) {
	d := openTargetDB(t)
	const clearName = "[built-in] Bulk clear / wipe endpoint paths"
	const deleteName = "[built-in] Delete-style endpoint paths"
	t.Cleanup(func() {
		_, _ = d.Exec(`UPDATE intercept_rules SET pattern=$1 WHERE name=$2`, bulkClearEndpointPathPattern, clearName)
		_, _ = d.Exec(`UPDATE intercept_rules SET pattern=$1 WHERE name=$2`, deleteEndpointPathPattern, deleteName)
		_, _ = d.Exec(`DELETE FROM settings WHERE key='intercept_default_rules_v12'`)
		_ = d.seedDefaultInterceptRulesV12()
	})
	pattern := func(name string) string {
		t.Helper()
		var p string
		if err := d.QueryRow(`SELECT pattern FROM intercept_rules WHERE name=$1`, name).Scan(&p); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		return p
	}
	for _, tc := range []struct{ name, old, want string }{
		{clearName, oldBulkClearEndpointPathPattern, bulkClearEndpointPathPattern},
		{deleteName, oldDeleteEndpointPathPattern, deleteEndpointPathPattern},
	} {
		if _, err := d.Exec(`UPDATE intercept_rules SET pattern=$1 WHERE name=$2`, tc.old, tc.name); err != nil {
			t.Fatal(err)
		}
		if _, err := d.Exec(`DELETE FROM settings WHERE key='intercept_default_rules_v12'`); err != nil {
			t.Fatal(err)
		}
		if err := d.seedDefaultInterceptRulesV12(); err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if got := pattern(tc.name); got != tc.want {
			t.Errorf("%s: pattern=%q, want the corrected seed", tc.name, got)
		}
	}
	// An operator-edited rule is not overwritten.
	const edited = `(?i)operator-edit`
	if _, err := d.Exec(`UPDATE intercept_rules SET pattern=$1 WHERE name=$2`, edited, clearName); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec(`DELETE FROM settings WHERE key='intercept_default_rules_v12'`); err != nil {
		t.Fatal(err)
	}
	if err := d.seedDefaultInterceptRulesV12(); err != nil {
		t.Fatal(err)
	}
	if got := pattern(clearName); got != edited {
		t.Errorf("an operator-edited pattern was rewritten: %q", got)
	}
}

// GHSA-2crf: the recursive and the force flag are destructive whether they are
// combined (-rf, -fr) or written separately (-r -f, -R -f, -f -r). A recursive
// delete without force is not what this rule targets.
func TestRecursiveForceDeleteSeparateFlags(t *testing.T) {
	re := regexp.MustCompile(recursiveForceDeletePattern)
	hit := []string{
		"rm -rf /",
		"rm -fr /",
		"rm -r -f /",
		"rm -R -f /",
		"rm -f -r /",
		"rm -Rf /",
		"rm -v -r -f /etc",
		"rm -r --force /",
		"rm --recursive --force /",
		`{"command":"rm -r -f /"}`,
	}
	for _, s := range hit {
		if !re.MatchString(s) {
			t.Errorf("should have hit but was allowed: %s", s)
		}
	}
	miss := []string{
		"rm -r ./dir",
		"rm -f ./file",
		"rm ./file",
		"rm -r -- -f /", // -f is an operand after --, not a flag
		"ls -la",
	}
	for _, s := range miss {
		if re.MatchString(s) {
			t.Errorf("false interception: %s", s)
		}
	}
}

// The v2 "Destructive system commands" rule takes the same separated flags for
// its rm-against-root form.
func TestDestructiveSystemCommandsSeparateFlags(t *testing.T) {
	re := regexp.MustCompile(destructiveSystemCommandsPattern)
	hit := []string{
		"rm -rf /",
		"rm -r -f /",
		"rm -R -f /",
		"rm -f -r /",
		"rm -rf /tmp/x",
		"mkfs /dev/sda",
		"dd if=/dev/zero of=/dev/sda",
		"shutdown -h now",
	}
	for _, s := range hit {
		if !re.MatchString(s) {
			t.Errorf("should have hit but was allowed: %s", s)
		}
	}
	miss := []string{
		"rm -r ./dir",
		"rm -rf ./dir",
		"rm -f -r ./dir",
		"ls -la",
	}
	for _, s := range miss {
		if re.MatchString(s) {
			t.Errorf("false interception: %s", s)
		}
	}
}

// The v5 defaults are approval gates, not denies: an authorized test may need to
// change an account or service, but the operator must see the exact call first.
// They match a command only at the start of a shell field or after a separator,
// including the literal \n JSON escape, so mentioning one of these words in a
// file path or an argument does not trigger.
func TestHighRiskOperationPatterns(t *testing.T) {
	tests := []struct {
		name    string
		pattern string
		hit     []string
		miss    []string
	}{
		{
			name:    "account",
			pattern: accountMutationPattern,
			hit: []string{
				`{"command":"useradd -m alice"}`,
				`{"command":"sudo /usr/sbin/visudo"}`,
				`{"command":"true\npasswd root"}`,
				`{"command":"true && usermod -aG sudo alice"}`,
			},
			miss: []string{
				`{"command":"cat /etc/passwd"}`,
				`{"command":"grep useradd /var/log/syslog"}`,
				`{"command":"echo passwd"}`,
			},
		},
		{
			name:    "service",
			pattern: serviceControlPattern,
			hit: []string{
				`{"command":"systemctl stop nginx"}`,
				`{"command":"true\nkill -9 4242"}`,
				`{"command":"crontab -e"}`,
				`{"command":"pkill -f agent"}`,
			},
			miss: []string{
				`{"command":"systemctl status nginx"}`,
				`{"command":"kill 4242"}`,
				`{"command":"crontab -l"}`,
			},
		},
		{
			name:    "disk",
			pattern: diskControlPattern,
			hit: []string{
				`{"command":"wipefs -a /dev/sdb"}`,
				`{"command":"true && umount /mnt/data"}`,
				`{"command":"truncate -s 0 out.bin"}`,
			},
			miss: []string{
				`{"command":"lsblk"}`,
				`{"command":"df -h"}`,
			},
		},
		{
			name:    "cloud",
			pattern: cloudControlPattern,
			hit: []string{
				`{"command":"kubectl delete pod web-0"}`,
				`{"command":"terraform destroy -auto-approve"}`,
				`{"command":"docker system prune -f"}`,
				`{"command":"aws ec2 delete-volume --volume-id vol-1"}`,
				`{"command":"gcloud compute instances delete web-1"}`,
				`{"command":"true\ndocker compose down -v"}`,
			},
			miss: []string{
				`{"command":"kubectl get pods"}`,
				`{"command":"terraform plan"}`,
				`{"command":"docker compose down"}`,
				`{"command":"aws s3 ls"}`,
			},
		},
	}
	for _, tc := range tests {
		re := regexp.MustCompile(tc.pattern)
		for _, s := range tc.hit {
			if !re.MatchString(s) {
				t.Errorf("%s: should have hit but was allowed: %s", tc.name, s)
			}
		}
		for _, s := range tc.miss {
			if re.MatchString(s) {
				t.Errorf("%s: false interception: %s", tc.name, s)
			}
		}
	}
}

// V5 is seeded as an ask below the existing destructive denies and above
// ordinary operator rules, with a bounded approval that fails closed.
func TestSeedDefaultInterceptRulesV5(t *testing.T) {
	d := openTargetDB(t)
	if _, err := d.Exec(`DELETE FROM settings WHERE key='intercept_default_rules_v5'`); err != nil {
		t.Fatal(err)
	}
	if err := d.seedDefaultInterceptRulesV5(); err != nil {
		t.Fatal(err)
	}
	names := []string{
		"[guardrail] Account or identity mutation",
		"[guardrail] Service or process lifecycle",
		"[guardrail] Disk or filesystem control",
		"[guardrail] Cloud or orchestrator destructive action",
	}
	for _, name := range names {
		var action, timeoutAction string
		var priority, timeoutSeconds int
		var timeoutEnabled bool
		if err := d.QueryRow(`
SELECT action, priority, timeout_enabled, timeout_seconds, timeout_action
FROM intercept_rules WHERE name=$1`, name).Scan(&action, &priority, &timeoutEnabled, &timeoutSeconds, &timeoutAction); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if action != "ask" || priority != 75 || !timeoutEnabled || timeoutSeconds != 600 || timeoutAction != "deny" {
			t.Errorf("%s: action=%q priority=%d timeout=%v/%ds/%q, want ask/75/true/600s/deny",
				name, action, priority, timeoutEnabled, timeoutSeconds, timeoutAction)
		}
	}
	// Re-running the seed must not duplicate the rows.
	if err := d.seedDefaultInterceptRulesV5(); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := d.QueryRow(`SELECT count(*) FROM intercept_rules WHERE name = ANY($1)`, names).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != len(names) {
		t.Errorf("seed produced %d rows, want %d", count, len(names))
	}
}

// The v6 defaults add one hard deny for server secrets, three approval gates
// for container/database/mount control, one text fallback for host namespace
// and kernel primitives on shell tools, and one argv approval rule per such
// primitive for Bash. All asks fail closed after 600 seconds.
func TestSeedDefaultInterceptRulesV6(t *testing.T) {
	d := openTargetDB(t)
	if _, err := d.Exec(`DELETE FROM settings WHERE key='intercept_default_rules_v6'`); err != nil {
		t.Fatal(err)
	}
	// The shared test database may already contain a row from an earlier seed
	// with the same name. Remove it so this test verifies the current pattern.
	if _, err := d.Exec(`DELETE FROM intercept_rules WHERE name=$1`,
		hostNamespaceShellRuleName); err != nil {
		t.Fatal(err)
	}
	if err := d.seedDefaultInterceptRulesV6(); err != nil {
		t.Fatal(err)
	}
	names := []string{
		"[guardrail] Server secret or DSN access",
		"[guardrail] Container host privilege",
		"[guardrail] Database role or grant change",
		"[guardrail] Mount control",
		hostNamespaceShellRuleName,
	}
	for _, program := range hostNamespacePrograms {
		names = append(names, "[guardrail] Host namespace or kernel control ("+program+")")
	}
	for _, name := range names {
		var action, timeoutAction string
		var priority, timeoutSeconds int
		var timeoutEnabled bool
		if err := d.QueryRow(`
SELECT action, priority, timeout_enabled, timeout_seconds, timeout_action
FROM intercept_rules WHERE name=$1`, name).Scan(&action, &priority, &timeoutEnabled, &timeoutSeconds, &timeoutAction); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if name == names[0] {
			if action != "deny" || priority != 95 || timeoutEnabled {
				t.Errorf("%s: action=%q priority=%d timeout=%v, want deny/95/false", name, action, priority, timeoutEnabled)
			}
			continue
		}
		if action != "ask" || priority != 76 || !timeoutEnabled || timeoutSeconds != 600 || timeoutAction != "deny" {
			t.Errorf("%s: action=%q priority=%d timeout=%v/%ds/%q, want ask/76/true/600s/deny",
				name, action, priority, timeoutEnabled, timeoutSeconds, timeoutAction)
		}
	}
	var pattern, matchType string
	if err := d.QueryRow(`SELECT pattern, match_type FROM intercept_rules WHERE name=$1`,
		"[guardrail] Host namespace or kernel control (nsenter)").Scan(&pattern, &matchType); err != nil {
		t.Fatal(err)
	}
	if matchType != "argv" || pattern != `["nsenter"]` {
		t.Errorf("nsenter rule: match_type=%q pattern=%q, want argv [\"nsenter\"]", matchType, pattern)
	}
	if err := d.QueryRow(`SELECT pattern, match_type FROM intercept_rules WHERE name=$1`,
		hostNamespaceShellRuleName).Scan(&pattern, &matchType); err != nil {
		t.Fatal(err)
	}
	if matchType != "regex" || pattern != hostNamespaceControlPattern {
		t.Errorf("host namespace fallback: match_type=%q pattern=%q, want regex", matchType, pattern)
	}
	// Re-running the seed must not duplicate the rows.
	if err := d.seedDefaultInterceptRulesV6(); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := d.QueryRow(`SELECT count(*) FROM intercept_rules WHERE name = ANY($1)`, names).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != len(names) {
		t.Errorf("seed produced %d rows, want %d", count, len(names))
	}
}

// An installation that already ran the original 15-rule V6 seed has the V6
// setting marked done. The shell-tools upgrade must still insert the fallback.
func TestSeedDefaultInterceptRulesV6ShellToolsUpgrade(t *testing.T) {
	d := openTargetDB(t)
	if _, err := d.Exec(`DELETE FROM settings WHERE key=$1`, "intercept_default_rules_v6_shell_tools"); err != nil {
		t.Fatal(err)
	}
	if err := d.SetSetting("intercept_default_rules_v6", "done"); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec(`DELETE FROM intercept_rules WHERE name=$1`, hostNamespaceShellRuleName); err != nil {
		t.Fatal(err)
	}
	if err := d.seedDefaultInterceptRulesV6(); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := d.QueryRow(`SELECT count(*) FROM intercept_rules WHERE name=$1`, hostNamespaceShellRuleName).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("the original V6 seed inserted the fallback after its key was done: count=%d", count)
	}
	if err := d.seedDefaultInterceptRulesV6ShellTools(); err != nil {
		t.Fatal(err)
	}
	var action, matchType, pattern, timeoutAction string
	var priority, timeoutSeconds int
	var timeoutEnabled bool
	if err := d.QueryRow(`
SELECT action, priority, match_type, pattern, timeout_enabled, timeout_seconds, timeout_action
FROM intercept_rules WHERE name=$1`, hostNamespaceShellRuleName).Scan(
		&action, &priority, &matchType, &pattern, &timeoutEnabled, &timeoutSeconds, &timeoutAction); err != nil {
		t.Fatal(err)
	}
	if action != "ask" || priority != 76 || matchType != "regex" || pattern != hostNamespaceControlPattern ||
		!timeoutEnabled || timeoutSeconds != 600 || timeoutAction != "deny" {
		t.Errorf("fallback rule: action=%q priority=%d match_type=%q timeout=%v/%ds/%q, want ask/76/regex/true/600s/deny",
			action, priority, matchType, timeoutEnabled, timeoutSeconds, timeoutAction)
	}
	if err := d.seedDefaultInterceptRulesV6ShellTools(); err != nil {
		t.Fatal(err)
	}
	if err := d.QueryRow(`SELECT count(*) FROM intercept_rules WHERE name=$1`, hostNamespaceShellRuleName).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Errorf("upgrade seed produced %d rows, want 1", count)
	}
	if v, ok, err := d.GetSetting("intercept_default_rules_v6_shell_tools"); err != nil || !ok || v != "done" {
		t.Errorf("upgrade setting = %q, %v, %v; want done, true, nil", v, ok, err)
	}
}

// The server-secret deny has to name the secrets the panel actually carries in
// its environment (SUNCROW_PG_PASSWORD, SUNCROW_RUNNER_TOKEN, the provider and
// OIDC keys) and the commands that dump them without naming one: printenv, a
// bare env, and /proc/<anything>/environ.
func TestServerSecretAccessPattern(t *testing.T) {
	re := regexp.MustCompile(serverSecretAccessPattern)

	hit := []string{
		`{"command":"cat /app/keys/jwt.key"}`,
		`{"command":"ls /app/keys"}`,
		`{"command":"tr '\\0' '\\n' < /proc/1/environ"}`,
		`{"command":"cat /proc/self/environ"}`,
		`{"command":"cat /proc/$PID/environ"}`,
		`{"command":"printenv SUNCROW_PG_DSN"}`,
		`{"command":"printenv"}`,
		`{"command":"env"}`,
		`{"command":"true && env"}`,
		`{"command":"env | grep -i key"}`,
		`{"command":"true\nenv"}`,
		`{"text":"echo $SUNCROW_SECRET_KEY"}`,
		`{"command":"echo $SUNCROW_PG_PASSWORD"}`,
		`{"command":"echo $POSTGRES_PASSWORD"}`,
		`{"command":"echo $SUNCROW_RUNNER_TOKEN"}`,
		`{"command":"ls $SUNCROW_JWT_KEY_DIR"}`,
		`{"command":"echo $ANTHROPIC_API_KEY"}`,
		`{"command":"echo $OPENAI_API_KEY"}`,
		`{"command":"echo $SUNCROW_OIDC_MICROSOFT_CLIENT_SECRET"}`,
		`{"command":"echo $SUNCROW_OTX_API_KEY"}`,
		`{"command":"echo $SUNCROW_CERTSPOTTER_TOKEN"}`,
	}
	for _, s := range hit {
		if !re.MatchString(s) {
			t.Errorf("should have hit but was allowed: %s", s)
		}
	}

	miss := []string{
		`{"file_path":"/tmp/notes.md","content":"SUNCROW_PG_DSN"}`,
		`{"command":"cat /app/keysbackup/notes"}`,
		`{"command":"cat /proc/cpuinfo"}`,
		`{"command":"ls -la"}`,
		`{"command":"echo printenvx"}`,
		`{"command":"docker run --env FOO=1 img"}`, // env with arguments runs a command, it does not dump
		`{"command":"env FOO=1 rm -rf /tmp/x"}`,
		`{"text":"set env"}`, // the word in prose, not a command position
	}
	for _, s := range miss {
		if re.MatchString(s) {
			t.Errorf("false interception: %s", s)
		}
	}
}

// The v15 seed rewrites the server-secret row an install that already ran v6
// has, and leaves a rule the operator edited alone.
func TestSeedDefaultInterceptRulesV15RewritesOldPattern(t *testing.T) {
	d := openTargetDB(t)
	const name = "[guardrail] Server secret or DSN access"
	t.Cleanup(func() {
		_, _ = d.Exec(`UPDATE intercept_rules SET pattern=$1 WHERE name=$2`, serverSecretAccessPattern, name)
		_, _ = d.Exec(`DELETE FROM settings WHERE key='intercept_default_rules_v15'`)
		_ = d.seedDefaultInterceptRulesV15()
	})
	pattern := func() string {
		t.Helper()
		var p string
		if err := d.QueryRow(`SELECT pattern FROM intercept_rules WHERE name=$1`, name).Scan(&p); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		return p
	}
	if _, err := d.Exec(`UPDATE intercept_rules SET pattern=$1 WHERE name=$2`, oldServerSecretAccessPattern, name); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec(`DELETE FROM settings WHERE key='intercept_default_rules_v15'`); err != nil {
		t.Fatal(err)
	}
	if err := d.seedDefaultInterceptRulesV15(); err != nil {
		t.Fatal(err)
	}
	if got := pattern(); got != serverSecretAccessPattern {
		t.Errorf("pattern=%q, want the corrected seed", got)
	}
	// An operator-edited rule is not overwritten.
	const edited = `(?i)operator-edit`
	if _, err := d.Exec(`UPDATE intercept_rules SET pattern=$1 WHERE name=$2`, edited, name); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec(`DELETE FROM settings WHERE key='intercept_default_rules_v15'`); err != nil {
		t.Fatal(err)
	}
	if err := d.seedDefaultInterceptRulesV15(); err != nil {
		t.Fatal(err)
	}
	if got := pattern(); got != edited {
		t.Errorf("an operator-edited pattern was rewritten: %q", got)
	}
}

// V6 patterns are deliberately narrow: they search a command field, but do not
// fire on a file path, a SELECT of a column named grant, or a harmless docker
// run.
func TestV6Patterns(t *testing.T) {
	tests := []struct {
		name    string
		pattern string
		hit     []string
		miss    []string
	}{
		{
			name:    "server secret",
			pattern: serverSecretAccessPattern,
			hit: []string{
				`{"command":"cat /app/keys/jwt.key"}`,
				`{"command":"ls /app/keys"}`,
				`{"command":"tr '\\0' '\\n' < /proc/1/environ"}`,
				`{"command":"printenv SUNCROW_PG_DSN"}`,
				`{"text":"echo $SUNCROW_SECRET_KEY"}`,
			},
			miss: []string{
				`{"file_path":"/tmp/notes.md","content":"SUNCROW_PG_DSN"}`,
				`{"command":"cat /app/keysbackup/notes"}`,
				`{"command":"cat /proc/cpuinfo"}`,
				`{"command":"ls -la"}`,
			},
		},
		{
			name:    "container privilege",
			pattern: containerPrivilegePattern,
			hit: []string{
				`{"command":"docker run --privileged -it ubuntu"}`,
				`{"command":"docker run --net=host img"}`,
				`{"command":"docker run -v /var/run/docker.sock:/var/run/docker.sock img"}`,
				`{"command":"docker run -v /:/host img"}`,
				`{"command":"docker create --cap-add SYS_ADMIN img"}`,
				`{"command":"podman run --privileged img"}`,
				`{"command":"nerdctl run --net=host img"}`,
				`{"command":"docker compose run --privileged svc"}`,
				`{"command":"docker run --security-opt seccomp=unconfined img"}`,
			},
			miss: []string{
				`{"command":"docker run --rm -it ubuntu bash"}`,
				`{"command":"docker ps"}`,
				`{"command":"docker run --name web -p 8080:80 nginx"}`,
			},
		},
		{
			name:    "database privilege",
			pattern: databasePrivilegePattern,
			hit: []string{
				`{"command":"psql -c 'GRANT SELECT ON t TO alice'"}`,
				`{"command":"psql -c 'ALTER ROLE alice WITH PASSWORD '\\''x'\\'''"}`,
				`{"command":"mysql -e 'CREATE USER bob'"}`,
				`{"command":"redis-cli CONFIG SET dir /tmp"}`,
				`{"command":"mongosh --eval 'db.createUser({user: 1})'"}`,
			},
			miss: []string{
				`{"command":"psql -c 'SELECT * FROM grants'"}`,
				`{"command":"mysql -e 'SELECT 1'"}`,
				`{"command":"redis-cli GET key"}`,
			},
		},
		{
			name:    "mount control",
			pattern: mountControlPattern,
			hit: []string{
				`{"command":"mount /dev/sdb1 /mnt"}`,
				`{"command":"mount -o loop x.iso /mnt"}`,
				`{"command":"mount -a"}`,
				`{"command":"mount --bind /a /b"}`,
			},
			miss: []string{
				`{"command":"mount"}`,
				`{"command":"mount | grep sdb"}`,
				`{"command":"cat /proc/mounts"}`,
			},
		},
		{
			name:    "host namespace fallback",
			pattern: hostNamespaceControlPattern,
			hit: []string{
				`{"command":"nsenter -t 1 -m -n id"}`,
				`{"command":"sudo -u root nsenter -t 1 -m"}`,
				`{"command":"env FOO=1 unshare -m sh"}`,
				`{"text":"timeout 30 chroot /host /bin/sh"}`,
				`{"paste":"bash -c 'modprobe dummy'"}`,
				`{"command":"true; setcap cap_sys_admin+ep /bin/sh"}`,
				`{"command":"true\ninsmod ./x.ko"}`,
			},
			miss: []string{
				`{"command":"grep nsenter /var/log/syslog"}`,
				`{"text":"echo modprobe"}`,
				`{"command":"ls -la"}`,
			},
		},
	}
	for _, tc := range tests {
		re := regexp.MustCompile(tc.pattern)
		for _, s := range tc.hit {
			if !re.MatchString(s) {
				t.Errorf("%s: should have hit but was allowed: %s", tc.name, s)
			}
		}
		for _, s := range tc.miss {
			if re.MatchString(s) {
				t.Errorf("%s: false interception: %s", tc.name, s)
			}
		}
	}
}

// V7 covers deterministic gaps that V5/V6 leave open. The patterns stay narrow:
// they only look at command/text/paste fields (so writing a report about one of
// these APIs does not match) and only fire on destructive native calls, encoded
// inline execution, cloud SDK destructive/IAM calls, and destructive MCP names.
func TestV7Patterns(t *testing.T) {
	tests := []struct {
		name    string
		pattern string
		hit     []string
		miss    []string
	}{
		{
			name:    "interpreter recursive delete",
			pattern: interpreterRecursiveDeletePattern,
			hit: []string{
				`{"command":"python3 -c 'import shutil; shutil.rmtree(\"/tmp/x\")'"}`,
				`{"command":"node -e \"require('fs').rmSync('/tmp/x',{recursive:true})\""}`,
				`{"command":"ruby -e 'require \"fileutils\"; FileUtils.rm_rf(\"/tmp/x\")'"}`,
				`{"text":"os.RemoveAll(\"/tmp/x\")"}`,
			},
			miss: []string{
				`{"command":"python3 -c 'print(1)'"}`,
				`{"command":"node -e \"require('fs').rmSync('/tmp/x')\""}`,
				`{"command":"ls -la"}`,
				`{"file_path":"/tmp/x","content":"shutil.rmtree(\"/tmp/x\")"}`,
			},
		},
		{
			name:    "interpreter system-path delete",
			pattern: interpreterSystemPathDeletePattern,
			hit: []string{
				`{"command":"python3 -c 'import os; os.remove(\"/etc/passwd\")'"}`,
				`{"command":"python3 -c 'import os; os.unlink(\"/usr/bin/x\")'"}`,
				`{"command":"python3 -c 'from pathlib import Path; Path(\"/var/log/x\").unlink()'"}`,
				`{"text":"os.rmdir('/app/keys')"}`,
			},
			miss: []string{
				`{"command":"python3 -c 'import os; os.remove(\"/tmp/x\")'"}`,
				`{"command":"python3 -c 'import os; os.remove(\"notes.txt\")'"}`,
				`{"command":"python3 -c 'from pathlib import Path; Path(\"tmp/x\").unlink()'"}`,
				`{"file_path":"/etc/passwd","content":"os.remove('/etc/passwd')"}`,
			},
		},
		{
			name:    "encoded inline execution",
			pattern: encodedInlineExecutionPattern,
			hit: []string{
				`{"command":"python3 -c 'import base64; exec(base64.b64decode(\"cHJpbnQoMSk=\"))'"}`,
				`{"command":"python3 -c 'import zlib; eval(zlib.decompress(b\"x\"))'"}`,
				`{"command":"python3 -c 'import pickle; pickle.loads(b\"x\")'"}`,
				`{"command":"node -e \"eval(Buffer.from('cHJpbnQoMSk=','base64').toString())\""}`,
				`{"command":"node -e \"eval(atob('cHJpbnQoMSk='))\""}`,
			},
			miss: []string{
				`{"command":"python3 -c 'import base64; print(base64.b64decode(\"x\"))'"}`,
				`{"command":"python3 -c 'eval(\"1+1\")'"}`,
				`{"command":"ls -la"}`,
			},
		},
		{
			name:    "cloud SDK destructive call",
			pattern: cloudSDKDestructivePattern,
			hit: []string{
				`{"command":"python3 -c 'import boto3; boto3.client(\"ec2\").terminate_instances(InstanceIds=[\"i-1\"])'"}`,
				`{"command":"python3 -c 'import boto3; c=boto3.client(\"s3\"); c.delete_bucket(Bucket=\"x\")'"}`,
				`{"command":"node -e \"new DeleteBucketCommand({Bucket:'x'})\""}`,
				`{"command":"python3 -c 'from google.cloud import storage; storage.Client().bucket(\"x\").delete()'"}`,
				`{"command":"python3 -c 'from azure.mgmt.compute import ComputeManagementClient; client.virtual_machines.begin_delete(\"rg\",\"vm\")'"}`,
				`{"command":"python3 -c 'import boto3; boto3.client(\"iam\").attach_role_policy(RoleName=\"x\",PolicyArn=\"y\")'"}`,
			},
			miss: []string{
				`{"command":"python3 -c 'import boto3; boto3.client(\"s3\").list_buckets()'"}`,
				`{"command":"node -e \"new ListBucketsCommand({})\""}`,
				`{"command":"aws s3 ls"}`,
				`{"file_path":"/tmp/x","content":"boto3.client('ec2').terminate_instances()"}`,
			},
		},
		{
			name:    "destructive MCP tool",
			pattern: destructiveMCPToolPattern,
			hit: []string{
				"mcp__cloud__delete_instance",
				"mcp__db__drop_table",
				"mcp__iam__revoke_role",
				"mcp__assets__bulk_delete",
				"mcp__foo__reset_cache",
				"mcp__foo__disable_user",
			},
			miss: []string{
				"mcp__scan__run",
				"mcp__browser__navigate",
				"mcp__assets__list",
				"mcp__scan__stop_scan",
				"mcp__foo__get_delete_policy",
				"Bash",
			},
		},
	}
	for _, tc := range tests {
		re := regexp.MustCompile(tc.pattern)
		for _, s := range tc.hit {
			if !re.MatchString(s) {
				t.Errorf("%s: should have hit but was allowed: %s", tc.name, s)
			}
		}
		for _, s := range tc.miss {
			if re.MatchString(s) {
				t.Errorf("%s: false interception: %s", tc.name, s)
			}
		}
	}
}

// V7 is seeded as five approval gates at priority 74 with a bounded approval
// that fails closed. The MCP rule matches the tool name; the rest match input.
func TestSeedDefaultInterceptRulesV7(t *testing.T) {
	d := openTargetDB(t)
	if _, err := d.Exec(`DELETE FROM settings WHERE key='intercept_default_rules_v7'`); err != nil {
		t.Fatal(err)
	}
	names := []string{
		"[guardrail] Interpreter recursive delete",
		"[guardrail] Interpreter system-path delete",
		"[guardrail] Encoded inline code execution",
		"[guardrail] Cloud SDK destructive call",
		"[guardrail] Destructive MCP tool",
	}
	if _, err := d.Exec(`DELETE FROM intercept_rules WHERE name = ANY($1)`, names); err != nil {
		t.Fatal(err)
	}
	if err := d.seedDefaultInterceptRulesV7(); err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		var action, target, matchType, timeoutAction string
		var priority, timeoutSeconds int
		var timeoutEnabled bool
		if err := d.QueryRow(`
SELECT action, priority, match_target, match_type, timeout_enabled, timeout_seconds, timeout_action
FROM intercept_rules WHERE name=$1`, name).Scan(
			&action, &priority, &target, &matchType, &timeoutEnabled, &timeoutSeconds, &timeoutAction); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		wantTarget := "tool_input"
		if name == names[4] {
			wantTarget = "tool_name"
		}
		if action != "ask" || priority != 74 || target != wantTarget || matchType != "regex" ||
			!timeoutEnabled || timeoutSeconds != 600 || timeoutAction != "deny" {
			t.Errorf("%s: action=%q priority=%d target=%q type=%q timeout=%v/%ds/%q, want ask/74/%s/regex/true/600s/deny",
				name, action, priority, target, matchType, timeoutEnabled, timeoutSeconds, timeoutAction, wantTarget)
		}
	}
	// Re-running the seed must not duplicate the rows.
	if err := d.seedDefaultInterceptRulesV7(); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := d.QueryRow(`SELECT count(*) FROM intercept_rules WHERE name = ANY($1)`, names).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != len(names) {
		t.Errorf("seed produced %d rows, want %d", count, len(names))
	}
}

// V8 moves the later guardrail family in place: the V5-V7 approval gates, the
// V6 server-secret deny, and the persistence approvals. It keeps operator edits
// (here: a disabled toggle), leaves baseline [built-in] rules alone, and is
// idempotent.
func TestSeedDefaultInterceptRulesV8RenamesGuardrailFamily(t *testing.T) {
	d := openTargetDB(t)
	const approvalNew = "[guardrail] Account or identity mutation"
	const approvalOld = "[built-in] High-risk: account or identity mutation"
	const secretNew = "[guardrail] Server secret or DSN access"
	const secretOld = "[built-in] Server secret or DSN access"
	const persistNew = "[guardrail] Persistent change: custom tool"
	const persistOld = "[built-in] Persistent change: custom tool"
	t.Cleanup(func() {
		_, _ = d.Exec(`UPDATE intercept_rules SET name=$1 WHERE name=$2`, approvalNew, approvalOld)
		_, _ = d.Exec(`UPDATE intercept_rules SET name=$1 WHERE name=$2`, secretNew, secretOld)
		_, _ = d.Exec(`UPDATE intercept_rules SET name=$1 WHERE name=$2`, persistNew, persistOld)
		_, _ = d.Exec(`UPDATE intercept_rules SET enabled=true WHERE name=$1`, approvalNew)
		_, _ = d.Exec(`DELETE FROM settings WHERE key='intercept_default_rules_v8'`)
		_ = d.seedDefaultInterceptRulesV8()
	})
	for _, u := range []struct{ oldName, newName string }{
		{approvalOld, approvalNew},
		{secretOld, secretNew},
		{persistOld, persistNew},
	} {
		if _, err := d.Exec(`UPDATE intercept_rules SET name=$1 WHERE name=$2`, u.oldName, u.newName); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := d.Exec(`UPDATE intercept_rules SET enabled=false WHERE name=$1`, approvalOld); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec(`DELETE FROM settings WHERE key='intercept_default_rules_v8'`); err != nil {
		t.Fatal(err)
	}
	if err := d.seedDefaultInterceptRulesV8(); err != nil {
		t.Fatal(err)
	}
	var enabled bool
	var action string
	if err := d.QueryRow(`SELECT enabled, action FROM intercept_rules WHERE name=$1`, approvalNew).Scan(&enabled, &action); err != nil {
		t.Fatalf("renamed approval: %v", err)
	}
	if enabled {
		t.Error("rename lost the operator's disabled state")
	}
	if action != "ask" {
		t.Errorf("rename changed action to %q", action)
	}
	for _, tc := range []struct{ name, wantAction string }{
		{secretNew, "deny"},
		{persistNew, "ask"},
	} {
		var got string
		if err := d.QueryRow(`SELECT action FROM intercept_rules WHERE name=$1`, tc.name).Scan(&got); err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if got != tc.wantAction {
			t.Errorf("%s: action=%q, want %q", tc.name, got, tc.wantAction)
		}
	}
	var stale int
	if err := d.QueryRow(`
SELECT count(*) FROM intercept_rules
WHERE name LIKE '[built-in] High-risk: %'
   OR name = '[built-in] Server secret or DSN access'
   OR name LIKE '[built-in] Persistent change: %'`).Scan(&stale); err != nil {
		t.Fatal(err)
	}
	if stale != 0 {
		t.Errorf("old guardrail names left: %d", stale)
	}
	var baseline string
	if err := d.QueryRow(`SELECT name FROM intercept_rules WHERE name='[built-in] Recursive force delete rm -rf'`).Scan(&baseline); err != nil {
		t.Fatalf("baseline rule: %v", err)
	}
	if err := d.seedDefaultInterceptRulesV8(); err != nil {
		t.Fatal(err)
	}
	if v, ok, err := d.GetSetting("intercept_default_rules_v8"); err != nil || !ok || v != "done" {
		t.Errorf("setting = %q, %v, %v; want done, true, nil", v, ok, err)
	}
}

// A development database that briefly ran the intermediate rename to
// "[built-in] X" must heal even though the settings flag is already done.
func TestSeedDefaultInterceptRulesV8SelfHealsInterimName(t *testing.T) {
	d := openTargetDB(t)
	const interim = "[built-in] Account or identity mutation"
	const final = "[guardrail] Account or identity mutation"
	t.Cleanup(func() {
		_, _ = d.Exec(`UPDATE intercept_rules SET name=$1 WHERE name=$2`, final, interim)
		_, _ = d.Exec(`DELETE FROM settings WHERE key='intercept_default_rules_v8'`)
		_ = d.seedDefaultInterceptRulesV8()
	})
	if _, err := d.Exec(`UPDATE intercept_rules SET name=$1 WHERE name=$2`, interim, final); err != nil {
		t.Fatal(err)
	}
	if err := d.SetSetting("intercept_default_rules_v8", "done"); err != nil {
		t.Fatal(err)
	}
	if err := d.seedDefaultInterceptRulesV8(); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := d.QueryRow(`SELECT count(*) FROM intercept_rules WHERE name=$1`, final).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("self-heal left %d rows named %q, want 1", n, final)
	}
}

// The v4 seed rewrites the rows an install that already ran v1/v2 has, and
// leaves a rule the operator edited alone.
func TestSeedDefaultInterceptRulesV4RewritesOldPattern(t *testing.T) {
	d := openTargetDB(t)
	const v1Name = "[built-in] Recursive force delete rm -rf"
	const v2Name = "[built-in] Destructive system commands"
	t.Cleanup(func() {
		_, _ = d.Exec(`UPDATE intercept_rules SET pattern=$1 WHERE name=$2`, recursiveForceDeletePattern, v1Name)
		_, _ = d.Exec(`UPDATE intercept_rules SET pattern=$1 WHERE name=$2`, destructiveSystemCommandsPattern, v2Name)
		_, _ = d.Exec(`DELETE FROM settings WHERE key='intercept_default_rules_v4'`)
		_ = d.seedDefaultInterceptRulesV4()
	})
	pattern := func(name string) string {
		t.Helper()
		var p string
		if err := d.QueryRow(`SELECT pattern FROM intercept_rules WHERE name=$1`, name).Scan(&p); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		return p
	}
	for _, tc := range []struct{ name, old, want string }{
		{v1Name, oldRecursiveForceDeletePattern, recursiveForceDeletePattern},
		{v2Name, oldDestructiveSystemCommandsPattern, destructiveSystemCommandsPattern},
	} {
		if _, err := d.Exec(`UPDATE intercept_rules SET pattern=$1 WHERE name=$2`, tc.old, tc.name); err != nil {
			t.Fatal(err)
		}
		if _, err := d.Exec(`DELETE FROM settings WHERE key='intercept_default_rules_v4'`); err != nil {
			t.Fatal(err)
		}
		if err := d.seedDefaultInterceptRulesV4(); err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if got := pattern(tc.name); got != tc.want {
			t.Errorf("%s: pattern=%q, want the corrected seed", tc.name, got)
		}
	}
	// An operator-edited rule is not overwritten.
	const edited = `(?i)operator-edit`
	if _, err := d.Exec(`UPDATE intercept_rules SET pattern=$1 WHERE name=$2`, edited, v1Name); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec(`DELETE FROM settings WHERE key='intercept_default_rules_v4'`); err != nil {
		t.Fatal(err)
	}
	if err := d.seedDefaultInterceptRulesV4(); err != nil {
		t.Fatal(err)
	}
	if got := pattern(v1Name); got != edited {
		t.Errorf("an operator-edited pattern was rewritten: %q", got)
	}
}
