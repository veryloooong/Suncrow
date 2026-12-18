package db

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/LCUstiEcho/suncrow/scan"
	"github.com/LCUstiEcho/suncrow/scan/ingest"
	"github.com/jackc/pgx/v5/pgconn"
)

// ErrScanLeaseStale is returned for a result whose lease was superseded.
var ErrScanLeaseStale = errors.New("stale scan lease")

// ErrScanWorkCancelled is returned when a job was cancelled while a node held
// the work item; the node must stop the engine and must not upload a result.
var ErrScanWorkCancelled = errors.New("scan work item was cancelled")

// CompleteScanWorkResult summarizes one idempotent result write.
type CompleteScanWorkResult struct {
	Observations int    `json:"observations"`
	Assets       int    `json:"assets"`
	Candidates   int    `json:"candidates"`
	Duplicate    bool   `json:"duplicate"`
	JobStatus    string `json:"job_status"`
	// AssetIDs is returned to the server layer so newly ingested assets can be
	// handed to the automatic completion collector immediately. It is not part
	// of the scan-node wire response.
	AssetIDs []int64 `json:"-"`
}

// CompleteScanWork applies a result batch under the work-item row lock. The
// lease check and observation/asset/candidate writes share one transaction.
func (s *ScanStore) CompleteScanWork(batch scan.ScanResultBatch) (*CompleteScanWorkResult, error) {
	return s.CompleteScanWorkForNode(0, batch)
}

