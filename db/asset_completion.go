package db

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// Completion kinds. Screenshot completion keeps its existing columns and scan
// job pipeline; only the lanes that run in-process are recorded here.
const (
	CompletionKindDNS       = "dns"
	CompletionKindHTTP      = "http"
	CompletionKindIdentity  = "identity"
	CompletionKindDiscovery = "discovery"
)

// Completion states shared by the collector, the engine observer and the API.
const (
	CompletionPending = "pending"
	CompletionQueued  = "queued"
	CompletionRunning = "running"
	CompletionDone    = "done"
	CompletionSkipped = "skipped"
	CompletionFailed  = "failed"
)

// CompletionRow is one persisted lane state.
type CompletionRow struct {
	AssetID       int64      `json:"asset_id"`
	Kind          string     `json:"kind"`
	State         string     `json:"state"`
	Attempts      int        `json:"attempts"`
	NextAttemptAt *time.Time `json:"next_attempt_at,omitempty"`
	LastAttemptAt *time.Time `json:"last_attempt_at,omitempty"`
	LastError     string     `json:"last_error,omitempty"`
}

// CompletionCandidate is one asset claimed for a completion lane. TaskIDs are
// carried so HTTP probes can run under the linked task's target scope.
type CompletionCandidate struct {
	AssetID    int64
	CompanyID  *int64
	TaskIDs    []int64
	Type       string
	Domain     string
	RootDomain string
	URL        string
	IP         string
}

// CompletionStore owns asset_completion reads and writes.
type CompletionStore struct {
	db *DB
}

// Completion returns the asset completion state store.
func (d *DB) Completion() *CompletionStore { return &CompletionStore{db: d} }

// ClaimDNS atomically claims assets that still need a DNS lookup. Root domains
// are rechecked periodically even when a scanner already wrote child records;
// subdomains and URL assets only when their own record/IP is missing.
func (s *CompletionStore) ClaimDNS(limit int, retryAfter time.Duration) ([]CompletionCandidate, error) {
	const where = `
        (a.type='root_domain' AND COALESCE(a.domain,'') <> '')
        OR (a.type='subdomain' AND COALESCE(a.domain,'') <> ''
            AND (
                cardinality(COALESCE(a.record_value,'{}'))=0
                OR NOT EXISTS (
                    SELECT 1 FROM asset_dns_records d WHERE d.asset_id=a.id
                )
            ))
        OR (a.type IN ('service','endpoint') AND COALESCE(a.url,'') <> ''
            AND COALESCE(a.ip,'')='')
    `
	return s.claim(CompletionKindDNS, where, limit, retryAfter)
}

// ClaimHTTP atomically claims HTTP apps, services and endpoints that are
// missing either a status code or the structured HTTP detail row. Assets
// without a linked task are excluded: a probe must run under the task target
// scope, and retrying without one would just burn the queue.
func (s *CompletionStore) ClaimHTTP(limit int, retryAfter time.Duration) ([]CompletionCandidate, error) {
	const where = `
        a.type IN ('app','service','endpoint')
        AND COALESCE(a.url,'') ~* '^https?://'
        AND (
            a.status_code IS NULL
            OR NOT EXISTS (
                SELECT 1 FROM asset_http_details h WHERE h.asset_id=a.id
            )
        )
        AND EXISTS (
            SELECT 1 FROM tasks t
            WHERE t.id = ANY(a.task_ids)
              AND t.deleted_at IS NULL
        )
    `
	return s.claim(CompletionKindHTTP, where, limit, retryAfter)
}

// ClaimIdentity atomically claims IP assets that still need ASN attribution and
// domain assets that still need RDAP/WHOIS registration facts. Neither lookup
// touches the target.
func (s *CompletionStore) ClaimIdentity(limit int, retryAfter time.Duration) ([]CompletionCandidate, error) {
	const where = `
        (a.type='ip' AND COALESCE(a.ip,'') <> '')
        OR (a.type IN ('root_domain','subdomain') AND COALESCE(a.domain,'') <> '')
    `
	return s.claim(CompletionKindIdentity, where, limit, retryAfter)
}

