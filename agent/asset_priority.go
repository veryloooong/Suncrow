package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	actool "github.com/Autumn-27/norma/tool"
	"github.com/LCUstiEcho/suncrow/db"
)

type priorityEntryCandidate struct {
	AssetID              int64            `json:"asset_id"`
	ScoreID              *int64           `json:"score_id,omitempty"`
	EntryKind            string           `json:"entry_kind"`
	EntryKey             string           `json:"entry_key"`
	EligibilityStatus    string           `json:"eligibility_status"`
	TaskFit              string           `json:"task_fit"`
	CoverageState        string           `json:"coverage_state"`
	NextAction           string           `json:"next_action"`
	Label                string           `json:"label"`
	PriorityScore        *float64         `json:"priority_score"`
	PriorityBand         string           `json:"priority_band"`
	Confidence           *float64         `json:"confidence"`
	ConfidenceNote       string           `json:"confidence_note"`
	ScoreStatus          string           `json:"score_status"`
	ProfileCompleteness  int              `json:"profile_completeness"`
	ProfileStatus        string           `json:"profile_status"`
	MissingProfile       []string         `json:"missing_profile_fields"`
	ScoreComponents      map[string]any   `json:"score_components"`
	EvidenceFindingIDs   []int64          `json:"evidence_finding_ids,omitempty"`
	EvidenceFindings     []map[string]any `json:"evidence_findings,omitempty"`
	EvidenceCandidateIDs []int64          `json:"evidence_scan_candidate_ids,omitempty"`
	EvidenceCandidates   []map[string]any `json:"evidence_scan_candidates,omitempty"`
	EvidenceRiskSignals  []map[string]any `json:"evidence_risk_intel,omitempty"`
	NeedsFindingReview   bool             `json:"needs_finding_review"`
	NeedsRefresh         bool             `json:"needs_refresh"`
	NeedsRotation        bool             `json:"needs_rotation"`
	SelectionReason      string           `json:"selection_reason"`
	RecommendedActions   []map[string]any `json:"recommended_actions"`
	EvidenceObservedAt   *time.Time       `json:"-"`
}

// RecomputePriorityEntries exposes the deterministic, non-network scoring
// pass to the task-scoped operator API. All candidate data still comes from
// the current approved task scope enforced by the DB query.
func RecomputePriorityEntries(ctx context.Context, assetStore *db.AssetStore, taskID int64) (json.RawMessage, error) {
	if assetStore == nil || taskID <= 0 {
		return nil, fmt.Errorf("asset store and task context are required")
	}
	tool := (&ToolSet{as: assetStore, taskID: taskID}).listPriorityEntries()
	result, err := tool.Call(ctx, json.RawMessage(`{"limit":20}`), nil)
	if err != nil {
		return nil, err
	}
	if result.IsError {
		if len(result.Content) > 0 {
			return nil, fmt.Errorf("%s", result.Content[0].Text)
		}
		return nil, fmt.Errorf("priority recomputation failed")
	}
	if len(result.Content) == 0 || result.Content[0].Text == "" {
		return nil, fmt.Errorf("priority recomputation returned no result")
	}
	return json.RawMessage(result.Content[0].Text), nil
}

// GlobalAssetPriorityRefreshResult summarizes a task-independent recompute
// over the selected company inventory.
type GlobalAssetPriorityRefreshResult struct {
	ModelVersion string    `json:"model_version"`
	AssetCount   int       `json:"asset_count"`
	EntryCount   int       `json:"entry_count"`
	UpdatedAt    time.Time `json:"updated_at"`
}

var ErrAssetPriorityNotFound = errors.New("asset priority not found")

// RecomputeGlobalAssetPriorities refreshes the persisted entry-priority field
// for external assets in the selected company inventory. It reads only stored
// evidence and never requires or mutates a task.
func RecomputeGlobalAssetPriorities(
	ctx context.Context,
	assetStore *db.AssetStore,
	companyID *int64,
	unassigned bool,
) (*GlobalAssetPriorityRefreshResult, error) {
	if assetStore == nil {
		return nil, fmt.Errorf("asset store is required")
	}
	const pageSize = 200
	result := &GlobalAssetPriorityRefreshResult{ModelVersion: "asset-priority-v2-preview"}
	for offset := 0; ; offset += pageSize {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		page, total, err := assetStore.ListGlobalAssetPriorityInventory(companyID, unassigned, pageSize, offset)
		if err != nil {
			return nil, fmt.Errorf("load priority inventory: %w", err)
		}
		if len(page) == 0 {
			break
		}
		ids := make([]int64, 0, len(page))
		labels := make(map[int64]string, len(page))
		for _, item := range page {
			ids = append(ids, item.ID)
			labels[item.ID] = item.Label
		}
		assets, err := assetStore.GetByIDs(ids)
		if err != nil {
			return nil, fmt.Errorf("load inventory asset details: %w", err)
		}
		candidates, err := evaluatePriorityAssets(ctx, assetStore, assets, labels, priorityEvaluationOptions{})
		if err != nil {
			return nil, err
		}
		result.AssetCount += len(assets)
		result.EntryCount += len(candidates)
		if offset+len(page) >= total {
			break
		}
	}
	result.UpdatedAt = time.Now().UTC()
	return result, nil
}

// RecomputeGlobalAssetPriorityByID refreshes the task-independent priority
// field for a single external asset. It reads stored evidence only.
func RecomputeGlobalAssetPriorityByID(
	ctx context.Context,
	assetStore *db.AssetStore,
	assetID int64,
) (*GlobalAssetPriorityRefreshResult, error) {
	if assetStore == nil {
		return nil, fmt.Errorf("asset store is required")
	}
	if assetID <= 0 {
		return nil, ErrAssetPriorityNotFound
	}
	item, err := assetStore.GetGlobalAssetPriorityInventoryAsset(assetID)
	if err != nil {
		return nil, fmt.Errorf("load priority inventory asset: %w", err)
	}
	if item == nil {
		return nil, ErrAssetPriorityNotFound
	}
	assets, err := assetStore.GetByIDs([]int64{assetID})
	if err != nil {
		return nil, fmt.Errorf("load asset details: %w", err)
	}
	if len(assets) == 0 {
		return nil, ErrAssetPriorityNotFound
	}
	labels := map[int64]string{item.ID: item.Label}
	candidates, err := evaluatePriorityAssets(ctx, assetStore, assets, labels, priorityEvaluationOptions{})
	if err != nil {
		return nil, err
	}
	return &GlobalAssetPriorityRefreshResult{
		ModelVersion: "asset-priority-v2-preview",
		AssetCount:   len(assets),
		EntryCount:   len(candidates),
		UpdatedAt:    time.Now().UTC(),
	}, nil
}

type priorityEvaluationOptions struct {
	taskScoped      bool
	refreshByAsset  map[int64]bool
	rotationByAsset map[int64]bool
}

