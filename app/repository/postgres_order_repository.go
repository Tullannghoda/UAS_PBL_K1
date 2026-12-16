package repository

import (
	"context"
	"errors"
	"time"

	"bakeorder/app/model"

	"github.com/jackc/pgx/v5"
)

// PostgresOrderRepository implements order data operations using PostgreSQL.
type PostgresOrderRepository struct {
	db DBTX
}

// NewPostgresOrderRepository creates a PostgreSQL order repository.
func NewPostgresOrderRepository(db DBTX) *PostgresOrderRepository {
	return &PostgresOrderRepository{db: db}
}

// WithTx returns a repository that uses the provided transaction.
func (r *PostgresOrderRepository) WithTx(tx DBTX) *PostgresOrderRepository {
	return &PostgresOrderRepository{db: tx}
}

// GetProductPricing retrieves product, variant, and topping prices.
func (r *PostgresOrderRepository) GetProductPricing(
	ctx context.Context,
	productID int64,
	variantID *int64,
	toppingIDs []int64,
) (*model.ProductPricing, error) {
	if productID <= 0 {
		return nil, ErrInvalidID
	}

	var variantArg any
	if variantID != nil {
		if *variantID <= 0 {
			return nil, ErrInvalidID
		}
		variantArg = *variantID
	}

	pricing := &model.ProductPricing{}

	err := r.db.QueryRow(ctx, `
		SELECT
			p.id,
			p.category_id,
			p.name,
			p.base_price,
			p.min_order_qty,
			c.base_lead_time_hours,
			c.busy_threshold,
			c.extra_hours_per_step,
			c.max_extra_hours,
			COALESCE(pv.price_adjustment, 0)
		FROM products p
		JOIN categories c ON c.id = p.category_id
		LEFT JOIN product_variants pv
			ON pv.id = $2
			AND pv.product_id = p.id
			AND pv.is_active = TRUE
		WHERE p.id = $1
			AND p.is_active = TRUE
			AND ($2::BIGINT IS NULL OR pv.id IS NOT NULL)
	`, productID, variantArg).Scan(
		&pricing.ProductID,
		&pricing.CategoryID,
		&pricing.ProductName,
		&pricing.BasePrice,
		&pricing.MinOrderQty,
		&pricing.BaseLeadTimeHours,
		&pricing.BusyThreshold,
		&pricing.ExtraHoursPerStep,
		&pricing.MaxExtraHours,
		&pricing.VariantAdjustment,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}

	pricing.Toppings = []model.ToppingPricing{}

	if len(toppingIDs) == 0 {
		return pricing, nil
	}

	seen := make(map[int64]bool, len(toppingIDs))
	for _, id := range toppingIDs {
		if id <= 0 || seen[id] {
			return nil, ErrInvalidID
		}
		seen[id] = true
	}

	rows, err := r.db.Query(ctx, `
		SELECT t.id, t.name, t.extra_price
		FROM product_toppings pt
		JOIN toppings t ON t.id = pt.topping_id
		WHERE pt.product_id = $1
			AND t.id = ANY($2::BIGINT[])
			AND t.is_active = TRUE
		ORDER BY t.id
	`, productID, toppingIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	for rows.Next() {
		var topping model.ToppingPricing

		if err := rows.Scan(
			&topping.ID,
			&topping.Name,
			&topping.ExtraPrice,
		); err != nil {
			return nil, err
		}

		pricing.Toppings = append(pricing.Toppings, topping)
	}

	if err := rows.Err(); err != nil {
		return nil, err
	}

	if len(pricing.Toppings) != len(toppingIDs) {
		return nil, ErrNotFound
	}

	return pricing, nil
}

// GetCategoryLoad retrieves the active order count for a category and date.
func (r *PostgresOrderRepository) GetCategoryLoad(
	ctx context.Context,
	categoryID int64,
	productionDate time.Time,
) (int, error) {
	if categoryID <= 0 || productionDate.IsZero() {
		return 0, ErrInvalidID
	}

	var activeOrderCount int

	err := r.db.QueryRow(ctx, `
		SELECT active_order_count
		FROM daily_production_loads
		WHERE category_id = $1
			AND production_date = $2
	`,
		categoryID,
		productionDate.Format("2006-01-02"),
	).Scan(&activeOrderCount)

	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return 0, nil
		}
		return 0, err
	}

	return activeOrderCount, nil
}

