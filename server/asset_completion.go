package server

import (
	"context"
	"log"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/LCUstiEcho/suncrow/db"
)

const (
	assetCompletionTick       = 2 * time.Minute
	assetCompletionDelay      = 20 * time.Second
	assetCompletionBatch      = 100
	assetCompletionStaleAfter = 15 * time.Minute
	assetOfflineBackfillBatch = 2000
)

// assetCompletionObserver persists lane state transitions from the enrich
// engine, so both automatic and manual jobs leave a durable trace.
type assetCompletionObserver struct {
	store *db.CompletionStore
}

func (o assetCompletionObserver) CompletionStarted(kind string, assetID int64) {
	if o.store == nil {
		return
	}
	if err := o.store.MarkRunning(kind, assetID); err != nil {
		slog.Warn("[completion] mark running failed", "kind", kind, "asset", assetID, "err", err)
	}
}

func (o assetCompletionObserver) CompletionFinished(kind string, assetID int64, outcome string, err error) {
	if o.store == nil {
		return
	}
	switch {
	case err != nil:
		_ = o.store.MarkFailed(kind, assetID, err.Error())
	case outcome == "disabled":
		_ = o.store.MarkSkipped(kind, assetID, "disabled")
	case outcome == "empty":
		_ = o.store.MarkSkipped(kind, assetID, "no_records")
	default:
		_ = o.store.MarkDone(kind, assetID)
	}
}

// runAssetCompletion is the automatic backfill loop. It mirrors the screenshot
// collector: wait for startup to settle, then claim a bounded batch every tick.
// The manual Enrich button reuses the same lanes with force=true.
func (s *Server) runAssetCompletion(ctx context.Context) {
	auto := assetCompletionEnabled()
	if !auto {
		log.Printf("[completion] automatic asset completion disabled by SUNCROW_ASSET_AUTO_ENRICH")
	}
	timer := time.NewTimer(assetCompletionDelay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return
	case <-timer.C:
	}
	s.resolveAssetRelationships()
	s.materializeOfflineAssetCollections()
	if auto {
		s.collectAssetCompletion()
	}
	ticker := time.NewTicker(assetCompletionTick)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.resolveAssetRelationships()
			s.materializeOfflineAssetCollections()
			if auto {
				s.collectAssetCompletion()
			}
		}
	}
}

// materializeOfflineAssetCollections turns already stored scan observations
// and imported source rows into structured child tables without probing.
func (s *Server) materializeOfflineAssetCollections() {
	if s.m == nil || s.m.PG() == nil {
		return
	}
	scanCount, sourceCount, err := s.m.Assets().BackfillOfflineCollections(assetOfflineBackfillBatch)
	if err != nil {
		log.Printf("[completion] offline collection backfill: %v", err)
		return
	}
	if scanCount > 0 || sourceCount > 0 {
		log.Printf("[completion] materialized offline collections: observations=%d source_rows=%d", scanCount, sourceCount)
	}
}

// notifyAssetCompletion wakes the collector after scan ingestion. It never
// blocks the scan-node response and tolerates overlapping ticks via completionMu.
func (s *Server) notifyAssetCompletion() {
	go s.collectAssetCompletion()
}

func (s *Server) collectAssetCompletion() {
	if !s.completionMu.TryLock() {
		// Scan ingestion can notify several times in a burst. Let the running
		// pass finish instead of piling up goroutines on the mutex.
		return
	}
	defer s.completionMu.Unlock()
	if !assetCompletionEnabled() || s.m == nil || s.m.PG() == nil {
		return
	}
	store := s.m.PG().Completion()
	s.collectDNSCompletion(store)
	s.collectHTTPCompletion(store)
	s.collectIdentityCompletion(store)
	s.collectDiscoveryCompletion(store)
}

func (s *Server) resolveAssetRelationships() {
	if s.m == nil || s.m.PG() == nil {
		return
	}
	if resolved, err := s.m.Assets().ResolveAssetRelationships(assetCompletionBatch); err != nil {
		log.Printf("[completion] resolve relationships: %v", err)
	} else if resolved > 0 {
		log.Printf("[completion] resolved %d asset relationships", resolved)
	}
}

