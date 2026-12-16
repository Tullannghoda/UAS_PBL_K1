package service

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"bakeorder/app/model"
	"bakeorder/app/repository"
	"bakeorder/helper"

	"github.com/gofiber/fiber/v2"
	"github.com/jackc/pgx/v5"
)

var (
	ErrInvalidOrderRequest  = errors.New("permintaan pesanan tidak valid")
	ErrMinimumOrderQty      = errors.New("jumlah pesanan kurang dari minimum")
	ErrLeadTimeNotMet       = errors.New("waktu pengambilan belum memenuhi lead time")
	ErrDailyCapacityReached = errors.New("kapasitas produksi harian sudah penuh")
)

type OrderService struct {
	repo            repository.OrderRepository
	txManager       repository.TxManager
	outbox          repository.OutboxRepository
	now             func() time.Time
	uploadDir       string
	maxUploadSizeMB int64
}

func NewOrderService(
	repo repository.OrderRepository,
	txManager repository.TxManager,
) *OrderService {
	return &OrderService{
		repo:      repo,
		txManager: txManager,
		now:       time.Now,
	}
}

func (s *OrderService) SetOutbox(outbox repository.OutboxRepository) {
	s.outbox = outbox
}

func (s *OrderService) SetUploadConfig(uploadDir string, maxSizeMB int64) {
	s.uploadDir = uploadDir
	s.maxUploadSizeMB = maxSizeMB
}

type categoryLoad struct {
	activeOrderCount int
	maxDailyOrders   int
	pricing          model.ProductPricing
}

type preparedOrderItem struct {
	item     model.OrderItem
	toppings []model.OrderItemTopping
}

func validateOrderItems(items []model.OrderItemRequest) error {
	if len(items) == 0 {
		return fmt.Errorf("%w: minimal harus ada satu item", ErrInvalidOrderRequest)
	}

	for i, item := range items {
		if item.ProductID <= 0 {
			return fmt.Errorf("%w: product_id item ke-%d tidak valid", ErrInvalidOrderRequest, i+1)
		}
		if item.Quantity <= 0 {
			return fmt.Errorf("%w: quantity item ke-%d harus lebih dari nol", ErrInvalidOrderRequest, i+1)
		}
		if item.VariantID != nil && *item.VariantID <= 0 {
			return fmt.Errorf("%w: variant_id item ke-%d tidak valid", ErrInvalidOrderRequest, i+1)
		}
	}
	return nil
}

func validateCreateRequest(req model.CreateOrderRequest) error {
	if strings.TrimSpace(req.CustomerName) == "" {
		return fmt.Errorf("%w: nama pelanggan wajib diisi", ErrInvalidOrderRequest)
	}
	if strings.TrimSpace(req.CustomerPhone) == "" {
		return fmt.Errorf("%w: nomor telepon wajib diisi", ErrInvalidOrderRequest)
	}
	if req.PickupAt.IsZero() {
		return fmt.Errorf("%w: waktu pengambilan wajib diisi", ErrInvalidOrderRequest)
	}
	return validateOrderItems(req.Items)
}

func calculateUnitPrice(pricing model.ProductPricing) int64 {
	unitPrice := pricing.BasePrice + pricing.VariantAdjustment

	for _, topping := range pricing.Toppings {
		unitPrice += topping.ExtraPrice
	}

	return unitPrice
}

