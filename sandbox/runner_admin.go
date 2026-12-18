package sandbox

import (
	"encoding/json"
	"io"
	"net/http"
)

func (rs *RunnerServer) handleSandboxInventory(w http.ResponseWriter, r *http.Request) {
	rs.writeSandboxInventory(w, r)
}

func (rs *RunnerServer) handleTaskSandboxInventory(w http.ResponseWriter, r *http.Request) {
	taskID := r.PathValue("id")
	if err := ValidateTaskID(taskID); err != nil {
		writeRunnerErr(w, http.StatusBadRequest, err.Error())
		return
	}
	rs.writeSandboxInventory(w, r)
}

func (rs *RunnerServer) writeSandboxInventory(w http.ResponseWriter, r *http.Request) {
	provider, ok := rs.backend.(SandboxInventoryProvider)
	if !ok {
		writeRunnerError(w, http.StatusNotImplemented, "unsupported", "sandbox inventory is not supported by this backend")
		return
	}
	taskID := r.PathValue("id")
	withStats := r.URL.Query().Get("stats") == "1"
	resp, err := provider.SandboxInventory(r.Context(), taskID, withStats)
	if err != nil {
		rs.writeBackendErr(w, err)
		return
	}
	resp.Version = rs.version
	if resp.Containers == nil {
		resp.Containers = []SandboxContainerInfo{}
	}
	writeRunnerJSON(w, http.StatusOK, resp)
}

func (rs *RunnerServer) handleRecreateTaskSandbox(w http.ResponseWriter, r *http.Request) {
	taskID := r.PathValue("id")
	if err := ValidateTaskID(taskID); err != nil {
		writeRunnerErr(w, http.StatusBadRequest, err.Error())
		return
	}
	controller, ok := rs.backend.(TaskSandboxController)
	if !ok {
		writeRunnerError(w, http.StatusNotImplemented, "unsupported", "sandbox recreate is not supported by this backend")
		return
	}
	var req struct {
		ClearWorkspace bool `json:"clear_workspace"`
	}
	dec := json.NewDecoder(io.LimitReader(r.Body, 64<<10))
	if err := dec.Decode(&req); err != nil && err != io.EOF {
		writeRunnerErr(w, http.StatusBadRequest, "invalid json: "+err.Error())
		return
	}
	if err := controller.RecreateTaskSandbox(r.Context(), taskID, req.ClearWorkspace); err != nil {
		rs.writeBackendErr(w, err)
		return
	}
	writeRunnerJSON(w, http.StatusOK, SandboxTaskRecreateResponse{
		OK:             true,
		TaskID:         taskID,
		ClearWorkspace: req.ClearWorkspace,
	})
}

func (rs *RunnerServer) handlePruneSandboxes(w http.ResponseWriter, r *http.Request) {
	pruner, ok := rs.backend.(SandboxPruner)
	if !ok {
		writeRunnerError(w, http.StatusNotImplemented, "unsupported", "sandbox prune is not supported by this backend")
		return
	}
	res, err := pruner.PruneSandboxes(r.Context())
	if err != nil {
		rs.writeBackendErr(w, err)
		return
	}
	writeRunnerJSON(w, http.StatusOK, res)
}