// LockCategoryLoad creates the daily load row if needed,
// then locks it to prevent concurrent order updates.
// This method must be called inside a transaction.
func (r *PostgresOrderRepository) LockCategoryLoad(
	ctx context.Context,
	categoryID int64,
	productionDate time.Time,
) (int, int, error) {
	if categoryID <= 0 || productionDate.IsZero() {
		return 0, 0, ErrInvalidID
	}

	date := productionDate.Format("2006-01-02")

	_, err := r.db.Exec(ctx, `
		INSERT INTO daily_production_loads (
			production_date,
			category_id
		)
		VALUES ($1, $2)
		ON CONFLICT (production_date, category_id)
		DO NOTHING
	`, date, categoryID)
	if err != nil {
		return 0, 0, err
	}

	var activeOrderCount int
	var maxDailyOrders int

	err = r.db.QueryRow(ctx, `
		SELECT active_order_count, max_daily_orders
		FROM daily_production_loads
		WHERE production_date = $1
			AND category_id = $2
		FOR UPDATE
	`, date, categoryID).Scan(
		&activeOrderCount,
		&maxDailyOrders,
	)
	if err != nil {
		return 0, 0, err
	}

	return activeOrderCount, maxDailyOrders, nil
}

// IncrementCategoryLoad increases the active order count.
// Call this after LockCategoryLoad inside the same transaction.
func (r *PostgresOrderRepository) IncrementCategoryLoad(
	ctx context.Context,
	categoryID int64,
	productionDate time.Time,
) error {
	if categoryID <= 0 || productionDate.IsZero() {
		return ErrInvalidID
	}

	tag, err := r.db.Exec(ctx, `
		UPDATE daily_production_loads
		SET active_order_count = active_order_count + 1,
			version = version + 1,
			updated_at = NOW()
		WHERE category_id = $1
			AND production_date = $2
	`,
		categoryID,
		productionDate.Format("2006-01-02"),
	)
	if err != nil {
		return err
	}

	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}

	return nil
}

// Create saves an order and its related items and toppings.
// Call this method inside a transaction when saving a complete order.
func (r *PostgresOrderRepository) Create(
	ctx context.Context,
	order *model.Order,
	items []model.OrderItemWithToppings,
) error {
	if order == nil || len(items) == 0 {
		return ErrInvalidID
	}

	err := r.db.QueryRow(ctx, `
		INSERT INTO orders (
			order_code,
			user_id,
			customer_name,
			customer_phone,
			order_channel,
			pickup_at,
			earliest_pickup_snapshot,
			notes,
			total_price,
			status,
			payment_status,
			payment_method,
			paid_amount
		)
		VALUES (
			$1, $2, $3, $4, $5, $6, $7,
			$8, $9, $10, $11, $12, $13
		)
		RETURNING id, created_at, updated_at, version
	`,
		order.OrderCode,
		order.UserID,
		order.CustomerName,
		order.CustomerPhone,
		order.OrderChannel,
		order.PickupAt,
		order.EarliestPickupSnapshot,
		order.Notes,
		order.TotalPrice,
		order.Status,
		order.PaymentStatus,
		order.PaymentMethod,
		order.PaidAmount,
	).Scan(
		&order.ID,
		&order.CreatedAt,
		&order.UpdatedAt,
		&order.Version,
	)
	if err != nil {
		return err
	}

	for _, itemWithToppings := range items {
		item := itemWithToppings.Item

		var itemID int64

		err := r.db.QueryRow(ctx, `
			INSERT INTO order_items (
				order_id,
				product_id,
				variant_id,
				quantity,
				unit_price,
				subtotal,
				custom_spec,
				reference_image_url
			)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
			RETURNING id
		`,
			order.ID,
			item.ProductID,
			item.VariantID,
			item.Quantity,
			item.UnitPrice,
			item.Subtotal,
			item.CustomSpec,
			item.ReferenceImageURL,
		).Scan(&itemID)
		if err != nil {
			return err
		}

		for _, topping := range itemWithToppings.Toppings {
			_, err := r.db.Exec(ctx, `
				INSERT INTO order_item_toppings (
					order_item_id,
					topping_id,
					topping_name,
					extra_price
				)
				VALUES ($1, $2, $3, $4)
			`,
				itemID,
				topping.ToppingID,
				topping.ToppingName,
				topping.ExtraPrice,
			)
			if err != nil {
				return err
			}
		}
	}

	return nil
}

