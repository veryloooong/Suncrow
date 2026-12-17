package sandbox

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
)

const taskNetworkPoolStatusTTL = 15 * time.Second

// TaskNetworkPoolStatus reports how many configured task-network slots are
// occupied by any Docker network overlapping the pool.
func (b *DockerBackend) TaskNetworkPoolStatus(ctx context.Context) (TaskNetworkPoolStatus, bool, error) {
	if b.poolErr != nil {
		return TaskNetworkPoolStatus{}, false, b.poolErr
	}
	if b.pool == nil {
		return TaskNetworkPoolStatus{}, false, nil
	}
	if status, ok := b.cachedTaskNetworkPoolStatus(); ok {
		return status, true, nil
	}
	b.poolStatusRefreshMu.Lock()
	defer b.poolStatusRefreshMu.Unlock()
	if status, ok := b.cachedTaskNetworkPoolStatus(); ok {
		return status, true, nil
	}

	b.poolStatusMu.Lock()
	gen := b.poolStatusGen
	b.poolStatusMu.Unlock()

	networks, err := b.listNetworks(ctx)
	if err != nil {
		return TaskNetworkPoolStatus{}, true, err
	}
	occupied := b.pool.occupied(existingNetworkPrefixes(networks))
	status := b.pool.status(occupied)
	b.poolStatusMu.Lock()
	if b.poolStatusGen == gen {
		b.poolStatus = status
		b.poolStatusAt = time.Now()
		b.poolStatusOK = true
	}
	b.poolStatusMu.Unlock()
	return status, true, nil
}

func (b *DockerBackend) cachedTaskNetworkPoolStatus() (TaskNetworkPoolStatus, bool) {
	b.poolStatusMu.Lock()
	defer b.poolStatusMu.Unlock()
	if b.poolStatusOK && time.Since(b.poolStatusAt) < taskNetworkPoolStatusTTL {
		return b.poolStatus, true
	}
	return TaskNetworkPoolStatus{}, false
}

func (b *DockerBackend) invalidateTaskNetworkPoolStatus() {
	b.poolStatusMu.Lock()
	b.poolStatusOK = false
	b.poolStatusGen++
	b.poolStatusMu.Unlock()
}

// SweepOrphanNetworks removes runner-managed task networks that have no
// attached containers and are not owned by an active in-memory task. It only
// considers networks whose name carries the configured task prefix and whose
// labels prove both runner ownership and the matching task ID.
func (b *DockerBackend) SweepOrphanNetworks(ctx context.Context) (int, error) {
	networks, err := b.listNetworks(ctx)
	if err != nil {
		return 0, err
	}

	removed := 0
	var errs []error
	for _, network := range networks {
		if err := ctx.Err(); err != nil {
			errs = append(errs, err)
			break
		}
		if !strings.HasPrefix(network.Name, b.cfg.TaskNetPrefix) ||
			network.Labels[LabelManagedBy] != ManagedByRunner {
			continue
		}
		taskID := strings.TrimPrefix(network.Name, b.cfg.TaskNetPrefix)
		if ValidateTaskID(taskID) != nil || network.Labels[LabelTask] != taskID {
			continue
		}
		didRemove, sweepErr := b.sweepOrphanNetwork(ctx, network, taskID)
		if sweepErr != nil {
			errs = append(errs, sweepErr)
			continue
		}
		if didRemove {
			removed++
		}
	}
	return removed, errors.Join(errs...)
}

func (b *DockerBackend) sweepOrphanNetwork(ctx context.Context, network dockerNetworkSummary, taskID string) (bool, error) {
	// Serialize one inspect/delete at a time with ensureNetwork, then re-check
	// active ownership under the lock. If ensureTask starts after this check it
	// must wait for networkMu, so it will inspect the deleted network and create
	// a fresh one instead of attaching to a network being removed.
	b.networkMu.Lock()
	defer b.networkMu.Unlock()
	b.mu.Lock()
	_, active := b.tasks[taskID]
	b.mu.Unlock()
	if active {
		return false, nil
	}
	ref := network.ID
	if ref == "" {
		ref = network.Name
	}
	info, found, err := b.inspectNetwork(ctx, ref)
	if err != nil {
		return false, fmt.Errorf("inspect orphan candidate %s: %w", network.Name, err)
	}
	if !found || len(info.Containers) > 0 {
		return false, nil
	}
	if info.Labels[LabelManagedBy] != ManagedByRunner || info.Labels[LabelTask] != taskID {
		return false, nil
	}
	deleteRef := info.ID
	if deleteRef == "" {
		deleteRef = ref
	}
	return b.removeNetworkRef(ctx, deleteRef)
}

var _ TaskNetworkPoolReporter = (*DockerBackend)(nil)
var _ OrphanNetworkSweeper = (*DockerBackend)(nil)