func (s *OrderService) prepareItems(
	ctx context.Context,
	repo repository.OrderRepository,
	requestItems []model.OrderItemRequest,
	referenceImageURL *string,
) ([]preparedOrderItem, map[int64]model.ProductPricing, int64, error) {
	prepared := make([]preparedOrderItem, 0, len(requestItems))
	pricings := make(map[int64]model.ProductPricing)
	var totalPrice int64

	for i, requestItem := range requestItems {
		pricing, err := repo.GetProductPricing(
			ctx,
			requestItem.ProductID,
			requestItem.VariantID,
			requestItem.ToppingIDs,
		)
		if err != nil {
			return nil, nil, 0, fmt.Errorf("gagal mengambil harga produk item %d: %w", i+1, err)
		}

		if requestItem.Quantity < pricing.MinOrderQty {
			return nil, nil, 0, fmt.Errorf(
				"%w: produk %s membutuhkan minimal %d item",
				ErrMinimumOrderQty,
				pricing.ProductName,
				pricing.MinOrderQty,
			)
		}

		unitPrice := calculateUnitPrice(*pricing)

		toppingPrices := make([]int64, 0, len(pricing.Toppings))
		toppings := make([]model.OrderItemTopping, 0, len(pricing.Toppings))

		for _, topping := range pricing.Toppings {
			toppingPrices = append(toppingPrices, topping.ExtraPrice)
			toppings = append(toppings, model.OrderItemTopping{
				ToppingID:   topping.ID,
				ToppingName: topping.Name,
				ExtraPrice:  topping.ExtraPrice,
			})
		}

		subtotal := CalculateItemSubtotal(OrderPriceInput{
			Quantity:          requestItem.Quantity,
			BasePrice:         pricing.BasePrice,
			VariantAdjustment: pricing.VariantAdjustment,
			ToppingPrices:     toppingPrices,
		})

		customSpec := requestItem.CustomSpec
		if customSpec == nil {
			customSpec = model.CustomSpec{}
		}

		var itemImageURL *string
		if i == 0 && referenceImageURL != nil {
			itemImageURL = referenceImageURL
		}

		prepared = append(prepared, preparedOrderItem{
			item: model.OrderItem{
				ProductID:         requestItem.ProductID,
				VariantID:         requestItem.VariantID,
				Quantity:          requestItem.Quantity,
				UnitPrice:         unitPrice,
				Subtotal:          subtotal,
				CustomSpec:        customSpec,
				ReferenceImageURL: itemImageURL,
			},
			toppings: toppings,
		})

		pricings[pricing.CategoryID] = *pricing
		totalPrice += subtotal
	}

	return prepared, pricings, totalPrice, nil
}

func (s *OrderService) calculateEarliestPickup(
	now time.Time,
	pricings map[int64]model.ProductPricing,
	loads map[int64]categoryLoad,
) (time.Time, bool) {
	var earliest time.Time
	isBusy := false

	for categoryID, pricing := range pricings {
		load := loads[categoryID]

		leadHours := CalculateCategoryLeadHours(LeadTimeInput{
			BaseLeadTimeHours: pricing.BaseLeadTimeHours,
			BusyThreshold:     pricing.BusyThreshold,
			ExtraHoursPerStep: pricing.ExtraHoursPerStep,
			MaxExtraHours:     pricing.MaxExtraHours,
			ActiveOrderCount:  load.activeOrderCount,
		})

		categoryEarliest := CalculateEarliestPickup(now, leadHours)

		if earliest.IsZero() || categoryEarliest.After(earliest) {
			earliest = categoryEarliest
		}

		if pricing.BusyThreshold > 0 &&
			load.activeOrderCount >= pricing.BusyThreshold {
			isBusy = true
		}
	}

	return earliest, isBusy
}

// Estimate menghitung estimasi harga dan waktu pengambilan pesanan.
func (s *OrderService) Estimate(
	ctx context.Context,
	req model.EstimateRequest,
) (*model.EstimateResponse, error) {
	if req.PickupAt.IsZero() {
		return nil, fmt.Errorf("%w: pickup_at wajib diisi", ErrInvalidOrderRequest)
	}

	if err := validateOrderItems(req.Items); err != nil {
		return nil, err
	}

	_, pricings, totalPrice, err := s.prepareItems(
		ctx,
		s.repo,
		req.Items,
		nil,
	)
	if err != nil {
		return nil, err
	}

	loads := make(map[int64]categoryLoad)

	for categoryID, pricing := range pricings {
		activeCount, err := s.repo.GetCategoryLoad(
			ctx,
			categoryID,
			req.PickupAt,
		)
		if err != nil {
			return nil, fmt.Errorf("gagal mengambil beban produksi: %w", err)
		}

		loads[categoryID] = categoryLoad{
			activeOrderCount: activeCount,
			pricing:          pricing,
		}
	}

	earliest, isBusy := s.calculateEarliestPickup(
		s.now(),
		pricings,
		loads,
	)

	return &model.EstimateResponse{
		TotalPrice:       totalPrice,
		EarliestPickupAt: earliest,
		IsBusy:           isBusy,
	}, nil
}

func generateOrderCode(now time.Time) (string, error) {
	randomBytes := make([]byte, 4)

	if _, err := rand.Read(randomBytes); err != nil {
		return "", fmt.Errorf("gagal membuat kode pesanan: %w", err)
	}

	return fmt.Sprintf(
		"BO-%s-%s",
		now.Format("20060102"),
		strings.ToUpper(hex.EncodeToString(randomBytes)),
	), nil
}

