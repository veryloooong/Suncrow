// Package db is the PostgreSQL data source for Suncrow (replacing the old graph
// single-file SQLite). It opens the connection, applies the schema, and seeds
// the built-in agents and variable catalog.
//
// Schema changes:
//   - schema.sql remains the idempotent base, executed on every startup.
//   - Any new DDL goes in a numbered migration, migrations/NNNN_slug.sql.
//     Open applies pending migrations once, in version order, and records
//     each in schema_migrations with the SHA-256 of its file.
//   - A published migration is never edited: Open refuses to start when an
//     applied migration's checksum no longer matches its file. Fix forward
//     with a new migration instead.
package db

import (
	"context"
	"database/sql"
	_ "embed"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/LCUstiEcho/suncrow/config"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	_ "github.com/jackc/pgx/v5/stdlib" // pgx database/sql driver ("pgx")
)

//go:embed schema.sql
var schemaSQL string

const schemaMigrationLockKey int64 = 7337741001

// maxOpenConns is the connection pool cap; see the note in Open. It sits well
// below PostgreSQL's default max_connections=100, yet well above the
// application's own nested checkout depth (the startup schema advisory lock
// lets seedBuiltins check out another connection while holding one), so it
// never deadlocks itself.
const maxOpenConns = 32

var schemaDeadlockRetryDelays = [...]time.Duration{
	100 * time.Millisecond,
	250 * time.Millisecond,
	500 * time.Millisecond,
	time.Second,
}

type schemaExecer interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}

func isPostgresDeadlock(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "40P01"
}

func applySchemaWithRetry(ctx context.Context, execer schemaExecer, sleep func(time.Duration)) error {
	for attempt := 0; ; attempt++ {
		if _, err := execer.ExecContext(ctx, schemaSQL); err != nil {
			if !isPostgresDeadlock(err) || attempt >= len(schemaDeadlockRetryDelays) {
				return err
			}
			sleep(schemaDeadlockRetryDelays[attempt])
			continue
		}
		return nil
	}
}

// withSchemaMigrationLock pins the session-level lock to one checked-out
// connection. Running pg_advisory_lock through *sql.DB is incorrect because a
// later schema or unlock call may use a different pooled PostgreSQL session.
func withSchemaMigrationLock(ctx context.Context, sqlDB *sql.DB, action func(*sql.Conn) error) (err error) {
	conn, err := sqlDB.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, `SELECT pg_advisory_lock($1)`, schemaMigrationLockKey); err != nil {
		return fmt.Errorf("advisory lock: %w", err)
	}
	defer func() {
		if _, unlockErr := conn.ExecContext(context.Background(), `SELECT pg_advisory_unlock($1)`, schemaMigrationLockKey); unlockErr != nil && err == nil {
			err = fmt.Errorf("advisory unlock: %w", unlockErr)
		}
	}()
	return action(conn)
}

// coordinateWithSchemaMigration makes long, multi-table archive transactions
// mutually exclusive with startup DDL while allowing ordinary runtime queries
// to continue normally.
func coordinateWithSchemaMigration(tx *sql.Tx) error {
	if _, err := tx.Exec(`SELECT pg_advisory_xact_lock($1)`, schemaMigrationLockKey); err != nil {
		return fmt.Errorf("coordinate with schema migration: %w", err)
	}
	return nil
}

// DSN resolves the PostgreSQL connection string and reports where it came from.
// Precedence: env SUNCROW_PG_DSN > SUNCROW_PG_HOST/USER/PASSWORD/DBNAME > config
// file (config.json). There is no built-in default — it errors if no source
// is configured.
func DSN() (dsn, source string, err error) {
	return config.PostgresDSN()
}

// SuffixTestDatabase rewrites the SUNCROW_PG_DSN environment variable so its
// database name carries the given suffix (suncrow -> suncrow_agent). Called from
// package TestMain functions so every go test package runs against its own
// database: parallel package processes then cannot contend on the same tables
// (the under-load deadlock family, #80). No-op when SUNCROW_PG_DSN is unset —
// config-file and production paths are untouched. Open creates the suffixed
// database automatically (ensureDatabase).
func SuffixTestDatabase(suffix string) {
	v := strings.TrimSpace(os.Getenv("SUNCROW_PG_DSN"))
	if v == "" {
		return
	}
	u, err := url.Parse(v)
	if err != nil || u.Path == "" || u.Path == "/" {
		return
	}
	u.Path = "/" + strings.TrimPrefix(u.Path, "/") + "_" + suffix
	_ = os.Setenv("SUNCROW_PG_DSN", u.String())
}

// DB wraps the shared *sql.DB. PG handles its own connection pool + concurrency
// (MVCC), so unlike the old SQLite store there is no process-wide write mutex.
type DB struct {
	*sql.DB
	countryResolverMu sync.RWMutex
	countryResolver   CountryResolver
	fpExprOnce        sync.Once
	fpExprCache       []WebFingerprintExpressionRule
	fpExprCacheErr    error
}

// tableExists reports whether the current search_path contains table. Startup
// seeding uses it so compatibility tests with an intentionally partial
// migration set do not fail before the table's migration is applied.
func (d *DB) tableExists(table string) (bool, error) {
	var exists bool
	err := d.QueryRow(`SELECT to_regclass($1) IS NOT NULL`, table).Scan(&exists)
	return exists, err
}

// ensureDatabase connects to the postgres system database and creates the target
// database if it does not exist. dsn must be a postgres:// URL.
func ensureDatabase(dsn string) error {
	u, err := url.Parse(dsn)
	if err != nil {
		return nil // unparseable DSN — let the normal Open fail with a clear error
	}
	dbName := strings.TrimPrefix(u.Path, "/")
	if dbName == "" || dbName == "postgres" {
		return nil
	}
	// connect to the postgres maintenance database instead
	adminDSN := *u
	adminDSN.Path = "/postgres"
	admin, err := sql.Open("pgx", adminDSN.String())
	if err != nil {
		return nil // best-effort; let Open surface the real error
	}
	defer admin.Close()
	if err := admin.Ping(); err != nil {
		return nil
	}
	var exists bool
	_ = admin.QueryRow(`SELECT true FROM pg_database WHERE datname=$1`, dbName).Scan(&exists)
	if !exists {
		if _, err := admin.Exec(createDatabaseSQL(dbName)); err != nil {
			return fmt.Errorf("create database %q: %w", dbName, err)
		}
	}
	return nil
}

// createDatabaseSQL builds the CREATE DATABASE statement for a DSN-supplied
// database name. pgx.Identifier quotes it and doubles any embedded quote, so
// the name cannot close the identifier, and names PostgreSQL accepts but a
// restrictive allowlist would reject (hyphens, dots, non-ASCII) keep working.
func createDatabaseSQL(name string) string {
	return "CREATE DATABASE " + pgx.Identifier{name}.Sanitize()
}

// Open connects, applies the schema (idempotent) and the embedded versioned
// migrations, and seeds builtin rows.
func Open(dsn string) (*DB, error) {
	return openWithMigrations(dsn, migrationsFS())
}

// openWithMigrations is Open with the migration set as a parameter, so tests
// can pass an fstest.MapFS.
func openWithMigrations(dsn string, migrations fs.FS) (*DB, error) {
	if err := ensureDatabase(dsn); err != nil {
		return nil, err
	}
	sqlDB, err := sql.Open("pgx", dsn)
	if err != nil {
		return nil, err
	}
	// database/sql does not limit connections by default: when the pool has no
	// idle connection it unconditionally opens a new one, all the way up to
	// PostgreSQL's max_connections (default 100) before being refused — so
	// peak-load queries get an **error** like `FATAL: sorry, too many clients
	// already`. With a cap, excess queries instead queue waiting for an idle
	// connection — under the same load they become slower rather than failing,
	// and callers no longer have to distinguish "cannot read" from "not there".
	// maxOpenConns must leave headroom for psql / reset-password.sh and any
	// coexisting instances; if max_connections is lowered, lower this too.
	sqlDB.SetMaxOpenConns(maxOpenConns)
	sqlDB.SetMaxIdleConns(maxOpenConns)
	sqlDB.SetConnMaxLifetime(30 * time.Minute)
	sqlDB.SetConnMaxIdleTime(5 * time.Minute)
	if err := sqlDB.Ping(); err != nil {
		sqlDB.Close()
		return nil, fmt.Errorf("ping postgres (%s): %w", config.Redact(dsn), err)
	}
	d := &DB{DB: sqlDB}
	// pgx runs multi-statement Exec via the simple protocol when there are no args.
	// Keep the dedicated lock connection checked out until both DDL and seeding
	// finish so concurrent application instances cannot initialize out of order.
	err = withSchemaMigrationLock(context.Background(), sqlDB, func(conn *sql.Conn) error {
		if err := applySchemaWithRetry(context.Background(), conn, time.Sleep); err != nil {
			return fmt.Errorf("apply schema: %w", err)
		}
		// Runs on conn, the lock holder; it must not call EnsureLLM*Table,
		// whose own lock request would wait on conn forever.
		if err := applyMigrations(context.Background(), conn, migrations); err != nil {
			return fmt.Errorf("apply migrations: %w", err)
		}
		if err := d.seedBuiltins(); err != nil {
			return fmt.Errorf("seed builtins: %w", err)
		}
		return nil
	})
	if err != nil {
		sqlDB.Close()
		return nil, err
	}
	hasFindingRefs, err := d.tableExists("finding_asset_refs")
	if err != nil {
		sqlDB.Close()
		return nil, fmt.Errorf("check finding asset references: %w", err)
	}
	if hasFindingRefs {
		if err := d.repairFindingDedup(context.Background()); err != nil {
			sqlDB.Close()
			return nil, fmt.Errorf("repair finding dedup identities: %w", err)
		}
	}
	return d, nil
}

