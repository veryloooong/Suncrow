package server

import (
	"context"
	"strings"

	"github.com/LCUstiEcho/suncrow/agent"
	"github.com/LCUstiEcho/suncrow/intercept"
)

// assetProbeContext is the context every panel-side HTTP asset probe must use.
// Target-gate scope alone is not enough: in SUNCROW_SANDBOX=required mode the
// enrich engine also reads the task's sandbox egress policy from the context.
// Without that metadata the policy is empty and every probe is denied, even
// when the task scope grants the domain.
func (s *Server) assetProbeContext(task *Task) context.Context {
	ctx := context.Background()
	if s == nil || task == nil {
		return ctx
	}
	info := agent.SandboxRunInfo{}
	if s.m != nil && s.m.pg != nil {
		taskID := strings.TrimSpace(task.ID)
		if taskID != "" {
			info = taskSandboxRunInfo(s.m.pg, s.dataDir, taskID)
			info.ResolveScope = func() ([]string, []string) {
				fresh := taskSandboxRunInfo(s.m.pg, s.dataDir, taskID)
				return fresh.ScopeDomains, fresh.ScopeCIDRs
			}
			info.ResolveDeny = func() ([]string, []string) {
				fresh := taskSandboxRunInfo(s.m.pg, s.dataDir, taskID)
				return fresh.DenyDomains, fresh.DenyCIDRs
			}
		}
	}
	return withAssetProbeContext(ctx, task, info)
}

func withAssetProbeContext(ctx context.Context, task *Task, info agent.SandboxRunInfo) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	if info.TaskID != "" || len(info.ScopeDomains) > 0 || len(info.ScopeCIDRs) > 0 {
		ctx = agent.WithSandboxRunInfo(ctx, info)
	}
	if task == nil {
		return ctx
	}
	return intercept.WithTargetScope(ctx, task.targetScope(intercept.DefaultTargetWaitBound))
}