// Create membuat pesanan melalui transaksi database.
func (s *OrderService) Create(
	ctx context.Context,
	req model.CreateOrderRequest,
	userID *int64,
	referenceImageURL *string,
) (*model.Order, error) {
	if err := validateCreateRequest(req); err != nil {
		return nil, err
	}

	now := s.now()

	orderCode, err := generateOrderCode(now)
	if err != nil {
		return nil, err
	}

	order := &model.Order{
		OrderCode:     orderCode,
		CustomerName:  strings.TrimSpace(req.CustomerName),
		CustomerPhone: strings.TrimSpace(req.CustomerPhone),
		PickupAt:      req.PickupAt,
		Notes:         strings.TrimSpace(req.Notes),
		Status:        "pending",
		PaymentStatus: "unpaid",
		CreatedAt:     now,
		UpdatedAt:     now,
		Version:       1,
	}

	if userID != nil {
		id := *userID
		order.UserID = &id
		order.OrderChannel = "online"
	} else {
		order.OrderChannel = "walk_in"
	}

	err = s.txManager.WithTx(ctx, func(tx pgx.Tx) error {
		txRepo := s.repo.WithTx(tx)

		preparedItems, pricings, totalPrice, err := s.prepareItems(
			ctx,
			txRepo,
			req.Items,
			referenceImageURL,
		)
		if err != nil {
			return err
		}

		categoryIDs := make([]int64, 0, len(pricings))
		for categoryID := range pricings {
			categoryIDs = append(categoryIDs, categoryID)
		}

		// Mengunci kategori secara berurutan untuk mengurangi risiko deadlock.
		sort.Slice(categoryIDs, func(i, j int) bool {
			return categoryIDs[i] < categoryIDs[j]
		})

		loads := make(map[int64]categoryLoad)

		for _, categoryID := range categoryIDs {
			activeCount, maxDailyOrders, err := txRepo.LockCategoryLoad(
				ctx,
				categoryID,
				req.PickupAt,
			)
			if err != nil {
				return fmt.Errorf("gagal mengunci beban produksi: %w", err)
			}

			if maxDailyOrders > 0 && activeCount >= maxDailyOrders {
				return fmt.Errorf(
					"%w: kategori %d",
					ErrDailyCapacityReached,
					categoryID,
				)
			}

			loads[categoryID] = categoryLoad{
				activeOrderCount: activeCount,
				maxDailyOrders:   maxDailyOrders,
				pricing:          pricings[categoryID],
			}
		}

		earliest, _ := s.calculateEarliestPickup(
			now,
			pricings,
			loads,
		)

		if req.PickupAt.Before(earliest) {
			return fmt.Errorf(
				"%w: waktu paling awal adalah %s",
				ErrLeadTimeNotMet,
				earliest.Format(time.RFC3339),
			)
		}

		// Beban produksi bertambah satu kali untuk setiap kategori unik.
		for _, categoryID := range categoryIDs {
			if err := txRepo.IncrementCategoryLoad(
				ctx,
				categoryID,
				req.PickupAt,
			); err != nil {
				return fmt.Errorf("gagal memperbarui beban produksi: %w", err)
			}
		}

		order.TotalPrice = totalPrice
		order.EarliestPickupSnapshot = earliest

		items := make([]model.OrderItemWithToppings, 0, len(preparedItems))

		for _, prepared := range preparedItems {
			items = append(items, model.OrderItemWithToppings{
				Item:     prepared.item,
				Toppings: prepared.toppings,
			})
		}

		if err := txRepo.Create(ctx, order, func() []model.OrderItemWithToppings {
			return items
		}()); err != nil {
			return fmt.Errorf("gagal menyimpan pesanan: %w", err)
		}

		if s.outbox != nil && order.UserID != nil && *order.UserID > 0 {
			if err := s.outbox.InsertWithExec(ctx, tx, model.EventOrderCreated, model.OrderNotificationEvent{
				OrderID:      order.ID,
				OrderCode:    order.OrderCode,
				UserID:       *order.UserID,
				CustomerName: order.CustomerName,
				Status:       order.Status,
				TotalPrice:   order.TotalPrice,
				PickupAt:     order.PickupAt,
			}); err != nil {
				return fmt.Errorf("gagal mencatat event outbox: %w", err)
			}
		}

		return nil
	})

	if err != nil {
		return nil, err
	}

	return order, nil
}

