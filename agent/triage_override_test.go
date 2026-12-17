package agent

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"testing"

	"github.com/LCUstiEcho/suncrow/db"
)

// dupTriageClient answers "the same defect" every time, so the suppression path
// runs without a decision-model server.
type dupTriageClient struct{ target int64 }

func (c dupTriageClient) Duplicate(context.Context, TriageCandidate, []TriageCandidate) (DuplicateAnswer, error) {
	return DuplicateAnswer{DuplicateOf: c.target, Confidence: 0.99}, nil
}

func findingNodes(t *testing.T, ts *ToolSet) []*db.Node {
	t.Helper()
	nodes, err := ts.ts.ListByKindWithSources(db.KindFinding, 50)
	if err != nil {
		t.Fatal(err)
	}
	if err := ts.ts.PopulateFindingTrafficIDs(nodes); err != nil {
		t.Fatal(err)
	}
	return nodes
}

// A triage duplicate suggestion retains the observation and links it to the
// canonical row; force_register then keeps a genuinely distinct defect independent.
func TestReportFindingForceRegisterOverridesDuplicateLink(t *testing.T) {
	d := testDB(t)
	t.Cleanup(func() { _ = d.Close() })
	task, err := d.CreateTaskWithOptions("triage override", "exercise the duplicate override", db.TaskCreateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.DeleteTask(task.ID) })

	ts := NewToolSet(d.Exploration(task.ExplorationID), "worker-1")
	ts.SetTaskID(task.ID)
	body := `{"vulnclass":"sqli","severity":"high","summary":"GET /rest/products/search?q= is concatenated into SQL; UNION SELECT dumps Users."}`

	if res := callGuardTool(t, ts.addFinding(), body); res.IsError {
		t.Fatalf("first report_finding failed: %s", res.Flatten())
	}
	nodes := findingNodes(t, ts)
	if len(nodes) != 1 {
		t.Fatalf("findings after the first call = %d, want 1", len(nodes))
	}
	fid, nid := nodes[0].FindingID, nodes[0].ID
	if fid <= 0 || nid <= 0 {
		t.Fatalf("fixture ids = finding %d / node %d", fid, nid)
	}

	ts.SetTriageClient(dupTriageClient{target: fid})
	res := callGuardTool(t, ts.addFinding(), body)
	if res.IsError {
		t.Fatalf("duplicate report_finding returned an error: %s", res.Flatten())
	}
	text := res.Flatten()
	if !strings.Contains(text, `"duplicate_of":"`+strconv.FormatInt(fid, 10)+`"`) {
		t.Fatalf("second observation was not linked to the canonical finding: %s", text)
	}
	// The caller must be able to act on the answer: both ids, and the node id is
	// the one update_finding_report takes.
	var ans struct {
		DuplicateOf int64 `json:"duplicate_of,string"`
	}
	payload := text[strings.Index(text, "{"):]
	if err := json.Unmarshal([]byte(payload), &ans); err != nil {
		t.Fatalf("duplicate finding answer is not JSON: %v (%s)", err, text)
	}
	if ans.DuplicateOf != fid {
		t.Fatalf("duplicate_of = %d, want canonical finding %d", ans.DuplicateOf, fid)
	}
	if !strings.Contains(text, "linked to canonical finding "+strconv.FormatInt(fid, 10)) {
		t.Fatalf("answer does not explain the canonical link: %s", text)
	}
	if got := len(findingNodes(t, ts)); got != 2 {
		t.Fatalf("rows after repeated observation = %d, want 2", got)
	}

	// force_register is the way out: the same call now registers.
	forced := `{"force_register":true,"vulnclass":"sqli","severity":"high","summary":"GET /rest/products/search?q= is concatenated into SQL; UNION SELECT dumps Users."}`
	if res := callGuardTool(t, ts.addFinding(), forced); res.IsError {
		t.Fatalf("forced report_finding failed: %s", res.Flatten())
	} else if strings.Contains(res.Flatten(), "duplicate_not_registered") {
		t.Fatalf("force_register was ignored: %s", res.Flatten())
	}
	if got := len(findingNodes(t, ts)); got != 3 {
		t.Fatalf("rows after force_register = %d, want 3", got)
	}
	var bypass bool
	if err := d.QueryRow(`SELECT dedup_bypass FROM findings WHERE task_id=$1 ORDER BY id DESC LIMIT 1`, task.ID).Scan(&bypass); err != nil || !bypass {
		t.Fatalf("force_register row dedup_bypass=%t err=%v", bypass, err)
	}
}

// The parameter has to be advertised, or the model never learns the way out.
func TestReportFindingAdvertisesForceRegister(t *testing.T) {
	schema := NewToolSet(nil, "").addFinding().InputSchema()
	raw, err := json.Marshal(schema)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "force_register") {
		t.Fatalf("report_finding schema does not advertise force_register: %s", raw)
	}
}