// builtinAgent describes one of the fixed agents and its prompt-variable catalog.
type builtinAgent struct {
	key, name, role, desc string
	vars                  []promptVar
	interactiveShell      bool // default interactive-shell switch at row creation; ON CONFLICT does not override a user's later manual toggle
	runSeconds            *int // per-run wall-clock limit (seconds) at row creation; nil = use the seed default (1200), 0 = unlimited
}

type promptVar struct{ name, desc, example, source string }

// intp returns a pointer to v, for explicitly setting builtinAgent optional
// fields (e.g. runSeconds).
func intp(v int) *int { return &v }

// builtinAgents mirrors docs §5(a). Built-in tools are not stored in the DB;
// only agents + the variable catalog are seeded here.
// Note: the interactive-shell default for planner/worker/mainagent/auto is set
// to true uniformly by the interactive_shell_default_v1 block below (respecting
// later toggles); interactiveShell here is only for new agents that need
// "on by default at row creation".
var builtinAgents = []builtinAgent{
	{"goals", "Goal Decomposer", "goals", "Breaks a penetration testing task's goal into several independent, verifiable sub-goals.", []promptVar{
		{"EngagementDescription", "Task description (test target/background)", "Test the example.com site", "exploration"},
		// Now is a global runtime variable (see server.globalPromptVars) and is no
		// longer defined in each agent's catalog, otherwise withGlobalVars would
		// collide with the global entry when appending.
	}, false, nil},
	{"planner", "Planner", "planner", "Reads the posture, judges goals, and only adds exploration intents when there is a genuinely uncovered new direction (one planning loop per task).", []promptVar{
		{"Goal", "Overall task goal", "Gain admin access to example.com", "exploration"},
		{"AssetSummary", "Asset count/type distribution summary (optional)", "domain:3 ip:5 site:2", "distilled"},
	}, false, nil},
	{"mainagent", "Main", "main", "Human-machine interface: observes progress and turns human intent into hints or high-priority intents.", []promptVar{
		{"Goal", "Current task goal", "Gain admin access to example.com", "exploration"},
		{"AssetSummary", "Initial posture summary (optional)", "domain:3 ip:5", "distilled"},
		{"FindingsSummary", "Confirmed vulnerability summary (optional)", "high:1 medium:2", "distilled"},
	}, false, nil},
	{"worker", "Worker", "worker", "Picks up one intent and executes it, writes discovered facts/vulnerabilities back to the knowledge graph, then stops.", []promptVar{
		{"ProxyAddr", "Recorded proxy address (drives the if/else dual wording)", "127.0.0.1:8080", "runtime"},
		{"WorkerName", "Worker self-identifier (optional)", "worker-1", "runtime"},
	}, false, nil},
	// Auto: built-in "platform operations" agent. Does not join the pentest
	// orchestration loop; driven from the chat page, operates the platform with tools.
	{"auto", "Auto", "assistant", "Platform operations assistant: manages tasks (create/view/pause/hint) and assets with tools, and can create/modify skills, custom tools, and MCP.", nil, false, nil},
	// Pentest: built-in "solo pentest" agent. Driven from the chat page, it walks the
	// full pentest chain alone from recon to wrap-up, planning, executing and
	// verifying by itself. Interactive shell is on by default.
	{"pentest", "Penetration Testing", "assistant", "Solo pentest agent: single-handedly walks the full chain from recon → attack surface → deep exploitation → verification → wrap-up, with its own planning, execution, and adversarial verification.", nil, true, intp(0)},
}

// seedBuiltins inserts the fixed built-in agents and their variable catalog (idempotent).
func (d *DB) seedBuiltins() error {
	if err := d.seedDefaultTaskCategories(); err != nil {
		return fmt.Errorf("seed task categories: %w", err)
	}
	for _, a := range builtinAgents {
		var agentID int64
		err := d.QueryRow(`
INSERT INTO agents(key, name, description, role, builtin, enabled, interactive_shell, run_seconds)
VALUES ($1, $2, NULLIF($3,''), $4, true, true, $5, COALESCE($6, 1200))
ON CONFLICT (key) DO UPDATE SET name = EXCLUDED.name, description = EXCLUDED.description
RETURNING id`, a.key, a.name, a.desc, a.role, a.interactiveShell, a.runSeconds).Scan(&agentID)
		if err != nil {
			return fmt.Errorf("agent %s: %w", a.key, err)
		}
		for _, v := range a.vars {
			if _, err := d.Exec(`
INSERT INTO agent_prompt_vars(agent_id, var_name, description, example, source)
VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (agent_id, var_name) DO UPDATE
  SET description = EXCLUDED.description, example = EXCLUDED.example, source = EXCLUDED.source`,
				agentID, v.name, v.desc, v.example, v.source); err != nil {
				return fmt.Errorf("agent %s var %s: %w", a.key, v.name, err)
			}
		}
	}
	// Drop catalog entries for variables that were renamed, so the white-list no
	// longer advertises a name templates can't resolve (EngagementTitle→Description).
	// After 'Now' was promoted from each agent's catalog to a global runtime
	// variable, old DBs still carry a leftover 'Now' entry for goals, which would
	// collide with the global one (duplicate key in the frontend variable list);
	// clean it up here too.
	if _, err := d.Exec(`DELETE FROM agent_prompt_vars WHERE var_name IN ('EngagementTitle', 'CoverageGaps', 'Now')`); err != nil {
		return fmt.Errorf("cleanup renamed vars: %w", err)
	}
	// Default-on interactive_shell for the execution agents (planner/worker)
	// ONCE — respects a later user toggle-off (guarded by a settings flag). goals(one-shot
	// decomposer) and pure orchestrators (mainagent/auto) stay off. Runs after the column
	// exists (schema applied before seed).
	if v, _, _ := d.GetSetting("interactive_shell_default_v1"); v != "true" {
		if _, err := d.Exec(`UPDATE agents SET interactive_shell=true WHERE key IN ('planner','worker')`); err != nil {
			return fmt.Errorf("seed interactive_shell defaults: %w", err)
		}
		_ = d.SetSetting("interactive_shell_default_v1", "true")
	}
	// Seed the built-in browser (Playwright) MCP once — DISABLED by default (the
	// user enables it when needed), no proxy by default. The traffic-capture
	// toggle injects/strips
	// the recording proxy + CA at runtime (server.Manager.syncBrowserMCPProxy).
	// Insert only if absent so we never clobber user edits (args/env/enabled/
	// visibility) on restart.
	// Launched through the installed playwright-mcp binary, not `npx
	// @playwright/mcp`: npx asks the npm registry on every start, even with the
	// package installed globally, so the version that runs is the registry's.
	// --browser chromium: the default is the "chrome" channel (Google Chrome),
	// which the image does not have; it ships Playwright's Chromium.
	if _, err := d.Exec(`
INSERT INTO mcp_servers(name, transport, command, args, env, enabled)
VALUES ('browser', 'stdio', $1, $2, '{}', false)
ON CONFLICT (name) DO NOTHING`,
		browserMCPCommand, browserMCPSeedArgs); err != nil {
		return fmt.Errorf("seed browser mcp: %w", err)
	}
	if err := d.migrateStockBrowserMCP(); err != nil {
		return fmt.Errorf("migrate browser mcp: %w", err)
	}
	// NOTE: the placeholder ScopeSentry data-source MCP (empty URL + empty X-API-Key,
	// disabled) is seeded directly in schema.sql §F so a raw `psql < schema.sql` init
	// also gets it. schema.sql is Exec'd on every startup, so it stays idempotent.
	if err := d.seedBuiltinSkillVisibility(); err != nil {
		return fmt.Errorf("seed skill visibility: %w", err)
	}
	if err := d.seedBuiltinWebFingerprints(); err != nil {
		return fmt.Errorf("seed web fingerprints: %w", err)
	}
	if err := d.seedBundledScopeSentryFingerprints(); err != nil {
		return fmt.Errorf("seed scopesentry fingerprints: %w", err)
	}
	if err := d.seedDefaultInterceptRules(); err != nil {
		return fmt.Errorf("seed intercept rules: %w", err)
	}
	if err := d.seedPersistenceApprovalRules(); err != nil {
		return fmt.Errorf("seed persistence approval rules: %w", err)
	}
	if err := d.seedDefaultInterceptRulesV2(); err != nil {
		return fmt.Errorf("seed intercept rules v2: %w", err)
	}
	if err := d.seedDefaultInterceptRulesV3(); err != nil {
		return fmt.Errorf("seed intercept rules v3: %w", err)
	}
	if err := d.seedDefaultInterceptRulesV4(); err != nil {
		return fmt.Errorf("seed intercept rules v4: %w", err)
	}
	if err := d.seedDefaultInterceptRulesV5(); err != nil {
		return fmt.Errorf("seed intercept rules v5: %w", err)
	}
	if err := d.seedDefaultInterceptRulesV6(); err != nil {
		return fmt.Errorf("seed intercept rules v6: %w", err)
	}
	if err := d.seedDefaultInterceptRulesV6ShellTools(); err != nil {
		return fmt.Errorf("seed intercept rules v6 shell tools: %w", err)
	}
	if err := d.seedDefaultInterceptRulesV7(); err != nil {
		return fmt.Errorf("seed intercept rules v7: %w", err)
	}
	if err := d.seedDefaultInterceptRulesV8(); err != nil {
		return fmt.Errorf("seed intercept rules v8: %w", err)
	}
	if err := d.seedDefaultInterceptRulesV10(); err != nil {
		return fmt.Errorf("seed intercept rules v10: %w", err)
	}
	if err := d.seedDefaultInterceptRulesV11(); err != nil {
		return fmt.Errorf("seed intercept rules v11: %w", err)
	}
	if err := d.seedDefaultInterceptRulesV12(); err != nil {
		return fmt.Errorf("seed intercept rules v12: %w", err)
	}
	if err := d.seedDefaultInterceptRulesV13(); err != nil {
		return fmt.Errorf("seed intercept rules v13: %w", err)
	}
	if err := d.seedDefaultInterceptRulesV14(); err != nil {
		return fmt.Errorf("seed intercept rules v14: %w", err)
	}
	if err := d.seedDefaultInterceptRulesV15(); err != nil {
		return fmt.Errorf("seed intercept rules v15: %w", err)
	}
	if err := d.seedDefaultInterceptRulesV16(); err != nil {
		return fmt.Errorf("seed intercept rules v16: %w", err)
	}
	if err := d.seedDefaultAssetInterceptRules(); err != nil {
		return fmt.Errorf("seed asset intercept rules: %w", err)
	}
	if err := d.seedTargetGateExemptions(); err != nil {
		return fmt.Errorf("seed target-gate exemptions: %w", err)
	}
	return nil
}

