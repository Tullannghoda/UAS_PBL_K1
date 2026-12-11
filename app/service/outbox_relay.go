package service

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"

	"bakeorder/app/model"
	"bakeorder/app/repository"

	"github.com/hibiken/asynq"
)

type TaskEnqueuer interface {
	Enqueue(task *asynq.Task, opts ...asynq.Option) (*asynq.TaskInfo, error)
}

type OutboxRelay struct {
	outbox   repository.OutboxRepository
	queue    TaskEnqueuer
	logger   *slog.Logger
	interval time.Duration
	batch    int
}

func NewOutboxRelay(
	outbox repository.OutboxRepository,
	queue TaskEnqueuer,
	logger *slog.Logger,
	interval time.Duration,
	batch int,
) *OutboxRelay {
	if interval <= 0 {
		interval = time.Second
	}
	if batch <= 0 {
		batch = 100
	}
	return &OutboxRelay{
		outbox:   outbox,
		queue:    queue,
		logger:   logger,
		interval: interval,
		batch:    batch,
	}
}

func (r *OutboxRelay) Run(ctx context.Context) {
	ticker := time.NewTicker(r.interval)
	defer ticker.Stop()

	for {
		n, err := r.RelayOnce(ctx)
		if err != nil {
			if r.logger != nil {
				r.logger.Warn("relay_delayed",
					slog.Int("published", n),
					slog.String("error", err.Error()),
				)
			}
		} else if n > 0 && r.logger != nil {
			r.logger.Info("relay_done", slog.Int("published", n))
		}

		if err == nil && n == r.batch && ctx.Err() == nil {
			continue
		}

		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (r *OutboxRelay) RelayOnce(ctx context.Context) (int, error) {
	var published int

	err := r.outbox.RunBatchTx(ctx, r.batch, func(events []model.OutboxEvent) ([]int64, error) {
		ids := make([]int64, 0, len(events))
		for _, e := range events {
			jobBytes, err := json.Marshal(model.NotificationJob{
				OutboxID:  e.ID,
				EventType: e.EventType,
				Payload:   e.Payload,
			})
			if err != nil {
				return ids, fmt.Errorf("marshal job outbox %d: %w", e.ID, err)
			}

			task := asynq.NewTask(model.TaskSendNotification, jobBytes)
			_, err = r.queue.Enqueue(
				task,
				asynq.Queue(model.QueueNotifications),
				asynq.TaskID(fmt.Sprintf("outbox-%d", e.ID)),
				asynq.MaxRetry(5),
			)
			if err != nil {
				return ids, fmt.Errorf("enqueue outbox %d: %w", e.ID, err)
			}

			ids = append(ids, e.ID)
			published++
		}
		return ids, nil
	})

	return published, err
}