func normalizePagination(cursor int64, limit int) (int64, int, error) {
	if cursor < 0 {
		return 0, 0, fmt.Errorf("%w: cursor tidak boleh negatif", ErrInvalidOrderRequest)
	}

	if limit <= 0 {
		limit = 20
	}
	if limit > 100 {
		limit = 100
	}

	return cursor, limit, nil
}

// Mine mengambil riwayat pesanan milik pelanggan.
func (s *OrderService) Mine(
	ctx context.Context,
	userID int64,
	cursor int64,
	limit int,
) ([]model.OrderResponse, error) {
	if userID <= 0 {
		return nil, fmt.Errorf("%w: user ID tidak valid", ErrInvalidOrderRequest)
	}

	cursor, limit, err := normalizePagination(cursor, limit)
	if err != nil {
		return nil, err
	}

	return s.repo.GetMine(ctx, userID, cursor, limit)
}

// List mengambil daftar pesanan untuk staff atau admin.
// Pemeriksaan hak akses tetap harus dilakukan melalui middleware.
func (s *OrderService) List(
	ctx context.Context,
	status string,
	pickupDate *time.Time,
	cursor int64,
	limit int,
) ([]model.OrderResponse, error) {
	cursor, limit, err := normalizePagination(cursor, limit)
	if err != nil {
		return nil, err
	}

	status = strings.TrimSpace(status)

	if status != "" {
		validStatuses := map[string]bool{
			"pending":       true,
			"confirmed":     true,
			"in_production": true,
			"ready":         true,
			"completed":     true,
			"cancelled":     true,
			"rejected":      true,
		}

		if !validStatuses[status] {
			return nil, fmt.Errorf("%w: status pesanan tidak dikenal", ErrInvalidOrderRequest)
		}
	}

	return s.repo.List(ctx, status, pickupDate, cursor, limit)
}

func isValidStatusTransition(from, to string) bool {
	transitions := map[string][]string{
		"pending":       {"confirmed", "rejected"},
		"confirmed":     {"in_production"},
		"in_production": {"ready"},
		"ready":         {"completed"},
	}

	for _, allowed := range transitions[from] {
		if allowed == to {
			return true
		}
	}

	return false
}

// UpdateStatus mengubah status pesanan dengan optimistic locking.
func (s *OrderService) UpdateStatus(
	ctx context.Context,
	orderID int64,
	status string,
	actorID int64,
	note string,
	expectedVersion int64,
) error {
	if orderID <= 0 || actorID <= 0 || expectedVersion <= 0 {
		return fmt.Errorf("%w: ID atau version tidak valid", ErrInvalidOrderRequest)
	}

	status = strings.TrimSpace(status)

	current, err := s.repo.GetByID(ctx, orderID)
	if err != nil {
		return err
	}

	if !isValidStatusTransition(current.Order.Status, status) {
		return fmt.Errorf(
			"%w: perubahan status dari %s ke %s tidak diperbolehkan",
			ErrInvalidOrderRequest,
			current.Order.Status,
			status,
		)
	}

	trimmedNote := strings.TrimSpace(note)
	if s.outbox != nil && current.Order.UserID != nil && *current.Order.UserID > 0 {
		return s.txManager.WithTx(ctx, func(tx pgx.Tx) error {
			if err := s.repo.WithTx(tx).UpdateStatus(
				ctx,
				orderID,
				status,
				actorID,
				trimmedNote,
				expectedVersion,
			); err != nil {
				return err
			}
			return s.outbox.InsertWithExec(ctx, tx, model.EventOrderStatusChanged, model.OrderNotificationEvent{
				OrderID:      current.Order.ID,
				OrderCode:    current.Order.OrderCode,
				UserID:       *current.Order.UserID,
				CustomerName: current.Order.CustomerName,
				Status:       status,
				TotalPrice:   current.Order.TotalPrice,
				PickupAt:     current.Order.PickupAt,
				Note:         trimmedNote,
			})
		})
	}

	return s.repo.UpdateStatus(
		ctx,
		orderID,
		status,
		actorID,
		trimmedNote,
		expectedVersion,
	)
}

