package model

import "time"

// CustomSpec stores custom specifications for an order item.
type CustomSpec map[string]any

// ProductPricing contains product prices and its category lead-time rules.
type ProductPricing struct {
	ProductID         int64            `json:"product_id"`
	CategoryID        int64            `json:"category_id"`
	ProductName       string           `json:"product_name"`
	BasePrice         int64            `json:"base_price"`
	MinOrderQty       int              `json:"min_order_qty"`
	BaseLeadTimeHours int              `json:"base_lead_time_hours"`
	BusyThreshold     int              `json:"busy_threshold"`
	ExtraHoursPerStep int              `json:"extra_hours_per_step"`
	MaxExtraHours     int              `json:"max_extra_hours"`
	VariantAdjustment int64            `json:"variant_adjustment"`
	Toppings          []ToppingPricing `json:"toppings,omitempty"`
}

// ToppingPricing contains the price of a selected topping.
type ToppingPricing struct {
	ID         int64  `json:"id"`
	Name       string `json:"name"`
	ExtraPrice int64  `json:"extra_price"`
}

// Order represents a customer order.
type Order struct {
	ID                     int64      `json:"id"`
	OrderCode              string     `json:"order_code"`
	UserID                 *int64     `json:"user_id,omitempty"`
	CustomerName           string     `json:"customer_name"`
	CustomerPhone          string     `json:"customer_phone"`
	OrderChannel           string     `json:"order_channel"`
	PickupAt               time.Time  `json:"pickup_at"`
	EarliestPickupSnapshot time.Time  `json:"earliest_pickup_snapshot"`
	Notes                  string     `json:"notes,omitempty"`
	TotalPrice             int64      `json:"total_price"`
	Status                 string     `json:"status"`
	PaymentStatus          string     `json:"payment_status"`
	PaymentMethod          *string    `json:"payment_method,omitempty"`
	PaidAmount             int64      `json:"paid_amount"`
	PaymentConfirmedBy     *int64     `json:"payment_confirmed_by,omitempty"`
	PaidAt                 *time.Time `json:"paid_at,omitempty"`
	CreatedAt              time.Time  `json:"created_at"`
	UpdatedAt              time.Time  `json:"updated_at"`
	Version                int64      `json:"version"`
}

// OrderItem represents an item inside an order.
type OrderItem struct {
	ID                int64      `json:"id"`
	OrderID           int64      `json:"order_id"`
	ProductID         int64      `json:"product_id"`
	VariantID         *int64     `json:"variant_id,omitempty"`
	Quantity          int        `json:"quantity"`
	UnitPrice         int64      `json:"unit_price"`
	Subtotal          int64      `json:"subtotal"`
	CustomSpec        CustomSpec `json:"custom_spec"`
	ReferenceImageURL *string    `json:"reference_image_url,omitempty"`
}

// OrderItemWithToppings represents an order item and its selected toppings.
type OrderItemWithToppings struct {
	Item     OrderItem         `json:"item"`
	Toppings []OrderItemTopping `json:"toppings,omitempty"`
}

// OrderItemTopping represents a selected topping.
type OrderItemTopping struct {
	ID          int64  `json:"id"`
	OrderItemID int64  `json:"order_item_id"`
	ToppingID   int64  `json:"topping_id"`
	ToppingName string `json:"topping_name"`
	ExtraPrice  int64  `json:"extra_price"`
}

// OrderStatusLog represents an order status change.
type OrderStatusLog struct {
	ID         int64     `json:"id"`
	OrderID    int64     `json:"order_id"`
	ActorID    *int64    `json:"actor_id,omitempty"`
	FromStatus *string   `json:"from_status,omitempty"`
	ToStatus   string    `json:"to_status"`
	Note       string    `json:"note,omitempty"`
	CreatedAt  time.Time `json:"created_at"`
}

// OrderItemRequest represents an item submitted by the client.
type OrderItemRequest struct {
	ProductID  int64      `json:"product_id" validate:"required,gt=0"`
	VariantID  *int64     `json:"variant_id,omitempty" validate:"omitempty,gt=0"`
	Quantity   int        `json:"quantity" validate:"required,gt=0"`
	ToppingIDs []int64    `json:"topping_ids,omitempty"`
	CustomSpec CustomSpec `json:"custom_spec,omitempty"`
}

// EstimateRequest represents a request to calculate order price and lead time.
type EstimateRequest struct {
	PickupAt time.Time          `json:"pickup_at" validate:"required"`
	Items    []OrderItemRequest `json:"items" validate:"required,min=1,dive"`
}

// CreateOrderRequest represents a new order request.
type CreateOrderRequest struct {
	CustomerName  string             `json:"customer_name" validate:"required,min=2,max=150"`
	CustomerPhone string             `json:"customer_phone" validate:"required,max=30"`
	PickupAt      time.Time          `json:"pickup_at" validate:"required"`
	Notes         string             `json:"notes,omitempty"`
	Items         []OrderItemRequest `json:"items" validate:"required,min=1,dive"`
}

// UpdateOrderStatusRequest represents a status update request.
type UpdateOrderStatusRequest struct {
	Status string `json:"status" validate:"required,oneof=confirmed in_production ready completed rejected"`
	Note   string `json:"note,omitempty"`
}

// ConfirmPaymentRequest represents manual payment confirmation.
type ConfirmPaymentRequest struct {
	PaymentStatus string `json:"payment_status" validate:"required,oneof=dp_paid paid"`
	PaymentMethod string `json:"payment_method" validate:"required,max=50"`
	PaidAmount    int64  `json:"paid_amount" validate:"required,gt=0"`
}

// EstimateResponse represents the result of an order estimate.
type EstimateResponse struct {
	TotalPrice       int64     `json:"total_price"`
	EarliestPickupAt time.Time `json:"earliest_pickup_at"`
	IsBusy           bool      `json:"is_busy"`
}

// OrderResponse represents order details returned by the API.
type OrderResponse struct {
	Order      Order              `json:"order"`
	Items      []OrderItem        `json:"items"`
	Toppings   []OrderItemTopping `json:"toppings,omitempty"`
	StatusLogs []OrderStatusLog   `json:"status_logs,omitempty"`
}