// ClaimDiscovery atomically claims root domains for external discovery.
// Certificate transparency and passive DNS do not touch the target, so this can
// run without a task-scoped egress context.
func (s *CompletionStore) ClaimDiscovery(limit int, retryAfter time.Duration) ([]CompletionCandidate, error) {
	const where = `
        a.type='root_domain'
        AND COALESCE(a.domain,'') <> ''
    `
	return s.claim(CompletionKindDiscovery, where, limit, retryAfter)
}

func (s *CompletionStore) claim(kind, where string, limit int, retryAfter time.Duration) ([]CompletionCandidate, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	if retryAfter <= 0 {
		retryAfter = 10 * time.Minute
	}
	rows, err := s.db.Query(`
WITH candidates AS (
    SELECT a.id
    FROM assets a
    LEFT JOIN asset_completion c ON c.asset_id=a.id AND c.kind=$1
    WHERE (`+where+`)
      AND (
          c.asset_id IS NULL
          OR (c.state NOT IN ('queued','running')
              AND (c.next_attempt_at IS NULL OR c.next_attempt_at <= now()))
          OR (c.state IN ('queued','running')
              AND (c.last_attempt_at IS NULL OR c.last_attempt_at <= now() - interval '15 minutes'))
      )
    ORDER BY a.last_seen DESC NULLS LAST, a.id
    LIMIT $2
    FOR UPDATE OF a SKIP LOCKED
), claimed AS (
    INSERT INTO asset_completion(asset_id, kind, state, attempts, last_attempt_at, next_attempt_at, updated_at)
    SELECT id, $1, 'queued', 1, now(), now() + ($3::int * interval '1 second'), now()
    FROM candidates
    ON CONFLICT (asset_id, kind) DO UPDATE SET
        state='queued',
        attempts=asset_completion.attempts + 1,
        last_attempt_at=now(),
        next_attempt_at=now() + ($3::int * interval '1 second'),
        last_error='',
        updated_at=now()
    RETURNING asset_id
)
SELECT a.id, a.company_id, COALESCE(array_to_json(a.task_ids)::text, '[]'), a.type,
       COALESCE(a.domain,''), COALESCE(a.root_domain,''), COALESCE(a.url,''), COALESCE(a.ip,'')
FROM assets a
JOIN claimed ON claimed.asset_id=a.id
ORDER BY a.id`, kind, limit, int(retryAfter/time.Second))
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []CompletionCandidate
	for rows.Next() {
		var item CompletionCandidate
		var companyID sql.NullInt64
		var taskIDsRaw string
		if err := rows.Scan(&item.AssetID, &companyID, &taskIDsRaw, &item.Type,
			&item.Domain, &item.RootDomain, &item.URL, &item.IP); err != nil {
			return nil, err
		}
		if companyID.Valid {
			id := companyID.Int64
			item.CompanyID = &id
		}
		if taskIDsRaw != "" {
			_ = json.Unmarshal([]byte(taskIDsRaw), &item.TaskIDs)
		}
		item.Domain = strings.TrimSpace(item.Domain)
		item.RootDomain = strings.TrimSpace(item.RootDomain)
		item.URL = strings.TrimSpace(item.URL)
		item.IP = strings.TrimSpace(item.IP)
		out = append(out, item)
	}
	return out, rows.Err()
}

// MarkRunning records that a worker picked the job up.
func (s *CompletionStore) MarkRunning(kind string, assetID int64) error {
	if assetID <= 0 {
		return nil
	}
	_, err := s.db.Exec(`
UPDATE asset_completion
SET state='running', updated_at=now()
WHERE asset_id=$1 AND kind=$2`, assetID, kind)
	return err
}