func (s *Server) collectDNSCompletion(store *db.CompletionStore) {
	candidates, err := store.ClaimDNS(assetCompletionBatch, 10*time.Minute)
	if err != nil {
		log.Printf("[completion] claim dns: %v", err)
		return
	}
	for _, item := range candidates {
		host := strings.TrimSpace(item.Domain)
		if host == "" {
			host = strings.TrimSpace(item.RootDomain)
		}
		if host == "" && item.URL != "" {
			host = completionURLHost(item.URL)
		}
		if host == "" {
			_ = store.MarkSkipped(db.CompletionKindDNS, item.AssetID, "no_domain")
			continue
		}
		if !s.m.Enrich().ResolveDomainForce(item.AssetID, host) {
			_ = store.MarkFailed(db.CompletionKindDNS, item.AssetID, "queue_full")
		}
	}
}

func (s *Server) collectHTTPCompletion(store *db.CompletionStore) {
	candidates, err := store.ClaimHTTP(assetCompletionBatch, 10*time.Minute)
	if err != nil {
		log.Printf("[completion] claim http: %v", err)
		return
	}
	probeCtx := make(map[string]context.Context)
	for _, item := range candidates {
		var task *Task
		for _, taskID := range item.TaskIDs {
			if found, ok := s.m.Task(strconv.FormatInt(taskID, 10)); ok {
				task = found
				break
			}
		}
		if task == nil {
			_ = store.MarkSkipped(db.CompletionKindHTTP, item.AssetID, "no_task")
			continue
		}
		ctx, ok := probeCtx[task.ID]
		if !ok {
			ctx = s.assetProbeContext(task)
			probeCtx[task.ID] = ctx
		}
		if !s.m.Enrich().ProbeSiteForce(ctx, item.AssetID, item.URL) {
			_ = store.MarkFailed(db.CompletionKindHTTP, item.AssetID, "queue_full")
		}
	}
}

func (s *Server) collectIdentityCompletion(store *db.CompletionStore) {
	candidates, err := store.ClaimIdentity(assetCompletionBatch, 10*time.Minute)
	if err != nil {
		log.Printf("[completion] claim identity: %v", err)
		return
	}
	for _, item := range candidates {
		value := completionIdentitySubject(item)
		if value == "" {
			_ = store.MarkSkipped(db.CompletionKindIdentity, item.AssetID, "no_subject")
			continue
		}
		if !s.m.Enrich().ResolveIdentityForce(item.AssetID, value) {
			_ = store.MarkFailed(db.CompletionKindIdentity, item.AssetID, "queue_full")
		}
	}
}

// completionIdentitySubject picks the attribution subject by asset type. Domain
// assets usually have a resolved ip too, but their identity lane is RDAP/WHOIS
// (the IP's ASN is attributed on the IP asset itself); taking the ip first would
// silently turn every domain lookup into a second ASN lookup.
func completionIdentitySubject(item db.CompletionCandidate) string {
	switch item.Type {
	case "ip":
		return strings.TrimSpace(item.IP)
	case "subdomain":
		if root := strings.TrimSpace(item.RootDomain); root != "" {
			return root
		}
		return strings.TrimSpace(item.Domain)
	case "root_domain":
		return strings.TrimSpace(item.Domain)
	default:
		if value := strings.TrimSpace(item.IP); value != "" {
			return value
		}
		return strings.TrimSpace(item.Domain)
	}
}

func (s *Server) collectDiscoveryCompletion(store *db.CompletionStore) {
	candidates, err := store.ClaimDiscovery(assetCompletionBatch, 10*time.Minute)
	if err != nil {
		log.Printf("[completion] claim discovery: %v", err)
		return
	}
	for _, item := range candidates {
		root := strings.TrimSpace(item.Domain)
		if root == "" {
			_ = store.MarkSkipped(db.CompletionKindDiscovery, item.AssetID, "no_domain")
			continue
		}
		if !s.m.Enrich().DiscoverRootForce(item.AssetID, root) {
			_ = store.MarkFailed(db.CompletionKindDiscovery, item.AssetID, "queue_full")
		}
	}
}

