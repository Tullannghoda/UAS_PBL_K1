package repository

import (
	"context"
	"fmt"
	"strings"

	"bakeorder/app/model"

	"github.com/jackc/pgx/v5/pgxpool"
)

type CatalogRepository interface {
	ListCategories(ctx context.Context) ([]model.Category, error)
	ListProducts(ctx context.Context, filter model.ProductFilter) ([]model.Product, bool, error)
	ProductExists(ctx context.Context, id int64) (bool, error)
	HasCompletedOrderForProduct(ctx context.Context, userID, productID int64) (bool, error)
}

type catalogPostgresRepository struct {
	pool *pgxpool.Pool
}

func NewCatalogRepository(pool *pgxpool.Pool) CatalogRepository {
	return &catalogPostgresRepository{pool: pool}
}

var likeEscaper = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

func (r *catalogPostgresRepository) ListCategories(ctx context.Context) ([]model.Category, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT id, slug, name, description, base_lead_time_hours, busy_threshold,
		       extra_hours_per_step, max_extra_hours, allows_custom_design,
		       allows_reference_image, created_at
		FROM categories
		ORDER BY id ASC`)
	if err != nil {
		return nil, fmt.Errorf("list categories: %w", err)
	}
	defer rows.Close()

	categories := make([]model.Category, 0, 5)
	for rows.Next() {
		var c model.Category
		if err := rows.Scan(
			&c.ID,
			&c.Slug,
			&c.Name,
			&c.Description,
			&c.BaseLeadTimeHours,
			&c.BusyThreshold,
			&c.ExtraHoursPerStep,
			&c.MaxExtraHours,
			&c.AllowsCustomDesign,
			&c.AllowsReferenceImage,
			&c.CreatedAt,
		); err != nil {
			return nil, fmt.Errorf("scan category: %w", err)
		}
		categories = append(categories, c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list categories: %w", err)
	}
	return categories, nil
}

func (r *catalogPostgresRepository) ListProducts(ctx context.Context, filter model.ProductFilter) ([]model.Product, bool, error) {
	limit := filter.Limit
	if limit <= 0 {
		limit = 20
	}

	// Ambil limit+1 baris; baris ekstra hanya penanda masih ada halaman berikutnya.
	products, err := r.queryProducts(ctx, filter, limit+1)
	if err != nil {
		return nil, false, err
	}

	hasMore := len(products) > limit
	if hasMore {
		products = products[:limit]
	}
	if len(products) == 0 {
		return products, false, nil
	}

	ids := make([]int64, len(products))
	index := make(map[int64]int, len(products))
	for i, p := range products {
		ids[i] = p.ID
		index[p.ID] = i
	}

	if err := r.attachVariants(ctx, ids, index, products); err != nil {
		return nil, false, err
	}
	if err := r.attachToppings(ctx, ids, index, products); err != nil {
		return nil, false, err
	}
	return products, hasMore, nil
}

func (r *catalogPostgresRepository) queryProducts(ctx context.Context, filter model.ProductFilter, limit int) ([]model.Product, error) {
	search := likeEscaper.Replace(filter.Search)

	rows, err := r.pool.Query(ctx, `
		SELECT id, category_id, name, description, base_price, unit_type, min_order_qty, created_at
		FROM products
		WHERE is_active = TRUE
		  AND id > $1
		  AND ($2::bigint = 0 OR category_id = $2::bigint)
		  AND ($3::text = '' OR name ILIKE '%' || $3::text || '%')
		ORDER BY id ASC
		LIMIT $4`,
		filter.CursorID, filter.CategoryID, search, limit,
	)
	if err != nil {
		return nil, fmt.Errorf("list products: %w", err)
	}
	defer rows.Close()

	products := make([]model.Product, 0, limit)
	for rows.Next() {
		var p model.Product
		if err := rows.Scan(
			&p.ID,
			&p.CategoryID,
			&p.Name,
			&p.Description,
			&p.BasePrice,
			&p.UnitType,
			&p.MinOrderQty,
			&p.CreatedAt,
		); err != nil {
			return nil, fmt.Errorf("scan product: %w", err)
		}
		// Slice kosong agar JSON menjadi [] dan bukan null.
		p.Variants = []model.ProductVariant{}
		p.Toppings = []model.Topping{}
		products = append(products, p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list products: %w", err)
	}
	return products, nil
}

func (r *catalogPostgresRepository) attachVariants(ctx context.Context, ids []int64, index map[int64]int, products []model.Product) error {
	rows, err := r.pool.Query(ctx, `
		SELECT id, product_id, variant_type, name, price_adjustment
		FROM product_variants
		WHERE is_active = TRUE AND product_id = ANY($1)
		ORDER BY product_id ASC, id ASC`, ids)
	if err != nil {
		return fmt.Errorf("list product variants: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var v model.ProductVariant
		if err := rows.Scan(&v.ID, &v.ProductID, &v.VariantType, &v.Name, &v.PriceAdjustment); err != nil {
			return fmt.Errorf("scan product variant: %w", err)
		}
		if i, ok := index[v.ProductID]; ok {
			products[i].Variants = append(products[i].Variants, v)
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("list product variants: %w", err)
	}
	return nil
}

func (r *catalogPostgresRepository) attachToppings(ctx context.Context, ids []int64, index map[int64]int, products []model.Product) error {
	rows, err := r.pool.Query(ctx, `
		SELECT pt.product_id, t.id, t.name, t.extra_price
		FROM product_toppings pt
		JOIN toppings t ON t.id = pt.topping_id
		WHERE t.is_active = TRUE AND pt.product_id = ANY($1)
		ORDER BY pt.product_id ASC, t.id ASC`, ids)
	if err != nil {
		return fmt.Errorf("list product toppings: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var productID int64
		var t model.Topping
		if err := rows.Scan(&productID, &t.ID, &t.Name, &t.ExtraPrice); err != nil {
			return fmt.Errorf("scan product topping: %w", err)
		}
		if i, ok := index[productID]; ok {
			products[i].Toppings = append(products[i].Toppings, t)
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("list product toppings: %w", err)
	}
	return nil
}

func (r *catalogPostgresRepository) ProductExists(ctx context.Context, id int64) (bool, error) {
	var exists bool
	err := r.pool.QueryRow(ctx,
		`SELECT EXISTS (SELECT 1 FROM products WHERE id = $1 AND is_active = TRUE)`, id,
	).Scan(&exists)
	if err != nil {
		return false, fmt.Errorf("check product exists: %w", err)
	}
	return exists, nil
}

func (r *catalogPostgresRepository) HasCompletedOrderForProduct(ctx context.Context, userID, productID int64) (bool, error) {
	var eligible bool
	err := r.pool.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1
			FROM orders o
			JOIN order_items oi ON oi.order_id = o.id
			WHERE o.user_id = $1
			  AND o.status = 'completed'
			  AND oi.product_id = $2
		)`, userID, productID,
	).Scan(&eligible)
	if err != nil {
		return false, fmt.Errorf("check completed order for product: %w", err)
	}
	return eligible, nil
}