// CompleteScanWorkForNode additionally requires the lease to belong to nodeID.
func (s *ScanStore) CompleteScanWorkForNode(nodeID int64, batch scan.ScanResultBatch) (*CompleteScanWorkResult, error) {
	if err := batch.Validate(); err != nil {
		return nil, err
	}
	batch = s.preflightResultBatch(batch)
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback() //nolint:errcheck

	var (
		jobID         int64
		stepID        int64
		engine        string
		state         string
		leaseNodeID   sql.NullInt64
		leaseInstance string
		leaseEpoch    int64
		leaseExpires  sql.NullTime
		taskID        sql.NullInt64
		paramsRaw     []byte
	)
	err = tx.QueryRow(`
SELECT job_id, step_id, engine, state, lease_node_id, lease_instance_id,
       lease_epoch, lease_expires_at, params
FROM scan_work_items WHERE id=$1 FOR UPDATE`, batch.WorkItemID).
		Scan(&jobID, &stepID, &engine, &state, &leaseNodeID, &leaseInstance, &leaseEpoch, &leaseExpires, &paramsRaw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrScanWorkCancelled
	}
	if err != nil {
		return nil, err
	}
	if state == scan.WorkItemStatusCancelled {
		return nil, ErrScanWorkCancelled
	}
	if leaseEpoch != batch.LeaseEpoch || leaseInstance != batch.NodeInstanceID {
		s.recordNodeLeaseRejection(leaseNodeID, jobID, batch.WorkItemID)
		return nil, ErrScanLeaseStale
	}
	if nodeID > 0 && (!leaseNodeID.Valid || leaseNodeID.Int64 != nodeID) {
		s.recordNodeLeaseRejection(leaseNodeID, jobID, batch.WorkItemID)
		return nil, ErrScanLeaseStale
	}
	if state != scan.WorkItemStatusLeased && state != scan.WorkItemStatusRunning {
		return nil, ErrScanLeaseStale
	}
	if leaseNodeID.Valid {
		var currentInstance string
		var revoked sql.NullTime
		if err := tx.QueryRow(`SELECT instance_id, token_revoked_at FROM scan_nodes WHERE id=$1`, leaseNodeID.Int64).
			Scan(&currentInstance, &revoked); err != nil {
			return nil, err
		}
		if revoked.Valid || (currentInstance != "" && currentInstance != batch.NodeInstanceID) {
			s.recordNodeLeaseRejection(leaseNodeID, jobID, batch.WorkItemID)
			return nil, ErrScanLeaseStale
		}
	}
	if leaseExpires.Valid && leaseExpires.Time.Before(time.Now()) {
		s.recordNodeLeaseRejection(leaseNodeID, jobID, batch.WorkItemID)
		return nil, ErrScanLeaseStale
	}
	if engine != batch.Engine {
		return nil, fmt.Errorf("engine mismatch: work item is %s", engine)
	}
	var (
		jobStatus      string
		companyID      sql.NullInt64
		assetPlane     string
		networkScopeID sql.NullInt64
	)
	if err := tx.QueryRow(`
SELECT status, COALESCE(task_id,0), company_id, COALESCE(asset_plane,'external'), network_scope_id
FROM scan_jobs WHERE id=$1 FOR UPDATE`, jobID).
		Scan(&jobStatus, &taskID, &companyID, &assetPlane, &networkScopeID); err != nil {
		return nil, err
	}
	if jobStatus == scan.JobStatusCancelled || jobStatus == scan.JobStatusCancelling {
		return nil, ErrScanWorkCancelled
	}
	var runID int64
	var runInstance string
	var runEpoch int64
	err = tx.QueryRow(`
SELECT id, node_instance_id, lease_epoch FROM scan_runs
WHERE work_item_id=$1 AND status='running' FOR UPDATE`, batch.WorkItemID).
		Scan(&runID, &runInstance, &runEpoch)
	if errors.Is(err, sql.ErrNoRows) {
		egress := "direct"
		err = tx.QueryRow(`
INSERT INTO scan_runs(work_item_id, node_id, node_instance_id, lease_epoch, egress_label,
                      engine, engine_version, image_digest, status)
VALUES ($1,$2,$3,$4,$5,$6,$7,'','running')
RETURNING id`,
			batch.WorkItemID, nullableInt64(leaseNodeID), batch.NodeInstanceID, batch.LeaseEpoch,
			egress, batch.Engine, batch.EngineVersion).Scan(&runID)
	}
	if err != nil {
		return nil, err
	}
	if runInstance != "" && (runInstance != batch.NodeInstanceID || runEpoch != batch.LeaseEpoch) {
		return nil, ErrScanLeaseStale
	}
	var intranetCtx *intranetScanContext
	var jobNetworkScopeID *int64
	if networkScopeID.Valid {
		value := networkScopeID.Int64
		jobNetworkScopeID = &value
	}
	if assetPlane == scan.AssetPlaneIntranet {
		ownerScopeID, err := ensureScanOwnerScopeTx(tx, companyID.Int64)
		if err != nil {
			return nil, err
		}
		sourceID, err := ensureInternalScanSourceTx(tx, ownerScopeID)
		if err != nil {
			return nil, err
		}
		intranetCtx = &intranetScanContext{
			ownerScopeID: ownerScopeID,
			sourceID:     sourceID,
			jobID:        jobID,
			runID:        runID,
			taskID:       taskID.Int64,
			engine:       batch.Engine,
		}
	}
	if batch.Status == "" {
		batch.Status = scan.RunStatusSucceeded
	}
	if _, err := tx.Exec(`
UPDATE scan_runs
SET status=$1, exit_code=$2, finished_at=now(),
    error=$3, engine_version=COALESCE(NULLIF($4,''), engine_version)
WHERE id=$5`,
		batch.Status, batch.ExitCode, batch.Error, batch.EngineVersion, runID); err != nil {
		return nil, err
	}
	result := &CompleteScanWorkResult{}
	provenanceMeta := map[string]any{
		"job_id": jobID, "run_id": runID, "task_id": taskID.Int64,
		"engine": batch.Engine, "node_instance_id": batch.NodeInstanceID,
	}
	if leaseNodeID.Valid {
		provenanceMeta["node_id"] = leaseNodeID.Int64
	}
	as := &AssetStore{
		db:      s.db,
		company: s.db.Companies(),
		tx:      tx,
		source: &AssetProvenanceInput{
			SourceKind: AssetSourceScan,
			SourceRef:  fmt.Sprintf("scan_job:%d/run:%d", jobID, runID),
			Engine:     batch.Engine,
			Metadata:   provenanceMeta,
		},
	}
	// The work item is the source of truth for candidate policy: an older or
	// remote node may not stamp the category or redact secrets itself.
	defaultCategory, redact := candidatePolicy(paramsRaw)
	for i, obs := range batch.Observations {
		if strings.TrimSpace(obs.RecordHash) == "" {
			obs.RecordHash = observationHash(obs)
		}
		data := rawJSONOrObject(obs.Data)
		var obsID int64
		err := tx.QueryRow(`
INSERT INTO scan_observations(job_id, run_id, kind, asset_key, observed_at, data, record_hash)
VALUES ($1,$2,$3,$4,$5,$6::jsonb,$7)
ON CONFLICT (job_id, run_id, record_hash) DO NOTHING
RETURNING id`,
			jobID, runID, obs.Kind, obs.AssetKey, obs.ObservedAt, data, obs.RecordHash).Scan(&obsID)
		if errors.Is(err, sql.ErrNoRows) {
			result.Duplicate = true
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("observation %d: %w", i, err)
		}
		result.Observations++
		applied, err := applyObservationTx(as, tx, jobID, runID, obsID, taskID.Int64, companyID.Int64, batch.Engine, defaultCategory, redact, obs, assetPlane, jobNetworkScopeID, intranetCtx)
		if err != nil {
			return nil, fmt.Errorf("observation %d: %w", i, err)
		}
		if applied.Asset {
			result.Assets++
			if applied.AssetID > 0 {
				result.AssetIDs = append(result.AssetIDs, applied.AssetID)
			}
		}
		if applied.Candidate {
			result.Candidates++
		}
	}
	if intranetCtx != nil {
		if err := touchInternalScanSourceTx(tx, intranetCtx.sourceID, time.Now().UTC()); err != nil {
			return nil, err
		}
	}
	summary, _ := json.Marshal(map[string]any{
		"observations": result.Observations,
		"duplicate":    result.Duplicate,
	})
	workState := scan.WorkItemStatusSucceeded
	if batch.Status == scan.RunStatusFailed || batch.Status == scan.RunStatusCancelled {
		workState = scan.WorkItemStatusFailed
	}
	if _, err := tx.Exec(`
UPDATE scan_work_items
SET state=$1, result_summary=$2::jsonb, error=$3, lease_expires_at=NULL, updated_at=now()
WHERE id=$4`, workState, summary, batch.Error, batch.WorkItemID); err != nil {
		return nil, err
	}
	if err := advanceScanJob(tx, jobID, true); err != nil {
		return nil, err
	}
	if err := tx.QueryRow(`SELECT status FROM scan_jobs WHERE id=$1`, jobID).Scan(&result.JobStatus); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return result, nil
}