func assetCompletionEnabled() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("SUNCROW_ASSET_AUTO_ENRICH"))) {
	case "0", "false", "off", "no":
		return false
	default:
		return true
	}
}

// GET /api/assets/{id}/completion
func (s *Server) assetCompletionStatus(w http.ResponseWriter, r *http.Request) {
	as := s.assetStore()
	if as == nil {
		writeErr(w, http.StatusServiceUnavailable, "database unavailable")
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeErr(w, http.StatusBadRequest, "invalid asset id")
		return
	}
	assets, err := as.GetByIDs([]int64{id})
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if len(assets) == 0 {
		writeErr(w, http.StatusNotFound, "asset not found")
		return
	}
	states := map[int64]map[string]db.CompletionRow{}
	if s.m != nil && s.m.PG() != nil {
		states, err = s.m.PG().Completion().States([]int64{id})
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
	}
	screenshotOK := false
	if assets[0].ScreenshotArtifactID != nil && *assets[0].ScreenshotArtifactID > 0 {
		screenshotOK, err = s.m.PG().Scans().ScreenshotArtifactAvailable(id)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
	}
	hasHTTPDetail, err := as.HasAssetHTTPDetail(id)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	hasLiveTask := false
	if s.m != nil {
		for _, taskID := range assets[0].TaskIDs {
			if _, ok := s.m.Task(strconv.FormatInt(taskID, 10)); ok {
				hasLiveTask = true
				break
			}
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"completion": buildAssetCompletion(assets[0], states[id], screenshotOK, hasHTTPDetail, hasLiveTask),
	})
}

type completionLane struct {
	State         string     `json:"state"`
	Reason        string     `json:"reason,omitempty"`
	Attempts      int        `json:"attempts"`
	LastAttemptAt *time.Time `json:"last_attempt_at,omitempty"`
}

func buildAssetCompletion(asset *db.Asset, states map[string]db.CompletionRow, screenshotOK, hasHTTPDetail, hasLiveTask bool) map[string]completionLane {
	return map[string]completionLane{
		"dns":        dnsCompletionLane(asset, states[db.CompletionKindDNS]),
		"http":       httpCompletionLane(asset, states[db.CompletionKindHTTP], hasHTTPDetail, hasLiveTask),
		"identity":   identityCompletionLane(asset, states[db.CompletionKindIdentity]),
		"discovery":  discoveryCompletionLane(asset, states[db.CompletionKindDiscovery]),
		"screenshot": screenshotCompletionLane(asset, screenshotOK),
	}
}

func discoveryCompletionLane(asset *db.Asset, row db.CompletionRow) completionLane {
	if asset.Type != "root_domain" {
		return completionLane{State: db.CompletionSkipped, Reason: "root_domain_only"}
	}
	if row.State != "" {
		if completionRowStale(row) {
			return completionLane{State: db.CompletionPending}
		}
		return completionLane{State: row.State, Reason: row.LastError, Attempts: row.Attempts, LastAttemptAt: row.LastAttemptAt}
	}
	return completionLane{State: db.CompletionPending}
}

func dnsCompletionLane(asset *db.Asset, row db.CompletionRow) completionLane {
	switch asset.Type {
	case "root_domain", "subdomain":
		if len(asset.RecordValue) > 0 {
			return completionLane{State: db.CompletionDone}
		}
	case "service", "endpoint":
		if strings.TrimSpace(asset.IP) != "" {
			return completionLane{State: db.CompletionDone}
		}
	default:
		return completionLane{State: db.CompletionSkipped, Reason: "no_domain"}
	}
	if row.State != "" {
		if completionRowStale(row) {
			return completionLane{State: db.CompletionPending}
		}
		return completionLane{State: row.State, Reason: row.LastError, Attempts: row.Attempts, LastAttemptAt: row.LastAttemptAt}
	}
	return completionLane{State: db.CompletionPending}
}

