package task

import (
	"context"
	"encoding/json"
	"errors"
	"log"
)

type insertTaskFunc func(context.Context, string, string, json.RawMessage, TaskOptions) (int64, error)

func runPublisher(ctx context.Context, owner string, p *TaskPublisher, insert insertTaskFunc) error {
	var drainErr error
	draining := false
	for {
		if !draining {
			select {
			case <-p.stopping:
				draining = true
			default:
			}
		}
		if draining {
			select {
			case req := <-p.requests:
				if err := publishOne(ctx, owner, req, insert); err != nil && req.response == nil {
					drainErr = errors.Join(drainErr, err)
				}
			case <-p.drained:
				for {
					select {
					case req := <-p.requests:
						if err := publishOne(ctx, owner, req, insert); err != nil && req.response == nil {
							drainErr = errors.Join(drainErr, err)
						}
					default:
						return drainErr
					}
				}
			}
			continue
		}
		select {
		case req := <-p.requests:
			if err := publishOne(ctx, owner, req, insert); err != nil && req.response == nil {
				select {
				case <-p.stopping:
					drainErr = errors.Join(drainErr, err)
					draining = true
				default:
				}
			}
		case <-p.stopping:
			draining = true
		case <-ctx.Done():
			p.stopAdmissions(ctx.Err())
			drainErr = errors.Join(drainErr, ctx.Err())
			draining = true
		}
	}
}
func publishOne(lifetime context.Context, owner string, req publishRequest, insert insertTaskFunc) error {
	ctx := lifetime
	if req.response != nil {
		if err := req.ctx.Err(); err != nil {
			req.response <- PublishResult{Error: err}
			return err
		}
		var cancel context.CancelFunc
		ctx, cancel = context.WithCancel(req.ctx)
		stop := context.AfterFunc(lifetime, cancel)
		defer func() { stop(); cancel() }()
	}
	id, err := insert(ctx, owner, req.taskType, req.payload, req.options)
	if req.response != nil {
		req.response <- PublishResult{TaskID: id, Error: err}
		return err
	}
	if err != nil {
		log.Printf("task publish failed: module=%q type=%q error=%v", owner, req.taskType, err)
	}
	return err
}
