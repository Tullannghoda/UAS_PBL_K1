package config

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"bakeorder/app/model"

	"github.com/hibiken/asynq"
)

// RedisOpt menyusun opsi koneksi Redis Asynq dari Config.
func RedisOpt(cfg *Config) asynq.RedisClientOpt {
	if cfg == nil {
		return asynq.RedisClientOpt{
			Addr:         "localhost:6379",
			DialTimeout:  2 * time.Second,
			ReadTimeout:  2 * time.Second,
			WriteTimeout: 2 * time.Second,
		}
	}
	return asynq.RedisClientOpt{
		Addr:         cfg.RedisAddr,
		Password:     cfg.RedisPassword,
		DB:           cfg.RedisDB,
		DialTimeout:  2 * time.Second,
		ReadTimeout:  2 * time.Second,
		WriteTimeout: 2 * time.Second,
	}
}

// NewWorkerServer menyiapkan server Asynq untuk memproses antrean notifikasi BakeOrder.
func NewWorkerServer(cfg *Config, logger *slog.Logger) *asynq.Server {
	concurrency := 5
	if cfg != nil && cfg.WorkerConcurrency > 0 {
		concurrency = cfg.WorkerConcurrency
	}

	return asynq.NewServer(RedisOpt(cfg), asynq.Config{
		Concurrency: concurrency,
		Queues:      map[string]int{model.QueueNotifications: 1},
		RetryDelayFunc: func(n int, err error, t *asynq.Task) time.Duration {
			return time.Duration((n+1)*2) * time.Second
		},
		ShutdownTimeout: 10 * time.Second,
		ErrorHandler: asynq.ErrorHandlerFunc(func(ctx context.Context, t *asynq.Task, err error) {
			retry, _ := asynq.GetRetryCount(ctx)
			maxRetry, _ := asynq.GetMaxRetry(ctx)
			if logger != nil {
				logger.Error("task_failed",
					slog.String("type", t.Type()),
					slog.String("attempt", fmt.Sprintf("%d/%d", retry+1, maxRetry+1)),
					slog.String("error", err.Error()),
				)
			}
		}),
	})
}