type observationApplied struct {
	Asset     bool
	AssetID   int64
	Candidate bool
}

func observationHash(obs scan.ScanObservation) string {
	h := sha256.New()
	_, _ = h.Write([]byte(obs.Kind))
	_, _ = h.Write([]byte{0})
	_, _ = h.Write([]byte(obs.AssetKey))
	_, _ = h.Write([]byte{0})
	_, _ = h.Write(obs.Data)
	return hex.EncodeToString(h.Sum(nil))
}

// candidatePolicy derives the category and redaction flag from the work item
// params. Nodes set both, but the control plane must not trust them to.
func candidatePolicy(params []byte) (string, bool) {
	category := scan.CandidateCategoryVulnerability
	redact := false
	if len(params) == 0 {
		return category, redact
	}
	var p map[string]any
	if json.Unmarshal(params, &p) != nil {
		return category, redact
	}
	if v, ok := p["candidate_category"].(string); ok {
		category = scan.NormalizeCandidateCategory(v)
	}
	if v, ok := p["redact"].(bool); ok {
		redact = v
	}
	return category, redact
}

func applyObservationTx(as *AssetStore, tx *sql.Tx, jobID, runID, obsID, taskID, companyID int64, engine, defaultCategory string, redact bool, obs scan.ScanObservation, assetPlane string, jobNetworkScopeID *int64, intranetCtx *intranetScanContext) (observationApplied, error) {
	var out observationApplied
	var payload scan.ObservationPayload
	if len(obs.Data) > 0 {
		if err := json.Unmarshal(obs.Data, &payload); err != nil {
			return out, err
		}
	}
	if payload.Asset != nil {
		if assetPlane == scan.AssetPlaneIntranet && intranetCtx != nil {
			refs, err := applyIntranetScanObservationTx(tx, *intranetCtx, jobNetworkScopeID, payload.Asset, obs)
			if err != nil {
				return out, err
			}
			if len(refs) > 0 {
				out.Asset = true
			}
			if payload.Candidate != nil {
				if err := applyObservationCandidateTx(tx, jobID, runID, obsID, companyID, engine, defaultCategory, redact, obs, payload.Candidate, &out); err != nil {
					return out, err
				}
			}
			if _, err := tx.Exec(`UPDATE scan_observations SET collection_materialized_at=now() WHERE id=$1`, obsID); err != nil {
				return out, err
			}
			return out, nil
		}
		if obs.MatchContext != nil &&
			(payload.Asset.URL == "" || strings.EqualFold(payload.Asset.URL, obs.MatchContext.URL)) {
			payload.Asset.ApplyMatchInputs(obs.MatchContext.ResponseHeaders, obs.MatchContext.ResponseBodyPreview)
		}
		id, err := upsertObservationAsset(as, taskID, payload.Asset)
		if err != nil {
			return out, err
		}
		if id > 0 {
			out.Asset = true
			out.AssetID = id
			metadata := map[string]any(nil)
			if payload.EdgeEvidence != nil {
				metadata = map[string]any{"edge": payload.EdgeEvidence}
			}
			screenshotID := payload.ScreenshotArtifactID
			skipReason := ""
			if screenshotID > 0 && screenshotIsGenericErrorPage(payload.Asset) {
				// A generic 404/403/5xx page is not useful evidence. Drop the
				// reference and let the quality lane explain why.
				screenshotID = 0
				skipReason = "error_page"
			}
			if err := as.UpdateAssetEnrichment(id, AssetEnrichment{
				WebServer:            payload.WebServer,
				CDNName:              payload.CDNName,
				JARM:                 payload.JARM,
				Tags:                 payload.Tags,
				TLS:                  payload.TLS,
				ResponseBodyHash:     payload.ResponseBodyHash,
				FirstSeen:            payload.FirstSeen,
				ScreenshotArtifactID: screenshotID,
				Metadata:             metadata,
			}); err != nil {
				return out, err
			}
			if skipReason != "" {
				// Stay on the ingestion transaction: a second connection would
				// block on the row lock this transaction already holds.
				if err := as.MarkScreenshotSkipped(id, skipReason); err != nil {
					return out, err
				}
			}
			if err := applyObservationCollectionTx(as, id, &payload, engine, "scan"); err != nil {
				return out, err
			}
		}
	}
	if payload.Candidate != nil {
		if err := applyObservationCandidateTx(tx, jobID, runID, obsID, companyID, engine, defaultCategory, redact, obs, payload.Candidate, &out); err != nil {
			return out, err
		}
	}
	if _, err := tx.Exec(`UPDATE scan_observations SET collection_materialized_at=now() WHERE id=$1`, obsID); err != nil {
		return out, err
	}
	return out, nil
}