// MarkDone records a successful completion. The next attempt is a week away so
// an asset whose scanner data later disappears still gets rechecked eventually.
func (s *CompletionStore) MarkDone(kind string, assetID int64) error {
	if assetID <= 0 {
		return nil
	}
	_, err := s.db.Exec(`
UPDATE asset_completion
SET state='done', last_error='', next_attempt_at=now() + interval '7 days', updated_at=now()
WHERE asset_id=$1 AND kind=$2`, assetID, kind)
	return err
}

// MarkSkipped records a non-error outcome (no DNS records, no applicable URL,
// etc.). Identity lookups are rechecked weekly because RDAP has no answer for
// many TLDs and a daily retry across the whole domain inventory is wasteful.
func (s *CompletionStore) MarkSkipped(kind string, assetID int64, reason string) error {
	if assetID <= 0 {
		return nil
	}
	_, err := s.db.Exec(`
UPDATE asset_completion
SET state='skipped', last_error=$3,
    next_attempt_at=now() + CASE WHEN $2='identity' THEN interval '7 days' ELSE interval '24 hours' END,
    updated_at=now()
WHERE asset_id=$1 AND kind=$2`, assetID, kind, strings.TrimSpace(reason))
	return err
}

// MarkFailed records a transient failure with exponential backoff.
func (s *CompletionStore) MarkFailed(kind string, assetID int64, reason string) error {
	if assetID <= 0 {
		return nil
	}
	_, err := s.db.Exec(`
UPDATE asset_completion
SET state='failed',
    last_error=$3,
    next_attempt_at=now() + CASE
        WHEN attempts <= 1 THEN interval '10 minutes'
        WHEN attempts = 2 THEN interval '1 hour'
        ELSE interval '24 hours'
    END,
    updated_at=now()
WHERE asset_id=$1 AND kind=$2`, assetID, kind, strings.TrimSpace(reason))
	return err
}

// Reset makes a lane immediately eligible again and marks it queued so a
// double-click cannot enqueue the same lane twice. Manual enrichment uses this
// so the button is a real retry, not a request that the backoff swallows.
func (s *CompletionStore) Reset(kind string, assetID int64) error {
	if assetID <= 0 {
		return nil
	}
	_, err := s.db.Exec(`
INSERT INTO asset_completion(asset_id, kind, state, attempts, last_attempt_at, next_attempt_at, last_error, updated_at)
VALUES ($1, $2, 'queued', 0, now(), now(), '', now())
ON CONFLICT (asset_id, kind) DO UPDATE SET
    state='queued',
    attempts=0,
    last_attempt_at=now(),
    next_attempt_at=now(),
    last_error='',
    updated_at=now()`, assetID, kind)
	return err
}

// States returns the persisted lanes for the given assets, keyed by asset id
// then kind. Missing rows mean "pending".
func (s *CompletionStore) States(assetIDs []int64) (map[int64]map[string]CompletionRow, error) {
	out := map[int64]map[string]CompletionRow{}
	if len(assetIDs) == 0 {
		return out, nil
	}
	rows, err := s.db.Query(`
SELECT asset_id, kind, state, attempts, next_attempt_at, last_attempt_at, last_error
FROM asset_completion
WHERE asset_id = ANY($1::bigint[])`, assetIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var row CompletionRow
		var next, last sql.NullTime
		if err := rows.Scan(&row.AssetID, &row.Kind, &row.State, &row.Attempts,
			&next, &last, &row.LastError); err != nil {
			return nil, err
		}
		if next.Valid {
			t := next.Time
			row.NextAttemptAt = &t
		}
		if last.Valid {
			t := last.Time
			row.LastAttemptAt = &t
		}
		if out[row.AssetID] == nil {
			out[row.AssetID] = map[string]CompletionRow{}
		}
		out[row.AssetID][row.Kind] = row
	}
	return out, rows.Err()
}

// ValidateCompletionKind guards the string columns against caller mistakes.
func ValidateCompletionKind(kind string) error {
	switch kind {
	case CompletionKindDNS, CompletionKindHTTP, CompletionKindIdentity, CompletionKindDiscovery:
		return nil
	default:
		return fmt.Errorf("invalid completion kind %q", kind)
	}
}