// evaluatePriorityAssets is the shared scoring path for the task-independent
// asset field and the task-scoped Planner queue. Task-specific eligibility,
// coverage and ranking are applied only when taskScoped is true.
func evaluatePriorityAssets(
	ctx context.Context,
	assetStore *db.AssetStore,
	assets []*db.Asset,
	labels map[int64]string,
	options priorityEvaluationOptions,
) ([]priorityEntryCandidate, error) {
	if len(assets) == 0 {
		return []priorityEntryCandidate{}, nil
	}
	ids := make([]int64, 0, len(assets))
	for _, asset := range assets {
		if asset != nil && asset.ID > 0 {
			ids = append(ids, asset.ID)
		}
	}
	if len(ids) == 0 {
		return []priorityEntryCandidate{}, nil
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	findingRows, err := assetStore.AssetPriorityFindings(ids)
	if err != nil {
		return nil, fmt.Errorf("load finding evidence: %w", err)
	}
	findingsByAsset := make(map[int64][]db.AssetPriorityFinding)
	for _, finding := range findingRows {
		findingsByAsset[finding.AssetID] = append(findingsByAsset[finding.AssetID], finding)
	}
	candidateRows, err := assetStore.AssetPriorityScanCandidates(ids)
	if err != nil {
		return nil, fmt.Errorf("load scanner candidate evidence: %w", err)
	}
	candidatesByAsset := make(map[int64][]db.AssetPriorityScanCandidate)
	for _, candidate := range candidateRows {
		candidatesByAsset[candidate.AssetID] = append(candidatesByAsset[candidate.AssetID], candidate)
	}
	httpByAsset, err := assetStore.AssetPriorityHTTPDetails(ids)
	if err != nil {
		return nil, fmt.Errorf("load HTTP observations: %w", err)
	}
	servicesByAsset, err := assetStore.AssetPriorityServices(ids)
	if err != nil {
		return nil, fmt.Errorf("load network service observations: %w", err)
	}
	riskRows, err := assetStore.AssetPriorityRiskSignals(ids)
	if err != nil {
		return nil, fmt.Errorf("load matched risk intelligence: %w", err)
	}
	riskByAsset := make(map[int64][]db.AssetPriorityRiskSignal)
	for _, signal := range riskRows {
		riskByAsset[signal.AssetID] = append(riskByAsset[signal.AssetID], signal)
	}
	businessImpactByEntry, err := assetStore.AssetPriorityBusinessImpacts(ids)
	if err != nil {
		return nil, fmt.Errorf("load operator business-impact labels: %w", err)
	}
	candidates := make([]priorityEntryCandidate, 0, len(assets))
	for _, asset := range assets {
		if asset == nil {
			continue
		}
		assetFindings := findingsByAsset[asset.ID]
		assetScanCandidates := candidatesByAsset[asset.ID]
		httpDetail, hasHTTPDetail := httpByAsset[asset.ID]
		assetServices := servicesByAsset[asset.ID]
		assetSnapshot := *asset
		// The legacy assets row does not retain per-field observation times.
		// Only a current structured HTTP observation may contribute status.
		assetSnapshot.StatusCode = nil
		if hasHTTPDetail && httpDetail.StatusCode != nil && priorityEvidenceIsCurrent(httpDetail.ObservedAt) {
			assetSnapshot.StatusCode = httpDetail.StatusCode
			if strings.TrimSpace(assetSnapshot.WebServer) == "" {
				assetSnapshot.WebServer = httpDetail.Server
			}
		}
		observedProducts := observedAssetPriorityProducts(asset)
		if hasHTTPDetail && priorityEvidenceIsCurrent(httpDetail.ObservedAt) {
			observedProducts = append(observedProducts, observedHTTPPriorityProducts(httpDetail)...)
		}
		for _, service := range assetServices {
			if priorityEvidenceIsCurrent(service.LastSeen) {
				observedProducts = append(observedProducts, observedServicePriorityProducts(service)...)
			}
		}
		assetRiskSignals := currentPriorityRiskSignals(riskByAsset[asset.ID])
		candidate := scorePriorityEntry(&assetSnapshot, labels[asset.ID], assetFindings, assetScanCandidates, assetRiskSignals, observedProducts)
		exposure := assetPriorityExposure(httpDetail, hasHTTPDetail, assetServices)
		applyPriorityObservedExposure(&candidate, exposure)
		candidate.NeedsRefresh = options.refreshByAsset[asset.ID]
		candidate.NeedsRotation = options.rotationByAsset[asset.ID] && !candidate.NeedsFindingReview && !candidate.NeedsRefresh
		candidate.EntryKind = "asset"
		candidate.EntryKey = "self"
		candidate.EvidenceObservedAt = latestPriorityEvidence(assetFindings, assetScanCandidates)
		if exposure.Applicable {
			candidate.EvidenceObservedAt = latestPriorityTime(candidate.EvidenceObservedAt, exposure.ObservedAt)
		}
		for _, signal := range assetRiskSignals {
			candidate.EvidenceObservedAt = latestPriorityTime(candidate.EvidenceObservedAt, signal.UpdatedAt)
		}
		applyPriorityBusinessImpact(&candidate, businessImpactByEntry)
		setAssetPrioritySelectionReason(&candidate, exposure)
		candidates = append(candidates, candidate)
		if hasHTTPDetail {
			httpCandidate := scorePriorityHTTPEntry(asset, httpDetail, matchingHTTPScanCandidates(httpDetail, assetScanCandidates))
			httpCandidate.NeedsRefresh = options.refreshByAsset[asset.ID]
			httpCandidate.NeedsRotation = options.rotationByAsset[asset.ID] && !httpCandidate.NeedsRefresh
			applyPriorityBusinessImpact(&httpCandidate, businessImpactByEntry)
			candidates = append(candidates, httpCandidate)
		}
		for _, service := range assetServices {
			if strings.TrimSpace(service.IP) == "" && strings.TrimSpace(asset.IP) == "" && strings.TrimSpace(asset.Domain) == "" {
				continue
			}
			serviceCandidate := scorePriorityServiceEntry(asset, service, matchingServiceScanCandidates(service, asset, assetScanCandidates), matchingServiceRiskSignals(service, riskByAsset[asset.ID]))
			serviceCandidate.NeedsRefresh = options.refreshByAsset[asset.ID]
			serviceCandidate.NeedsRotation = options.rotationByAsset[asset.ID] && !serviceCandidate.NeedsRefresh
			applyPriorityBusinessImpact(&serviceCandidate, businessImpactByEntry)
			candidates = append(candidates, serviceCandidate)
		}
	}
	for i := range candidates {
		candidate := &candidates[i]
		if options.taskScoped {
			candidate.EligibilityStatus = "eligible"
			candidate.TaskFit = "in_scope"
			switch {
			case candidate.NeedsFindingReview:
				candidate.CoverageState = "finding_review"
			case candidate.NeedsRefresh:
				candidate.CoverageState = "refresh_candidate"
			case candidate.NeedsRotation:
				candidate.CoverageState = "rotation_candidate"
			default:
				candidate.CoverageState = "uncovered_candidate"
			}
		} else {
			candidate.CoverageState = "inventory"
		}
		if options.taskScoped {
			candidate.RecommendedActions = priorityRecommendedActions(candidate)
			if len(candidate.RecommendedActions) > 0 {
				candidate.NextAction, _ = candidate.RecommendedActions[0]["action_id"].(string)
			}
		}
		profileCompleteness := float64(candidate.ProfileCompleteness)
		missingData := append([]string{}, candidate.MissingProfile...)
		if !priorityComponentApplicable(candidate.ScoreComponents, "impact") {
			missingData = append(missingData, "business_impact")
		}
		missingData = append(missingData, "evidence_freshness", "source_independence")
		scoreID, err := assetStore.UpsertAssetEntryScore(db.AssetEntryScoreInput{
			AssetID: candidate.AssetID, EntryKind: candidate.EntryKind, EntryKey: candidate.EntryKey,
			PriorityScore: candidate.PriorityScore, PriorityBand: candidate.PriorityBand,
			Confidence: candidate.Confidence, ProfileCompleteness: &profileCompleteness,
			ProfileStatus: candidate.ProfileStatus, ScoreStatus: candidate.ScoreStatus,
			Components: candidate.ScoreComponents,
			Reasons: []map[string]any{{
				"selection_reason":        candidate.SelectionReason,
				"finding_evidence":        candidate.EvidenceFindings,
				"scan_candidate_evidence": candidate.EvidenceCandidates,
				"risk_intel_evidence":     candidate.EvidenceRiskSignals,
			}},
			MissingData: missingData, ModelVersion: "asset-priority-v2-preview",
			ProfileModelVersion: "asset-profile-v1-preview", EvidenceUpdatedAt: candidate.EvidenceObservedAt,
		})
		if err != nil {
			return nil, fmt.Errorf("store priority score: %w", err)
		}
		candidate.ScoreID = &scoreID
	}
	sort.Slice(candidates, func(i, j int) bool {
		if options.taskScoped {
			coverageRank := func(candidate priorityEntryCandidate) int {
				switch candidate.CoverageState {
				case "finding_review":
					return 0
				case "uncovered_candidate":
					return 1
				case "refresh_candidate":
					return 2
				case "rotation_candidate":
					return 3
				default:
					return 4
				}
			}
			if coverageRank(candidates[i]) != coverageRank(candidates[j]) {
				return coverageRank(candidates[i]) < coverageRank(candidates[j])
			}
		}
		if candidates[i].PriorityScore != nil && candidates[j].PriorityScore != nil && *candidates[i].PriorityScore != *candidates[j].PriorityScore {
			return *candidates[i].PriorityScore > *candidates[j].PriorityScore
		}
		if (candidates[i].PriorityScore != nil) != (candidates[j].PriorityScore != nil) {
			return candidates[i].PriorityScore != nil
		}
		if candidates[i].ProfileCompleteness != candidates[j].ProfileCompleteness {
			return candidates[i].ProfileCompleteness < candidates[j].ProfileCompleteness
		}
		if candidates[i].Label != candidates[j].Label {
			return candidates[i].Label < candidates[j].Label
		}
		if candidates[i].AssetID != candidates[j].AssetID {
			return candidates[i].AssetID < candidates[j].AssetID
		}
		if candidates[i].EntryKind != candidates[j].EntryKind {
			return candidates[i].EntryKind < candidates[j].EntryKind
		}
		return candidates[i].EntryKey < candidates[j].EntryKey
	})
	return candidates, nil
}

// listPriorityEntries provides a deterministic first-pass Planner queue from
// assets that the current task has not covered. Scope membership is resolved
// by the existing task-scope query before any asset details are loaded.
func (t *ToolSet) listPriorityEntries() actool.CoreTool {
	return readTool(
		"list_priority_entries",
		"Return a small, deterministic queue of uncovered assets and active confirmed-finding review targets in this task's operator-approved test scope. Recalculates and stores a derived score snapshot; it does not initiate network activity. Reports priority_band=insufficient_data when evidence coverage is insufficient. Execution tools still recheck scope.",
		obj(map[string]any{"limit": intp("Maximum candidates, default 10, max 20.")}),
		func(ctx context.Context, in json.RawMessage) (actool.Result, error) {
			if t.as == nil {
				return actool.Errorf("list_priority_entries is not enabled: AssetStore is not initialized"), nil
			}
			if t.taskID <= 0 {
				return actool.Errorf("list_priority_entries requires the current task context"), nil
			}
			var args struct {
				Limit int `json:"limit"`
			}
			_ = json.Unmarshal(in, &args)
			limit := clampToolLimit(args.Limit, 10)
			if limit > 20 {
				limit = 20
			}

			// Walk the entire task-scoped candidate set before ranking. Taking a
			// fixed multiplier here can silently omit the true Top-N when a later
			// page contains stronger evidence.
			const pageSize = 200
			backlog := make([]db.CoverageAsset, 0)
			total := 0
			for offset := 0; ; offset += pageSize {
				page, count, err := t.as.ListAssetPriorityCandidates(t.taskID, pageSize, offset)
				if err != nil {
					return actool.Errorf("load task-scope candidates: " + err.Error()), nil
				}
				total = count
				backlog = append(backlog, page...)
				if len(page) == 0 || len(backlog) >= total {
					break
				}
			}
			ids := make([]int64, 0, len(backlog))
			labels := make(map[int64]string, len(backlog))
			refreshByAsset := make(map[int64]bool, len(backlog))
			rotationByAsset := make(map[int64]bool, len(backlog))
			for _, item := range backlog {
				ids = append(ids, item.ID)
				labels[item.ID] = item.Label
				refreshByAsset[item.ID] = item.NeedsRefresh
				rotationByAsset[item.ID] = item.NeedsRotation
			}
			var assets []*db.Asset
			if len(ids) > 0 {
				scopedAssets, err := t.as.GetByIDsInScope(t.taskID, ids)
				if err != nil {
					return actool.Errorf("load scoped asset details: " + err.Error()), nil
				}
				assets = scopedAssets
			}
			candidates, err := evaluatePriorityAssets(ctx, t.as, assets, labels, priorityEvaluationOptions{
				taskScoped:      true,
				refreshByAsset:  refreshByAsset,
				rotationByAsset: rotationByAsset,
			})
			if err != nil {
				return actool.Errorf(err.Error()), nil
			}
			evaluatedEntryCount := len(candidates)
			if len(candidates) > limit {
				candidates = candidates[:limit]
			}
			return jsonResult(map[string]any{
				"model_version":              "asset-priority-v2-preview",
				"candidates":                 candidates,
				"candidate_count_in_backlog": total,
				"evaluated_asset_count":      len(backlog),
				"evaluated_entry_count":      evaluatedEntryCount,
				"returned_count":             len(candidates),
				"truncated":                  evaluatedEntryCount > len(candidates),
				"evaluation_truncated":       false,
				"ordering":                   "active confirmed finding review first, then numeric score, then profile gaps; stable label, asset id, entry kind, and entry key break ties",
				"limitations":                []string{"Business impact remains unknown until an operator labels the entry. A numeric score is emitted only when applicable evidence weights meet the 60% coverage threshold.", "Freshness is enforced for structured HTTP/service observations and exact-linked scan candidates. Legacy asset profile fields lack per-field observation times. Covered-asset rotation is a fixed 5% monthly hash sample without parent diversity caps; action-attempt history and calibration are pending."},
			})
		},
	)
}

// getPriorityExplanation retrieves a persisted explanation only if the score's
// asset still belongs to the current task's approved scope.
func (t *ToolSet) getPriorityExplanation() actool.CoreTool {
	return readTool(
		"get_priority_explanation",
		"Return the stored score components, evidence references, profile gaps, and model timestamps for a score from list_priority_entries. The current task's approved scope is rechecked; this tool does not initiate network activity.",
		obj(map[string]any{"score_id": intp("Score ID returned by list_priority_entries.")}),
		func(_ context.Context, in json.RawMessage) (actool.Result, error) {
			if t.as == nil || t.taskID <= 0 {
				return actool.Errorf("get_priority_explanation requires an initialized asset store and current task context"), nil
			}
			var args struct {
				ScoreID int64 `json:"score_id"`
			}
			if err := json.Unmarshal(in, &args); err != nil || args.ScoreID <= 0 {
				return actool.Errorf("score_id must be a positive integer"), nil
			}
			explanation, err := t.as.GetAssetPriorityExplanation(t.taskID, args.ScoreID)
			if err != nil {
				return actool.Errorf("load priority explanation: " + err.Error()), nil
			}
			if explanation == nil {
				return actool.Errorf("priority score not found in the current task scope"), nil
			}
			return jsonResult(explanation)
		},
	)
}

// recordPriorityDecision preserves the Planner's choice against the current
// score snapshot. It records audit data only and never starts an action.
func (t *ToolSet) recordPriorityDecision() actool.CoreTool {
	return writeTool(
		"record_priority_decision",
		"Append an audit record for a task-scoped priority candidate decision. Record selected for the chosen candidate, skipped for a candidate deliberately deferred, or outside_queue for a justified target not returned by list_priority_entries. This records the score snapshot and rationale only; it does not authorize or execute work.",
		obj(map[string]any{
			"score_id":  intp("Score ID from list_priority_entries or get_priority_explanation."),
			"decision":  str("selected | skipped | outside_queue"),
			"reason":    str("Concrete goal, evidence, coverage, or budget reason (1–2000 characters)."),
			"action_id": str("Optional recommended action identifier."),
		}),
		func(_ context.Context, in json.RawMessage) (actool.Result, error) {
			if t.as == nil || t.taskID <= 0 {
				return actool.Errorf("record_priority_decision requires an initialized asset store and current task context"), nil
			}
			var args struct {
				ScoreID  int64  `json:"score_id"`
				Decision string `json:"decision"`
				Reason   string `json:"reason"`
				ActionID string `json:"action_id"`
			}
			if err := json.Unmarshal(in, &args); err != nil {
				return actool.Errorf("invalid decision input: " + err.Error()), nil
			}
			if err := t.as.RecordAssetPriorityDecision(t.taskID, args.ScoreID, args.Decision, args.Reason, args.ActionID); err != nil {
				return actool.Errorf("record priority decision: " + err.Error()), nil
			}
			return jsonResult(map[string]any{"recorded": true, "score_id": args.ScoreID, "decision": strings.TrimSpace(strings.ToLower(args.Decision))})
		},
	)
}

func scorePriorityEntry(
	asset *db.Asset,
	label string,
	findings []db.AssetPriorityFinding,
	scanCandidates []db.AssetPriorityScanCandidate,
	riskSignals []db.AssetPriorityRiskSignal,
	observedProducts []priorityObservedProduct,
) priorityEntryCandidate {
	if strings.Contains(label, "://") {
		if safeLabel := normalizePriorityURL(label); safeLabel != "" {
			label = safeLabel
		}
	}
	fields, weights := assetProfileFields(asset)
	total, present := 0, 0
	missing := make([]string, 0)
	for field, weight := range weights {
		total += weight
		if fields[field] {
			present += weight
		} else {
			missing = append(missing, field)
		}
	}
	sort.Strings(missing)
	completeness := 0
	if total > 0 {
		completeness = present * 100 / total
	}
	kind, key := "asset", "self"
	if asset.URL != "" || asset.ServiceType == "http" || asset.Type == "endpoint" {
		kind = "web_endpoint"
		key = normalizePriorityURL(asset.URL)
		if key == "" {
			key = strings.TrimSpace(asset.Domain)
		}
	}
	if label == "" {
		label = normalizePriorityURL(asset.URL)
	}
	if label == "" {
		label = asset.Domain
	}
	if label == "" {
		label = asset.IP
	}
	weaknessRating := 0
	weaknessKnown := len(findings) > 0 || len(scanCandidates) > 0
	needsReview := false
	findingIDs := make([]int64, 0, len(findings))
	for _, finding := range findings {
		findingIDs = append(findingIDs, finding.FindingID)
		verified := finding.Status == "confirmed" || finding.VerificationStatus == "verified" || finding.POELevel >= 3
		rating := severityRating(finding.Severity)
		if !verified && rating > 3 {
			rating = 3
		}
		if rating > weaknessRating {
			weaknessRating = rating
		}
		if verified && finding.Status != "resolved" && finding.Status != "fixed" {
			needsReview = true
		}
	}
	scanCandidateIDs := make([]int64, 0, len(scanCandidates))
	for _, candidate := range scanCandidates {
		scanCandidateIDs = append(scanCandidateIDs, candidate.CandidateID)
		rating := severityRating(candidate.Severity)
		if candidate.State != "confirmed" && rating > 3 {
			rating = 3
		} else if rating > 4 {
			rating = 4
		}
		if rating > weaknessRating {
			weaknessRating = rating
		}
	}
	evidenceCandidates := make([]map[string]any, 0, len(scanCandidates))
	for _, candidate := range scanCandidates {
		evidenceCandidates = append(evidenceCandidates, map[string]any{
			"candidate_id": candidate.CandidateID,
			"severity":     candidate.Severity,
			"state":        candidate.State,
			"category":     candidate.Category,
			"created_at":   candidate.CreatedAt,
		})
	}
	riskEvidence := make([]map[string]any, 0)
	for _, signal := range riskSignals {
		if !priorityEvidenceIsCurrent(signal.UpdatedAt) {
			continue
		}
		match, ok := evaluatePriorityRiskSignal(signal, observedProducts)
		if !ok {
			continue
		}
		weaknessKnown = true
		if match.Rating > weaknessRating {
			weaknessRating = match.Rating
		}
		riskEvidence = append(riskEvidence, priorityRiskEvidence(signal, match))
	}
	evidenceFindings := make([]map[string]any, 0, len(findings))
	for _, finding := range findings {
		evidenceFindings = append(evidenceFindings, map[string]any{
			"finding_id":          finding.FindingID,
			"severity":            finding.Severity,
			"status":              finding.Status,
			"verification_status": finding.VerificationStatus,
			"poe_level":           finding.POELevel,
		})
	}
	var weaknessRatingValue any
	if weaknessKnown {
		weaknessRatingValue = weaknessRating
	}
	var exposureRatingValue any
	if asset.StatusCode != nil {
		exposureRatingValue = 2
	}
	weaknessComponent := map[string]any{
		"weight": 50, "rating": weaknessRatingValue, "applicable": weaknessKnown,
		"evidence_finding_ids": findingIDs, "evidence_scan_candidate_ids": scanCandidateIDs,
	}
	if len(riskEvidence) > 0 {
		weaknessComponent["evidence_risk_cves"] = riskEvidence
	}
	components := map[string]any{
		"weakness": weaknessComponent,
		"exposure": map[string]any{"weight": 30, "rating": exposureRatingValue, "applicable": asset.StatusCode != nil, "reason": "recentness is not yet evaluated"},
		"impact":   map[string]any{"weight": 20, "rating": nil, "applicable": false, "reason": "business criticality evidence is not joined"},
	}
	candidate := priorityEntryCandidate{
		AssetID: asset.ID, EntryKind: kind, EntryKey: key, Label: label,
		Confidence:          nil,
		ConfidenceNote:      "Confidence is withheld until evidence freshness and source independence are evaluated.",
		ScoreStatus:         "current",
		ProfileCompleteness: completeness, ProfileStatus: "incomplete", MissingProfile: missing, ScoreComponents: components,
		EvidenceFindings:   evidenceFindings,
		EvidenceFindingIDs: findingIDs, EvidenceCandidateIDs: scanCandidateIDs,
		EvidenceCandidates:  evidenceCandidates,
		EvidenceRiskSignals: riskEvidence,
		NeedsFindingReview:  needsReview,
	}
	recalculatePriorityCandidate(&candidate)
	reason := "Technical profile has missing fields; gather low-impact fingerprints before targeted validation."
	if needsReview {
		reason = "An active confirmed or verified finding is linked to this asset; review its evidence before repeating discovery scans."
	} else if candidate.PriorityScore != nil && len(riskEvidence) > 0 {
		reason = "Current exposure and concrete matched threat intelligence support a preliminary priority score. External CVE intelligence is not proof of exploitability."
	} else if candidate.PriorityScore != nil {
		reason = "Current weakness evidence and exposure support a preliminary priority score."
	}
	if len(missing) == 0 {
		if !needsReview && candidate.PriorityScore == nil {
			reason = "Profile fields are populated, but risk evidence coverage is insufficient for a numeric priority score."
		}
	}
	candidate.SelectionReason = reason
	return candidate
}

const priorityEvidenceFreshnessWindow = 30 * 24 * time.Hour

func scorePriorityHTTPEntry(asset *db.Asset, observation db.AssetHTTPDetail, scanCandidates []db.AssetPriorityScanCandidate) priorityEntryCandidate {
	observed := *asset
	observed.URL = observation.URL
	if observed.URL == "" {
		observed.URL = observation.FinalURL
	}
	observed.ServiceType = "http"
	observed.StatusCode = observation.StatusCode
	observed.WebServer = observation.Server
	observed.TLS, _ = json.Marshal(observation.TLS)
	label := normalizePriorityURL(observed.URL)
	if label == "" {
		label = asset.Domain
	}
	if !priorityEvidenceIsCurrent(observation.ObservedAt) {
		observed.StatusCode = nil
	}
	candidate := scorePriorityEntry(&observed, label, nil, scanCandidates, nil, nil)
	candidate.ProfileCompleteness, candidate.MissingProfile = priorityProfileCompleteness(map[string]bool{
		"host_or_url": label != "", "http_status": observation.StatusCode != nil,
		"page_title": false, "web_technology": false, "service_product": false,
		"service_version": false, "tls_fingerprint": len(observation.TLS) > 0,
		"web_server": observation.Server != "",
	}, map[string]int{
		"host_or_url": 10, "http_status": 15, "page_title": 10,
		"web_technology": 20, "service_product": 15, "service_version": 15,
		"tls_fingerprint": 10, "web_server": 5,
	})
	candidate.EntryKind = "web_endpoint"
	if candidate.EntryKey == "" {
		candidate.EntryKey = label
	}
	candidate.Label = label
	candidate.EvidenceObservedAt = &observation.ObservedAt
	httpCurrent := priorityEvidenceIsCurrent(observation.ObservedAt)
	if !httpCurrent {
		candidate.ProfileStatus = "stale"
		candidate.MissingProfile = append(candidate.MissingProfile, "http_observation_stale")
	} else if observation.StatusCode == nil {
		candidate.MissingProfile = append(candidate.MissingProfile, "http_status")
	}
	setPriorityExposure(candidate.ScoreComponents, 2, observation.StatusCode != nil && httpCurrent,
		"direct HTTP observation; freshness window 30 days", observation.ObservedAt)
	if httpCurrent && candidate.ProfileCompleteness == 100 {
		candidate.ProfileStatus = "current"
	} else if httpCurrent {
		candidate.ProfileStatus = "incomplete"
	}
	if len(scanCandidates) == 0 {
		candidate.ScoreComponents["weakness"] = map[string]any{"weight": 50, "rating": nil, "applicable": false, "reason": "no current weakness evidence is precisely linked to this endpoint"}
		recalculatePriorityCandidate(&candidate)
		candidate.SelectionReason = "A web endpoint has a direct HTTP observation; no current weakness candidate is precisely linked to its URL."
	} else if candidate.PriorityScore != nil {
		candidate.SelectionReason = "A current direct HTTP observation and URL-matched scanner candidate support this preliminary priority score."
		setPriorityConfidence(&candidate, scanCandidates, observation.ObservedAt)
	}
	return candidate
}

func scorePriorityServiceEntry(asset *db.Asset, service db.AssetServiceDetail, scanCandidates []db.AssetPriorityScanCandidate, riskSignals []db.AssetPriorityRiskSignal) priorityEntryCandidate {
	observed := *asset
	observed.Type = "ip"
	observed.URL = ""
	observed.ServiceType = ""
	host := service.IP
	if host == "" {
		host = asset.IP
	}
	if host == "" {
		host = asset.Domain
	}
	observed.IP = host
	port := service.Port
	observed.Port = &port
	observed.OpenPorts = nil
	observed.ServiceName = service.ServiceName
	observed.ServiceProduct = service.Product
	observed.ServiceVersion = service.Version
	observed.ServiceCPE = service.CPE
	observed.StatusCode = nil
	label := net.JoinHostPort(host, strconv.Itoa(service.Port)) + "/" + strings.ToLower(strings.TrimSpace(service.Protocol))
	candidate := scorePriorityEntry(&observed, label, nil, scanCandidates, nil, nil)
	candidate.ProfileCompleteness, candidate.MissingProfile = priorityProfileCompleteness(map[string]bool{
		"host_or_ip": host != "", "open_ports": service.Port > 0,
		"service_product": service.Product != "" || service.ServiceName != "",
		"service_version": service.Version != "", "service_cpe": len(service.CPE) > 0,
	}, map[string]int{
		"host_or_ip": 15, "open_ports": 20, "service_product": 20,
		"service_version": 25, "service_cpe": 20,
	})
	candidate.EntryKind = "network_service"
	candidate.EntryKey = label
	candidate.Label = label
	candidate.EvidenceObservedAt = &service.LastSeen
	serviceCurrent := priorityEvidenceIsCurrent(service.LastSeen)
	open := strings.EqualFold(strings.TrimSpace(service.State), "open")
	rating := 0
	if open {
		rating = 3
	}
	setPriorityExposure(candidate.ScoreComponents, rating, serviceCurrent,
		"port-level service observation; freshness window 30 days", service.LastSeen)
	if serviceCurrent && candidate.ProfileCompleteness == 100 {
		candidate.ProfileStatus = "current"
	} else if serviceCurrent {
		candidate.ProfileStatus = "incomplete"
	}
	weakness := candidate.ScoreComponents["weakness"].(map[string]any)
	weaknessRating := priorityComponentRating(candidate.ScoreComponents, "weakness")
	hasWeakness := priorityComponentApplicable(candidate.ScoreComponents, "weakness")
	serviceProducts := observedServicePriorityProducts(service)
	riskEvidence := make([]map[string]any, 0, len(riskSignals))
	for _, signal := range riskSignals {
		if !priorityEvidenceIsCurrent(signal.UpdatedAt) {
			continue
		}
		match, ok := evaluatePriorityRiskSignal(signal, serviceProducts)
		if !ok {
			continue
		}
		if match.Rating > weaknessRating {
			weaknessRating = match.Rating
		}
		hasWeakness = true
		riskEvidence = append(riskEvidence, priorityRiskEvidence(signal, match))
	}
	candidate.EvidenceRiskSignals = riskEvidence
	if hasWeakness {
		weakness["rating"] = weaknessRating
		weakness["applicable"] = true
		weakness["evidence_scan_candidate_ids"] = candidate.EvidenceCandidateIDs
		weakness["evidence_risk_cves"] = riskEvidence
	}
	if !hasWeakness {
		clearPriorityScore(&candidate)
	} else if serviceCurrent && open {
		recalculatePriorityCandidate(&candidate)
		if len(scanCandidates) > 0 {
			setPriorityConfidence(&candidate, scanCandidates, service.LastSeen)
		}
	} else {
		clearPriorityScore(&candidate)
	}
	switch {
	case !serviceCurrent:
		candidate.ProfileStatus = "stale"
		candidate.MissingProfile = append(candidate.MissingProfile, "service_observation_stale")
		candidate.SelectionReason = "The port-level observation is stale; refresh service data before targeted validation."
	case !open:
		candidate.SelectionReason = "The latest port-level observation does not report an open service."
	case hasWeakness:
		candidate.SelectionReason = "Current service exposure and entry-matched weakness or product/version threat intelligence support this preliminary priority score. External CVE intelligence is not proof of exploitability."
	default:
		candidate.SelectionReason = "A directly observed open network service is available; entry-specific weakness evidence is not linked yet."
	}
	return candidate
}

func setPriorityExposure(components map[string]any, rating int, applicable bool, reason string, observedAt time.Time) {
	var value any
	if applicable {
		value = rating
	}
	components["exposure"] = map[string]any{
		"weight": 30, "rating": value, "applicable": applicable,
		"reason": reason, "observed_at": observedAt,
	}
}

func setPriorityConfidence(candidate *priorityEntryCandidate, scanCandidates []db.AssetPriorityScanCandidate, exposedAt time.Time) {
	if candidate == nil || len(scanCandidates) == 0 || !priorityEvidenceIsCurrent(exposedAt) {
		return
	}
	coverageRating := 5 // exact-entry weakness plus current, direct exposure
	reliabilityRating := 3
	for _, evidence := range scanCandidates {
		switch evidence.State {
		case "confirmed":
			reliabilityRating = 4
		case "verifying":
			if reliabilityRating < 3 {
				reliabilityRating = 3
			}
		}
	}
	oldestEvidenceAt := exposedAt
	for _, evidence := range scanCandidates {
		if evidence.CreatedAt.Before(oldestEvidenceAt) {
			oldestEvidenceAt = evidence.CreatedAt
		}
	}
	age := time.Since(oldestEvidenceAt)
	freshnessRating := 1
	switch {
	case age <= 24*time.Hour:
		freshnessRating = 5
	case age <= 7*24*time.Hour:
		freshnessRating = 4
	case age <= priorityEvidenceFreshnessWindow:
		freshnessRating = 3
	}
	// The current evidence tables do not prove independent collection sources.
	// Keep this factor conservative and visible instead of inferring independence.
	independenceRating := 1
	value := float64(35*coverageRating+25*reliabilityRating+20*independenceRating+20*freshnessRating) / 5
	candidate.Confidence = &value
	candidate.ConfidenceNote = "Provisional confidence uses current exact-entry coverage and recency; source independence is conservatively rated 1/5 because provenance independence is not yet available."
	candidate.ScoreComponents["confidence"] = map[string]any{
		"value": value,
		"factors": map[string]any{
			"evidence_coverage":   map[string]any{"rating": coverageRating, "weight": 35},
			"source_reliability":  map[string]any{"rating": reliabilityRating, "weight": 25},
			"source_independence": map[string]any{"rating": independenceRating, "weight": 20, "reason": "source provenance independence is unavailable"},
			"freshness":           map[string]any{"rating": freshnessRating, "weight": 20, "observed_at": oldestEvidenceAt},
		},
	}
}

func priorityEvidenceIsCurrent(observedAt time.Time) bool {
	if observedAt.IsZero() {
		return false
	}
	age := time.Since(observedAt)
	return age >= -5*time.Minute && age <= priorityEvidenceFreshnessWindow
}

func priorityProfileCompleteness(fields map[string]bool, weights map[string]int) (int, []string) {
	total, present := 0, 0
	missing := make([]string, 0)
	for field, weight := range weights {
		total += weight
		if fields[field] {
			present += weight
		} else {
			missing = append(missing, field)
		}
	}
	sort.Strings(missing)
	if total == 0 {
		return 0, missing
	}
	return present * 100 / total, missing
}

func matchingHTTPScanCandidates(observation db.AssetHTTPDetail, candidates []db.AssetPriorityScanCandidate) []db.AssetPriorityScanCandidate {
	keys := map[string]bool{}
	for _, raw := range []string{observation.URL, observation.FinalURL} {
		if key := normalizePriorityURL(raw); key != "" {
			keys[strings.ToLower(key)] = true
		}
	}
	matched := make([]db.AssetPriorityScanCandidate, 0)
	for _, candidate := range candidates {
		if !priorityEvidenceIsCurrent(candidate.CreatedAt) {
			continue
		}
		key := strings.TrimRight(strings.ToLower(strings.TrimSpace(candidate.AssetKey)), "/")
		if normalized := normalizePriorityURL(candidate.AssetKey); normalized != "" {
			key = strings.ToLower(normalized)
		}
		if keys[key] {
			matched = append(matched, candidate)
		}
	}
	return matched
}

func matchingServiceScanCandidates(service db.AssetServiceDetail, asset *db.Asset, candidates []db.AssetPriorityScanCandidate) []db.AssetPriorityScanCandidate {
	host := service.IP
	if host == "" {
		host = asset.IP
	}
	if host == "" {
		host = asset.Domain
	}
	expected := strings.ToLower(net.JoinHostPort(host, strconv.Itoa(service.Port)) + "/" + strings.ToLower(strings.TrimSpace(service.Protocol)))
	matched := make([]db.AssetPriorityScanCandidate, 0)
	for _, candidate := range candidates {
		if priorityEvidenceIsCurrent(candidate.CreatedAt) && strings.EqualFold(strings.TrimRight(strings.TrimSpace(candidate.AssetKey), "/"), expected) {
			matched = append(matched, candidate)
		}
	}
	return matched
}

func matchingServiceRiskSignals(service db.AssetServiceDetail, signals []db.AssetPriorityRiskSignal) []db.AssetPriorityRiskSignal {
	matched := make([]db.AssetPriorityRiskSignal, 0)
	for _, signal := range signals {
		if !priorityEvidenceIsCurrent(signal.UpdatedAt) {
			continue
		}
		if rating, _ := riskSignalRating(signal, service); rating > 0 {
			matched = append(matched, signal)
		}
	}
	return matched
}

func riskSignalRating(signal db.AssetPriorityRiskSignal, service db.AssetServiceDetail) (rating int, exactVersion bool) {
	match, ok := evaluatePriorityRiskSignal(signal, observedServicePriorityProducts(service))
	if !ok {
		return 0, false
	}
	return match.Rating, match.ExactVersion
}

func cpeIdentity(cpe string) (vendor, product, version string) {
	parts := strings.Split(strings.TrimSpace(strings.ToLower(cpe)), ":")
	switch {
	case len(parts) >= 6 && parts[0] == "cpe" && parts[1] == "2.3":
		return parts[3], parts[4], parts[5]
	case len(parts) >= 5 && parts[0] == "cpe" && strings.HasPrefix(parts[1], "/"):
		return parts[2], parts[3], parts[4]
	case len(parts) >= 4 && parts[0] == "cpe" && strings.HasPrefix(parts[1], "/"):
		return parts[2], parts[3], ""
	default:
		return "", "", ""
	}
}

type priorityObservedProduct struct {
	Vendor  string
	Product string
	Version string
	Source  string
}

type priorityObservedExposure struct {
	Rating     int
	Applicable bool
	ObservedAt time.Time
	Reason     string
}

type priorityRiskMatch struct {
	Rating          int
	ExactVersion    bool
	MatchType       string
	RiskProduct     string
	ObservedProduct string
	ObservedSource  string
	ObservedVersion string
	RiskVersion     string
}

var priorityProductAliases = map[string]string{
	"iis":                           "internet-information-services-iis",
	"microsoft-iis":                 "internet-information-services-iis",
	"internet-information-services": "internet-information-services-iis",
	"rails":                         "ruby-on-rails",
}

var priorityGenericProductTokens = map[string]bool{
	"a": true, "an": true, "and": true, "api": true, "apis": true, "app": true,
	"application": true, "apps": true, "audio": true, "automation": true, "basic": true,
	"center": true, "centre": true, "client": true, "cloud": true, "component": true,
	"config": true, "configuration": true, "content": true, "control": true, "core": true,
	"data": true, "database": true, "desktop": true, "driver": true, "edition": true,
	"endpoint": true, "engine": true, "enterprise": true, "file": true, "for": true,
	"framework": true, "gateway": true, "http": true, "https": true, "identity": true,
	"in": true, "library": true, "linux": true, "management": true, "manager": true,
	"media": true, "mobile": true, "module": true, "monitor": true, "monitoring": true,
	"network": true, "of": true, "on": true, "package": true, "panel": true,
	"platform": true, "plugin": true, "portal": true, "professional": true, "protocol": true,
	"proxy": true, "remote": true, "runtime": true, "security": true, "server": true,
	"service": true, "services": true, "software": true, "stack": true, "standard": true,
	"storage": true, "suite": true, "system": true, "systems": true, "the": true,
	"to": true, "tool": true, "tools": true, "unix": true, "update": true,
	"video": true, "virtual": true, "web": true,
}

func currentPriorityRiskSignals(signals []db.AssetPriorityRiskSignal) []db.AssetPriorityRiskSignal {
	current := make([]db.AssetPriorityRiskSignal, 0, len(signals))
	for _, signal := range signals {
		if priorityEvidenceIsCurrent(signal.UpdatedAt) {
			current = append(current, signal)
		}
	}
	return current
}

func assetPriorityExposure(httpDetail db.AssetHTTPDetail, hasHTTPDetail bool, services []db.AssetServiceDetail) priorityObservedExposure {
	exposure := priorityObservedExposure{
		Reason: "No current direct HTTP observation or open network service is available for asset-level exposure.",
	}
	consider := func(rating int, observedAt time.Time, reason string) {
		if rating > exposure.Rating || (rating == exposure.Rating && observedAt.After(exposure.ObservedAt)) {
			exposure.Rating = rating
			exposure.Applicable = true
			exposure.ObservedAt = observedAt
			exposure.Reason = reason
		}
	}
	if hasHTTPDetail && httpDetail.StatusCode != nil && priorityEvidenceIsCurrent(httpDetail.ObservedAt) {
		consider(2, httpDetail.ObservedAt, "recent direct HTTP observation; freshness window 30 days")
	}
	for _, service := range services {
		if !priorityEvidenceIsCurrent(service.LastSeen) {
			continue
		}
		if strings.EqualFold(strings.TrimSpace(service.State), "open") {
			consider(3, service.LastSeen, "recent directly observed open network service; freshness window 30 days")
		}
	}
	return exposure
}

func applyPriorityObservedExposure(candidate *priorityEntryCandidate, exposure priorityObservedExposure) {
	if candidate == nil {
		return
	}
	setPriorityExposure(candidate.ScoreComponents, exposure.Rating, exposure.Applicable, exposure.Reason, exposure.ObservedAt)
	recalculatePriorityCandidate(candidate)
}

func setAssetPrioritySelectionReason(candidate *priorityEntryCandidate, exposure priorityObservedExposure) {
	if candidate == nil {
		return
	}
	hasImpact := priorityComponentApplicable(candidate.ScoreComponents, "impact")
	switch {
	case candidate.NeedsFindingReview:
		candidate.SelectionReason = "An active confirmed or verified finding is linked to this asset; review its evidence before repeating discovery scans."
	case candidate.PriorityScore != nil && len(candidate.EvidenceRiskSignals) > 0 && exposure.Applicable:
		candidate.SelectionReason = "Current direct exposure and concrete matched threat intelligence support this preliminary priority score. External CVE intelligence is not proof of exploitability."
	case candidate.PriorityScore != nil && len(candidate.EvidenceRiskSignals) > 0:
		candidate.SelectionReason = "Concrete matched threat intelligence and operator-rated business impact support this preliminary priority score. External CVE intelligence is not proof of exploitability."
	case candidate.PriorityScore != nil && exposure.Applicable:
		candidate.SelectionReason = "Current linked weakness evidence and direct exposure support this preliminary priority score."
	case candidate.PriorityScore != nil:
		candidate.SelectionReason = "Current linked weakness evidence and operator-rated business impact support this preliminary priority score."
	case len(candidate.EvidenceRiskSignals) > 0:
		candidate.SelectionReason = "Matched threat intelligence is present, but current exposure and applicable evidence remain insufficient for a numeric priority score."
	case exposure.Applicable:
		candidate.SelectionReason = "Direct exposure is observed, but current weakness evidence is insufficient for a numeric priority score."
	}
	if hasImpact {
		candidate.SelectionReason += fmt.Sprintf(" Operator-rated business impact is %d/5.", priorityComponentRating(candidate.ScoreComponents, "impact"))
	}
}

func recalculatePriorityCandidate(candidate *priorityEntryCandidate) {
	if candidate == nil {
		return
	}
	weighted, covered := 0, 0
	coreApplicable := false
	for _, component := range []struct {
		name   string
		weight int
	}{
		{"weakness", 50}, {"exposure", 30}, {"impact", 20},
	} {
		if !priorityComponentApplicable(candidate.ScoreComponents, component.name) {
			continue
		}
		weighted += priorityComponentRating(candidate.ScoreComponents, component.name) * component.weight
		covered += component.weight
		if component.name != "impact" {
			coreApplicable = true
		}
	}
	if !coreApplicable || covered < 60 {
		clearPriorityScore(candidate)
		return
	}
	score := float64(weighted) * 100 / float64(covered*5)
	candidate.PriorityScore = &score
	candidate.PriorityBand = priorityBand(&score)
}

func clearPriorityScore(candidate *priorityEntryCandidate) {
	if candidate == nil {
		return
	}
	candidate.PriorityScore = nil
	candidate.PriorityBand = "insufficient_data"
}

func observedAssetPriorityProducts(asset *db.Asset) []priorityObservedProduct {
	if asset == nil {
		return nil
	}
	out := make([]priorityObservedProduct, 0, len(asset.ServiceCPE)+len(asset.Technologies)+2)
	for _, cpe := range asset.ServiceCPE {
		out = appendPriorityObservedCPE(out, cpe, "asset_cpe")
	}
	if product, ok := priorityObservedProductFromParts("", asset.ServiceProduct, asset.ServiceVersion, "asset_service_product"); ok {
		out = appendPriorityObservedProduct(out, product)
	}
	for _, technology := range asset.Technologies {
		if product, ok := priorityObservedProductFromParts("", technology, "", "asset_technology"); ok {
			out = appendPriorityObservedProduct(out, product)
		}
	}
	for _, value := range []struct {
		raw    string
		source string
	}{
		{asset.WebServer, "asset_web_server"},
		{asset.ServiceName, "asset_service_name"},
		{asset.AppName, "asset_app_name"},
	} {
		if product, ok := priorityObservedProductFromParts("", value.raw, "", value.source); ok {
			out = appendPriorityObservedProduct(out, product)
		}
	}
	return out
}

func observedHTTPPriorityProducts(detail db.AssetHTTPDetail) []priorityObservedProduct {
	out := make([]priorityObservedProduct, 0, 1)
	if product, ok := priorityObservedProductFromParts("", detail.Server, "", "http_server"); ok {
		out = appendPriorityObservedProduct(out, product)
	}
	return out
}

func observedServicePriorityProducts(service db.AssetServiceDetail) []priorityObservedProduct {
	out := make([]priorityObservedProduct, 0, len(service.CPE)+2)
	for _, cpe := range service.CPE {
		out = appendPriorityObservedCPE(out, cpe, "service_cpe")
	}
	if product, ok := priorityObservedProductFromParts("", service.Product, service.Version, "service_product"); ok {
		out = appendPriorityObservedProduct(out, product)
	}
	if product, ok := priorityObservedProductFromParts("", service.ServiceName, "", "service_name"); ok {
		out = appendPriorityObservedProduct(out, product)
	}
	return out
}

func appendPriorityObservedCPE(out []priorityObservedProduct, cpe, source string) []priorityObservedProduct {
	vendor, product, version := cpeIdentity(cpe)
	if product == "" {
		return out
	}
	observed := priorityObservedProduct{
		Vendor:  normalizePrioritySoftwareName(vendor),
		Product: canonicalPriorityProduct(product),
		Version: normalizePriorityVersion(version),
		Source:  source,
	}
	return appendPriorityObservedProduct(out, observed)
}

func appendPriorityObservedProduct(out []priorityObservedProduct, observed priorityObservedProduct) []priorityObservedProduct {
	if observed.Product == "" {
		return out
	}
	for _, existing := range out {
		if existing.Vendor == observed.Vendor && existing.Product == observed.Product &&
			existing.Version == observed.Version && existing.Source == observed.Source {
			return out
		}
	}
	return append(out, observed)
}

func priorityObservedProductFromParts(vendor, product, version, source string) (priorityObservedProduct, bool) {
	product = strings.TrimSpace(product)
	if product == "" {
		return priorityObservedProduct{}, false
	}
	name, inferredVersion := splitPriorityFingerprint(product)
	if strings.TrimSpace(version) == "" {
		version = inferredVersion
	}
	name = canonicalPriorityProduct(name)
	if name == "" {
		return priorityObservedProduct{}, false
	}
	return priorityObservedProduct{
		Vendor:  normalizePrioritySoftwareName(vendor),
		Product: name,
		Version: normalizePriorityVersion(version),
		Source:  source,
	}, true
}

func splitPriorityFingerprint(raw string) (name, version string) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", ""
	}
	if index := strings.IndexAny(raw, ":/"); index > 0 {
		candidate := strings.TrimSpace(raw[index+1:])
		if parsed, ok := leadingPriorityVersion(candidate); ok {
			return strings.TrimSpace(raw[:index]), parsed
		}
	}
	return raw, ""
}