// GetByID retrieves an order and its related details.
func (r *PostgresOrderRepository) GetByID(
	ctx context.Context,
	id int64,
) (*model.OrderResponse, error) {
	if id <= 0 {
		return nil, ErrInvalidID
	}

	var order model.Order

	err := r.db.QueryRow(ctx, `
		SELECT
			id, order_code, user_id, customer_name, customer_phone,
			order_channel, pickup_at, earliest_pickup_snapshot,
			notes, total_price, status, payment_status,
			payment_method, paid_amount, payment_confirmed_by,
			paid_at, created_at, updated_at, version
		FROM orders
		WHERE id = $1
	`, id).Scan(
		&order.ID,
		&order.OrderCode,
		&order.UserID,
		&order.CustomerName,
		&order.CustomerPhone,
		&order.OrderChannel,
		&order.PickupAt,
		&order.EarliestPickupSnapshot,
		&order.Notes,
		&order.TotalPrice,
		&order.Status,
		&order.PaymentStatus,
		&order.PaymentMethod,
		&order.PaidAmount,
		&order.PaymentConfirmedBy,
		&order.PaidAt,
		&order.CreatedAt,
		&order.UpdatedAt,
		&order.Version,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}

	response := &model.OrderResponse{
		Order:      order,
		Items:      []model.OrderItem{},
		Toppings:   []model.OrderItemTopping{},
		StatusLogs: []model.OrderStatusLog{},
	}

	itemRows, err := r.db.Query(ctx, `
		SELECT
			id, order_id, product_id, variant_id,
			quantity, unit_price, subtotal,
			custom_spec, reference_image_url
		FROM order_items
		WHERE order_id = $1
		ORDER BY id
	`, id)
	if err != nil {
		return nil, err
	}

	for itemRows.Next() {
		var item model.OrderItem

		if err := itemRows.Scan(
			&item.ID,
			&item.OrderID,
			&item.ProductID,
			&item.VariantID,
			&item.Quantity,
			&item.UnitPrice,
			&item.Subtotal,
			&item.CustomSpec,
			&item.ReferenceImageURL,
		); err != nil {
			itemRows.Close()
			return nil, err
		}

		response.Items = append(response.Items, item)
	}

	if err := itemRows.Err(); err != nil {
		itemRows.Close()
		return nil, err
	}
	itemRows.Close()

	toppingRows, err := r.db.Query(ctx, `
		SELECT
			t.id, t.order_item_id, t.topping_id,
			t.topping_name, t.extra_price
		FROM order_item_toppings t
		JOIN order_items i ON i.id = t.order_item_id
		WHERE i.order_id = $1
		ORDER BY t.id
	`, id)
	if err != nil {
		return nil, err
	}

	for toppingRows.Next() {
		var topping model.OrderItemTopping

		if err := toppingRows.Scan(
			&topping.ID,
			&topping.OrderItemID,
			&topping.ToppingID,
			&topping.ToppingName,
			&topping.ExtraPrice,
		); err != nil {
			toppingRows.Close()
			return nil, err
		}

		response.Toppings = append(response.Toppings, topping)
	}

	if err := toppingRows.Err(); err != nil {
		toppingRows.Close()
		return nil, err
	}
	toppingRows.Close()

	logRows, err := r.db.Query(ctx, `
		SELECT
			id, order_id, actor_id, from_status,
			to_status, note, created_at
		FROM order_status_logs
		WHERE order_id = $1
		ORDER BY created_at
	`, id)
	if err != nil {
		return nil, err
	}

	for logRows.Next() {
		var log model.OrderStatusLog

		if err := logRows.Scan(
			&log.ID,
			&log.OrderID,
			&log.ActorID,
			&log.FromStatus,
			&log.ToStatus,
			&log.Note,
			&log.CreatedAt,
		); err != nil {
			logRows.Close()
			return nil, err
		}

		response.StatusLogs = append(response.StatusLogs, log)
	}

	if err := logRows.Err(); err != nil {
		logRows.Close()
		return nil, err
	}
	logRows.Close()

	return response, nil
}