func applyObservationCandidateTx(tx *sql.Tx, jobID, runID, obsID, companyID int64, engine, defaultCategory string, redact bool, obs scan.ScanObservation, c *scan.CandidatePayload, out *observationApplied) error {
	if c == nil || out == nil {
		return nil
	}
	data := c.Data
	if len(data) == 0 {
		data = []byte(`{}`)
	}
	if redact {
		masked := &ingest.Result{Candidates: []ingest.Candidate{{Data: data}}}
		masked.RedactCandidateSecrets()
		data = masked.Candidates[0].Data
	}
	title := strings.TrimSpace(c.Title)
	if title == "" {
		title = strings.TrimSpace(c.TemplateID)
	}
	category := scan.NormalizeCandidateCategory(c.Category)
	if strings.TrimSpace(c.Category) == "" {
		category = defaultCategory
	}
	if _, err := insertScanCandidate(tx, jobID, runID, obsID, companyID, engine,
		strings.ToLower(c.Severity), title, obs.AssetKey, category, data, c.TemplateID); err != nil {
		return err
	}
	out.Candidate = true
	return nil
}

// screenshotIsGenericErrorPage identifies the default server/vendor error
// pages that carry no asset-specific evidence. Custom-branded error pages and
// login walls are intentionally kept.
func screenshotIsGenericErrorPage(a *ingest.Asset) bool {
	if a == nil || a.StatusCode == nil || *a.StatusCode < 400 {
		return false
	}
	title := strings.ToLower(strings.Join(strings.Fields(a.PageTitle), " "))
	if title == "" {
		return a.ContentLength != nil && *a.ContentLength > 0 && *a.ContentLength < 512
	}
	for _, marker := range []string{
		"400 bad request", "401 unauthorized", "403 forbidden", "404 not found",
		"500 internal server error", "502 bad gateway", "503 service unavailable",
		"504 gateway timeout", "access denied", "page not found", "not found",
	} {
		if title == marker || strings.HasPrefix(title, marker+" ") || strings.HasSuffix(title, " "+marker) {
			return true
		}
	}
	return false
}

// insertScanCandidate writes one candidate and marks it as a duplicate when the
// same identity was already recorded for the company. The canonical row keeps
// the unique dedup_key; duplicates keep their own job/observation history and
// point at it through duplicate_of.
func insertScanCandidate(tx *sql.Tx, jobID, runID, obsID, companyID int64, engine, severity, title, assetKey, category string, data []byte, templateID string) (int64, error) {
	fingerprint := scanCandidateFingerprint(companyID, engine, severity, title, assetKey, category, templateID, data)
	key := scanCandidateDedupKey(companyID, fingerprint)

	var canonical int64
	err := tx.QueryRow(`SELECT id FROM scan_candidates WHERE dedup_key=$1`, key).Scan(&canonical)
	if errors.Is(err, sql.ErrNoRows) {
		var id int64
		err = tx.QueryRow(`
INSERT INTO scan_candidates(
    job_id, run_id, observation_id, engine, severity, title, asset_key, category,
    state, data, fingerprint, dedup_key)
VALUES ($1,$2,$3,$4,$5,$6,$7,$8,'new',$9::jsonb,$10,$11)
RETURNING id`,
			jobID, runID, obsID, engine, severity, title, assetKey, category,
			data, fingerprint, key).Scan(&id)
		if err == nil {
			return id, nil
		}
		if !isCandidateUniqueViolation(err) {
			return 0, err
		}
		if err := tx.QueryRow(`SELECT id FROM scan_candidates WHERE dedup_key=$1`, key).Scan(&canonical); err != nil {
			return 0, err
		}
	} else if err != nil {
		return 0, err
	}

	_, err = tx.Exec(`
INSERT INTO scan_candidates(
    job_id, run_id, observation_id, engine, severity, title, asset_key, category,
    state, data, fingerprint, duplicate_of)
VALUES ($1,$2,$3,$4,$5,$6,$7,$8,'new',$9::jsonb,$10,$11)`,
		jobID, runID, obsID, engine, severity, title, assetKey, category,
		data, fingerprint, canonical)
	return canonical, err
}