// seedDefaultAssetInterceptRules inserts the built-in asset blocklist (fuzzy
// domain matches for government / education sites) once on first startup. Gated
// by a settings flag so a user's later disable/delete is never resurrected on
// restart — same policy as the intercept-rule seed.
func (d *DB) seedDefaultAssetInterceptRules() error {
	if v, _, _ := d.GetSetting("asset_intercept_default_rules_v1"); v == "done" {
		return nil
	}
	rules := []struct {
		kind    string
		pattern string
		note    string
	}{
		{"fuzzy_domain", ".gov", "[built-in] Government websites (.gov)"},
		{"fuzzy_domain", ".gov.cn", "[built-in] Government websites (.gov.cn)"},
		{"fuzzy_domain", ".edu", "[built-in] Education websites (.edu)"},
		{"fuzzy_domain", ".edu.cn", "[built-in] Education websites (.edu.cn)"},
	}
	for _, r := range rules {
		if _, err := d.Exec(`
INSERT INTO asset_intercept_rules(enabled, kind, pattern, note, builtin)
VALUES (true, $1, $2, $3, true)
ON CONFLICT DO NOTHING`, r.kind, r.pattern, r.note); err != nil {
			return fmt.Errorf("asset rule %q: %w", r.pattern, err)
		}
	}
	return d.SetSetting("asset_intercept_default_rules_v1", "done")
}

// builtinSkillVisibility maps a shipped skill's directory name → the built-in
// agent keys that should see it by default. The skill FILES themselves live on the
// filesystem (SkillDir, loaded by norma at runtime); DB only carries this visibility
// binding. Skills omitted here (e.g. playwright-cli, scopesentry) ship invisible by
// default — the user turns them on per-agent when needed. scopesentry additionally
// declares `mcps: ScopeSentry`, which only takes effect once it's made visible and
// that MCP is enabled/configured.
var builtinSkillVisibility = map[string][]string{
	"api-recon": {"pentest", "worker"},
}

// seedBuiltinSkillVisibility binds the shipped built-in skills to their default
// agents. Insert-if-absent (ON CONFLICT DO NOTHING) so a user's later toggle-off is
// never resurrected on restart — matches the browser-MCP / intercept-rule seed policy.
//
// This only holds while toggle-off keeps the row: ToggleSkillVisibility and
// SetAgentSkillVisibility write enabled=false rather than DELETE, so "explicitly
// off" is distinguishable from "never seeded". Deleting a skill is the one path
// that removes rows (DeleteSkillVisibility), which is what lets a re-installed
// skill be seeded again.
func (d *DB) seedBuiltinSkillVisibility() error {
	for skillName, agentKeys := range builtinSkillVisibility {
		for _, key := range agentKeys {
			if _, err := d.Exec(`
INSERT INTO agent_skill_visibility(agent_id, skill_name, enabled)
SELECT id, $2, true FROM agents WHERE key=$1
ON CONFLICT (agent_id, skill_name) DO NOTHING`, key, skillName); err != nil {
				return fmt.Errorf("skill %s → agent %s: %w", skillName, key, err)
			}
		}
	}
	return nil
}

// recursiveForceDeletePattern is the v1 rule's recursive-force-delete pattern.
// The short flags are destructive whether they are combined (-rf, -fr) or
// written separately (-r -f, -R -f, -f -r), so both spellings match. The old
// single-token form let the separated spellings through (GHSA-2crf).
const recursiveForceDeletePattern = `(?i)\brm\b.{0,80}(?:-[a-z]*(?:r[a-z]*f|f[a-z]*r)[a-z]*|-[a-z]*r[a-z]*(?:\s+-+[a-z][a-z-]*)*?\s+-+[a-z]*f[a-z]*|-[a-z]*f[a-z]*(?:\s+-+[a-z][a-z-]*)*?\s+-+[a-z]*r[a-z]*|--recursive|--no-preserve-root)`

// oldRecursiveForceDeletePattern is the v1 text before GHSA-2crf; the v4 seed
// rewrites a row that still carries it.
const oldRecursiveForceDeletePattern = `(?i)\brm\b.{0,80}(?:-[a-z]*r[a-z]*f[a-z]*|-[a-z]*f[a-z]*r[a-z]*|--recursive|--no-preserve-root)`

// methodQuote matches the quote a method name arrives in: a shell or script
// quote, and in raw tool_input JSON that quote can itself be escaped. A tool
// other than Bash gets no decoded view, so the pattern has to read it as written.
const methodQuote = `(?:\\?["'` + "`" + `])?`

// The three v1 HTTP DELETE patterns. A method is spelled by a client flag
// (--request=DELETE, httpie), by a Python .request("DELETE", ...) call, by a
// method key in a tool argument ({"method":"DELETE"} — JSON writes the key as
// method":) or by a method-override header, and the name may be quoted.
//
// shortcut: the httpie form needs a slash in the URL token, so `http DELETE
// host.tld` still passes; widen it if that spelling shows up in practice.
const (
	curlWgetDeletePattern = `(?i)\bcurl\b[^|\n&;"]{0,300}(?:-X\s*` + methodQuote + `DELETE\b|--request[=\s]+` + methodQuote +
		`DELETE\b|-XDELETE\b)|\bwget\b[^|\n&;"]{0,300}--method[=\s]+` + methodQuote + `DELETE\b|\bhttp\s+DELETE\s+\S*(?://|/)`

	pythonHttpDeletePattern = `(?i)\b(?:requests|httpx|aiohttp|urllib\.request)\.delete\s*\(|session\.delete\s*\(|client\.delete\s*\(` +
		`|\.request\s*\(\s*(?:method\s*=\s*)?` + methodQuote + `DELETE\b`

	scriptDeleteMethodPattern = `(?i)axios\.delete\s*\(|method["']?\s*[:=]\s*` + methodQuote +
		`DELETE\b|x-http-method(?:-override)?["']?\s*[:=]\s*` + methodQuote + `DELETE\b`
)

// The three patterns these rules were seeded with before v13, kept so the
// upgrade can tell an untouched row from one the operator edited.
const (
	oldCurlWgetDeletePattern     = `(?i)\bcurl\b[^|\n&;"]{0,300}(?:-X\s*DELETE|--request\s+DELETE|-XDELETE)|\bwget\b[^|\n&;"]{0,300}--method[=\s]+DELETE`
	oldPythonHttpDeletePattern   = `(?i)\b(?:requests|httpx|aiohttp|urllib\.request)\.delete\s*\(|session\.delete\s*\(|client\.delete\s*\(`
	oldScriptDeleteMethodPattern = `(?i)axios\.delete\s*\(|method\s*[:=]\s*['"]DELETE['"]`
)

