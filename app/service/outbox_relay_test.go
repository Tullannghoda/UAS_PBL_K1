package service

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	"bakeorder/app/model"
	"bakeorder/app/repository"

	"github.com/hibiken/asynq"
)

type fakeOutboxRepo struct {
	events      []model.OutboxEvent
	publishedID []int64
}

func (f *fakeOutboxRepo) Insert(_ context.Context, _ string, _ any) error { return nil }
func (f *fakeOutboxRepo) InsertWithExec(_ context.Context, _ repository.SQLExecutor, _ string, _ any) error {
	return nil
}

func (f *fakeOutboxRepo) RunBatchTx(_ context.Context, _ int, fn func(events []model.OutboxEvent) ([]int64, error)) error {
	ids, err := fn(f.events)
	f.publishedID = append(f.publishedID, ids...)
	return err
}

type fakeEnqueuer struct {
	failAt int
	calls  int
	tasks  []*asynq.Task
}

func (q *fakeEnqueuer) Enqueue(task *asynq.Task, _ ...asynq.Option) (*asynq.TaskInfo, error) {
	q.calls++
	if q.failAt > 0 && q.calls == q.failAt {
		return nil, errors.New("redis down")
	}
	q.tasks = append(q.tasks, task)
	return &asynq.TaskInfo{ID: "ok"}, nil
}

func TestOutboxRelayOncePartialAndFullBatch(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	repo := &fakeOutboxRepo{
		events: []model.OutboxEvent{
			{ID: 11, EventType: model.EventOrderCreated, Payload: []byte(`{"order_id":1}`)},
			{ID: 12, EventType: model.EventOrderStatusChanged, Payload: []byte(`{"order_id":1}`)},
		},
	}

	queue := &fakeEnqueuer{failAt: 2}
	relay := NewOutboxRelay(repo, queue, logger, time.Second, 10)

	n, err := relay.RelayOnce(context.Background())
	if err == nil {
		t.Fatal("expected error when second enqueue fails")
	}
	if n != 1 || len(repo.publishedID) != 1 || repo.publishedID[0] != 11 {
		t.Fatalf("expected only id=11 marked published before failure, got n=%d published=%v", n, repo.publishedID)
	}
}