func leadingPriorityVersion(raw string) (string, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", false
	}
	if raw[0] == 'v' || raw[0] == 'V' {
		raw = raw[1:]
	}
	if raw == "" || raw[0] < '0' || raw[0] > '9' {
		return "", false
	}
	index := 0
	for index < len(raw) {
		char := raw[index]
		if (char >= '0' && char <= '9') || (char >= 'a' && char <= 'z') || (char >= 'A' && char <= 'Z') ||
			char == '.' || char == '_' || char == '-' {
			index++
			continue
		}
		break
	}
	value := normalizePriorityVersion(strings.Trim(raw[:index], ".-_"))
	if value == "" {
		return "", false
	}
	return value, true
}

func normalizePriorityVersion(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	value = strings.TrimPrefix(value, "v")
	if value == "" || value == "*" || value == "-" {
		return ""
	}
	return value
}

func normalizePrioritySoftwareName(value string) string {
	var builder strings.Builder
	lastDash := false
	for _, char := range strings.ToLower(strings.TrimSpace(value)) {
		switch {
		case unicode.IsLetter(char) || unicode.IsDigit(char):
			builder.WriteRune(char)
			lastDash = false
		case !lastDash:
			builder.WriteByte('-')
			lastDash = true
		}
	}
	return strings.Trim(builder.String(), "-")
}