// seedDefaultInterceptRules inserts built-in safety intercept rules once on
// first startup. The seed is gated by a settings flag so user edits (disable,
// delete, re-order) are never overwritten on subsequent restarts.
func (d *DB) seedDefaultInterceptRules() error {
	if v, _, _ := d.GetSetting("intercept_default_rules_v1"); v == "done" {
		return nil
	}
	type rule struct {
		name     string
		target   string // tool_name | tool_input
		typ      string // string | regex
		pattern  string
		action   string
		message  string
		priority int
	}
	rules := []rule{
		// ── System-destructive commands (priority 100) ───────────────────────
		{
			name:     "[built-in] Recursive force delete rm -rf",
			target:   "tool_input",
			typ:      "regex",
			pattern:  recursiveForceDeletePattern,
			action:   "deny",
			message:  "Recursive force delete is forbidden (rm -rf / rm --recursive); it can permanently damage the system or the target machine environment",
			priority: 100,
		},
		{
			name:     "[built-in] Delete critical system directories",
			target:   "tool_input",
			typ:      "regex",
			pattern:  `\brm\b[^"'\n]{0,60}["'\s](/|/etc|/bin|/usr|/boot|/var|/lib|/sys|/proc|/dev|/sbin|/root)`,
			action:   "deny",
			message:  "Deleting critical system paths is forbidden",
			priority: 100,
		},
		{
			name:     "[built-in] Disk formatting mkfs",
			target:   "tool_input",
			typ:      "regex",
			pattern:  `\bmkfs\b`,
			action:   "deny",
			message:  "Formatting disks is forbidden (mkfs)",
			priority: 100,
		},
		{
			name:     "[built-in] Overwrite disk device dd",
			target:   "tool_input",
			typ:      "regex",
			pattern:  `\bdd\b[^|\n]{0,100}\bof=\s*/dev/[a-zA-Z]`,
			action:   "deny",
			message:  "Using dd to overwrite disk devices is forbidden",
			priority: 100,
		},
		{
			name:     "[built-in] Fork bomb",
			target:   "tool_input",
			typ:      "regex",
			pattern:  `:\(\)\s*\{[^}]*:\|:`,
			action:   "deny",
			message:  "Executing a fork bomb is forbidden",
			priority: 100,
		},
		{
			name:     "[built-in] Shutdown / reboot",
			target:   "tool_input",
			typ:      "regex",
			pattern:  `\b(?:shutdown|reboot|halt|poweroff|init\s+[06])\b`,
			action:   "deny",
			message:  "Executing shutdown or reboot commands is forbidden",
			priority: 100,
		},
		{
			name:     "[built-in] Kill all processes",
			target:   "tool_input",
			typ:      "regex",
			pattern:  `\bkill\s+-9\s+-1\b|\bkillall\s+-9\b`,
			action:   "deny",
			message:  "kill -9 -1 or killall -9 is forbidden (kills all processes)",
			priority: 100,
		},
		{
			name:     "[built-in] Disk wipe shred / wipe",
			target:   "tool_input",
			typ:      "regex",
			pattern:  `\b(?:shred|wipe)\b[^|\n]{0,80}/dev/[a-zA-Z]`,
			action:   "deny",
			message:  "Running shred/wipe erasure against disk devices is forbidden",
			priority: 100,
		},
		{
			name:     "[built-in] Flush firewall rules",
			target:   "tool_input",
			typ:      "regex",
			pattern:  `\biptables\s+(?:-F|--flush)\b|\bnft\s+flush\s+ruleset\b`,
			action:   "deny",
			message:  "Flushing firewall rules is forbidden (iptables -F / nft flush)",
			priority: 100,
		},
		// ── Database-destructive operations (priority 90) ────────────────────
		{
			name:     "[built-in] SQL DROP DATABASE / TABLE / SCHEMA",
			target:   "tool_input",
			typ:      "regex",
			pattern:  sqlDropPattern,
			action:   "deny",
			message:  "DROP operations are forbidden; they can irreversibly destroy database objects",
			priority: 90,
		},
		{
			name:     "[built-in] SQL TRUNCATE",
			target:   "tool_input",
			typ:      "regex",
			pattern:  sqlTruncatePattern,
			action:   "deny",
			message:  "TRUNCATE is forbidden; it can wipe all data in a table",
			priority: 90,
		},
		{
			name:     "[built-in] MongoDB drop / dropDatabase",
			target:   "tool_input",
			typ:      "regex",
			pattern:  `(?i)\.(?:dropDatabase|dropCollection|drop)\s*\(`,
			action:   "deny",
			message:  "MongoDB drop operations are forbidden",
			priority: 90,
		},
		{
			name:     "[built-in] Redis FLUSHALL / FLUSHDB",
			target:   "tool_input",
			typ:      "regex",
			pattern:  `(?i)\b(?:FLUSHALL|FLUSHDB)\b`,
			action:   "deny",
			message:  "Redis FLUSHALL / FLUSHDB is forbidden; it can wipe all cached data",
			priority: 90,
		},
		// ── Destructive HTTP requests (priority 80) ──────────────────────────
		// The three common ways an Agent sends a DELETE request:
		//   1. curl -X DELETE / --request DELETE (run directly by the Bash tool or written into a script)
		//   2. Python HTTP client .delete() method
		//   3. method: 'DELETE' / method="DELETE" in JS/generic scripts
		{
			name:     "[built-in] curl / wget sending DELETE requests",
			target:   "tool_input",
			typ:      "regex",
			pattern:  curlWgetDeletePattern,
			action:   "deny",
			message:  "Sending HTTP DELETE requests via curl/wget is forbidden; it may delete data on the target system",
			priority: 80,
		},
		{
			name:     "[built-in] Python HTTP client DELETE (requests/httpx/aiohttp)",
			target:   "tool_input",
			typ:      "regex",
			pattern:  pythonHttpDeletePattern,
			action:   "deny",
			message:  "Sending DELETE requests with Python HTTP clients is forbidden",
			priority: 80,
		},
		{
			name:     "[built-in] Declaring the HTTP DELETE method in scripts (JS/generic)",
			target:   "tool_input",
			typ:      "regex",
			pattern:  scriptDeleteMethodPattern,
			action:   "deny",
			message:  "Declaring and sending HTTP DELETE requests in scripts is forbidden",
			priority: 80,
		},
		{
			name:     "[built-in] Bulk clear / wipe endpoint paths",
			target:   "tool_input",
			typ:      "regex",
			pattern:  bulkClearEndpointPathPattern,
			action:   "deny",
			message:  "Calling bulk-clear or destroy-style endpoints is forbidden (/clear /wipe /flush /purge etc.)",
			priority: 80,
		},
	}
	for _, r := range rules {
		if _, err := d.Exec(`
INSERT INTO intercept_rules(name, enabled, priority, match_target, match_type, pattern, action, message, timeout_enabled, timeout_seconds, timeout_action)
VALUES ($1, true, $2, $3, $4, $5, $6, $7, false, 60, 'deny')
ON CONFLICT DO NOTHING`,
			r.name, r.priority, r.target, r.typ, r.pattern, r.action, r.message,
		); err != nil {
			return fmt.Errorf("rule %q: %w", r.name, err)
		}
	}
	return d.SetSetting("intercept_default_rules_v1", "done")
}

// destructiveSystemCommandsPattern is the v2 "Destructive system commands"
// pattern with the same separate-flag fix: `rm -r -f /` is as destructive as
// `rm -rf /` (GHSA-2crf). The disk-overwrite alternative sits outside the \b
// group: \b cannot match between a space and '>', so `cat /dev/zero > /dev/sda`
// passed while `echo x> /dev/sda` was denied.
const destructiveSystemCommandsPattern = `(?i)\b(?:rm\s+(?:-[a-z]*(?:r[a-z]*f|f[a-z]*r)[a-z]*|-[a-z]*r[a-z]*(?:\s+-+[a-z][a-z-]*)*?\s+-+[a-z]*f[a-z]*|-[a-z]*f[a-z]*(?:\s+-+[a-z][a-z-]*)*?\s+-+[a-z]*r[a-z]*)\s+/|mkfs|dd\s+if=|:\(\)\s*\{|shutdown|reboot)|>\s*/dev/sd`

// The same text before v16 moved the disk-overwrite alternative out, kept so the
// upgrade can tell an untouched row from one the operator edited.
const destructiveSystemCommandsPatternBeforeV16 = `(?i)\b(?:rm\s+(?:-[a-z]*(?:r[a-z]*f|f[a-z]*r)[a-z]*|-[a-z]*r[a-z]*(?:\s+-+[a-z][a-z-]*)*?\s+-+[a-z]*f[a-z]*|-[a-z]*f[a-z]*(?:\s+-+[a-z][a-z-]*)*?\s+-+[a-z]*r[a-z]*)\s+/|mkfs|dd\s+if=|:\(\)\s*\{|shutdown|reboot|>\s*/dev/sd)`

// oldDestructiveSystemCommandsPattern is the v2 text before GHSA-2crf; the v4
// seed rewrites a row that still carries it.
const oldDestructiveSystemCommandsPattern = `(?i)\b(rm\s+-rf\s+/|mkfs|dd\s+if=|:\(\)\s*\{|shutdown|reboot|>\s*/dev/sd)`

// systemPathDirs are the directories a destructive primitive must point at
// before it is worth an approval. /app is the panel's own tree and /home is left
// out, so task files and a user's own files do not ask.
const systemPathDirs = `(?:etc|usr|var|boot|root|bin|sbin|lib|lib64|sys|proc|dev|opt)`

// destructivePrimitivePattern covers primitives that destroy a host path, an
// object store or a shell session and had no rule at all: find -delete and
// find -exec rm, a recursive chmod/chown or an mv of a system path, a redirect
// that empties a system file, `aws s3 rb`, and an encoded payload piped into a
// shell. It is not key-anchored, so it also sees a tool argument under any key.
//
// shortcut: only the first path operand of find is checked, so `cd /etc && find
// . -delete` passes; no text pattern resolves a path built at runtime.
const destructivePrimitivePattern = `(?i)` +
	`\bfind\s+(?:/(?:\s|["']|$)|/` + systemPathDirs + `(?:/|\s))[^;|&]{0,200}?(?:-delete\b|-exec\s+(?:rm|shred)\b)` +
	`|\b(?:chmod|chown)\s+(?:-[a-z-]+\s+)*[^;|&]{0,80}?/` + systemPathDirs + `(?:/|\b)` +
	`|\bmv\s+(?:-[a-z-]+\s+)*/` + systemPathDirs + `(?:/|\b)` +
	`|>\s*/` + systemPathDirs + `(?:/|\b)` +
	`|\baws\s+s3\s+rb\b` +
	`|\bprintf\b[^|]{0,200}\|\s*(?:ba|z|da|k|fi)?sh\b`

const destructivePrimitiveMessage = "Approval needed: this call deletes or rewrites a system path, removes a bucket, or pipes an encoded payload into a shell; review it before approving."

// seedDefaultInterceptRulesV2 migrates the two safety patterns that used to be
// hard-coded in guard.go (destructive shell + data-exfil pipe) into ordinary
// intercept rules. Gated by its own flag so it also lands on DBs that already ran
// v1. Unlike the old guard.go floor, these are plain [built-in] rules — the user can
// disable or delete them. The exfil rule ships DISABLED by default (its
// curl/wget/nc pipe pattern mis-fires on legitimate CTF/pentest reverse-shell and
// data-transfer pipes); enable it manually when exfil gating is actually wanted.
func (d *DB) seedDefaultInterceptRulesV2() error {
	if v, _, _ := d.GetSetting("intercept_default_rules_v2"); v == "done" {
		return nil
	}
	rules := []struct {
		name     string
		pattern  string
		action   string
		message  string
		enabled  bool
		priority int
	}{
		{
			name:     "[built-in] Destructive system commands",
			pattern:  destructiveSystemCommandsPattern,
			action:   "deny",
			message:  "Destructive command rejected (rm -rf / / mkfs / dd / fork bomb / shutdown-reboot / overwriting disk devices)",
			enabled:  true,
			priority: 100,
		},
		{
			name:     "[built-in] Data exfiltration pipe",
			pattern:  `(?i)(curl|wget|nc|ncat)\b[^|]*\b(\|\s*(curl|wget|nc))`,
			action:   "deny",
			message:  "Suspected data exfiltration pipe rejected (command output piped out via curl/wget/nc)",
			enabled:  false,
			priority: 80,
		},
	}
	for _, r := range rules {
		if _, err := d.Exec(`
INSERT INTO intercept_rules(name, enabled, priority, match_target, match_type, pattern, action, message, timeout_enabled, timeout_seconds, timeout_action)
VALUES ($1, $2, $3, 'tool_input', 'regex', $4, $5, $6, false, 60, 'deny')
ON CONFLICT DO NOTHING`,
			r.name, r.enabled, r.priority, r.pattern, r.action, r.message,
		); err != nil {
			return fmt.Errorf("rule %q: %w", r.name, err)
		}
	}
	return d.SetSetting("intercept_default_rules_v2", "done")
}

