package service

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	"bakeorder/app/model"
	"bakeorder/app/repository"
	"bakeorder/helper"

	"github.com/hibiken/asynq"
)

type fakeNotifRepo struct {
	claimed map[int64]model.Notification
	byUser  []model.Notification
}

func newFakeNotifRepo() *fakeNotifRepo {
	return &fakeNotifRepo{claimed: make(map[int64]model.Notification)}
}

func (f *fakeNotifRepo) ClaimAndRun(_ context.Context, n model.Notification, sendFn func() error) (bool, error) {
	if _, exists := f.claimed[n.OutboxID]; exists {
		return true, nil
	}
	if err := sendFn(); err != nil {
		return false, err
	}
	f.claimed[n.OutboxID] = n
	return false, nil
}

func (f *fakeNotifRepo) FindByUser(_ context.Context, _ int64, _ int) ([]model.Notification, error) {
	return f.byUser, nil
}

type fakeMailer struct {
	err  error
	sent []model.Message
}

func (m *fakeMailer) Send(_ context.Context, msg model.Message) error {
	if m.err != nil {
		return m.err
	}
	m.sent = append(m.sent, msg)
	return nil
}

func TestBuildOrderMessage(t *testing.T) {
	pickup := time.Date(2026, 12, 12, 14, 0, 0, 0, time.UTC)
	ev := model.OrderNotificationEvent{
		OrderID:      10,
		OrderCode:    "BO-2026-0010",
		UserID:       2,
		CustomerName: "Budi",
		Status:       "in_production",
		TotalPrice:   250000,
		PickupAt:     pickup,
		Note:         "Mulai panggang",
	}

	for _, eventType := range []string{
		model.EventOrderCreated,
		model.EventOrderStatusChanged,
		model.EventOrderCancelled,
	} {
		msg, err := BuildOrderMessage(eventType, ev, "budi@example.com")
		if err != nil {
			t.Fatalf("BuildOrderMessage(%s) error: %v", eventType, err)
		}
		if msg.To != "budi@example.com" || msg.Subject == "" || msg.Body == "" {
			t.Fatalf("incomplete message for %s: %+v", eventType, msg)
		}
	}

	if _, err := BuildOrderMessage("unknown.event", ev, "budi@example.com"); !errors.Is(err, errUnknownOutboxEvent) {
		t.Fatalf("expected errUnknownOutboxEvent, got %v", err)
	}
}

func TestNotificationWorkerIdempotencyAndFailures(t *testing.T) {
	users := newMemUserRepo()
	createdUser, _ := users.Create(context.Background(), model.User{
		Name: "Budi", Username: "budi", Email: "budi@example.com", Role: model.RoleCustomer, IsActive: true,
	})

	notifs := newFakeNotifRepo()
	mailer := &fakeMailer{}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	worker := NewNotificationWorker(users, notifs, mailer, logger)

	eventBytes, _ := json.Marshal(model.OrderNotificationEvent{
		OrderID: 1, OrderCode: "BO-001", UserID: createdUser.ID, CustomerName: "Budi", Status: "pending",
		TotalPrice: 150000, PickupAt: time.Now().Add(5 * time.Hour),
	})
	jobBytes, _ := json.Marshal(model.NotificationJob{
		OutboxID:  99,
		EventType: model.EventOrderCreated,
		Payload:   eventBytes,
	})
	task := asynq.NewTask(model.TaskSendNotification, jobBytes)

	// Eksekusi pertama mengirim tepat 1 email.
	if err := worker.HandleSend(context.Background(), task); err != nil {
		t.Fatalf("first HandleSend error: %v", err)
	}
	if len(mailer.sent) != 1 {
		t.Fatalf("sent count = %d, want 1", len(mailer.sent))
	}

	// Eksekusi kedua untuk outbox_id sama harus idempoten (tidak kirim ulang).
	if err := worker.HandleSend(context.Background(), task); err != nil {
		t.Fatalf("second HandleSend error: %v", err)
	}
	if len(mailer.sent) != 1 {
		t.Fatalf("expected idempotent delivery, sent count = %d", len(mailer.sent))
	}

	// Permanent failure membungkus asynq.SkipRetry.
	permWorker := NewNotificationWorker(users, newFakeNotifRepo(), &fakeMailer{err: helper.ErrPermanentDelivery}, logger)
	err := permWorker.HandleSend(context.Background(), task)
	if !errors.Is(err, asynq.SkipRetry) {
		t.Fatalf("expected asynq.SkipRetry on permanent failure, got %v", err)
	}

	// Temporary failure TIDAK membungkus asynq.SkipRetry agar Asynq melakukan retry.
	tempWorker := NewNotificationWorker(users, newFakeNotifRepo(), &fakeMailer{err: helper.ErrTemporaryDelivery}, logger)
	err = tempWorker.HandleSend(context.Background(), task)
	if err == nil || errors.Is(err, asynq.SkipRetry) {
		t.Fatalf("expected retryable error on temporary failure, got %v", err)
	}

	// User tidak ditemukan membungkus asynq.SkipRetry.
	missingUserJob, _ := json.Marshal(model.NotificationJob{
		OutboxID:  100,
		EventType: model.EventOrderCreated,
		Payload:   []byte(`{"user_id":9999}`),
	})
	err = worker.HandleSend(context.Background(), asynq.NewTask(model.TaskSendNotification, missingUserJob))
	if !errors.Is(err, asynq.SkipRetry) && !errors.Is(err, repository.ErrUserNotFound) {
		t.Fatalf("expected SkipRetry for missing user, got %v", err)
	}
}