// ConfirmPayment mengonfirmasi pembayaran pesanan.
func (s *OrderService) ConfirmPayment(
	ctx context.Context,
	orderID int64,
	request model.ConfirmPaymentRequest,
	actorID int64,
) error {
	if orderID <= 0 || actorID <= 0 {
		return fmt.Errorf("%w: ID pesanan atau actor tidak valid", ErrInvalidOrderRequest)
	}

	request.PaymentStatus = strings.TrimSpace(request.PaymentStatus)
	request.PaymentMethod = strings.TrimSpace(request.PaymentMethod)

	if request.PaymentStatus != "dp_paid" && request.PaymentStatus != "paid" {
		return fmt.Errorf("%w: status pembayaran harus dp_paid atau paid", ErrInvalidOrderRequest)
	}

	if request.PaymentMethod == "" || request.PaidAmount <= 0 {
		return fmt.Errorf("%w: metode dan jumlah pembayaran wajib valid", ErrInvalidOrderRequest)
	}

	order, err := s.repo.GetByID(ctx, orderID)
	if err != nil {
		return err
	}

	if order.Order.Status == "cancelled" || order.Order.Status == "rejected" {
		return fmt.Errorf("%w: pesanan sudah dibatalkan atau ditolak", ErrInvalidOrderRequest)
	}

	if request.PaymentStatus == "paid" && request.PaidAmount < order.Order.TotalPrice {
		return fmt.Errorf("%w: pembayaran lunas kurang dari total pesanan", ErrInvalidOrderRequest)
	}

	if request.PaymentStatus == "dp_paid" && request.PaidAmount >= order.Order.TotalPrice {
		return fmt.Errorf("%w: pembayaran DP harus kurang dari total pesanan", ErrInvalidOrderRequest)
	}

	return s.repo.ConfirmPayment(ctx, orderID, request, actorID)
}

// Cancel membatalkan pesanan milik pelanggan yang masih pending.
func (s *OrderService) Cancel(
	ctx context.Context,
	orderID int64,
	actorID int64,
	note string,
) error {
	if orderID <= 0 || actorID <= 0 {
		return fmt.Errorf("%w: ID pesanan atau pelanggan tidak valid", ErrInvalidOrderRequest)
	}

	order, err := s.repo.GetByID(ctx, orderID)
	if err != nil {
		return err
	}

	if order.Order.UserID == nil || *order.Order.UserID != actorID {
		return fmt.Errorf("%w: pesanan bukan milik pelanggan ini", ErrInvalidOrderRequest)
	}

	if order.Order.Status != "pending" {
		return fmt.Errorf("%w: hanya pesanan pending yang dapat dibatalkan", ErrInvalidOrderRequest)
	}

	trimmedNote := strings.TrimSpace(note)
	if s.outbox != nil && order.Order.UserID != nil && *order.Order.UserID > 0 {
		return s.txManager.WithTx(ctx, func(tx pgx.Tx) error {
			if err := s.repo.WithTx(tx).Cancel(ctx, orderID, actorID, trimmedNote); err != nil {
				return err
			}
			return s.outbox.InsertWithExec(ctx, tx, model.EventOrderCancelled, model.OrderNotificationEvent{
				OrderID:      order.Order.ID,
				OrderCode:    order.Order.OrderCode,
				UserID:       *order.Order.UserID,
				CustomerName: order.Order.CustomerName,
				Status:       "cancelled",
				TotalPrice:   order.Order.TotalPrice,
				PickupAt:     order.Order.PickupAt,
				Note:         trimmedNote,
			})
		})
	}

	return s.repo.Cancel(ctx, orderID, actorID, trimmedNote)
}

// @Summary      Estimasi harga dan waktu ambil
// @Description  Menghitung total harga dan waktu pengambilan tercepat (Smart Dynamic Lead Time). Wajib login.
// @Tags         Pesanan
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Param        body  body      model.EstimateRequest  true  "Waktu ambil dan item pesanan"
// @Success      200   {object}  model.WebResponse{data=model.EstimateResponse}
// @Failure      400   {object}  model.ErrorResponse
// @Failure      401   {object}  model.ErrorResponse
// @Failure      409   {object}  model.ErrorResponse
// @Router       /orders/estimate [post]
func (s *OrderService) EstimateHandler(c *fiber.Ctx) error {
	var req model.EstimateRequest

	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"message": "Format permintaan tidak valid",
		})
	}

	result, err := s.Estimate(c.UserContext(), req)
	if err != nil {
		return orderHandlerError(c, err)
	}

	return c.Status(fiber.StatusOK).JSON(fiber.Map{
		"message": "Estimasi pesanan berhasil",
		"data":    result,
	})
}