// scanCandidateFingerprint is the cross-job identity of a scanner hint. It is
// deliberately conservative: the asset, engine, template, category, severity
// and the URL path must all match. Query strings and fragments are dropped so
// per-parameter duplicates do not become separate findings.
func scanCandidateFingerprint(companyID int64, engine, severity, title, assetKey, category, templateID string, data []byte) string {
	var raw map[string]any
	if len(data) > 0 {
		_ = json.Unmarshal(data, &raw)
	}
	template := firstCandidateString(raw, "template-id", "template_id", "templateID")
	if template == "" {
		template = templateID
	}
	subject := normalizeCandidateSubject(firstCandidateString(raw, "matched-at", "matched_at", "host", "url"))
	if subject == "" {
		subject = normalizeCandidateSubject(assetKey)
	}
	parts := []string{
		strconv.FormatInt(companyID, 10),
		normalizeCandidateToken(assetKey),
		normalizeCandidateToken(engine),
		normalizeCandidateToken(template),
		normalizeCandidateToken(category),
		normalizeCandidateToken(severity),
		subject,
		normalizeCandidateToken(title),
	}
	sum := sha256.Sum256([]byte(strings.Join(parts, "\x1f")))
	return hex.EncodeToString(sum[:])
}

func scanCandidateDedupKey(companyID int64, fingerprint string) string {
	sum := sha256.Sum256([]byte(strconv.FormatInt(companyID, 10) + "\x1f" + fingerprint))
	return hex.EncodeToString(sum[:])
}

func firstCandidateString(raw map[string]any, keys ...string) string {
	for _, key := range keys {
		if value, ok := raw[key]; ok {
			if text, ok := value.(string); ok && strings.TrimSpace(text) != "" {
				return text
			}
		}
	}
	return ""
}

func normalizeCandidateSubject(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if u, err := url.Parse(s); err == nil && u.Host != "" {
		path := strings.TrimSuffix(u.EscapedPath(), "/")
		if path == "" {
			path = "/"
		}
		return strings.ToLower(u.Hostname()) + path
	}
	return strings.ToLower(strings.TrimSuffix(s, "/"))
}

func normalizeCandidateToken(raw string) string {
	return strings.ToLower(strings.Join(strings.Fields(strings.TrimSpace(raw)), " "))
}

func isCandidateUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}