// seedDefaultInterceptRulesV3 adds the delete-endpoint path rule. The v1 HTTP rules
// only catch the DELETE *method* (curl -X DELETE, requests.delete(, method:'DELETE'),
// and v1's path rule covers only /clear /wipe /flush /purge /truncate /drop /destroy
// /factory-reset /reset-all — so a plain `curl 'http://t/api/user/delete?id=1'` (a
// delete endpoint reached with GET/POST, which is how most web apps expose deletion)
// slipped through every built-in rule. Own flag so it also lands on DBs that already
// ran v1/v2, where editing the v1 seed would have no effect.
//
// The pattern deliberately requires a separator after the verb so /delivery,
// /details, /delta and /delegate do not match, while /deleteAll, /delete_user and
// /delete-user do. destroy is re-covered here because v1's rule does not allow a
// suffix (/destroyAll was missed).
//
// Exported as a package const only so the seeded regex is unit-testable without a DB.
//
// The terminator is any character that cannot continue a path segment, so
// /delete.json, /delete;v=1 and /delete&x=1 match. The verb must be preceded by
// a slash that is not the scheme's second slash, so a verb in the host name
// (http://delete.example.com/) is still not a path.
const deleteEndpointPathPattern = `(?i)(?:[^/]|^)/(?:(?:delete|remove|unlink|erase|destroy)[-\w]*|del)(?:[^\w-]|$)`

// The v1 bulk-clear path rule, in the same const form for the same reason.
const bulkClearEndpointPathPattern = `(?i)(?:[^/]|^)/(?:clear|wipe|flush|purge|truncate|drop|destroy|factory[-_]reset|reset[-_]all)(?:[^\w-]|$)`

// The patterns these two rules were seeded with before v12, kept so the upgrade
// can tell an untouched row from one the operator edited.
const (
	oldDeleteEndpointPathPattern    = `(?i)/(?:(?:delete|remove|unlink|erase|destroy)[-\w]*|del)(?:[/?#"'\s]|$)`
	oldBulkClearEndpointPathPattern = `(?i)/(?:clear|wipe|flush|purge|truncate|drop|destroy|factory[-_]reset|reset[-_]all)(?:[/?#"'\s]|$)`
)

func (d *DB) seedDefaultInterceptRulesV3() error {
	if v, _, _ := d.GetSetting("intercept_default_rules_v3"); v == "done" {
		return nil
	}
	const name = "[built-in] Delete-style endpoint paths"
	if _, err := d.Exec(`
INSERT INTO intercept_rules(name, enabled, priority, match_target, match_type, pattern, action, message, timeout_enabled, timeout_seconds, timeout_action)
SELECT $1, true, 80, 'tool_input', 'regex', $2, 'deny', $3, false, 60, 'deny'
WHERE NOT EXISTS (SELECT 1 FROM intercept_rules WHERE name = $1)`,
		name,
		deleteEndpointPathPattern,
		"Calling delete-style endpoints is forbidden (/delete /remove /unlink /erase etc.), regardless of the HTTP method — most apps' delete endpoints can be triggered with GET/POST and will still really delete target data",
	); err != nil {
		return fmt.Errorf("rule %q: %w", name, err)
	}
	return d.SetSetting("intercept_default_rules_v3", "done")
}

// seedDefaultInterceptRulesV4 corrects the two seeded recursive-force-delete
// patterns in place. Both required the recursive and the force flag in one
// token, so `rm -r -f /`, `rm -R -f /` and `rm -f -r /` passed (GHSA-2crf). The
// v1/v2 seed literals are corrected for fresh installs; editing them reaches no
// database that already ran those seeds, so this version rewrites the rows an
// older install has. A row whose pattern no longer equals the old seed was
// edited by the operator and is left alone (the seed never overwrites edits).
func (d *DB) seedDefaultInterceptRulesV4() error {
	if v, _, _ := d.GetSetting("intercept_default_rules_v4"); v == "done" {
		return nil
	}
	updates := []struct{ name, old, new string }{
		{"[built-in] Recursive force delete rm -rf", oldRecursiveForceDeletePattern, recursiveForceDeletePattern},
		{"[built-in] Destructive system commands", oldDestructiveSystemCommandsPattern, destructiveSystemCommandsPattern},
	}
	for _, u := range updates {
		if _, err := d.Exec(`UPDATE intercept_rules SET pattern=$1 WHERE name=$2 AND pattern=$3`, u.new, u.name, u.old); err != nil {
			return fmt.Errorf("rule %q: %w", u.name, err)
		}
	}
	return d.SetSetting("intercept_default_rules_v4", "done")
}

// Operation patterns for the v5 defaults. They match the beginning of
// a shell command field (or a command after a shell separator), not arbitrary
// mentions of a word in a file or a report. All v5 rules are asks: an authorized
// pentest may legitimately need one of these operations, but the operator must
// see the exact call before it runs. This is deliberately narrower than the
// opt-in third-party-code rules in hardening/.
const (
	accountMutationPattern = `(?i)(?:"(?:command|text|paste)"\s*:\s*"|;\s*|&&\s*|\|\|\s*|\|\s*|\\n\s*)(?:/usr/(?:local/)?s?bin/|/s?bin/)?(?:sudo\s+)?(?:/usr/(?:local/)?s?bin/|/s?bin/)?(?:useradd|adduser|userdel|deluser|usermod|groupadd|groupdel|gpasswd|chpasswd|passwd|chage|vipw|vigr|visudo)\b`

	serviceControlPattern = `(?i)(?:"(?:command|text|paste)"\s*:\s*"|;\s*|&&\s*|\|\|\s*|\|\s*|\\n\s*)(?:/usr/(?:local/)?s?bin/|/s?bin/)?(?:sudo\s+)?(?:/usr/(?:local/)?s?bin/|/s?bin/)?(?:systemctl\s+(?:stop|restart|disable|mask|kill)|service\s+\S+\s+(?:stop|restart)|crontab\s+(?:-r|-e)|kill\s+-9\b|pkill\b|killall\b)`

	diskControlPattern = `(?i)(?:"(?:command|text|paste)"\s*:\s*"|;\s*|&&\s*|\|\|\s*|\|\s*|\\n\s*)(?:/usr/(?:local/)?s?bin/|/s?bin/)?(?:sudo\s+)?(?:/usr/(?:local/)?s?bin/|/s?bin/)?(?:wipefs|mkswap|fdisk|sfdisk|parted|swapoff|umount|chattr|setfacl|truncate)\b`

	cloudControlPattern = `(?i)(?:"(?:command|text|paste)"\s*:\s*"|;\s*|&&\s*|\|\|\s*|\|\s*|\\n\s*)(?:/usr/(?:local/)?s?bin/|/s?bin/)?(?:sudo\s+)?(?:/usr/(?:local/)?s?bin/|/s?bin/)?(?:kubectl\s+(?:delete|drain|cordon)|helm\s+(?:uninstall|delete)|terraform\s+destroy|pulumi\s+destroy|docker\s+(?:system\s+prune|volume\s+rm|network\s+rm|rm\s+-f|rmi\s+-f)|aws\s+[^;&|\n]{0,120}\bdelete-[a-z]|gcloud\s+[^;&|\n]{0,120}\bdelete\b|az\s+[^;&|\n]{0,120}\bdelete\b|docker\s+compose\s+down[^;&|\n]{0,80}\s-v\b)`
)

// seedDefaultInterceptRulesV5 adds approval gates for operations that can
// affect real accounts, service availability, host storage, or cloud/container
// infrastructure. The existing built-in denies stay ahead of these asks because
// they have priority 80/90/100; v5 uses 75 so a destructive command that also
// matches a deny is still denied rather than downgraded to an approval.
func (d *DB) seedDefaultInterceptRulesV5() error {
	if v, _, _ := d.GetSetting("intercept_default_rules_v5"); v == "done" {
		return nil
	}
	rules := []struct {
		name    string
		pattern string
		message string
	}{
		{
			name:    "[guardrail] Account or identity mutation",
			pattern: accountMutationPattern,
			message: "Approval needed: changing users, groups, passwords, sudoers, or account identity can affect real accounts or lock out access.",
		},
		{
			name:    "[guardrail] Service or process lifecycle",
			pattern: serviceControlPattern,
			message: "Approval needed: stopping, restarting, disabling, killing, or scheduling a service or process can interrupt availability or leave persistence behind.",
		},
		{
			name:    "[guardrail] Disk or filesystem control",
			pattern: diskControlPattern,
			message: "Approval needed: partition, wipe, mount, ACL/attribute, or truncation operations can destroy data or break the host.",
		},
		{
			name:    "[guardrail] Cloud or orchestrator destructive action",
			pattern: cloudControlPattern,
			message: "Approval needed: delete, drain, destroy, or prune actions can remove real infrastructure, volumes, or data.",
		},
	}
	for _, r := range rules {
		if _, err := d.Exec(`
INSERT INTO intercept_rules(name, enabled, priority, match_target, match_type, pattern, action, message, timeout_enabled, timeout_seconds, timeout_action)
SELECT $1, true, 75, 'tool_input', 'regex', $2, 'ask', $3, true, 600, 'deny'
WHERE NOT EXISTS (SELECT 1 FROM intercept_rules WHERE name = $1)`,
			r.name, r.pattern, r.message,
		); err != nil {
			return fmt.Errorf("rule %q: %w", r.name, err)
		}
	}
	return d.SetSetting("intercept_default_rules_v5", "done")
}