func httpCompletionLane(asset *db.Asset, row db.CompletionRow, hasDetail, hasLiveTask bool) completionLane {
	if !isHTTPURL(asset.URL) {
		return completionLane{State: db.CompletionSkipped, Reason: "no_url"}
	}
	if asset.StatusCode != nil && hasDetail {
		return completionLane{State: db.CompletionDone}
	}
	if !hasLiveTask {
		return completionLane{State: db.CompletionSkipped, Reason: "no_task"}
	}
	if row.State != "" {
		if completionRowStale(row) {
			return completionLane{State: db.CompletionPending}
		}
		if row.State == db.CompletionDone && !hasDetail {
			return completionLane{State: db.CompletionPending, Reason: "details_missing"}
		}
		return completionLane{State: row.State, Reason: row.LastError, Attempts: row.Attempts, LastAttemptAt: row.LastAttemptAt}
	}
	if asset.ProbeAttempts >= 3 {
		return completionLane{State: db.CompletionPending, Reason: "probe_backoff"}
	}
	if asset.StatusCode != nil && !hasDetail {
		return completionLane{State: db.CompletionPending, Reason: "details_missing"}
	}
	return completionLane{State: db.CompletionPending, Reason: "awaiting_probe"}
}

func identityCompletionLane(asset *db.Asset, row db.CompletionRow) completionLane {
	if asset.Type != "ip" && asset.Type != "root_domain" && asset.Type != "subdomain" {
		return completionLane{State: db.CompletionSkipped, Reason: "no_subject"}
	}
	if row.State == db.CompletionDone {
		return completionLane{State: db.CompletionDone}
	}
	if row.State == "" {
		return completionLane{State: db.CompletionPending}
	}
	return completionLane{State: row.State, Reason: row.LastError, Attempts: row.Attempts, LastAttemptAt: row.LastAttemptAt}
}

// completionRowStale treats a queued/running row without a recent heartbeat as
// abandoned (for example the panel restarted mid-job). The collector re-claims
// it on the next tick; the drawer shows pending instead of a permanent spinner.
func completionRowStale(row db.CompletionRow) bool {
	if row.State != db.CompletionQueued && row.State != db.CompletionRunning {
		return false
	}
	return row.LastAttemptAt == nil || time.Since(*row.LastAttemptAt) > assetCompletionStaleAfter
}

func screenshotCompletionLane(asset *db.Asset, artifactAvailable bool) completionLane {
	if asset.Type != "service" || strings.TrimSpace(asset.URL) == "" {
		return completionLane{State: db.CompletionSkipped, Reason: "no_url"}
	}
	if asset.ScreenshotArtifactID != nil && *asset.ScreenshotArtifactID > 0 && artifactAvailable {
		return completionLane{State: db.CompletionDone}
	}
	if asset.ScreenshotArtifactID != nil && *asset.ScreenshotArtifactID > 0 {
		return completionLane{State: db.CompletionPending, Reason: "screenshot_unavailable"}
	}
	if asset.StatusCode != nil && *asset.StatusCode == 204 {
		return completionLane{State: db.CompletionSkipped, Reason: "no_content"}
	}
	if reason := strings.TrimSpace(asset.ScreenshotSkipReason); reason != "" {
		return completionLane{State: db.CompletionSkipped, Reason: reason}
	}
	if asset.StatusCode != nil && (*asset.StatusCode < 200 || *asset.StatusCode > 299) && asset.ScreenshotAttempts >= 3 {
		return completionLane{State: db.CompletionSkipped, Reason: "no_renderable_page"}
	}
	return completionLane{State: db.CompletionPending, Reason: "awaiting_capture"}
}

func isHTTPURL(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Hostname() != ""
}

func completionURLHost(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return ""
	}
	return u.Hostname()
}
