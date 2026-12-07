package helper

import (
	"net/http"

	"github.com/gofiber/fiber/v2"

	"bakeorder/app/model"
)

func Success(c *fiber.Ctx, data any, message ...string) error {
	msg := ""
	if len(message) > 0 {
		msg = message[0]
	}
	return c.Status(http.StatusOK).JSON(model.WebResponse{
		Success: true,
		Message: msg,
		Data:    data,
	})
}

func Created(c *fiber.Ctx, location string, data any) error {
	c.Set(fiber.HeaderLocation, location)
	return c.Status(http.StatusCreated).JSON(model.WebResponse{
		Success: true,
		Data:    data,
	})
}

func SuccessCursor(c *fiber.Ctx, data any, meta model.CursorMeta) error {
	return c.Status(http.StatusOK).JSON(model.CursorResponse{
		Success: true,
		Data:    data,
		Meta:    meta,
	})
}

func NoContent(c *fiber.Ctx) error {
	return c.SendStatus(http.StatusNoContent)
}