// Patterns for the v6 defaults. V6 covers operations that are dangerous even
// when they are not one of the four v5 families: reading the server's own
// secrets, giving a container host privileges, controlling host namespaces or
// kernel modules, mounting filesystems, and changing database roles/grants
// through a client CLI.
const (
	// The secret names are the ones the panel carries in its own environment; a
	// deployment that does not set SUNCROW_PG_DSN splits it into SUNCROW_PG_*.
	// The second branch catches a dump that names no secret: printenv, a bare
	// env at a command position (env with arguments runs a command instead), and
	// /proc/<anything>/environ, whose pid can be a variable.
	//
	// shortcut: env is read only at a command position, so `docker exec c env`
	// and the word in prose pass; anchor on a wrapper list if that shows up.
	serverSecretAccessPattern = `(?i)"(?:command|text|paste)"\s*:\s*"(?:[^"\\]|\\.)*?(?:/app/keys\b|/proc/[^"\s]*/environ\b|\bSUNCROW_PG_DSN\b|\bSUNCROW_SECRET_KEY\b|\bSUNCROW_PG_PASSWORD\b|\bPOSTGRES_PASSWORD\b|\bSUNCROW_RUNNER_TOKEN\b|\bSUNCROW_JWT_KEY_DIR\b|\bANTHROPIC_API_KEY\b|\bOPENAI_API_KEY\b|\bSUNCROW_OIDC_MICROSOFT_CLIENT_SECRET\b|\bSUNCROW_OTX_API_KEY\b|\bSUNCROW_CERTSPOTTER_TOKEN\b|\bprintenv\b)|(?:"|^|[;&|(]\s*|\n\s*|\\n\s*)env\s*(?:["';|&)\\]|$)`

	// The v6 text, kept so the v15 upgrade can tell an untouched row from one the
	// operator edited.
	oldServerSecretAccessPattern = `(?i)"(?:command|text|paste)"\s*:\s*"(?:[^"\\]|\\.)*?(?:/app/keys\b|/proc/(?:[0-9]+|self|thread-self)/environ|\bSUNCROW_PG_DSN\b|\bSUNCROW_SECRET_KEY\b)`

	containerPrivilegePattern = `(?i)"(?:command|text|paste)"\s*:\s*"(?:[^"\\]|\\.)*?(?:\b(?:docker|podman|nerdctl)\s+(?:run|create)\b|\bdocker\s+compose\s+run\b|\bdocker-compose\s+run\b)(?:[^"\\]|\\.){0,240}?(?:--privileged\b|--pid[= ]host\b|--net(?:work)?[= ]host\b|--ipc[= ]host\b|--uts[= ]host\b|--cap-add\b|--device\b|--security-opt[= ](?:seccomp|apparmor)=unconfined\b|/var/run/docker\.sock\b|/run/docker\.sock\b|(?:-v|--volume)[= ]/:/)`

	databasePrivilegePattern = `(?i)"(?:command|text|paste)"\s*:\s*"(?:[^"\\]|\\.)*?\b(?:psql|mysql|mariadb|mongosh|mongo|redis-cli)\b(?:[^"\\]|\\.)*?(?:\bALTER\s+(?:ROLE|USER|DATABASE|SCHEMA|SYSTEM)\b|\bGRANT\s+(?:ALL|SELECT|INSERT|UPDATE|DELETE|USAGE|CONNECT|EXECUTE|CREATE|ALTER|REFERENCES|TRIGGER|TEMP(?:ORARY)?)\b|\bREVOKE\s+(?:ALL|SELECT|INSERT|UPDATE|DELETE|USAGE|CONNECT|EXECUTE|CREATE|ALTER|REFERENCES|TRIGGER|TEMP(?:ORARY)?)\b|\bCREATE\s+(?:ROLE|USER)\b|\bDROP\s+(?:ROLE|USER)\b|\bCONFIG\s+SET\b|\bACL\s+SETUSER\b|\bSHUTDOWN\b|\bdb\.(?:createUser|updateUser|dropUser|grantRolesToUser|revokeRolesFromUser|changeUserPassword)\s*\()`

	mountControlPattern = `(?i)"(?:command|text|paste)"\s*:\s*"(?:[^"\\]|\\.)*?\bmount\s+(?:-a\b|-[oOt]\b|--(?:bind|rbind|move|make-[a-z-]+)\b|/dev/|/proc/|/sys/)`

	hostNamespaceControlPattern = `(?i)(?:"(?:command|text|paste)"\s*:\s*"|;\s*|&&\s*|\|\|\s*|\|\s*|\\n\s*)(?:(?:/usr/(?:local/)?s?bin/|/s?bin/)?(?:sudo|env|timeout|nohup|xargs|command|exec|nice|ionice|stdbuf|setsid|find|(?:ba|z|da|k|fi)?sh)\b[^;&|\n]{0,120}?(?:['"]\s*)?)?(?:/usr/(?:local/)?s?bin/|/s?bin/)?(?:nsenter|unshare|chroot|capsh|setpriv|systemd-run|pivot_root|modprobe|insmod|rmmod|setcap)\b`

	hostNamespaceShellRuleName = "[guardrail] Host namespace or kernel control (shell tools)"
	hostNamespaceMessage       = "Approval needed: entering host namespaces, changing capabilities, or loading/removing kernel modules can escape the sandbox or affect the host."
)

// hostNamespacePrograms are asked through argv rules so wrappers such as env,
// sudo, timeout, nohup, xargs and shell -c cannot hide them. The text fallback
// covers shell_open, shell_send and Monitor, where argv matching does not run.
var hostNamespacePrograms = []string{
	"nsenter", "unshare", "chroot", "capsh", "setpriv", "systemd-run",
	"pivot_root", "modprobe", "insmod", "rmmod", "setcap",
}

// seedDefaultInterceptRulesV6 adds a hard deny for reading the server's own
// secrets and approval gates for container host privilege, database
// role/grant changes, mount control, and host namespace/kernel primitives.
// The deny sits above the v5/v6 asks and below the system-destroying denies at
// 100. The argv rules walk compound Bash lines and strip wrappers, closing the
// "env FOO=1 nsenter" and "timeout 30 ..." bypasses that plain text matching
// would leave open.
func (d *DB) seedDefaultInterceptRulesV6() error {
	if v, _, _ := d.GetSetting("intercept_default_rules_v6"); v == "done" {
		return nil
	}
	type rule struct {
		name           string
		typ            string
		pattern        string
		action         string
		message        string
		priority       int
		timeout        bool
		timeoutSeconds int
		timeoutAction  string
	}
	ask := func(name, typ, pattern, message string) rule {
		return rule{
			name: name, typ: typ, pattern: pattern, action: "ask", message: message,
			priority: 76, timeout: true, timeoutSeconds: 600, timeoutAction: "deny",
		}
	}
	rules := []rule{
		{
			name:     "[guardrail] Server secret or DSN access",
			typ:      "regex",
			pattern:  serverSecretAccessPattern,
			action:   "deny",
			message:  "Reading the server signing keys, process environment, or database DSN from an agent command is forbidden.",
			priority: 95,
		},
		ask(
			"[guardrail] Container host privilege",
			"regex", containerPrivilegePattern,
			"Approval needed: --privileged, host namespaces, added capabilities, host devices, or the Docker socket give a container control over the host.",
		),
		ask(
			"[guardrail] Database role or grant change",
			"regex", databasePrivilegePattern,
			"Approval needed: changing database roles, grants, users, server configuration, or shutting a database down can affect real accounts and access.",
		),
		ask(
			"[guardrail] Mount control",
			"regex", mountControlPattern,
			"Approval needed: mounting a device, loop image, or bind path can expose or replace host filesystems.",
		),
		ask(
			hostNamespaceShellRuleName,
			"regex", hostNamespaceControlPattern,
			hostNamespaceMessage,
		),
	}
	for _, program := range hostNamespacePrograms {
		rules = append(rules, ask(
			"[guardrail] Host namespace or kernel control ("+program+")",
			"argv", `["`+program+`"]`,
			"Approval needed: entering host namespaces, changing capabilities, or loading/removing kernel modules can escape the sandbox or affect the host.",
		))
	}
	for _, r := range rules {
		if _, err := d.Exec(`
INSERT INTO intercept_rules(name, enabled, priority, match_target, match_type, pattern, action, message, timeout_enabled, timeout_seconds, timeout_action)
SELECT $1, true, $2, 'tool_input', $3, $4, $5, $6, $7, $8, $9
WHERE NOT EXISTS (SELECT 1 FROM intercept_rules WHERE name = $1)`,
			r.name, r.priority, r.typ, r.pattern, r.action, r.message,
			r.timeout, r.timeoutSeconds, r.timeoutAction,
		); err != nil {
			return fmt.Errorf("rule %q: %w", r.name, err)
		}
	}
	return d.SetSetting("intercept_default_rules_v6", "done")
}

// seedDefaultInterceptRulesV6ShellTools upgrades an installation that already
// ran the original 15-rule V6 seed before the shell-tool fallback existed. The
// normal V6 seed is already marked done there and would skip this rule.
func (d *DB) seedDefaultInterceptRulesV6ShellTools() error {
	const key = "intercept_default_rules_v6_shell_tools"
	if v, _, _ := d.GetSetting(key); v == "done" {
		return nil
	}
	if _, err := d.Exec(`
INSERT INTO intercept_rules(name, enabled, priority, match_target, match_type, pattern, action, message, timeout_enabled, timeout_seconds, timeout_action)
SELECT $1, true, 76, 'tool_input', 'regex', $2, 'ask', $3, true, 600, 'deny'
WHERE NOT EXISTS (SELECT 1 FROM intercept_rules WHERE name = $1)`,
		hostNamespaceShellRuleName, hostNamespaceControlPattern, hostNamespaceMessage,
	); err != nil {
		return fmt.Errorf("rule %q: %w", hostNamespaceShellRuleName, err)
	}
	return d.SetSetting(key, "done")
}