func canonicalPriorityProduct(value string) string {
	normalized := normalizePrioritySoftwareName(value)
	if alias, ok := priorityProductAliases[normalized]; ok {
		return alias
	}
	return normalized
}

func evaluatePriorityRiskSignal(signal db.AssetPriorityRiskSignal, observed []priorityObservedProduct) (priorityRiskMatch, bool) {
	if len(observed) == 0 {
		return priorityRiskMatch{}, false
	}
	riskProducts := make([]priorityObservedProduct, 0, len(signal.CPEs)+1)
	for _, raw := range signal.CPEs {
		vendor, product, version := cpeIdentity(raw)
		if product == "" {
			continue
		}
		riskProducts = append(riskProducts, priorityObservedProduct{
			Vendor:  normalizePrioritySoftwareName(vendor),
			Product: canonicalPriorityProduct(product),
			Version: normalizePriorityVersion(version),
		})
	}
	if len(riskProducts) == 0 && strings.TrimSpace(signal.Product) != "" {
		if product, ok := priorityObservedProductFromParts(signal.Vendor, signal.Product, "", "risk_intel"); ok {
			riskProducts = append(riskProducts, product)
		}
	}
	best := priorityRiskMatch{}
	for _, risk := range riskProducts {
		if !priorityRiskProductIsSpecific(risk.Product, risk.Vendor) {
			continue
		}
		for _, candidate := range observed {
			if candidate.Product == "" {
				continue
			}
			if risk.Vendor != "" && candidate.Vendor != "" && risk.Vendor != candidate.Vendor {
				continue
			}
			matchType := matchPriorityProduct(risk.Product, candidate.Product, risk.Vendor)
			if matchType == "" {
				continue
			}
			rating := 2
			exactVersion := false
			if matchType == "exact" {
				matchType = "exact_product"
				rating = 3
				if risk.Version != "" && candidate.Version != "" {
					if !priorityVersionsCompatible(candidate.Version, risk.Version) {
						continue
					}
					exactVersion = true
					matchType = "exact_product_version"
					if priorityHighRiskSignal(signal) {
						rating = 4
					}
				}
			}
			matched := priorityRiskMatch{
				Rating:          rating,
				ExactVersion:    exactVersion,
				MatchType:       matchType,
				RiskProduct:     risk.Product,
				ObservedProduct: candidate.Product,
				ObservedSource:  candidate.Source,
				ObservedVersion: candidate.Version,
				RiskVersion:     risk.Version,
			}
			if priorityRiskMatchBetter(matched, best) {
				best = matched
			}
		}
	}
	if best.Rating == 0 {
		return priorityRiskMatch{}, false
	}
	return best, true
}