func upsertObservationAsset(as *AssetStore, taskID int64, a *ingest.Asset) (int64, error) {
	if a.Type == "service" && a.URL != "" {
		if extra := matchWebFingerprintRules(as.loadWebFingerprintRules(), a); len(extra) > 0 {
			a.Technologies = append(a.Technologies, extra...)
		}
		if extra := matchWebFingerprintExpressionRules(as.loadWebFingerprintExpressionRules(), a); len(extra) > 0 {
			a.Technologies = append(a.Technologies, extra...)
		}
	}
	switch a.Type {
	case "root_domain":
		return as.UpsertRootDomain(UpsertRootDomainReq{Domain: a.Domain, ICP: a.ICP, TaskID: taskID})
	case "subdomain":
		return as.UpsertSubdomain(UpsertSubdomainReq{
			Domain: a.Domain, RecordType: a.RecordType, RecordValue: a.RecordValue, ICP: a.ICP, TaskID: taskID,
		})
	case "ip":
		ports := make([]PortService, 0, len(a.OpenPorts))
		for _, p := range a.OpenPorts {
			ports = append(ports, PortService{Port: p.Port, Protocol: p.Protocol, Service: p.Service})
		}
		return as.UpsertIP(UpsertIPReq{IP: a.IP, BoundDomains: a.BoundDomains, OpenPorts: ports, TaskID: taskID})
	case "service":
		var assetID int64
		var err error
		if strings.TrimSpace(a.URL) != "" {
			assetID, err = as.UpsertHTTPService(UpsertHTTPServiceReq{
				URL: a.URL, Technologies: a.Technologies, StatusCode: a.StatusCode,
				ContentLength: a.ContentLength, PageTitle: a.PageTitle,
				FaviconMMH3: a.FaviconMMH3, FaviconURL: a.FaviconURL, Auth: a.Auth, IP: a.IP,
				Product: a.ServiceProduct, Version: a.ServiceVersion, CPE: a.ServiceCPE, TaskID: taskID,
			})
		} else if strings.TrimSpace(a.ServiceName) == "" {
			// A port-only observation is still useful evidence even when the
			// scanner could not identify the service. Older nodes send these as
			// service assets with a placeholder name; keep the port on the host
			// instead of failing the whole result batch.
			if strings.TrimSpace(a.IP) == "" || a.Port <= 0 {
				return 0, nil
			}
			assetID, err = as.UpsertIP(UpsertIPReq{
				IP: a.IP, OpenPorts: []PortService{{Port: a.Port}}, TaskID: taskID,
			})
		} else {
			assetID, err = as.UpsertOtherService(UpsertOtherServiceReq{
				Domain: a.Domain, IP: a.IP, Port: a.Port, ServiceName: a.ServiceName,
				Product: a.ServiceProduct, Version: a.ServiceVersion, CPE: a.ServiceCPE,
				Auth: a.Auth, TaskID: taskID,
			})
		}
		if err != nil {
			return 0, err
		}
		if assetID > 0 && a.Port > 0 {
			proto := strings.ToLower(strings.TrimSpace(a.Proto))
			if proto == "" {
				proto = "tcp"
			}
			if err := as.UpsertAssetService(AssetServiceDetail{
				AssetID: assetID, IP: a.IP, Port: a.Port, Protocol: proto,
				ServiceName: a.ServiceName, Product: a.ServiceProduct,
				Version: a.ServiceVersion, CPE: a.ServiceCPE,
				Source: sanitizeCollectionSource(as.provenanceFor(taskID).SourceKind, AssetSourceLegacy),
			}); err != nil {
				return 0, err
			}
		}
		return assetID, nil
	case "endpoint":
		return as.UpsertEndpoint(UpsertEndpointReq{URL: a.URL, Method: a.Method, Params: a.Params, IP: a.IP, TaskID: taskID})
	case "app":
		return as.UpsertApp(UpsertAppReq{
			Name: a.AppName, BundleID: a.BundleID, Category: a.Category, Description: a.Description, ICP: a.AppICP, TaskID: taskID,
		})
	}
	return 0, fmt.Errorf("unsupported observation asset type %q", a.Type)
}

// AssetEnrichment carries scanner-only fields; empty values never erase data.
type AssetEnrichment struct {
	WebServer            string
	CDNName              string
	JARM                 string
	FaviconMMH3          string
	FaviconURL           string
	Tags                 []string
	TLS                  json.RawMessage
	ResponseBodyHash     string
	FirstSeen            *time.Time
	ScreenshotArtifactID int64
	RecordValues         []string
	CountryCode          string
	ICP                  string
	Metadata             map[string]any
}

