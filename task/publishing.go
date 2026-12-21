package task

import (
	"context"
	"encoding/json"
	"log"
)

type insertTaskFunc func(context.Context, string, string, json.RawMessage, TaskOptions) (int64, error)

func runPublisher(ctx context.Context, owner string, p *TaskPublisher, insert insertTaskFunc) error {
	for {
		select {
		case req := <-p.requests:
			publishOne(ctx, owner, req, insert)
		case <-p.drained:
			for {
				select {
				case req := <-p.requests:
					publishOne(ctx, owner, req, insert)
				default:
					return nil
				}
			}
		case <-ctx.Done():
			p.stopAdmissions(ctx.Err())
			return ctx.Err()
		}
	}
}
func publishOne(lifetime context.Context, owner string, req publishRequest, insert insertTaskFunc) {
	ctx := lifetime
	if req.response != nil {
		if err := req.ctx.Err(); err != nil {
			req.response <- PublishResult{Error: err}
			return
		}
		var cancel context.CancelFunc
		ctx, cancel = context.WithCancel(req.ctx)
		stop := context.AfterFunc(lifetime, cancel)
		defer func() { stop(); cancel() }()
	}
	id, err := insert(ctx, owner, req.taskType, req.payload, req.options)
	if req.response != nil {
		req.response <- PublishResult{TaskID: id, Error: err}
		return
	}
	if err != nil {
		log.Printf("task publish failed: module=%q type=%q error=%v", owner, req.taskType, err)
	}
}
