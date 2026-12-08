package repository

import (
	"context"
	"time"

	"bakeorder/app/model"
)

// OrderRepository defines the contract for order data operations.
type OrderRepository interface {
	// WithTx returns a repository that uses the provided transaction.
	WithTx(tx DBTX) *PostgresOrderRepository

	// GetProductPricing retrieves product, variant, and topping prices.
	GetProductPricing(
		ctx context.Context,
		productID int64,
		variantID *int64,
		toppingIDs []int64,
	) (*model.ProductPricing, error)

	// GetCategoryLoad retrieves the active order count for a category and date.
	GetCategoryLoad(
		ctx context.Context,
		categoryID int64,
		productionDate time.Time,
	) (int, error)

	LockCategoryLoad(
		ctx context.Context,
		categoryID int64,
		productionDate time.Time,
	) (activeOrderCount int, maxDailyOrders int, err error)

	IncrementCategoryLoad(
		ctx context.Context,
		categoryID int64,
		productionDate time.Time,
	) error

	// Create saves an order, its items, toppings, status log, and outbox event.
	Create(
		ctx context.Context,
		order *model.Order,
		items []model.OrderItemWithToppings,
	) error

	// GetByID retrieves an order by its ID.
	GetByID(ctx context.Context, id int64) (*model.OrderResponse, error)

	// GetByCode retrieves an order by its order code.
	GetByCode(ctx context.Context, orderCode string) (*model.OrderResponse, error)

	// GetMine retrieves orders belonging to a customer.
	GetMine(
		ctx context.Context,
		userID int64,
		cursor int64,
		limit int,
	) ([]model.OrderResponse, error)

	// List retrieves orders using optional filters.
	List(
		ctx context.Context,
		status string,
		pickupDate *time.Time,
		cursor int64,
		limit int,
	) ([]model.OrderResponse, error)

	// UpdateStatus updates an order status using optimistic locking.
	UpdateStatus(
		ctx context.Context,
		orderID int64,
		status string,
		actorID int64,
		note string,
		expectedVersion int64,
	) error

	// ConfirmPayment confirms an order payment.
	ConfirmPayment(
		ctx context.Context,
		orderID int64,
		request model.ConfirmPaymentRequest,
		actorID int64,
	) error

	// Cancel cancels a pending order and releases its production load.
	Cancel(
		ctx context.Context,
		orderID int64,
		actorID int64,
		note string,
	) error
}
