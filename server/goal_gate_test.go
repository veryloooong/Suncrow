package server

import (
	"net/http"
	"testing"
)

func TestGoalGateAcceptsShortAndTargetlessGoals(t *testing.T) {
	for _, goal := range []string{"获取管理员权限", "再审一次", "Find bugs"} {
		if err := goalGateCheck(goal); err != nil {
			t.Errorf("goalGateCheck(%q) = %v, want nil", goal, err)
		}
	}
	for _, goal := range []string{"", "   ", "\n\t"} {
		if err := goalGateCheck(goal); err == nil {
			t.Errorf("goalGateCheck(%q) = nil, want error", goal)
		}
	}
}

// A goal is the objective, not the target inventory: the target can live in the
// description, linked companies/tasks, or scope added later. Creating a task
// must not require a domain or a minimum length in the goal text.
func TestCreateTaskAllowsGoalWithoutDomain(t *testing.T) {
	g := newGateServer(t)
	for _, goal := range []string{"获取管理员权限", "Check the login flow for authorization bypass"} {
		code, body := g.do(t, "POST", "/api/tasks", `{"description":"目标任务","goal":"`+goal+`"}`)
		id, _ := body["id"].(string)
		if code != http.StatusCreated || id == "" {
			t.Fatalf("create with goal %q: status=%d body=%v", goal, code, body)
		}
		g.cleanupTask(t, id)
	}
}

func TestCreateTaskRequiresGoal(t *testing.T) {
	g := newGateServer(t)
	code, body := g.do(t, "POST", "/api/tasks", `{"description":"目标任务","goal":"   "}`)
	if code != http.StatusBadRequest {
		t.Fatalf("empty goal: status=%d body=%v, want 400", code, body)
	}
}
