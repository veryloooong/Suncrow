package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	actool "github.com/Autumn-27/norma/tool"
	"github.com/LCUstiEcho/suncrow/db"
	"github.com/LCUstiEcho/suncrow/scan"
)

// Scan tools are one-shot only: the agent can create and observe a job, but it
// can never create, pause, resume or edit a scan schedule.

func (t *ToolSet) scanStore() (*db.ScanStore, error) {
	if t.as == nil {
		return nil, errors.New("scan tools are not enabled: AssetStore is not initialized")
	}
	store := t.as.Scans()
	if store == nil {
		return nil, errors.New("scan tools are not enabled: database is unavailable")
	}
	return store, nil
}

func (t *ToolSet) scanJobForTask(id int64) (*scan.Job, *db.ScanStore, error) {
	if t.taskID <= 0 {
		return nil, nil, errors.New("scan tools require a task context")
	}
	store, err := t.scanStore()
	if err != nil {
		return nil, nil, err
	}
	job, err := store.GetScanJob(id)
	if errors.Is(err, db.ErrScanJobNotFound) {
		return nil, nil, errors.New("scan job not found")
	}
	if err != nil {
		return nil, nil, err
	}
	if job.TaskID == nil || *job.TaskID != t.taskID {
		return nil, nil, errors.New("scan job not found for this task")
	}
	return job, store, nil
}

func scanTerminal(status string) bool {
	switch status {
	case scan.JobStatusCancelled, scan.JobStatusCompleted, scan.JobStatusPartial, scan.JobStatusFailed:
		return true
	}
	return false
}

// scanStatus returns the planning-relevant view of a job: stage states, a
// compact work-item rollup, observation/candidate/artifact counts, and (once
// terminal) one durable summary fact in the task graph.
func (t *ToolSet) scanStatus(store *db.ScanStore, job *scan.Job) (map[string]any, error) {
	steps, err := store.ListScanJobSteps(job.ID)
	if err != nil {
		return nil, err
	}
	items, err := store.ListScanJobWorkItems(job.ID)
	if err != nil {
		return nil, err
	}
	byState := map[string]int{}
	byEngine := map[string]int{}
	compact := make([]map[string]any, 0, min(len(items), 100))
	for i, item := range items {
		byState[item.State]++
		byEngine[item.Engine]++
		if i < 100 {
			compact = append(compact, map[string]any{
				"id": item.ID, "engine": item.Engine, "state": item.State,
				"attempt": item.Attempt, "max_attempts": item.MaxAttempts, "error": item.Error,
			})
		}
	}
	_, obsTotal, err := store.ListScanJobObservations(job.ID, 1, 0)
	if err != nil {
		return nil, err
	}
	candidates, err := store.ListScanJobCandidates(job.ID, 500, "")
	if err != nil {
		return nil, err
	}
	artifacts, err := store.ListScanArtifacts(job.ID)
	if err != nil {
		return nil, err
	}
	stepView := make([]map[string]any, 0, len(steps))
	for _, st := range steps {
		stepView = append(stepView, map[string]any{
			"id": st.ID, "stage": st.Stage, "ordinal": st.Ordinal, "state": st.State,
			"depends_on": st.DependsOn,
		})
	}
	terminal := scanTerminal(job.Status)
	out := map[string]any{
		"job": job, "terminal": terminal, "steps": stepView,
		"work_item_count": len(items), "work_items_by_state": byState,
		"work_items_by_engine": byEngine, "work_items": compact,
		"observations": obsTotal, "candidates": len(candidates), "artifacts": len(artifacts),
	}
	if terminal {
		t.recordScanSummaryFact(job, obsTotal, len(candidates))
	}
	return out, nil
}

// recordScanSummaryFact makes a completed job visible in the task graph exactly
// once. It intentionally records counts and the job reference, not raw output.
func (t *ToolSet) recordScanSummaryFact(job *scan.Job, observations, candidates int) {
	if t.ts == nil || job == nil {
		return
	}
	summary := fmt.Sprintf("AI scan job #%d %s: %d observations, %d candidates", job.ID, job.Status, observations, candidates)
	detail := fmt.Sprintf("target_source=ai profile=%s placement=%s; candidates are unverified and must not be reported as findings without evidence.",
		job.ProfileName, job.NodePlacement)
	payload := map[string]any{
		"summary": summary, "detail": detail, "scan_job_id": job.ID,
		"status": job.Status, "observations": observations, "candidates": candidates,
		"source": "scan_plane", "subtype": "scan_summary",
	}
	_, _, _ = t.ts.AddFactOnce("scan_job_id", job.ID, payload, "confirmed", "scan")
}

