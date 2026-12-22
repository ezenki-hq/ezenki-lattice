package task

import (
	"context"
	"encoding/json"
	"gorm.io/gorm"
	"sync"
)

type publishRequest struct {
	taskType string
	payload  []byte
	options  TaskOptions
	ctx      context.Context
	response chan PublishResult
}

// TaskPublisher is a module-scoped capability assigned by Task during Setup.
type TaskPublisher struct {
	requests   chan publishRequest
	ready      chan struct{}
	stopping   chan struct{}
	drained    chan struct{}
	mu         sync.Mutex
	stopped    bool
	stopErr    error
	senders    sync.WaitGroup
	stopOnce   sync.Once
	lifeCtx    context.Context
	lifeCancel context.CancelFunc
	txCalls    sync.WaitGroup
	txInsert   txInsertTaskFunc
}

func newTaskPublisher() *TaskPublisher {
	lifeCtx, lifeCancel := context.WithCancel(context.Background())
	return &TaskPublisher{requests: make(chan publishRequest, 64), ready: make(chan struct{}), stopping: make(chan struct{}), drained: make(chan struct{}), lifeCtx: lifeCtx, lifeCancel: lifeCancel}
}
func (p *TaskPublisher) markReady() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.stopped {
		select {
		case <-p.ready:
		default:
			close(p.ready)
		}
	}
}
func (p *TaskPublisher) stopAdmissions(cause error) {
	p.stopOnce.Do(func() {
		p.mu.Lock()
		p.stopped = true
		p.stopErr = cause
		close(p.stopping)
		p.mu.Unlock()
		p.senders.Wait()
		close(p.drained)
	})
}

// cancelOperations is called only after graceful drain expires or completes.
func (p *TaskPublisher) cancelOperations() { p.lifeCancel() }

func (p *TaskPublisher) admitTransaction() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.stopped {
		return false
	}
	p.txCalls.Add(1)
	return true
}
func (p *TaskPublisher) stopError() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.stopErr != nil {
		return p.stopErr
	}
	return ErrStopped
}
func (p *TaskPublisher) usable() bool {
	return p != nil && p.requests != nil && p.ready != nil && p.stopping != nil && p.drained != nil
}
func (p *TaskPublisher) admit() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.stopped {
		return false
	}
	p.senders.Add(1)
	return true
}

// Publish waits until Data confirms task persistence and returns the task ID.
func (p *TaskPublisher) Publish(ctx context.Context, taskType string, payload any, options *TaskOptions) (int64, error) {
	if !p.usable() {
		return 0, ErrNotReady
	}
	if ctx == nil {
		return 0, ErrInvalidInput
	}
	encoded, opts, err := snapshotTask(taskType, payload, options)
	if err != nil {
		return 0, err
	}
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	select {
	case <-p.ready:
	case <-ctx.Done():
		return 0, ctx.Err()
	case <-p.stopping:
		return 0, p.stopError()
	}
	if !p.admit() {
		return 0, p.stopError()
	}
	reply := make(chan PublishResult, 1)
	req := publishRequest{taskType: taskType, payload: encoded, options: opts, ctx: ctx, response: reply}
	select {
	case p.requests <- req:
		p.senders.Done()
	case <-ctx.Done():
		p.senders.Done()
		return 0, ctx.Err()
	case <-p.stopping:
		p.senders.Done()
		return 0, p.stopError()
	}
	select {
	case result := <-reply:
		return result.TaskID, result.Error
	case <-ctx.Done():
		return 0, ctx.Err()
	case <-p.stopping:
		return 0, ErrStopped
	}
}

// PublishAsync returns when the snapshotted request is accepted into the internal channel.
func (p *TaskPublisher) PublishAsync(ctx context.Context, taskType string, payload any, options *TaskOptions) error {
	if !p.usable() {
		return ErrNotReady
	}
	if ctx == nil {
		return ErrInvalidInput
	}
	encoded, opts, err := snapshotTask(taskType, payload, options)
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	select {
	case <-p.ready:
	case <-ctx.Done():
		return ctx.Err()
	case <-p.stopping:
		return p.stopError()
	}
	if !p.admit() {
		return p.stopError()
	}
	select {
	case p.requests <- publishRequest{taskType: taskType, payload: encoded, options: opts}:
		p.senders.Done()
		return nil
	case <-ctx.Done():
		p.senders.Done()
		return ctx.Err()
	case <-p.stopping:
		p.senders.Done()
		return p.stopError()
	}
}

type txInsertTaskFunc func(context.Context, *gorm.DB, string, json.RawMessage, TaskOptions) (int64, error)

// PublishTx inserts a task inside the caller's live Data transaction. The caller
// owns commit or rollback; success does not mean the transaction has committed.
func (p *TaskPublisher) PublishTx(ctx context.Context, tx *gorm.DB, taskType string, payload any, options *TaskOptions) (int64, error) {
	if !p.usable() || p.txInsert == nil {
		return 0, ErrNotReady
	}
	if ctx == nil || tx == nil {
		return 0, ErrInvalidInput
	}
	encoded, opts, err := snapshotTask(taskType, payload, options)
	if err != nil {
		return 0, err
	}
	if err = ctx.Err(); err != nil {
		return 0, err
	}
	select {
	case <-p.ready:
	case <-ctx.Done():
		return 0, ctx.Err()
	case <-p.stopping:
		return 0, p.stopError()
	}
	if !p.admitTransaction() {
		return 0, p.stopError()
	}
	defer p.txCalls.Done()
	insertCtx, cancel := context.WithCancel(ctx)
	stop := context.AfterFunc(p.lifeCtx, cancel)
	defer func() { stop(); cancel() }()
	id, err := p.txInsert(insertCtx, tx, taskType, encoded, opts)
	return id, err
}