// @Summary      Buat pesanan
// @Description  Customer membuat pesanan online, staff/admin membuat pesanan walk-in. Handler juga membaca file referensi desain dari field form reference_image jika dikirim sebagai multipart/form-data (Swagger UI hanya mencoba body JSON).
// @Tags         Pesanan
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Param        body  body      model.CreateOrderRequest  true  "Data pemesan dan item pesanan"
// @Success      201   {object}  model.WebResponse{data=model.Order}
// @Failure      400   {object}  model.ErrorResponse
// @Failure      401   {object}  model.ErrorResponse
// @Failure      403   {object}  model.ErrorResponse
// @Failure      409   {object}  model.ErrorResponse
// @Router       /orders [post]
func (s *OrderService) CreateHandler(c *fiber.Ctx) error {
	var req model.CreateOrderRequest

	isMultipart := strings.HasPrefix(strings.ToLower(c.Get("Content-Type")), "multipart/form-data")
	if isMultipart && strings.TrimSpace(c.FormValue("payload")) != "" {
		if err := json.Unmarshal([]byte(c.FormValue("payload")), &req); err != nil {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
				"message": "Format field payload multipart tidak valid",
			})
		}
	} else {
		if err := c.BodyParser(&req); err != nil {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
				"message": "Format permintaan tidak valid",
			})
		}
		if isMultipart && len(req.Items) == 0 && strings.TrimSpace(c.FormValue("items")) != "" {
			if err := json.Unmarshal([]byte(c.FormValue("items")), &req.Items); err != nil {
				return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
					"message": "Format field items multipart tidak valid",
				})
			}
		}
	}

	role, ok := helper.GetRole(c)
	if !ok {
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{
			"message": "Informasi role tidak ditemukan",
		})
	}

	var userID *int64

	switch role {
	case "customer":
		id, exists := helper.GetUserID(c)
		if !exists || id <= 0 {
			return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{
				"message": "Identitas pelanggan tidak valid",
			})
		}
		userID = &id

	case "staff", "admin":
		// Pesanan walk-in tidak dikaitkan dengan akun pelanggan.

	default:
		return c.Status(fiber.StatusForbidden).JSON(fiber.Map{
			"message": "Role tidak diizinkan membuat pesanan",
		})
	}

	var imagePath *string

	if strings.HasPrefix(strings.ToLower(c.Get("Content-Type")), "multipart/form-data") {
		file, err := c.FormFile("reference_image")
		if err == nil {
			path, saveErr := helper.SaveReferenceImage(
				file,
				s.uploadDir,
				s.maxUploadSizeMB,
			)
			if saveErr != nil {
				return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
					"message": saveErr.Error(),
				})
			}
			imagePath = &path
		}
	}

	order, err := s.Create(
		c.UserContext(),
		req,
		userID,
		imagePath,
	)
	if err != nil {
		if imagePath != nil {
			_ = os.Remove(*imagePath)
		}
		return orderHandlerError(c, err)
	}

	c.Set("Location", "/orders/"+order.OrderCode)

	return c.Status(fiber.StatusCreated).JSON(fiber.Map{
		"message": "Pesanan berhasil dibuat",
		"data":    order,
	})
}

// @Summary      Riwayat pesanan saya
// @Description  Daftar pesanan milik customer yang sedang login. Cursor berupa ID pesanan terakhir (angka).
// @Tags         Pesanan
// @Produce      json
// @Security     BearerAuth
// @Param        cursor  query     int  false  "ID pesanan terakhir dari halaman sebelumnya (default 0)"
// @Param        limit   query     int  false  "Jumlah data (default 20, maks 100)"
// @Success      200     {object}  model.WebResponse{data=[]model.OrderResponse}
// @Failure      400     {object}  model.ErrorResponse
// @Failure      401     {object}  model.ErrorResponse
// @Failure      403     {object}  model.ErrorResponse
// @Router       /orders/mine [get]
func (s *OrderService) MineHandler(c *fiber.Ctx) error {
	userID, ok := helper.GetUserID(c)
	if !ok || userID <= 0 {
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{
			"message": "Identitas pengguna tidak valid",
		})
	}

	cursor, err := strconv.ParseInt(c.Query("cursor", "0"), 10, 64)
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"message": "Cursor tidak valid",
		})
	}

	limit, err := strconv.Atoi(c.Query("limit", "20"))
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"message": "Limit tidak valid",
		})
	}

	orders, err := s.Mine(c.UserContext(), userID, cursor, limit)
	if err != nil {
		return orderHandlerError(c, err)
	}

	return c.Status(fiber.StatusOK).JSON(fiber.Map{
		"message": "Riwayat pesanan berhasil diambil",
		"data":    orders,
	})
}

