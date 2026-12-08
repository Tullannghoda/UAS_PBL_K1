package handler

import (
	"errors"
	"strconv"
	"time"

	"bakeorder/app/model"
	"bakeorder/app/repository"
	"bakeorder/app/service"
	"bakeorder/helper"

	"github.com/gofiber/fiber/v2"
)

type OrderHandler struct {
	service         *service.OrderService
	uploadDir       string
	maxUploadSizeMB int64
}

func NewOrderHandler(
	orderService *service.OrderService,
	uploadDir string,
	maxUploadSizeMB int64,
) *OrderHandler {
	return &OrderHandler{
		service:         orderService,
		uploadDir:       uploadDir,
		maxUploadSizeMB: maxUploadSizeMB,
	}
}

func (h *OrderHandler) Estimate(c *fiber.Ctx) error {
	var req model.EstimateRequest

	if err := helper.ParseBody(c, &req); err != nil {
		return err
	}

	if err := helper.Validate(req); err != nil {
		return err
	}

	result, err := h.service.Estimate(c.UserContext(), req)
	if err != nil {
		return handleOrderError(err)
	}

	return helper.Success(c, result)
}

func (h *OrderHandler) Create(c *fiber.Ctx) error {
	var req model.CreateOrderRequest

	if err := helper.ParseBody(c, &req); err != nil {
		return err
	}

	if err := helper.Validate(req); err != nil {
		return err
	}

	var userID *int64
	if id, ok := helper.GetUserID(c); ok {
		userID = &id
	}

	order, err := h.service.Create(
		c.UserContext(),
		req,
		userID,
		nil,
	)
	if err != nil {
		return handleOrderError(err)
	}

	return helper.Created(c, "/orders/"+order.OrderCode, order)
}

func (h *OrderHandler) Mine(c *fiber.Ctx) error {
	userID, ok := helper.GetUserID(c)
	if !ok {
		return helper.Unauthorized("Silakan login terlebih dahulu")
	}

	cursor, limit, err := helper.ParseCursorQuery(c)
	if err != nil {
		return err
	}

	orders, err := h.service.Mine(c.UserContext(), userID, cursor, limit)
	if err != nil {
		return handleOrderError(err)
	}

	return helper.Success(c, orders)
}

func (h *OrderHandler) List(c *fiber.Ctx) error {
	if !isAdmin(c) {
		return helper.Forbidden("Akses khusus admin")
	}

	cursor, limit, err := helper.ParseCursorQuery(c)
	if err != nil {
		return err
	}

	var pickupDate *time.Time
	if value := c.Query("pickup_date"); value != "" {
		parsed, parseErr := time.Parse("2006-01-02", value)
		if parseErr != nil {
			return helper.BadRequest("Format pickup_date harus YYYY-MM-DD")
		}
		pickupDate = &parsed
	}

	orders, err := h.service.List(
		c.UserContext(),
		c.Query("status"),
		pickupDate,
		cursor,
		limit,
	)
	if err != nil {
		return handleOrderError(err)
	}

	return helper.Success(c, orders)
}

func (h *OrderHandler) UpdateStatus(c *fiber.Ctx) error {
	if !isAdmin(c) {
		return helper.Forbidden("Akses khusus admin")
	}

	orderID, err := helper.ParseIDParam(c, "id")
	if err != nil {
		return err
	}

	var req model.UpdateOrderStatusRequest
	if err := helper.ParseBody(c, &req); err != nil {
		return err
	}

	if err := helper.Validate(req); err != nil {
		return err
	}

	actorID, _ := helper.GetUserID(c)

	err = h.service.UpdateStatus(
		c.UserContext(),
		orderID,
		req.Status,
		actorID,
		req.Note,
		0,
	)
	if err != nil {
		return handleOrderError(err)
	}

	return helper.Success(c, fiber.Map{"id": orderID}, "Status pesanan berhasil diperbarui")
}

func (h *OrderHandler) ConfirmPayment(c *fiber.Ctx) error {
	if !isAdmin(c) {
		return helper.Forbidden("Akses khusus admin")
	}

	orderID, err := helper.ParseIDParam(c, "id")
	if err != nil {
		return err
	}

	var req model.ConfirmPaymentRequest
	if err := helper.ParseBody(c, &req); err != nil {
		return err
	}

	if err := helper.Validate(req); err != nil {
		return err
	}

	actorID, _ := helper.GetUserID(c)

	if err := h.service.ConfirmPayment(
		c.UserContext(),
		orderID,
		req,
		actorID,
	); err != nil {
		return handleOrderError(err)
	}

	return helper.Success(c, fiber.Map{"id": orderID}, "Pembayaran berhasil dikonfirmasi")
}

func (h *OrderHandler) Cancel(c *fiber.Ctx) error {
	userID, ok := helper.GetUserID(c)
	if !ok {
		return helper.Unauthorized("Silakan login terlebih dahulu")
	}

	orderID, err := helper.ParseIDParam(c, "id")
	if err != nil {
		return err
	}

	if err := h.service.Cancel(
		c.UserContext(),
		orderID,
		userID,
		"Pembatalan oleh pelanggan",
	); err != nil {
		return handleOrderError(err)
	}

	return helper.Success(c, fiber.Map{"id": orderID}, "Pesanan berhasil dibatalkan")
}

func isAdmin(c *fiber.Ctx) bool {
	role, ok := helper.GetRole(c)
	if !ok {
		return false
	}

	return role == "admin" || role == "cashier"
}

func handleOrderError(err error) error {
	switch {
	case errors.Is(err, repository.ErrNotFound):
		return helper.NotFound("Pesanan tidak ditemukan")
	case errors.Is(err, repository.ErrDuplicate):
		return helper.Conflict("Data pesanan sudah tersedia")
	case errors.Is(err, repository.ErrConflict):
		return helper.Conflict("Pesanan mengalami konflik perubahan")
	case errors.Is(err, repository.ErrInvalidID):
		return helper.BadRequest("ID pesanan tidak valid")
	case errors.Is(err, service.ErrInvalidOrderRequest):
		return helper.BadRequest(err.Error())
	case errors.Is(err, service.ErrMinimumOrderQty):
		return helper.BadRequest(err.Error())
	case errors.Is(err, service.ErrLeadTimeNotMet):
		return helper.Conflict(err.Error())
	case errors.Is(err, service.ErrDailyCapacityReached):
		return helper.Conflict(err.Error())
	default:
		return helper.Internal(err)
	}
}

func parseExpectedVersion(c *fiber.Ctx) (int64, error) {
	value := c.Get("If-Match")
	if value == "" {
		return 0, nil
	}

	version, err := strconv.ParseInt(value, 10, 64)
	if err != nil || version < 0 {
		return 0, helper.BadRequest("Header If-Match tidak valid")
	}

	return version, nil
}