func priorityRiskMatchBetter(candidate, current priorityRiskMatch) bool {
	if candidate.Rating != current.Rating {
		return candidate.Rating > current.Rating
	}
	if candidate.ExactVersion != current.ExactVersion {
		return candidate.ExactVersion
	}
	return candidate.MatchType > current.MatchType
}

func priorityRiskProductIsSpecific(product, vendor string) bool {
	tokens := priorityProductTokens(product)
	if len(tokens) == 0 {
		return false
	}
	if len(tokens) == 1 {
		token := tokens[0]
		return !priorityGenericProductTokens[token] && !priorityTokenLooksNumeric(token)
	}
	for _, token := range tokens {
		if token == "" || priorityGenericProductTokens[token] || token == vendor || priorityTokenLooksNumeric(token) {
			continue
		}
		return true
	}
	// A multi-word product such as "HTTP Server" is still concrete when the
	// advisory also identifies its vendor (for example apache:http_server).
	return vendor != ""
}

func matchPriorityProduct(riskProduct, observedProduct, riskVendor string) string {
	risk := canonicalPriorityProduct(riskProduct)
	observed := canonicalPriorityProduct(observedProduct)
	if risk == "" || observed == "" {
		return ""
	}
	if risk == observed {
		return "exact"
	}
	riskTokens := priorityProductTokens(risk)
	observedTokens := priorityProductTokens(observed)
	if riskVendor != "" {
		riskTokens = stripPriorityVendor(riskTokens, riskVendor)
		observedTokens = stripPriorityVendor(observedTokens, riskVendor)
	}
	if len(riskTokens) == 0 || len(observedTokens) == 0 {
		return ""
	}
	if samePriorityTokens(riskTokens, observedTokens) {
		return "exact"
	}
	if len(riskTokens) < len(observedTokens) && priorityTokensContainAll(observedTokens, riskTokens) &&
		priorityExtraTokensAreQualifiers(observedTokens, riskTokens) && priorityTokensHaveSpecific(riskTokens, riskVendor) {
		return "product_family"
	}
	if len(observedTokens) < len(riskTokens) && priorityTokensContainAll(riskTokens, observedTokens) &&
		priorityExtraTokensAreNumeric(riskTokens, observedTokens) && priorityTokensHaveSpecific(observedTokens, riskVendor) {
		return "product_family"
	}
	return ""
}