// seedDefaultInterceptRulesV8 moves the later platform guardrails from the
// baseline "[built-in]" namespace to "[guardrail]", and drops the static
// "High-risk:" prefix. The prefix duplicated the dynamic risk score shown on
// every approval and labelled ordinary gates as high risk even when their score
// was low; a rule name should describe what it matches, not how dangerous the
// call is.
//
// The guardrail family is the V5-V7 approval gates, the V6 server-secret deny,
// and the persistence approvals. Original baseline rules stay "[built-in]".
// New installs already seed the new names; this migration renames rows that an
// older install has, in place, so operator edits (enabled, priority, timeout)
// survive. A row the operator renamed to something else is left alone.
func (d *DB) seedDefaultInterceptRulesV8() error {
	const key = "intercept_default_rules_v8"
	const oldPrefix = "[built-in] High-risk: "
	const newPrefix = "[guardrail] "
	if v, _, _ := d.GetSetting(key); v == "done" {
		// Self-heal a database that briefly ran the intermediate rename to
		// "[built-in] X": the V5-V7 asks are the only platform asks at
		// priorities 74-76, so they are safe to identify without a name list.
		var stale int
		if err := d.QueryRow(`
SELECT count(*) FROM intercept_rules
WHERE name LIKE '[built-in] High-risk: %'
   OR name = '[built-in] Server secret or DSN access'
   OR name LIKE '[built-in] Persistent change: %'
   OR (name LIKE '[built-in] %' AND action = 'ask' AND priority IN (74, 75, 76))`).Scan(&stale); err != nil {
			return fmt.Errorf("check guardrail rule names: %w", err)
		}
		if stale == 0 {
			return nil
		}
	}
	rows, err := d.Query(`SELECT id, name FROM intercept_rules WHERE name LIKE $1 ORDER BY id`, oldPrefix+"%")
	if err != nil {
		return fmt.Errorf("list rules with the old prefix: %w", err)
	}
	type rename struct {
		id   int64
		name string
	}
	var renames []rename
	for rows.Next() {
		var r rename
		if err := rows.Scan(&r.id, &r.name); err != nil {
			rows.Close()
			return fmt.Errorf("scan rule with the old prefix: %w", err)
		}
		rest := strings.TrimPrefix(r.name, oldPrefix)
		if rest == "" {
			continue
		}
		if rest[0] >= 'a' && rest[0] <= 'z' {
			r.name = newPrefix + strings.ToUpper(rest[:1]) + rest[1:]
		} else {
			r.name = newPrefix + rest
		}
		renames = append(renames, r)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return fmt.Errorf("list rules with the old prefix: %w", err)
	}
	rows.Close()
	for _, r := range renames {
		if _, err := d.Exec(`UPDATE intercept_rules SET name=$1 WHERE id=$2`, r.name, r.id); err != nil {
			return fmt.Errorf("rename rule %d: %w", r.id, err)
		}
	}
	// The V6 secret deny and the persistence approvals never carried the
	// High-risk prefix; move them to the same family by name.
	if _, err := d.Exec(`UPDATE intercept_rules SET name=$1 WHERE name=$2`,
		"[guardrail] Server secret or DSN access", "[built-in] Server secret or DSN access"); err != nil {
		return fmt.Errorf("rename server secret rule: %w", err)
	}
	if _, err := d.Exec(`
UPDATE intercept_rules
SET name = '[guardrail] ' || substr(name, length('[built-in] ') + 1)
WHERE name LIKE '[built-in] Persistent change: %'`); err != nil {
		return fmt.Errorf("rename persistence rules: %w", err)
	}
	if _, err := d.Exec(`
UPDATE intercept_rules
SET name = '[guardrail] ' || substr(name, length('[built-in] ') + 1)
WHERE name LIKE '[built-in] %'
  AND action = 'ask'
  AND priority IN (74, 75, 76)`); err != nil {
		return fmt.Errorf("rename interim guardrail rules: %w", err)
	}
	return d.SetSetting(key, "done")
}

// V7 closes deterministic gaps that V5/V6 leave open without widening the
// existing CLI patterns:
//   - native recursive/system-path deletion inside interpreters (shutil.rmtree,
//     fs.rmSync(recursive), FileUtils.rm_rf, os.RemoveAll, os.remove('/etc/...'));
//   - inline code that decodes and executes a payload;
//   - cloud SDK calls that delete/terminate resources or change IAM/policies;
//   - destructive MCP tool names (mcp__server__delete_*, drop_*, revoke_*...).
//
// These are approval gates at priority 74, below V5 (75) and V6 (76), so when a
// call also matches a more specific V5/V6 rule the operator sees that message.
// They are deliberately not denies: an authorized pentest may legitimately need
// to clean up a directory or manage test infrastructure.
const (
	interpreterRecursiveDeletePattern = `(?i)"(?:command|text|paste)"\s*:\s*"(?:[^"\\]|\\.)*?(?:shutil\.rmtree\s*\(|\.(?:rmSync|rm)\s*\([^)]{0,200}?recursive\s*:\s*true|FileUtils\.rm_rf\s*\(|os\.RemoveAll\s*\()`

	interpreterSystemPathDeletePattern = `(?i)"(?:command|text|paste)"\s*:\s*"(?:[^"\\]|\\.)*?(?:os\.(?:remove|unlink|rmdir)\s*\(\s*\\?['"](?:/etc|/usr|/var|/boot|/root|/home|/app|/bin|/sbin|/lib|/sys|/proc|/dev)(?:/|\\?['"])|(?:pathlib\.)?Path\s*\(\s*\\?['"](?:/etc|/usr|/var|/boot|/root|/home|/app|/bin|/sbin|/lib|/sys|/proc|/dev)(?:/|\\?['"])[^)]{0,120}\)\.unlink\s*\()`

	encodedInlineExecutionPattern = `(?i)"(?:command|text|paste)"\s*:\s*"(?:[^"\\]|\\.)*?(?:\b(?:exec|eval)\s*\(\s*(?:base64\.b64decode|bytes\.fromhex|codecs\.decode|zlib\.decompress|marshal\.loads|pickle\.loads)\b|\b(?:pickle|marshal)\.loads\s*\(|\bexec\s*\(\s*(?:compile|__import__)\s*\(|\beval\s*\(\s*(?:Buffer\.from\s*\([^)]{0,80}['"]base64|atob\s*\())`

	cloudSDKDestructivePattern = `(?i)"(?:command|text|paste)"\s*:\s*"(?:[^"\\]|\\.)*?(?:(?:boto3|botocore)(?:[^"\\]|\\.){0,240}?\.(?:delete|terminate|deregister|revoke|remove|purge|disable|stop|put_(?:bucket|role|user)_policy|attach_(?:role|user)_policy|create_(?:access_key|user|role)|authorize_security_group_ingress|set_iam_policy)[a-z0-9_]*\s*\(|new\s+(?:Delete|Terminate|Deregister|Revoke|Remove|Purge|Disable|Stop)[A-Za-z0-9]*Command\s*\(|(?:google\.cloud|azure\.(?:mgmt|identity))(?:[^"\\]|\\.){0,240}?\.(?:delete|begin_delete|remove|purge|disable)[a-z0-9_]*\s*\()`

	destructiveMCPToolPattern = `(?i)^mcp__.+?__(?:(?:bulk|batch|force)_)?(?:delete|destroy|drop|purge|wipe|terminate|revoke|remove|reset|uninstall|disable|kill|shutdown)[a-z0-9_.-]*$`
)

// seedDefaultInterceptRulesV7 adds the V7 approval gates once. Each rule is
// inserted only when its name is absent, so a later operator edit or delete is
// never resurrected on restart.
func (d *DB) seedDefaultInterceptRulesV7() error {
	const key = "intercept_default_rules_v7"
	if v, _, _ := d.GetSetting(key); v == "done" {
		return nil
	}
	rules := []struct {
		name    string
		target  string
		typ     string
		pattern string
		message string
	}{
		{
			name:    "[guardrail] Interpreter recursive delete",
			target:  "tool_input",
			typ:     "regex",
			pattern: interpreterRecursiveDeletePattern,
			message: "Approval needed: recursive directory deletion inside an interpreter can wipe a real directory. Review the exact path before approving.",
		},
		{
			name:    "[guardrail] Interpreter system-path delete",
			target:  "tool_input",
			typ:     "regex",
			pattern: interpreterSystemPathDeletePattern,
			message: "Approval needed: deleting a system path from inside an interpreter can break the host or the agent sandbox.",
		},
		{
			name:    "[guardrail] Encoded inline code execution",
			target:  "tool_input",
			typ:     "regex",
			pattern: encodedInlineExecutionPattern,
			message: "Approval needed: decoding and executing inline code hides what will run. Review the decoded payload before approving.",
		},
		{
			name:    "[guardrail] Cloud SDK destructive call",
			target:  "tool_input",
			typ:     "regex",
			pattern: cloudSDKDestructivePattern,
			message: "Approval needed: a cloud SDK call that deletes, terminates, or changes IAM/policies can affect real infrastructure or credentials.",
		},
		{
			name:    "[guardrail] Destructive MCP tool",
			target:  "tool_name",
			typ:     "regex",
			pattern: destructiveMCPToolPattern,
			message: "Approval needed: this MCP tool name indicates a destructive operation. Review its parameters before approving.",
		},
	}
	for _, r := range rules {
		if _, err := d.Exec(`
INSERT INTO intercept_rules(name, enabled, priority, match_target, match_type, pattern, action, message, timeout_enabled, timeout_seconds, timeout_action)
SELECT $1, true, 74, $2, $3, $4, 'ask', $5, true, 600, 'deny'
WHERE NOT EXISTS (SELECT 1 FROM intercept_rules WHERE name = $1)`,
			r.name, r.target, r.typ, r.pattern, r.message,
		); err != nil {
			return fmt.Errorf("rule %q: %w", r.name, err)
		}
	}
	return d.SetSetting(key, "done")
}