func (t *ToolSet) createScanJobTool() actool.CoreTool {
	return writeTool("create_scan_job",
		"Create and start one immediate scan job for this task. This is the safe way to run a batch of recon/scan engines: do not hand-write subfinder/httpx/nuclei shell pipelines in the worker when a scan job fits. The target must already be within this task's operator-approved scope; the server re-checks and snapshots it. The job is one-shot (origin=manual, target_source=ai) and uses the built-in web-baseline profile by default. This tool cannot create or modify a recurring schedule. Candidates produced by nuclei are unverified hints, never findings: use list_scan_results, verify with evidence, then report_finding.",
		obj(map[string]any{
			"name": str("optional job name (<=200 bytes; generated when omitted)"),
			"scope": map[string]any{
				"type":        "object",
				"description": "targets to scan; at least one list must be non-empty",
				"properties": map[string]any{
					"root_domains": map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
					"subdomains":   map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
					"ips":          map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
					"cidrs":        map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
					"urls":         map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
				},
			},
			"profile_id": idp("optional scan template/profile id; omit to use web-baseline"),
			"node_placement": map[string]any{"type": "string", "enum": []string{"local_only", "local_first", "auto"},
				"description": "where to run: local built-in node (default), local first, or any online node; pinned placement is not available to the agent"},
			"allow_remote_overflow": map[string]any{"type": "boolean",
				"description": "only for local_first: allow overflow to remote nodes when the local node is busy/offline"},
			"wait_seconds": intp("optional 0-300: wait this long for a terminal status before returning (polling); 0 returns after starting"),
		}, "scope"),
		func(ctx context.Context, in json.RawMessage) (actool.Result, error) {
			if err := t.refuseInTriage("create_scan_job"); err != nil {
				return actool.Errorf(err.Error()), nil
			}
			if t.taskID <= 0 {
				return actool.Errorf("create_scan_job requires a task context; scans are always attributed to the current task"), nil
			}
			store, err := t.scanStore()
			if err != nil {
				return actool.Errorf(err.Error()), nil
			}
			var a struct {
				Name                string          `json:"name"`
				Scope               json.RawMessage `json:"scope"`
				ProfileID           int64           `json:"profile_id"`
				NodePlacement       string          `json:"node_placement"`
				AllowRemoteOverflow bool            `json:"allow_remote_overflow"`
				WaitSeconds         int             `json:"wait_seconds"`
			}
			if err := json.Unmarshal(in, &a); err != nil {
				return actool.Errorf("invalid input: " + err.Error()), nil
			}
			if len(a.Scope) == 0 {
				return actool.Errorf("scope is required: pass at least one root_domain/subdomain/ip/cidr/url"), nil
			}
			placement := strings.TrimSpace(a.NodePlacement)
			if placement == "" {
				placement = scan.NodePlacementLocalOnly
			}
			switch placement {
			case scan.NodePlacementLocalOnly, scan.NodePlacementLocalFirst, scan.NodePlacementAuto:
			default:
				return actool.Errorf("node_placement must be local_only, local_first or auto; pinned placement is not available to the agent"), nil
			}
			if a.AllowRemoteOverflow && placement != scan.NodePlacementLocalFirst {
				return actool.Errorf("allow_remote_overflow is only valid with local_first placement"), nil
			}
			name := strings.TrimSpace(a.Name)
			if name == "" {
				name = "AI scan " + time.Now().UTC().Format("2006-01-02 15:04:05Z")
			}
			job, err := store.CreateScanJob(db.CreateScanJobReq{
				TaskID: t.taskID, ProfileID: a.ProfileID, Name: name,
				TargetSource: scan.TargetSourceAI, Scope: a.Scope,
				NodePlacement: placement, AllowRemoteOverflow: a.AllowRemoteOverflow,
				CreatedBy: "ai",
			})
			if err != nil {
				return actool.Errorf("scan job was not created: " + err.Error()), nil
			}
			job, err = store.StartScanJob(job.ID)
			if err != nil {
				return actool.Errorf(fmt.Sprintf("scan job %d was created but could not start: %v", job.ID, err)), nil
			}
			wait := a.WaitSeconds
			if wait < 0 {
				wait = 0
			}
			if wait > 300 {
				wait = 300
			}
			waited := 0
			deadline := time.Now().Add(time.Duration(wait) * time.Second)
			for wait > 0 && !scanTerminal(job.Status) && time.Now().Before(deadline) {
				timer := time.NewTimer(2 * time.Second)
				select {
				case <-ctx.Done():
					timer.Stop()
					return actool.Errorf("wait cancelled; the scan job is still running"), nil
				case <-timer.C:
				}
				waited += 2
				job, err = store.GetScanJob(job.ID)
				if err != nil {
					return actool.Errorf("job started but status refresh failed: " + err.Error()), nil
				}
			}
			status, err := t.scanStatus(store, job)
			if err != nil {
				return actool.Errorf("job started but status lookup failed: " + err.Error()), nil
			}
			status["waited_seconds"] = waited
			return jsonResult(status)
		})
}

