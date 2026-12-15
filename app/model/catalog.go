package model

import "time"

type Category struct {
	ID                   int64     `json:"id"`
	Slug                 string    `json:"slug"`
	Name                 string    `json:"name"`
	Description          string    `json:"description"`
	BaseLeadTimeHours    int       `json:"base_lead_time_hours"`
	BusyThreshold        int       `json:"busy_threshold"`
	ExtraHoursPerStep    int       `json:"extra_hours_per_step"`
	MaxExtraHours        int       `json:"max_extra_hours"`
	AllowsCustomDesign   bool      `json:"allows_custom_design"`
	AllowsReferenceImage bool      `json:"allows_reference_image"`
	CreatedAt            time.Time `json:"created_at"`
}

type ProductVariant struct {
	ID              int64  `json:"id"`
	ProductID       int64  `json:"-"`
	VariantType     string `json:"variant_type"`
	Name            string `json:"name"`
	PriceAdjustment int64  `json:"price_adjustment"`
}

type Topping struct {
	ID         int64  `json:"id"`
	Name       string `json:"name"`
	ExtraPrice int64  `json:"extra_price"`
}

type Product struct {
	ID          int64            `json:"id"`
	CategoryID  int64            `json:"category_id"`
	Name        string           `json:"name"`
	Description string           `json:"description"`
	BasePrice   int64            `json:"base_price"`
	UnitType    string           `json:"unit_type"`
	MinOrderQty int              `json:"min_order_qty"`
	CreatedAt   time.Time        `json:"created_at"`
	Variants    []ProductVariant `json:"variants"`
	Toppings    []Topping        `json:"toppings"`
}

type ProductFilter struct {
	CategoryID int64
	Search     string
	CursorID   int64
	Limit      int
}

type ProductReview struct {
	ID        string    `json:"id"`
	ProductID int64     `json:"product_id"`
	UserID    int64     `json:"user_id"`
	Username  string    `json:"username"`
	Rating    int       `json:"rating"`
	Comment   string    `json:"comment"`
	Tags      []string  `json:"tags"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

type CreateReviewRequest struct {
	Rating  int      `json:"rating"  validate:"required,min=1,max=5"`
	Comment string   `json:"comment" validate:"required,max=1000"`
	Tags    []string `json:"tags"    validate:"omitempty,max=5"`
}