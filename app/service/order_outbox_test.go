package service

import (
	"context"
	"testing"
	"time"

	"bakeorder/app/model"
	"bakeorder/app/repository"

	"github.com/jackc/pgx/v5"
)

type spyOrderOutbox struct {
	events []string
	last   model.OrderNotificationEvent
}

func (s *spyOrderOutbox) Insert(_ context.Context, _ string, _ any) error { return nil }
func (s *spyOrderOutbox) RunBatchTx(_ context.Context, _ int, _ func([]model.OutboxEvent) ([]int64, error)) error {
	return nil
}
func (s *spyOrderOutbox) InsertWithExec(_ context.Context, _ repository.SQLExecutor, eventType string, event any) error {
	s.events = append(s.events, eventType)
	if ev, ok := event.(model.OrderNotificationEvent); ok {
		s.last = ev
	}
	return nil
}

type stubOrderTxManager struct{}

func (m *stubOrderTxManager) WithTx(_ context.Context, fn func(tx pgx.Tx) error) error {
	return fn(nil)
}
func (m *stubOrderTxManager) WithTxOnce(_ context.Context, fn func(tx pgx.Tx) error) error {
	return fn(nil)
}

type stubOrderRepo struct {
	orderResponse *model.OrderResponse
}

func (r *stubOrderRepo) WithTx(_ repository.DBTX) repository.OrderRepository { return r }
func (r *stubOrderRepo) GetProductPricing(_ context.Context, productID int64, _ *int64, _ []int64) (*model.ProductPricing, error) {
	return &model.ProductPricing{
		ProductID: productID, BasePrice: 100000, MinOrderQty: 1,
		CategoryID: 1, BaseLeadTimeHours: 4,
	}, nil
}
func (r *stubOrderRepo) GetCategoryLoad(_ context.Context, _ int64, _ time.Time) (int, error) {
	return 0, nil
}
func (r *stubOrderRepo) LockCategoryLoad(_ context.Context, _ int64, _ time.Time) (int, int, error) {
	return 0, 0, nil
}
func (r *stubOrderRepo) IncrementCategoryLoad(_ context.Context, _ int64, _ time.Time) error {
	return nil
}
func (r *stubOrderRepo) Create(_ context.Context, order *model.Order, _ []model.OrderItemWithToppings) error {
	order.ID = 77
	return nil
}
func (r *stubOrderRepo) GetByID(_ context.Context, _ int64) (*model.OrderResponse, error) {
	return r.orderResponse, nil
}
func (r *stubOrderRepo) GetByCode(_ context.Context, _ string) (*model.OrderResponse, error) {
	return r.orderResponse, nil
}
func (r *stubOrderRepo) GetMine(_ context.Context, _ int64, _ int64, _ int) ([]model.OrderResponse, error) {
	return nil, nil
}
func (r *stubOrderRepo) List(_ context.Context, _ string, _ *time.Time, _ int64, _ int) ([]model.OrderResponse, error) {
	return nil, nil
}
func (r *stubOrderRepo) UpdateStatus(_ context.Context, _ int64, _ string, _ int64, _ string, _ int64) error {
	return nil
}
func (r *stubOrderRepo) Cancel(_ context.Context, _ int64, _ int64, _ string) error {
	return nil
}
func (r *stubOrderRepo) ConfirmPayment(_ context.Context, _ int64, _ model.ConfirmPaymentRequest, _ int64) error {
	return nil
}

func TestOrderServicePublishesOutboxEvents(t *testing.T) {
	uid := int64(5)
	fixedNow := time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC)

	repo := &stubOrderRepo{
		orderResponse: &model.OrderResponse{
			Order: model.Order{
				ID:           77,
				OrderCode:    "BO-20261216-ABCD",
				UserID:       &uid,
				CustomerName: "Budi",
				Status:       "pending",
				TotalPrice:   100000,
				PickupAt:     fixedNow.Add(5 * time.Hour),
				Version:      1,
			},
		},
	}
	outbox := &spyOrderOutbox{}
	svc := NewOrderService(repo, &stubOrderTxManager{})
	svc.SetOutbox(outbox)
	svc.now = func() time.Time { return fixedNow }

	// 1. Create
	created, err := svc.Create(context.Background(), model.CreateOrderRequest{
		CustomerName:  "Budi",
		CustomerPhone: "08123456789",
		PickupAt:      fixedNow.Add(5 * time.Hour),
		Items:         []model.OrderItemRequest{{ProductID: 1, Quantity: 1}},
	}, &uid, nil)
	if err != nil {
		t.Fatalf("Create failed: %v", err)
	}
	if created.ID != 77 {
		t.Fatalf("expected ID 77, got %d", created.ID)
	}

	// 2. UpdateStatus
	if err := svc.UpdateStatus(context.Background(), 77, "confirmed", 2, "Mulai diproses", 1); err != nil {
		t.Fatalf("UpdateStatus failed: %v", err)
	}

	// 3. Cancel
	if err := svc.Cancel(context.Background(), 77, uid, "Batal"); err != nil {
		t.Fatalf("Cancel failed: %v", err)
	}

	want := []string{model.EventOrderCreated, model.EventOrderStatusChanged, model.EventOrderCancelled}
	if len(outbox.events) != len(want) {
		t.Fatalf("outbox events = %v, want %v", outbox.events, want)
	}
	for i := range want {
		if outbox.events[i] != want[i] {
			t.Fatalf("event[%d] = %q, want %q", i, outbox.events[i], want[i])
		}
	}
}