// UpdateAssetEnrichment merges enrichment fields onto one asset.
func (s *AssetStore) UpdateAssetEnrichment(assetID int64, e AssetEnrichment) error {
	if assetID <= 0 {
		return nil
	}
	tls := e.TLS
	if len(tls) == 0 {
		tls = []byte(`{}`)
	}
	tags := SanitizeAssetStringList(e.Tags, 64, 128)
	recordValues := SanitizeAssetStringList(e.RecordValues, 100, 2048)
	metadata := e.Metadata
	if metadata == nil {
		metadata = map[string]any{}
	}
	metadataJSON, err := json.Marshal(metadata)
	if err != nil {
		return err
	}
	firstSeen := any(nil)
	if e.FirstSeen != nil && !e.FirstSeen.IsZero() {
		firstSeen = *e.FirstSeen
	}
	priority := s.provenancePriority(0)
	_, err = s.execer().Exec(`
UPDATE assets SET
    web_server = CASE
        WHEN $16::int >= asset_source_priority(assets.primary_source_kind)
            THEN COALESCE(NULLIF($2,''), assets.web_server)
        ELSE COALESCE(NULLIF(assets.web_server,''), NULLIF($2,''), '') END,
    cdn_name = CASE
        WHEN $16::int >= asset_source_priority(assets.primary_source_kind)
            THEN COALESCE(NULLIF($3,''), assets.cdn_name)
        ELSE COALESCE(NULLIF(assets.cdn_name,''), NULLIF($3,''), '') END,
    jarm = CASE
        WHEN $16::int >= asset_source_priority(assets.primary_source_kind)
            THEN COALESCE(NULLIF($4,''), assets.jarm)
        ELSE COALESCE(NULLIF(assets.jarm,''), NULLIF($4,''), '') END,
    tags = (SELECT ARRAY(SELECT DISTINCT unnest(assets.tags || $5::text[]))),
    tls = assets.tls || $6::jsonb,
    response_body_hash = CASE
        WHEN $16::int >= asset_source_priority(assets.primary_source_kind)
            THEN COALESCE(NULLIF($7,''), assets.response_body_hash)
        ELSE COALESCE(NULLIF(assets.response_body_hash,''), NULLIF($7,''), '') END,
    first_seen = CASE WHEN $8::timestamptz IS NULL THEN first_seen ELSE LEAST(first_seen, $8::timestamptz) END,
    screenshot_artifact_id = CASE
        WHEN $16::int >= asset_source_priority(assets.primary_source_kind)
            THEN COALESCE(NULLIF($9::bigint,0), assets.screenshot_artifact_id)
        ELSE COALESCE(assets.screenshot_artifact_id, NULLIF($9::bigint,0)) END,
    screenshot_attempts = CASE WHEN NULLIF($9::bigint,0) IS NULL THEN screenshot_attempts ELSE 0 END,
    screenshot_skip_reason = CASE WHEN NULLIF($9::bigint,0) IS NULL THEN screenshot_skip_reason ELSE '' END,
    record_value = (SELECT ARRAY(SELECT DISTINCT unnest(assets.record_value || $10::text[]))),
    country_code = COALESCE(NULLIF(assets.country_code,''), NULLIF($11,''), ''),
    icp = COALESCE(NULLIF(assets.icp,''), NULLIF($12,'')),
    extra = assets.extra || $13::jsonb,
    favicon_mmh3 = CASE
        WHEN $16::int >= asset_source_priority(assets.primary_source_kind)
            THEN COALESCE(NULLIF($14,''), assets.favicon_mmh3)
        ELSE COALESCE(NULLIF(assets.favicon_mmh3,''), NULLIF($14,'')) END,
    favicon_url = CASE
        WHEN $16::int >= asset_source_priority(assets.primary_source_kind)
            THEN COALESCE(NULLIF($15,''), assets.favicon_url)
        ELSE COALESCE(NULLIF(assets.favicon_url,''), NULLIF($15,''), '') END
WHERE id=$1`,
		assetID, strings.TrimSpace(e.WebServer), strings.TrimSpace(e.CDNName), strings.TrimSpace(e.JARM),
		tags, tls, strings.TrimSpace(e.ResponseBodyHash), firstSeen, e.ScreenshotArtifactID,
		recordValues, strings.ToUpper(strings.TrimSpace(e.CountryCode)), SanitizeAssetText(e.ICP, 64), string(metadataJSON),
		SanitizeAssetText(e.FaviconMMH3, 128), SanitizeAssetText(e.FaviconURL, 2048), priority)
	return err
}

// SetAssetTakeoverEvidence replaces the current takeover snapshot and its
// derived tags. DNS evidence can disappear after a CNAME is removed, so unlike
// additive enrichment this method must also clear stale candidate tags.
func (s *AssetStore) SetAssetTakeoverEvidence(assetID int64, evidence any, tags []string) error {
	if assetID <= 0 {
		return nil
	}
	var raw any
	if evidence != nil {
		encoded, err := json.Marshal(evidence)
		if err != nil {
			return err
		}
		raw = string(encoded)
	}
	tags = SanitizeAssetStringList(tags, 8, 128)
	_, err := s.execer().Exec(`
UPDATE assets SET
    extra = CASE
        WHEN $2::jsonb IS NULL THEN extra - 'takeover'
        ELSE jsonb_set(extra, '{takeover}', $2::jsonb, true)
    END,
    tags = ARRAY(
        SELECT DISTINCT kept
        FROM (
            SELECT existing AS kept
            FROM unnest(assets.tags) AS existing
            WHERE existing <> 'takeover-candidate'
              AND existing NOT LIKE 'takeover:%'
            UNION ALL
            SELECT unnest($3::text[])
        ) merged
    )
WHERE id=$1`, assetID, raw, tags)
	return err
}

