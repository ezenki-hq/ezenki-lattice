package task

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"time"

	"github.com/ezenki-hq/ezenki-lattice/data"
	"gorm.io/gorm"
)

type taskStore struct {
	db     *gorm.DB
	config Config
}

func newTaskStore(db *gorm.DB, config Config) (*taskStore, error) {
	if db == nil || db.Dialector == nil {
		return nil, fmt.Errorf("task store requires Data database")
	}
	return &taskStore{db: db, config: config}, nil
}
func (s *taskStore) insert(ctx context.Context, owner, typ string, payload json.RawMessage, opts TaskOptions) (int64, error) {
	var id int64
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error { var e error; id, e = s.insertTx(ctx, tx, owner, typ, payload, opts); return e })
	return id, err
}
func (s *taskStore) insertTx(ctx context.Context, tx *gorm.DB, owner, typ string, payload json.RawMessage, opts TaskOptions) (int64, error) {
	tx = tx.WithContext(ctx)
	if err := data.RequireTransaction(s.db, tx); err != nil {
		return 0, err
	}
	now, err := data.DatabaseTime(ctx, tx)
	if err != nil {
		return 0, err
	}
	eligible := now
	if !opts.ScheduledAt.IsZero() {
		eligible = opts.ScheduledAt.UTC()
	}
	record := taskRecord{Module: owner, Type: typ, Payload: append(json.RawMessage(nil), payload...), Status: taskPending, MaxAttempts: opts.MaxAttempts, RetryDelays: append([]time.Duration(nil), opts.RetryDelays...), Priority: opts.Priority, NextEligibleAt: eligible}
	if err = tx.WithContext(ctx).Create(&record).Error; err != nil {
		return 0, err
	}
	if err = data.Notify(tx, "lattice_task_ready", owner); err != nil {
		return 0, err
	}
	return record.ID, nil
}
func (s *taskStore) claim(ctx context.Context, owners []string, limit int) ([]taskRecord, error) {
	out := make([]taskRecord, 0, limit)
	if limit <= 0 || len(owners) == 0 {
		return out, nil
	}
	now, err := data.DatabaseNow(s.db)
	if err != nil {
		return nil, err
	}
	lease, err := data.DatabaseTimeAfter(s.db, s.config.LeaseDuration)
	if err != nil {
		return nil, err
	}
	for len(out) < limit {
		token := make([]byte, 16)
		if _, err = rand.Read(token); err != nil {
			return out, err
		}
		var rows []taskRecord
		q := s.db.WithContext(ctx).Model(&taskRecord{}).Where("status = ? AND module IN ? AND next_eligible_at <= ?", taskPending, owners, now).Order("priority ASC, next_eligible_at ASC, id ASC")
		n, e := data.FindAndUpdate(q, &rows, map[string]any{"Status": taskRunning, "Attempts": gorm.Expr("attempts + 1"), "RetryCount": gorm.Expr("attempts"), "LastAttemptedAt": now, "LeaseExpiresAt": lease, "ClaimToken": hex.EncodeToString(token)}, 1)
		if e != nil {
			return out, e
		}
		if n == 0 {
			return out, nil
		}
		rows[0].RetryCount = rows[0].Attempts - 1
		out = append(out, rows...)
	}
	return out, nil
}

func (s *taskStore) renew(ctx context.Context, record taskRecord) (bool, error) {
	now, err := data.DatabaseTime(ctx, s.db)
	if err != nil {
		return false, err
	}
	next, err := data.DatabaseTimeAfter(s.db, s.config.LeaseDuration)
	if err != nil {
		return false, err
	}
	var changed []taskRecord
	n, err := data.FindAndUpdate(s.db.WithContext(ctx).Model(&taskRecord{}).Where("id = ? AND status = ? AND claim_token = ? AND lease_expires_at > ?", record.ID, taskRunning, record.ClaimToken, now).Order("id"), &changed, map[string]any{"LeaseExpiresAt": next}, 1)
	return n == 1, err
}

func (s *taskStore) finish(ctx context.Context, record taskRecord, result error) (bool, error) {
	now, err := data.DatabaseTime(ctx, s.db)
	if err != nil {
		return false, err
	}
	updates := map[string]any{"ClaimToken": "", "LeaseExpiresAt": nil, "FinishedAt": nil}
	if result == nil {
		updates["Status"] = taskCompleted
		updates["FinishedAt"] = now
	} else {
		updates["LastError"] = result.Error()
		if record.MaxAttempts > 0 && record.Attempts >= record.MaxAttempts {
			updates["Status"] = taskFailed
			updates["FinishedAt"] = now
		} else {
			updates["Status"] = taskPending
			delay := retryDelay(record.Attempts, record.RetryDelays)
			eligible, e := data.DatabaseTimeAfter(s.db, delay)
			if e != nil {
				return false, e
			}
			updates["NextEligibleAt"] = eligible
		}
	}
	var changed []taskRecord
	n, err := data.FindAndUpdate(s.db.WithContext(ctx).Model(&taskRecord{}).Where("id = ? AND status = ? AND claim_token = ? AND lease_expires_at > ?", record.ID, taskRunning, record.ClaimToken, now).Order("id"), &changed, updates, 1)
	return n == 1, err
}
