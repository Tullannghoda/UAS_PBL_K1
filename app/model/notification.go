package model

import (
	"encoding/json"
	"time"
)

const (
	EventOrderCreated       = "order.created"
	EventOrderStatusChanged = "order.status_changed"
	EventOrderCancelled     = "order.cancelled"
)

const (
	TaskSendNotification = "notification:send"
	QueueNotifications   = "notifications"
)

type OrderNotificationEvent struct {
	OrderID      int64     `json:"order_id"`
	OrderCode    string    `json:"order_code"`
	UserID       int64     `json:"user_id"`
	CustomerName string    `json:"customer_name"`
	Status       string    `json:"status"`
	TotalPrice   int64     `json:"total_price"`
	PickupAt     time.Time `json:"pickup_at"`
	Note         string    `json:"note,omitempty"`
}

type OutboxEvent struct {
	ID        int64
	EventType string
	Payload   []byte
	CreatedAt time.Time
}

type NotificationJob struct {
	OutboxID  int64           `json:"outbox_id"`
	EventType string          `json:"event_type"`
	Payload   json.RawMessage `json:"payload"`
}

type Message struct {
	To      string
	Subject string
	Body    string
}

type Notification struct {
	ID       int64     `json:"id"`
	OutboxID int64     `json:"outbox_id"`
	UserID   int64     `json:"user_id"`
	Channel  string    `json:"channel"`
	Subject  string    `json:"subject"`
	Body     string    `json:"body"`
	SentAt   time.Time `json:"sent_at"`
}