// SetAssetDNS writes resolved DNS records back onto the source asset. Root
// domains are updated in place so automatic completion does not create a
// separate same-name subdomain just to hold the records.
func (s *AssetStore) SetAssetDNS(assetID int64, recordType string, values []string, ip string) error {
	if assetID <= 0 {
		return nil
	}
	recordType = strings.ToUpper(SanitizeAssetText(recordType, 16))
	values = SanitizeAssetStringList(values, 100, 2048)
	ip = strings.TrimSpace(ip)
	if ip != "" {
		if err := ValidateAssetIP(ip); err != nil {
			return err
		}
	}
	var cseg string
	if ip != "" {
		cseg = calcCSegment(ip)
	}
	var csegVal any
	if cseg != "" {
		csegVal = cseg
	}
	_, err := s.execer().Exec(`
UPDATE assets SET
    record_type = COALESCE(NULLIF($2,''), record_type),
    record_value = (SELECT ARRAY(SELECT DISTINCT unnest(COALESCE(assets.record_value,'{}') || $3::text[]))),
    ip = CASE WHEN COALESCE(assets.ip,'') ~ '^198\.1[89]\.' THEN NULLIF($4,'')
              ELSE COALESCE(NULLIF(assets.ip,''), NULLIF($4,'')) END,
    c_segment = COALESCE(assets.c_segment, $5::cidr),
    updated_at = now()
WHERE id=$1`, assetID, recordType, values, ip, csegVal)
	if err != nil {
		return err
	}
	if ip != "" {
		s.setCountryCode(assetID, ip)
	}
	return nil
}

// SetAssetHTTP writes probe metadata onto the asset the probe was queued for.
// UpsertHTTPService keys by URL and would create a service row for an app or
// endpoint, leaving the original asset's status empty.
func (s *AssetStore) SetAssetHTTP(assetID int64, statusCode *int, contentLength *int64, title string) error {
	if assetID <= 0 {
		return nil
	}
	if err := ValidateAssetStatusCode(statusCode); err != nil {
		return err
	}
	if err := ValidateAssetContentLength(contentLength); err != nil {
		return err
	}
	title = SanitizeAssetText(title, 512)
	_, err := s.execer().Exec(`
UPDATE assets SET
    status_code = COALESCE($2, status_code),
    content_length = COALESCE($3, content_length),
    page_title = COALESCE(NULLIF($4,''), page_title),
    updated_at = now()
WHERE id=$1
  AND asset_source_priority(primary_source_kind) <= asset_collection_source_priority('enrich')`,
		assetID, statusCode, contentLength, title)
	return err
}

// SetAssetFavicon fills favicon metadata without replacing a scanner-provided
// value. The HTTP completion probe uses it so one request yields status, title
// and an icon hash.
func (s *AssetStore) SetAssetFavicon(assetID int64, hash, iconURL string) error {
	if assetID <= 0 {
		return nil
	}
	hash = SanitizeAssetText(hash, 128)
	iconURL = SanitizeAssetText(iconURL, 2048)
	if hash == "" && iconURL == "" {
		return nil
	}
	_, err := s.execer().Exec(`
UPDATE assets SET
    favicon_mmh3 = COALESCE(NULLIF(favicon_mmh3,''), NULLIF($2,'')),
    favicon_url = COALESCE(NULLIF(favicon_url,''), NULLIF($3,'')),
    updated_at = now()
WHERE id=$1
  AND asset_source_priority(primary_source_kind) <= asset_collection_source_priority('enrich')`,
		assetID, hash, iconURL)
	return err
}

// SetAssetIP fills an empty service/endpoint IP from an asynchronous DNS
// lookup. Existing scanner data always wins.
func (s *AssetStore) SetAssetIP(assetID int64, ip string) error {
	if assetID <= 0 {
		return nil
	}
	ip = strings.TrimSpace(ip)
	if ip == "" {
		return nil
	}
	if err := ValidateAssetIP(ip); err != nil {
		return err
	}
	var csegVal any
	if cseg := calcCSegment(ip); cseg != "" {
		csegVal = cseg
	}
	_, err := s.execer().Exec(`
UPDATE assets SET
    ip = CASE WHEN COALESCE(assets.ip,'') ~ '^198\.1[89]\.' THEN NULLIF($2,'')
              ELSE COALESCE(NULLIF(assets.ip,''), NULLIF($2,'')) END,
    c_segment = COALESCE(assets.c_segment, $3::cidr),
    updated_at = now()
WHERE id=$1`, assetID, ip, csegVal)
	if err != nil {
		return err
	}
	s.setCountryCode(assetID, ip)
	return nil
}

func nullableInt64(v sql.NullInt64) any {
	if !v.Valid {
		return nil
	}
	return v.Int64
}

func (s *ScanStore) recordNodeLeaseRejection(nodeID sql.NullInt64, jobID, workItemID int64) {
	if !nodeID.Valid {
		return
	}
	payload, _ := json.Marshal(map[string]any{"job_id": jobID, "work_item_id": workItemID})
	_, _ = s.db.Exec(`
INSERT INTO scan_node_events(node_id, event, reason, payload)
VALUES ($1,'stale_result_rejected','late result did not match the current lease',$2::jsonb)`,
		nodeID.Int64, payload)
}
