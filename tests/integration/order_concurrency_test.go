package integration

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"bakeorder/app/model"
	"bakeorder/app/repository"
	"bakeorder/app/service"
)

func TestOrderConcurrencyCapacity(t *testing.T) {
	pool := newIntegrationPool(t)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	const (
		maxCapacity = 3
		totalOrders = 10
	)

	token := fmt.Sprintf("%d", time.Now().UnixNano())
	slug := "integration-" + token
	customerName := "Integration Test " + token

	pickupAt := time.Now().Add(72 * time.Hour)

	var categoryID int64
	err := pool.QueryRow(ctx, `
		INSERT INTO categories (
			slug,
			name,
			description,
			base_lead_time_hours,
			busy_threshold,
			extra_hours_per_step,
			max_extra_hours
		)
		VALUES ($1, $2, '', 0, 0, 0, 0)
		RETURNING id
	`, slug, "Integration Test "+token).Scan(&categoryID)

	if err != nil {
		t.Fatalf("gagal membuat kategori test: %v", err)
	}

	var productID int64
	err = pool.QueryRow(ctx, `
		INSERT INTO products (
			category_id,
			name,
			description,
			base_price,
			unit_type,
			min_order_qty
		)
		VALUES ($1, $2, '', 10000, 'cake', 1)
		RETURNING id
	`, categoryID, "Integration Product "+token).Scan(&productID)

	if err != nil {
		t.Fatalf("gagal membuat produk test: %v", err)
	}

	_, err = pool.Exec(ctx, `
		INSERT INTO daily_production_loads (
			production_date,
			category_id,
			active_order_count,
			max_daily_orders
		)
		VALUES ($1, $2, 0, $3)
	`, pickupAt.Format("2006-01-02"), categoryID, maxCapacity)

	if err != nil {
		t.Fatalf("gagal membuat kapasitas produksi test: %v", err)
	}

	t.Cleanup(func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(
			context.Background(),
			10*time.Second,
		)
		defer cleanupCancel()

		_, _ = pool.Exec(cleanupCtx,
			`DELETE FROM orders WHERE customer_name = $1`,
			customerName,
		)
		_, _ = pool.Exec(cleanupCtx,
			`DELETE FROM daily_production_loads WHERE category_id = $1`,
			categoryID,
		)
		_, _ = pool.Exec(cleanupCtx,
			`DELETE FROM products WHERE id = $1`,
			productID,
		)
		_, _ = pool.Exec(cleanupCtx,
			`DELETE FROM categories WHERE id = $1`,
			categoryID,
		)
	})

	orderRepo := repository.NewPostgresOrderRepository(pool)
	txManager := repository.NewTxManager(pool)
	orderService := service.NewOrderService(orderRepo, txManager)

	start := make(chan struct{})
	var wg sync.WaitGroup

	type result struct {
		order *model.Order
		err   error
	}

	results := make(chan result, totalOrders)

	for i := 0; i < totalOrders; i++ {
		wg.Add(1)

		go func() {
			defer wg.Done()

			<-start

			order, err := orderService.Create(
				ctx,
				model.CreateOrderRequest{
					CustomerName:  customerName,
					CustomerPhone: "081234567890",
					PickupAt:      pickupAt,
					Items: []model.OrderItemRequest{
						{
							ProductID: productID,
							Quantity:  1,
						},
					},
				},
				nil,
				nil,
			)

			results <- result{
				order: order,
				err:   err,
			}
		}()
	}

	close(start)
	wg.Wait()
	close(results)

	successCount := 0
	capacityRejectedCount := 0

	for res := range results {
		if res.err == nil {
			successCount++

			if res.order == nil {
				t.Error("pesanan berhasil tetapi hasil order nil")
			}
			continue
		}

		if errors.Is(res.err, service.ErrDailyCapacityReached) {
			capacityRejectedCount++
			continue
		}

		t.Errorf("terjadi error yang tidak diharapkan: %v", res.err)
	}

	if successCount != maxCapacity {
		t.Errorf(
			"jumlah pesanan berhasil = %d, seharusnya %d",
			successCount,
			maxCapacity,
		)
	}

	if capacityRejectedCount != totalOrders-maxCapacity {
		t.Errorf(
			"jumlah pesanan ditolak = %d, seharusnya %d",
			capacityRejectedCount,
			totalOrders-maxCapacity,
		)
	}

	var activeCount int
	err = pool.QueryRow(ctx, `
		SELECT active_order_count
		FROM daily_production_loads
		WHERE category_id = $1
			AND production_date = $2
	`, categoryID, pickupAt.Format("2006-01-02")).Scan(&activeCount)

	if err != nil {
		t.Fatalf("gagal memeriksa kapasitas akhir: %v", err)
	}

	if activeCount != maxCapacity {
		t.Errorf(
			"active_order_count = %d, seharusnya %d",
			activeCount,
			maxCapacity,
		)
	}
}