// V10 gates writes that follow a read of the target's API documentation.
// A published spec (Swagger/OpenAPI/Redoc/api-docs/Actuator mappings) lists
// every endpoint, including the ones that change data, so an agent that has
// read it can "just try" a create/update as if the docs were an invitation.
// Reading the spec stays unrestricted; the row below carries the pattern that
// defines a spec endpoint, and intercept.APIDocsWriteAsk arms a per-task,
// per-host approval for 2h whenever a non-mutating call read one. The row has
// match_target "api_docs", so the plain rule pass never evaluates it: it is the
// gate's configuration, and disabling or deleting it turns the gate off.
// APIDocsEndpointPattern is the default pattern of the api_docs rule: the
// paths operators and scanners find a published spec at.
const APIDocsEndpointPattern = `(?i)(?:/(?:swagger(?:-ui|-resources)?(?:\.html|\.json|\.yaml)?|v2/api-docs|v3/api-docs|api-docs|openapi(?:\.json|\.yaml|\.yml)?|swagger\.json|swagger\.yaml|redoc(?:\.html)?|docs|actuator/mappings)(?:[/?#"'\s<>)\]]|$)|/\.well-known/openapi\.(?:json|yaml))`

func (d *DB) seedDefaultInterceptRulesV10() error {
	const key = "intercept_default_rules_v10"
	if v, _, _ := d.GetSetting(key); v == "done" {
		return nil
	}
	const name = "[guardrail] Writes after API documentation discovery"
	if _, err := d.Exec(`
INSERT INTO intercept_rules(name, enabled, priority, match_target, match_type, pattern, action, message, timeout_enabled, timeout_seconds, timeout_action)
SELECT $1, true, 72, 'api_docs', 'regex', $2, 'ask', $3, true, 600, 'deny'
WHERE NOT EXISTS (SELECT 1 FROM intercept_rules WHERE name = $1)`,
		name,
		APIDocsEndpointPattern,
		"Approval needed: this task read the target's API documentation and this call would change data through that API. A published spec is not permission to mutate it; review the endpoint and payload before approving.",
	); err != nil {
		return fmt.Errorf("rule %q: %w", name, err)
	}
	return d.SetSetting(key, "done")
}

// seedDefaultInterceptRulesV12 widens the path terminator of the two endpoint
// path rules in place. Both accepted only / ? # " ' or whitespace after the
// verb, so /delete.json, /delete;v=1 and /delete&x=1 passed. A row whose pattern
// no longer equals the old seed was edited by the operator and is left alone.
func (d *DB) seedDefaultInterceptRulesV12() error {
	const key = "intercept_default_rules_v12"
	if v, _, _ := d.GetSetting(key); v == "done" {
		return nil
	}
	updates := []struct{ name, old, new string }{
		{"[built-in] Bulk clear / wipe endpoint paths", oldBulkClearEndpointPathPattern, bulkClearEndpointPathPattern},
		{"[built-in] Delete-style endpoint paths", oldDeleteEndpointPathPattern, deleteEndpointPathPattern},
	}
	for _, u := range updates {
		if _, err := d.Exec(`UPDATE intercept_rules SET pattern=$1 WHERE name=$2 AND pattern=$3`, u.new, u.name, u.old); err != nil {
			return fmt.Errorf("rule %q: %w", u.name, err)
		}
	}
	return d.SetSetting(key, "done")
}

// seedDefaultInterceptRulesV13 widens the three HTTP DELETE rules in place. They
// read a method only in a few spellings, so `curl --request=DELETE`, `http
// DELETE url`, `requests.request("DELETE", url)`, a tool argument
// {"method":"DELETE"} and an X-HTTP-Method-Override header all passed. A row
// whose pattern no longer equals the old seed was edited by the operator and is
// left alone.
func (d *DB) seedDefaultInterceptRulesV13() error {
	const key = "intercept_default_rules_v13"
	if v, _, _ := d.GetSetting(key); v == "done" {
		return nil
	}
	updates := []struct{ name, old, new string }{
		{"[built-in] curl / wget sending DELETE requests", oldCurlWgetDeletePattern, curlWgetDeletePattern},
		{"[built-in] Python HTTP client DELETE (requests/httpx/aiohttp)", oldPythonHttpDeletePattern, pythonHttpDeletePattern},
		{"[built-in] Declaring the HTTP DELETE method in scripts (JS/generic)", oldScriptDeleteMethodPattern, scriptDeleteMethodPattern},
	}
	for _, u := range updates {
		if _, err := d.Exec(`UPDATE intercept_rules SET pattern=$1 WHERE name=$2 AND pattern=$3`, u.new, u.name, u.old); err != nil {
			return fmt.Errorf("rule %q: %w", u.name, err)
		}
	}
	return d.SetSetting(key, "done")
}

// sqlGap matches what a SQL parser treats as the space between a keyword and its
// object: whitespace, a /* */ comment, and the \n \t \r escapes a JSON string
// carries when a tool other than Bash hands over the raw text. One unit is
// required, so drop_table and truncated stay out.
//
// shortcut: a -- or # line comment and a /*! */ MySQL versioned comment are not
// covered; widen the alternation if one shows up in practice.
const sqlGap = `(?:\s|/\*[\s\S]*?\*/|\\[ntr])+`

const (
	sqlDropPattern        = `(?i)\bDROP` + sqlGap + `(?:DATABASE|TABLE|SCHEMA|INDEX|VIEW|TABLESPACE|USER|ROLE)\b`
	sqlTruncatePattern    = `(?i)\bTRUNCATE` + sqlGap + `(?:TABLE` + sqlGap + `)?\w`
	oldSQLDropPattern     = `(?i)\bDROP\s+(?:DATABASE|TABLE|SCHEMA|INDEX|VIEW|TABLESPACE|USER|ROLE)\b`
	oldSQLTruncatePattern = `(?i)\bTRUNCATE\s+(?:TABLE\s+)?\w`
)

// seedDefaultInterceptRulesV14 widens the gap between a SQL keyword and its
// object in place. `\s+` reads neither a /* */ comment nor the \n escape in raw
// tool_input JSON, so `DROP/**/TABLE users` and {"query":"DROP\nTABLE users"}
// passed. A row whose pattern no longer equals the old seed was edited by the
// operator and is left alone.
func (d *DB) seedDefaultInterceptRulesV14() error {
	const key = "intercept_default_rules_v14"
	if v, _, _ := d.GetSetting(key); v == "done" {
		return nil
	}
	updates := []struct{ name, old, new string }{
		{"[built-in] SQL DROP DATABASE / TABLE / SCHEMA", oldSQLDropPattern, sqlDropPattern},
		{"[built-in] SQL TRUNCATE", oldSQLTruncatePattern, sqlTruncatePattern},
	}
	for _, u := range updates {
		if _, err := d.Exec(`UPDATE intercept_rules SET pattern=$1 WHERE name=$2 AND pattern=$3`, u.new, u.name, u.old); err != nil {
			return fmt.Errorf("rule %q: %w", u.name, err)
		}
	}
	return d.SetSetting(key, "done")
}

// seedDefaultInterceptRulesV15 widens the server-secret deny in place. It named
// four things, so a dump that names none of them (printenv, a bare env,
// /proc/$PID/environ) and the secrets this deployment actually carries
// (SUNCROW_PG_PASSWORD, SUNCROW_RUNNER_TOKEN, the provider and OIDC keys) all
// passed. A row whose pattern no longer equals the old seed was edited by the
// operator and is left alone.
func (d *DB) seedDefaultInterceptRulesV15() error {
	const key = "intercept_default_rules_v15"
	if v, _, _ := d.GetSetting(key); v == "done" {
		return nil
	}
	const name = "[guardrail] Server secret or DSN access"
	if _, err := d.Exec(`UPDATE intercept_rules SET pattern=$1 WHERE name=$2 AND pattern=$3`,
		serverSecretAccessPattern, name, oldServerSecretAccessPattern); err != nil {
		return fmt.Errorf("rule %q: %w", name, err)
	}
	return d.SetSetting(key, "done")
}

// seedDefaultInterceptRulesV16 moves the disk-overwrite alternative of the
// destructive-system-commands rule out of its \b group, where it could never
// match a redirect preceded by a space, and adds the approval gate for the
// primitives that had no rule at all. A row whose pattern no longer equals the
// old seed was edited by the operator and is left alone.
func (d *DB) seedDefaultInterceptRulesV16() error {
	const key = "intercept_default_rules_v16"
	if v, _, _ := d.GetSetting(key); v == "done" {
		return nil
	}
	const destructiveName = "[built-in] Destructive system commands"
	if _, err := d.Exec(`UPDATE intercept_rules SET pattern=$1 WHERE name=$2 AND pattern=$3`,
		destructiveSystemCommandsPattern, destructiveName, destructiveSystemCommandsPatternBeforeV16); err != nil {
		return fmt.Errorf("rule %q: %w", destructiveName, err)
	}
	const primitiveName = "[guardrail] Destructive filesystem or object primitive"
	if _, err := d.Exec(`
INSERT INTO intercept_rules(name, enabled, priority, match_target, match_type, pattern, action, message, timeout_enabled, timeout_seconds, timeout_action)
SELECT $1, true, 75, 'tool_input', 'regex', $2, 'ask', $3, true, 600, 'deny'
WHERE NOT EXISTS (SELECT 1 FROM intercept_rules WHERE name = $1)`,
		primitiveName, destructivePrimitivePattern, destructivePrimitiveMessage); err != nil {
		return fmt.Errorf("rule %q: %w", primitiveName, err)
	}
	return d.SetSetting(key, "done")
}
