package task

import (
	"context"
	"fmt"
	"github.com/ezenki-hq/ezenki-lattice/data"
	"time"
)

func (s *taskStore) recoverExpired(ctx context.Context, owners []string, limit int) (int64, error) {
	if limit <= 0 || len(owners) == 0 {
		return 0, nil
	}
	now, err := data.DatabaseTime(ctx, s.db)
	if err != nil {
		return 0, err
	}
	var candidates []taskRecord
	if err = s.db.WithContext(ctx).Where("status = ? AND module IN ? AND lease_expires_at <= ?", taskRunning, owners, now).Order("id").Limit(limit).Find(&candidates).Error; err != nil {
		return 0, err
	}
	var recovered int64
	for _, r := range candidates {
		updates := map[string]any{"LastError": "execution lease expired", "ClaimToken": "", "LeaseExpiresAt": nil, "FinishedAt": nil}
		if r.MaxAttempts > 0 && r.Attempts >= r.MaxAttempts {
			updates["Status"] = taskFailed
			updates["FinishedAt"] = now
		} else {
			updates["Status"] = taskPending
			eligible, e := data.DatabaseTimeAfter(s.db, retryDelay(r.Attempts, r.RetryDelays))
			if e != nil {
				return recovered, e
			}
			updates["NextEligibleAt"] = eligible
		}
		var changed []taskRecord
		n, e := data.FindAndUpdate(s.db.WithContext(ctx).Model(&taskRecord{}).Where("id = ? AND status = ? AND module = ? AND claim_token = ? AND attempts = ? AND lease_expires_at <= ?", r.ID, taskRunning, r.Module, r.ClaimToken, r.Attempts, now).Order("id"), &changed, updates, 1)
		if e != nil {
			return recovered, e
		}
		recovered += n
	}
	return recovered, nil
}
func (s *taskStore) cleanup(ctx context.Context, limit int) (int64, error) {
	if limit <= 0 {
		return 0, nil
	}
	now, err := data.DatabaseTime(ctx, s.db)
	if err != nil {
		return 0, err
	}
	var deleted int64
	remaining := limit
	for _, policy := range []struct {
		status    string
		retention int64
	}{{taskCompleted, int64(s.config.CompletedRetention)}, {taskFailed, int64(s.config.FailedRetention)}} {
		if remaining <= 0 {
			break
		}
		if policy.retention <= 0 {
			continue
		}
		cutoff := now.Add(-time.Duration(policy.retention))
		n, e := data.DeleteBatch(s.db.WithContext(ctx).Model(&taskRecord{}).Where("status = ? AND finished_at < ?", policy.status, cutoff).Order("finished_at ASC, id ASC"), remaining)
		if e != nil {
			return deleted, e
		}
		deleted += n
		remaining -= int(n)
	}
	return deleted, nil
}
func validateOwners(owners []string) error {
	for _, owner := range owners {
		if owner == "" {
			return fmt.Errorf("empty task owner")
		}
	}
	return nil
}