// GetByCode retrieves an order using its order code.
func (r *PostgresOrderRepository) GetByCode(
	ctx context.Context,
	orderCode string,
) (*model.OrderResponse, error) {
	if orderCode == "" {
		return nil, ErrInvalidID
	}

	var id int64

	err := r.db.QueryRow(ctx, `
		SELECT id
		FROM orders
		WHERE order_code = $1
	`, orderCode).Scan(&id)

	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}

	return r.GetByID(ctx, id)
}

// GetMine retrieves orders belonging to a customer.
func (r *PostgresOrderRepository) GetMine(
	ctx context.Context,
	userID int64,
	cursor int64,
	limit int,
) ([]model.OrderResponse, error) {
	if userID <= 0 {
		return nil, ErrInvalidID
	}
	if limit <= 0 || limit > 100 {
		limit = 20
	}

	rows, err := r.db.Query(ctx, `
		SELECT id
		FROM orders
		WHERE user_id = $1
			AND ($2 <= 0 OR id < $2)
		ORDER BY id DESC
		LIMIT $3
	`, userID, cursor, limit)
	if err != nil {
		return nil, err
	}

	var ids []int64

	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		ids = append(ids, id)
	}

	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()

	result := make([]model.OrderResponse, 0, len(ids))

	for _, id := range ids {
		order, err := r.GetByID(ctx, id)
		if err != nil {
			return nil, err
		}
		result = append(result, *order)
	}

	return result, nil
}

// List retrieves orders using optional filters.
func (r *PostgresOrderRepository) List(
	ctx context.Context,
	status string,
	pickupDate *time.Time,
	cursor int64,
	limit int,
) ([]model.OrderResponse, error) {
	if limit <= 0 || limit > 100 {
		limit = 20
	}

	var dateArg any
	if pickupDate != nil {
		dateArg = pickupDate.Format("2006-01-02")
	}

	rows, err := r.db.Query(ctx, `
		SELECT id
		FROM orders
		WHERE ($1 = '' OR status = $1)
			AND ($2::DATE IS NULL OR pickup_at::DATE = $2::DATE)
			AND ($3 <= 0 OR id < $3)
		ORDER BY id DESC
		LIMIT $4
	`, status, dateArg, cursor, limit)
	if err != nil {
		return nil, err
	}

	var ids []int64

	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		ids = append(ids, id)
	}

	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()

	result := make([]model.OrderResponse, 0, len(ids))

	for _, id := range ids {
		order, err := r.GetByID(ctx, id)
		if err != nil {
			return nil, err
		}
		result = append(result, *order)
	}

	return result, nil
}