func (t *ToolSet) getScanStatusTool() actool.CoreTool {
	return readTool("get_scan_status",
		"Read one scan job created for this task: status, stages, work-item rollup, observation/candidate/artifact counts. A terminal job also records one summary fact in the task graph. Use wait_seconds on create_scan_job to wait, or poll this tool between other work.",
		obj(map[string]any{"job_id": idp("scan job id returned by create_scan_job")}, "job_id"),
		func(_ context.Context, in json.RawMessage) (actool.Result, error) {
			var a struct {
				JobID int64 `json:"job_id"`
			}
			if err := json.Unmarshal(in, &a); err != nil || a.JobID <= 0 {
				return actool.Errorf("job_id is required"), nil
			}
			job, store, err := t.scanJobForTask(a.JobID)
			if err != nil {
				return actool.Errorf(err.Error()), nil
			}
			out, err := t.scanStatus(store, job)
			if err != nil {
				return actool.Errorf(err.Error()), nil
			}
			return jsonResult(out)
		})
}

func (t *ToolSet) listScanResultsTool() actool.CoreTool {
	return readTool("list_scan_results",
		"List normalized observations, unverified candidates and artifact metadata for one scan job of this task. Observations are facts about the target; candidates (for example nuclei hits) are NOT findings and must be verified before report_finding. Bodies, screenshots and raw artifacts are not returned here; only their metadata is listed.",
		obj(map[string]any{
			"job_id":    idp("scan job id"),
			"limit":     intp("observations per page (1-200, default 50)"),
			"offset":    intp("observation offset (default 0)"),
			"kind":      str("optional observation kind: root_domain/subdomain/ip/app/service/endpoint/candidate"),
			"asset_key": str("optional exact asset key"),
			"engine":    str("optional engine name, for example nuclei or httpx"),
			"query":     str("optional case-insensitive substring search in the observation JSON"),
			"since_id":  idp("optional: return observations with id greater than this cursor"),
			"category":  str("optional candidate category: vulnerability/secret/takeover"),
			"include_duplicates": map[string]any{
				"type": "boolean", "description": "include candidates already linked to a canonical duplicate",
			},
		}, "job_id"),
		func(_ context.Context, in json.RawMessage) (actool.Result, error) {
			var a struct {
				JobID             int64  `json:"job_id"`
				Limit             int    `json:"limit"`
				Offset            int    `json:"offset"`
				Kind              string `json:"kind"`
				AssetKey          string `json:"asset_key"`
				Engine            string `json:"engine"`
				Query             string `json:"query"`
				SinceID           int64  `json:"since_id"`
				Category          string `json:"category"`
				IncludeDuplicates bool   `json:"include_duplicates"`
			}
			if err := json.Unmarshal(in, &a); err != nil || a.JobID <= 0 {
				return actool.Errorf("job_id is required"), nil
			}
			job, store, err := t.scanJobForTask(a.JobID)
			if err != nil {
				return actool.Errorf(err.Error()), nil
			}
			limit := a.Limit
			if limit <= 0 {
				limit = 50
			}
			if limit > 200 {
				limit = 200
			}
			offset := a.Offset
			if offset < 0 {
				offset = 0
			}
			obs, total, err := store.ListScanJobObservationsFiltered(job.ID, db.ScanObservationFilter{
				Kind: a.Kind, AssetKey: a.AssetKey, Engine: a.Engine, Category: a.Category,
				Query: a.Query, SinceID: a.SinceID, Limit: limit, Offset: offset,
			})
			if err != nil {
				return actool.Errorf("observations: " + err.Error()), nil
			}
			candidates, err := store.ListScanJobCandidatesFiltered(job.ID, 100, a.Category, a.IncludeDuplicates)
			if err != nil {
				return actool.Errorf("candidates: " + err.Error()), nil
			}
			artifacts, err := store.ListScanArtifacts(job.ID)
			if err != nil {
				return actool.Errorf("artifacts: " + err.Error()), nil
			}
			return jsonResult(map[string]any{
				"job_id": job.ID, "status": job.Status, "terminal": scanTerminal(job.Status),
				"observations": obs, "observations_total": total, "limit": limit, "offset": offset,
				"candidates": candidates, "candidates_total": len(candidates),
				"artifacts": artifacts, "note": "candidates are unverified hints, not findings",
				"filters": map[string]any{
					"kind": a.Kind, "asset_key": a.AssetKey, "engine": a.Engine,
					"query": a.Query, "since_id": a.SinceID, "category": a.Category,
					"include_duplicates": a.IncludeDuplicates,
				},
			})
		})
}