// @Summary      Daftar seluruh antrean pesanan
// @Description  Untuk staff dan admin (permission order:list). Bisa difilter status dan tanggal ambil.
// @Tags         Pesanan
// @Produce      json
// @Security     BearerAuth
// @Param        status       query     string  false  "pending, confirmed, in_production, ready, completed, cancelled, atau rejected"
// @Param        pickup_date  query     string  false  "Tanggal ambil, format YYYY-MM-DD"
// @Param        cursor       query     int     false  "ID pesanan terakhir dari halaman sebelumnya (default 0)"
// @Param        limit        query     int     false  "Jumlah data (default 20, maks 100)"
// @Success      200          {object}  model.WebResponse{data=[]model.OrderResponse}
// @Failure      400          {object}  model.ErrorResponse
// @Failure      401          {object}  model.ErrorResponse
// @Failure      403          {object}  model.ErrorResponse
// @Router       /orders [get]
func (s *OrderService) ListHandler(c *fiber.Ctx) error {
	cursor, err := strconv.ParseInt(c.Query("cursor", "0"), 10, 64)
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"message": "Cursor tidak valid",
		})
	}

	limit, err := strconv.Atoi(c.Query("limit", "20"))
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"message": "Limit tidak valid",
		})
	}

	var pickupDate *time.Time
	if dateValue := c.Query("pickup_date"); dateValue != "" {
		parsedDate, parseErr := time.Parse("2006-01-02", dateValue)
		if parseErr != nil {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
				"message": "Format pickup_date harus YYYY-MM-DD",
			})
		}
		pickupDate = &parsedDate
	}

	orders, err := s.List(
		c.UserContext(),
		c.Query("status"),
		pickupDate,
		cursor,
		limit,
	)
	if err != nil {
		return orderHandlerError(c, err)
	}

	return c.Status(fiber.StatusOK).JSON(fiber.Map{
		"message": "Daftar pesanan berhasil diambil",
		"data":    orders,
	})
}

// @Summary      Ubah status pesanan
// @Description  Untuk staff dan admin (permission order:update:status). Memakai optimistic locking: header If-Match wajib berisi nilai version pesanan.
// @Tags         Pesanan
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Param        id        path      int                             true  "ID pesanan"
// @Param        If-Match  header    int                             true  "Version pesanan saat ini"
// @Param        body      body      model.UpdateOrderStatusRequest  true  "Status baru dan catatan"
// @Success      200       {object}  model.WebResponse
// @Failure      400       {object}  model.ErrorResponse
// @Failure      401       {object}  model.ErrorResponse
// @Failure      403       {object}  model.ErrorResponse
// @Failure      404       {object}  model.ErrorResponse
// @Failure      409       {object}  model.ErrorResponse
// @Router       /orders/{id}/status [patch]
func (s *OrderService) UpdateStatusHandler(c *fiber.Ctx) error {
	orderID, err := strconv.ParseInt(c.Params("id"), 10, 64)
	if err != nil || orderID <= 0 {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"message": "ID pesanan tidak valid",
		})
	}

	actorID, ok := helper.GetUserID(c)
	if !ok || actorID <= 0 {
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{
			"message": "Identitas pengguna tidak valid",
		})
	}

	var req struct {
		Status string `json:"status"`
		Note   string `json:"note"`
	}

	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"message": "Format permintaan tidak valid",
		})
	}

	versionHeader := strings.TrimSpace(c.Get("If-Match"))
	versionHeader = strings.Trim(versionHeader, "\"")

	expectedVersion, err := strconv.ParseInt(versionHeader, 10, 64)
	if err != nil || expectedVersion <= 0 {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"message": "Header If-Match wajib berisi version pesanan yang valid",
		})
	}

	if err := s.UpdateStatus(
		c.UserContext(),
		orderID,
		req.Status,
		actorID,
		req.Note,
		expectedVersion,
	); err != nil {
		return orderHandlerError(c, err)
	}

	return c.Status(fiber.StatusOK).JSON(fiber.Map{
		"message": "Status pesanan berhasil diperbarui",
	})
}

