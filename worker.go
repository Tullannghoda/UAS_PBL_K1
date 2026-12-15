package main

import (
	"context"
	"log/slog"
	"time"

	"bakeorder/app/model"
	"bakeorder/app/repository"
	"bakeorder/app/service"
	"bakeorder/config"
	"bakeorder/helper"

	"github.com/hibiken/asynq"
	"github.com/jackc/pgx/v5/pgxpool"
)

func startWorker(ctx context.Context, cfg *config.Config, logger *slog.Logger, pgPool *pgxpool.Pool) func() {
	mailer, err := helper.NewLogMailer(
		cfg.MailLogFile,
		time.Duration(cfg.MailerDelayMS)*time.Millisecond,
		cfg.MailerFailEvery,
	)
	if err != nil {
		logger.Error("gagal menyiapkan mailer", slog.String("error", err.Error()))
		return nil
	}

	outboxRepo := repository.NewOutboxRepository(pgPool)
	userRepo := repository.NewUserRepository(pgPool)
	notifRepo := repository.NewNotificationRepository(pgPool)

	client := asynq.NewClient(config.RedisOpt(cfg))
	relay := service.NewOutboxRelay(
		outboxRepo,
		client,
		logger,
		time.Duration(cfg.RelayIntervalMS)*time.Millisecond,
		cfg.RelayBatch,
	)

	worker := service.NewNotificationWorker(userRepo, notifRepo, mailer, logger)

	mux := asynq.NewServeMux()
	mux.HandleFunc(model.TaskSendNotification, worker.HandleSend)

	srv := config.NewWorkerServer(cfg, logger)
	if err := srv.Start(mux); err != nil {
		_ = client.Close()
		logger.Error("gagal menyalakan worker asynq", slog.String("error", err.Error()))
		return nil
	}

	relayCtx, cancelRelay := context.WithCancel(ctx)
	relayDone := make(chan struct{})
	go func() {
		defer close(relayDone)
		relay.Run(relayCtx)
	}()

	logger.Info("worker outbox dan asynq aktif", slog.Int("concurrency", cfg.WorkerConcurrency))

	return func() {
		cancelRelay()
		<-relayDone
		srv.Shutdown()
		_ = client.Close()
		logger.Info("worker berhenti dengan rapi")
	}
}