// UpdateStatus updates an order and records its status history.
func (r *PostgresOrderRepository) UpdateStatus(
	ctx context.Context,
	orderID int64,
	status string,
	actorID int64,
	note string,
	expectedVersion int64,
) error {
	if orderID <= 0 || actorID <= 0 || expectedVersion <= 0 {
		return ErrInvalidID
	}

	tag, err := r.db.Exec(ctx, `
		WITH current_order AS MATERIALIZED (
			SELECT id, status
			FROM orders
			WHERE id = $2
				AND version = $3
			FOR UPDATE
		),
		updated_order AS (
			UPDATE orders AS o
			SET status = $1,
				version = version + 1,
				updated_at = NOW()
			FROM current_order AS c
			WHERE o.id = c.id
				AND o.version = $3
			RETURNING c.status AS old_status
		)
		INSERT INTO order_status_logs (
			order_id, actor_id, from_status, to_status, note
		)
		SELECT $2, $4, old_status, $1, $5
		FROM updated_order
	`,
		status,
		orderID,
		expectedVersion,
		actorID,
		note,
	)
	if err != nil {
		return err
	}

	if tag.RowsAffected() == 0 {
		return ErrConflict
	}

	return nil
}

// Cancel cancels a pending order, records its status history,
// and releases its production load.
// Call this method inside a transaction.
func (r *PostgresOrderRepository) Cancel(
	ctx context.Context,
	orderID int64,
	actorID int64,
	note string,
) error {
	if orderID <= 0 || actorID <= 0 {
		return ErrInvalidID
	}

	tag, err := r.db.Exec(ctx, `
		WITH current_order AS MATERIALIZED (
			SELECT id, status, pickup_at
			FROM orders
			WHERE id = $1
				AND status = 'pending'
			FOR UPDATE
		),
		updated_order AS (
			UPDATE orders AS o
			SET status = 'cancelled',
				version = version + 1,
				updated_at = NOW()
			FROM current_order AS c
			WHERE o.id = c.id
			RETURNING o.id, c.status AS old_status, c.pickup_at
		),
		order_categories AS (
			SELECT DISTINCT p.category_id
			FROM order_items oi
			JOIN products p ON p.id = oi.product_id
			JOIN updated_order u ON u.id = oi.order_id
		),
		updated_loads AS (
			UPDATE daily_production_loads d
			SET active_order_count = GREATEST(d.active_order_count - 1, 0),
				version = d.version + 1,
				updated_at = NOW()
			FROM order_categories c, updated_order u
			WHERE d.category_id = c.category_id
				AND d.production_date = u.pickup_at::DATE
			RETURNING d.id
		),
		inserted_log AS (
			INSERT INTO order_status_logs (
				order_id,
				actor_id,
				from_status,
				to_status,
				note
			)
			SELECT
				id,
				$2,
				old_status,
				'cancelled',
				$3
			FROM updated_order
			RETURNING id
		)
		SELECT COUNT(*)
		FROM inserted_log
	`,
		orderID,
		actorID,
		note,
	)
	if err != nil {
		return err
	}

	if tag.RowsAffected() == 0 {
		return ErrConflict
	}

	return nil
}

// ConfirmPayment confirms an order payment.
func (r *PostgresOrderRepository) ConfirmPayment(
	ctx context.Context,
	orderID int64,
	request model.ConfirmPaymentRequest,
	actorID int64,
) error {
	if orderID <= 0 || actorID <= 0 {
		return ErrInvalidID
	}

	if request.PaymentStatus != "dp_paid" &&
		request.PaymentStatus != "paid" {
		return ErrConflict
	}

	if request.PaymentMethod == "" || request.PaidAmount <= 0 {
		return ErrConflict
	}

	tag, err := r.db.Exec(ctx, `
		UPDATE orders
		SET payment_status = $1,
			payment_method = $2,
			paid_amount = $3,
			payment_confirmed_by = $4,
			paid_at = NOW(),
			updated_at = NOW(),
			version = version + 1
		WHERE id = $5
			AND status NOT IN ('cancelled', 'rejected')
	`,
		request.PaymentStatus,
		request.PaymentMethod,
		request.PaidAmount,
		actorID,
		orderID,
	)
	if err != nil {
		return err
	}

	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}

	return nil
}

// Ensure PostgresOrderRepository implements OrderRepository.
var _ OrderRepository = (*PostgresOrderRepository)(nil)

// Ensure pgx.Tx satisfies DBTX.
var _ DBTX = (pgx.Tx)(nil)