func priorityProductTokens(product string) []string {
	parts := strings.Split(strings.Trim(product, "-"), "-")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		if part != "" {
			out = append(out, part)
		}
	}
	return out
}

func removePriorityToken(tokens []string, target string) []string {
	if target == "" {
		return tokens
	}
	out := make([]string, 0, len(tokens))
	for _, token := range tokens {
		if token != target {
			out = append(out, token)
		}
	}
	return out
}

func stripPriorityVendor(tokens []string, vendor string) []string {
	if vendor == "" || len(tokens) <= 1 {
		return tokens
	}
	filtered := removePriorityToken(tokens, vendor)
	if len(filtered) == 0 {
		return tokens
	}
	return filtered
}

func samePriorityTokens(left, right []string) bool {
	return len(left) == len(right) && priorityTokensContainAll(left, right)
}

func priorityTokensContainAll(haystack, needles []string) bool {
	for _, needle := range needles {
		found := false
		for _, token := range haystack {
			if token == needle {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

func priorityExtraTokensAreQualifiers(tokens, required []string) bool {
	for _, token := range tokens {
		if priorityTokensContainAll(required, []string{token}) {
			continue
		}
		if priorityGenericProductTokens[token] || priorityTokenLooksNumeric(token) {
			continue
		}
		return false
	}
	return true
}

func priorityExtraTokensAreNumeric(tokens, required []string) bool {
	for _, token := range tokens {
		if priorityTokensContainAll(required, []string{token}) {
			continue
		}
		if !priorityTokenLooksNumeric(token) {
			return false
		}
	}
	return true
}

func priorityTokensHaveSpecific(tokens []string, vendor string) bool {
	for _, token := range tokens {
		if token == "" || token == vendor || priorityGenericProductTokens[token] || priorityTokenLooksNumeric(token) {
			continue
		}
		return true
	}
	return false
}

func priorityTokenLooksNumeric(token string) bool {
	if token == "" {
		return false
	}
	allDigits := true
	letters := 0
	for _, char := range token {
		if char >= '0' && char <= '9' {
			continue
		}
		allDigits = false
		if unicode.IsLetter(char) {
			letters++
			continue
		}
		return false
	}
	if allDigits {
		return true
	}
	// Windows release tokens such as 21h2/26h1 behave like version qualifiers.
	return len(token) >= 3 && len(token) <= 6 && token[0] >= '0' && token[0] <= '9' && letters == 1
}

func priorityVersionsCompatible(observed, risk string) bool {
	observed = normalizePriorityVersion(observed)
	risk = normalizePriorityVersion(risk)
	if observed == "" || risk == "" {
		return false
	}
	if observed == risk {
		return true
	}
	for _, separator := range []string{".", "-", "_"} {
		if strings.HasPrefix(observed, risk+separator) || strings.HasPrefix(risk, observed+separator) {
			return true
		}
	}
	return false
}

func priorityHighRiskSignal(signal db.AssetPriorityRiskSignal) bool {
	return signal.KEVAddedAt != "" || signal.CVSS >= 9 || signal.EPSS >= 0.5
}

func priorityRiskEvidence(signal db.AssetPriorityRiskSignal, match priorityRiskMatch) map[string]any {
	return map[string]any{
		"cve_id":               signal.CVEID,
		"severity":             signal.Severity,
		"cvss":                 signal.CVSS,
		"epss":                 signal.EPSS,
		"kev":                  signal.KEVAddedAt != "",
		"version_match":        match.ExactVersion,
		"match_type":           match.MatchType,
		"matched_risk_product": match.RiskProduct,
		"matched_observed":     match.ObservedProduct,
		"matched_source":       match.ObservedSource,
		"matched_observed_ver": match.ObservedVersion,
		"matched_risk_version": match.RiskVersion,
		"intel_updated_at":     signal.UpdatedAt,
		"disposition":          "supporting_threat_signal_not_confirmed_vulnerability",
	}
}

func priorityBand(score *float64) string {
	if score == nil {
		return "insufficient_data"
	}
	switch {
	case *score >= 80:
		return "critical"
	case *score >= 60:
		return "high"
	case *score >= 35:
		return "normal"
	default:
		return "low"
	}
}

func priorityRecommendedActions(candidate *priorityEntryCandidate) []map[string]any {
	if candidate == nil {
		return []map[string]any{}
	}
	if candidate.NeedsFindingReview {
		return []map[string]any{{
			"action_id": "review_finding_evidence", "purpose": "Review the linked finding and its proof before repeating discovery work.",
			"estimated_cost": "low", "risk_level": "low",
			"prerequisites":   []string{"finding remains active", "reviewer can access the current task scope"},
			"stop_conditions": []string{"finding is resolved, dismissed, or no longer linked to this asset"},
		}}
	}
	switch candidate.EntryKind {
	case "web_endpoint":
		return []map[string]any{{
			"action_id": "refresh_http_observation", "purpose": "Refresh the endpoint's HTTP, TLS, and technology profile using the task's existing probe controls.",
			"estimated_cost": "low", "risk_level": "low",
			"prerequisites":   []string{"endpoint is still in the current approved task scope", "probe policy permits the request"},
			"stop_conditions": []string{"scope check fails", "probe policy blocks the request", "probe times out"},
		}}
	case "network_service":
		return []map[string]any{{
			"action_id": "refresh_service_fingerprint", "purpose": "Refresh the service banner and version through the task's approved low-impact scan workflow.",
			"estimated_cost": "medium", "risk_level": "low",
			"prerequisites":   []string{"host and port remain in the current approved task scope", "scan policy permits service detection"},
			"stop_conditions": []string{"scope check fails", "scan policy blocks the probe", "runner is unavailable"},
		}}
	default:
		return []map[string]any{{
			"action_id": "review_profile_gaps", "purpose": "Review missing technical profile fields and gather already available passive evidence.",
			"estimated_cost": "low", "risk_level": "low",
			"prerequisites":   []string{"evidence source belongs to the current task or approved company"},
			"stop_conditions": []string{"asset ownership or scope is ambiguous"},
		}}
	}
}

func applyPriorityBusinessImpact(candidate *priorityEntryCandidate, annotations map[string]db.AssetPriorityBusinessImpact) {
	if candidate == nil {
		return
	}
	key := fmt.Sprintf("%d|%s|%s", candidate.AssetID, candidate.EntryKind, candidate.EntryKey)
	annotation, ok := annotations[key]
	impact := map[string]any{"weight": 20, "rating": nil, "applicable": false, "reason": "operator impact label has not been reviewed"}
	if ok {
		impact["rating"] = annotation.Rating
		impact["applicable"] = true
		impact["rationale"] = annotation.Rationale
		impact["updated_at"] = annotation.UpdatedAt
		impact["updated_by"] = annotation.ActorName
		candidate.MissingProfile = removePriorityValue(candidate.MissingProfile, "business_impact")
		candidate.SelectionReason += fmt.Sprintf(" Operator-rated business impact is %d/5.", annotation.Rating)
	}
	candidate.ScoreComponents["impact"] = impact
	if !ok {
		return
	}
	recalculatePriorityCandidate(candidate)
}

func priorityComponentRating(components map[string]any, name string) int {
	component, _ := components[name].(map[string]any)
	switch value := component["rating"].(type) {
	case int:
		return value
	case float64:
		return int(value)
	default:
		return 0
	}
}

func priorityComponentApplicable(components map[string]any, name string) bool {
	component, _ := components[name].(map[string]any)
	applicable, _ := component["applicable"].(bool)
	return applicable
}

func removePriorityValue(values []string, target string) []string {
	filtered := values[:0]
	for _, value := range values {
		if value != target {
			filtered = append(filtered, value)
		}
	}
	return filtered
}

func latestPriorityEvidence(findings []db.AssetPriorityFinding, candidates []db.AssetPriorityScanCandidate) *time.Time {
	var latest time.Time
	for _, finding := range findings {
		if finding.CreatedAt.After(latest) {
			latest = finding.CreatedAt
		}
	}
	for _, candidate := range candidates {
		if candidate.CreatedAt.After(latest) {
			latest = candidate.CreatedAt
		}
	}
	if latest.IsZero() {
		return nil
	}
	return &latest
}

func latestPriorityTime(current *time.Time, candidate time.Time) *time.Time {
	if candidate.IsZero() {
		return current
	}
	if current == nil || candidate.After(*current) {
		value := candidate
		return &value
	}
	return current
}

func severityRating(severity string) int {
	switch strings.ToLower(strings.TrimSpace(severity)) {
	case "critical", "high":
		return 5
	case "medium":
		return 4
	case "low":
		return 3
	default:
		return 3
	}
}

func assetProfileFields(asset *db.Asset) (map[string]bool, map[string]int) {
	if asset.URL != "" || asset.ServiceType == "http" || asset.Type == "endpoint" {
		return map[string]bool{
			"host_or_url":     asset.Domain != "" || asset.IP != "" || asset.URL != "",
			"http_status":     asset.StatusCode != nil,
			"page_title":      asset.PageTitle != "",
			"web_technology":  len(asset.Technologies) > 0,
			"service_product": asset.ServiceProduct != "" || asset.ServiceName != "",
			"service_version": asset.ServiceVersion != "",
			"tls_fingerprint": len(asset.TLS) > 0,
			"web_server":      asset.WebServer != "",
		}, map[string]int{"host_or_url": 10, "http_status": 15, "page_title": 10, "web_technology": 20, "service_product": 15, "service_version": 15, "tls_fingerprint": 10, "web_server": 5}
	}
	if asset.Type == "ip" || asset.Port != nil || len(asset.OpenPorts) > 0 {
		return map[string]bool{
			"host_or_ip":      asset.IP != "" || asset.Domain != "",
			"open_ports":      asset.Port != nil || len(asset.OpenPorts) > 0,
			"service_product": asset.ServiceProduct != "" || asset.ServiceName != "",
			"service_version": asset.ServiceVersion != "",
			"service_cpe":     len(asset.ServiceCPE) > 0,
			"tls_fingerprint": len(asset.TLS) > 0,
		}, map[string]int{"host_or_ip": 15, "open_ports": 20, "service_product": 20, "service_version": 20, "service_cpe": 15, "tls_fingerprint": 10}
	}
	return map[string]bool{
		"host_or_domain":  asset.Domain != "" || asset.IP != "",
		"dns_record":      asset.RecordType != "" || len(asset.RecordValue) > 0,
		"web_technology":  len(asset.Technologies) > 0,
		"http_status":     asset.StatusCode != nil,
		"tls_fingerprint": len(asset.TLS) > 0,
		"web_server":      asset.WebServer != "",
	}, map[string]int{"host_or_domain": 15, "dns_record": 15, "web_technology": 25, "http_status": 15, "tls_fingerprint": 15, "web_server": 10}
}

func normalizePriorityURL(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" {
		return ""
	}
	u.User = nil
	u.RawQuery = ""
	u.Fragment = ""
	u.Path = strings.TrimRight(u.Path, "/")
	if u.Path == "" {
		u.Path = "/"
	}
	return u.String()
}