// @Summary      Konfirmasi pembayaran manual
// @Description  Untuk staff dan admin (permission order:confirm:payment). Mencatat pembayaran dp_paid atau paid di kasir.
// @Tags         Pesanan
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Param        id    path      int                           true  "ID pesanan"
// @Param        body  body      model.ConfirmPaymentRequest   true  "Status, metode, dan jumlah pembayaran"
// @Success      200   {object}  model.WebResponse
// @Failure      400   {object}  model.ErrorResponse
// @Failure      401   {object}  model.ErrorResponse
// @Failure      403   {object}  model.ErrorResponse
// @Failure      404   {object}  model.ErrorResponse
// @Router       /orders/{id}/payment [patch]
func (s *OrderService) ConfirmPaymentHandler(c *fiber.Ctx) error {
	orderID, err := strconv.ParseInt(c.Params("id"), 10, 64)
	if err != nil || orderID <= 0 {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"message": "ID pesanan tidak valid",
		})
	}

	actorID, ok := helper.GetUserID(c)
	if !ok || actorID <= 0 {
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{
			"message": "Identitas pengguna tidak valid",
		})
	}

	var req model.ConfirmPaymentRequest
	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"message": "Format permintaan pembayaran tidak valid",
		})
	}

	if err := s.ConfirmPayment(
		c.UserContext(),
		orderID,
		req,
		actorID,
	); err != nil {
		return orderHandlerError(c, err)
	}

	return c.Status(fiber.StatusOK).JSON(fiber.Map{
		"message": "Pembayaran berhasil dikonfirmasi",
	})
}

// @Summary      Batalkan pesanan
// @Description  Customer membatalkan pesanannya sendiri selama status masih pending.
// @Tags         Pesanan
// @Produce      json
// @Security     BearerAuth
// @Param        id   path      int  true  "ID pesanan"
// @Success      200  {object}  model.WebResponse
// @Failure      400  {object}  model.ErrorResponse
// @Failure      401  {object}  model.ErrorResponse
// @Failure      403  {object}  model.ErrorResponse
// @Failure      404  {object}  model.ErrorResponse
// @Router       /orders/{id}/cancel [post]
func (s *OrderService) CancelHandler(c *fiber.Ctx) error {
	orderID, err := strconv.ParseInt(c.Params("id"), 10, 64)
	if err != nil || orderID <= 0 {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"message": "ID pesanan tidak valid",
		})
	}

	actorID, ok := helper.GetUserID(c)
	if !ok || actorID <= 0 {
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{
			"message": "Identitas pengguna tidak valid",
		})
	}

	if err := s.Cancel(
		c.UserContext(),
		orderID,
		actorID,
		"Pembatalan oleh pelanggan",
	); err != nil {
		return orderHandlerError(c, err)
	}

	return c.Status(fiber.StatusOK).JSON(fiber.Map{
		"message": "Pesanan berhasil dibatalkan",
	})
}

// orderHandlerError menerjemahkan error service dan repository menjadi HTTP response.
func orderHandlerError(c *fiber.Ctx, err error) error {
	switch {
	case errors.Is(err, repository.ErrNotFound):
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{
			"message": "Pesanan tidak ditemukan",
		})

	case errors.Is(err, repository.ErrDuplicate):
		return c.Status(fiber.StatusConflict).JSON(fiber.Map{
			"message": "Data pesanan sudah tersedia",
		})

	case errors.Is(err, repository.ErrConflict):
		return c.Status(fiber.StatusConflict).JSON(fiber.Map{
			"message": "Pesanan mengalami konflik perubahan",
		})

	case errors.Is(err, repository.ErrInvalidID),
		errors.Is(err, ErrInvalidOrderRequest),
		errors.Is(err, ErrMinimumOrderQty):
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"message": err.Error(),
		})

	case errors.Is(err, ErrLeadTimeNotMet),
		errors.Is(err, ErrDailyCapacityReached):
		return c.Status(fiber.StatusConflict).JSON(fiber.Map{
			"message": err.Error(),
		})

	default:
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"message": "Terjadi kesalahan saat memproses pesanan",
		})
	}
}
