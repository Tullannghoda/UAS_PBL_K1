package config

import (
	"errors"
	"log/slog"
	"net/http"

	"bakeorder/app/model"
	"bakeorder/helper"
	"bakeorder/middleware"

	"github.com/gofiber/fiber/v2"
)

// NewApp mengonfigurasi Fiber dengan ErrorHandler terpusat dan middleware global.
func NewApp(cfg *Config) *fiber.App {
	bodyLimit := 6 * 1024 * 1024
	if cfg != nil && cfg.MaxUploadSizeMB > 0 {
		bodyLimit = int(cfg.MaxUploadSizeMB)*1024*1024 + 1024*1024
	}

	app := fiber.New(fiber.Config{
		AppName:      "BakeOrder API",
		BodyLimit:    bodyLimit,
		ErrorHandler: errorHandler,
	})

	app.Use(middleware.RequestID())
	app.Use(middleware.Logger())
	app.Use(middleware.CORS("*"))

	return app
}

func errorHandler(c *fiber.Ctx, err error) error {
	if appErr, ok := helper.AsAppError(err); ok {
		if appErr.Status >= http.StatusInternalServerError && appErr.Err != nil {
			slog.Error("internal error",
				slog.String("request_id", helper.GetRequestID(c)),
				slog.String("method", c.Method()),
				slog.String("path", c.Path()),
				slog.String("error", appErr.Err.Error()),
			)
		}
		return c.Status(appErr.Status).JSON(model.ErrorResponse{
			Success: false,
			Code:    appErr.Code,
			Message: appErr.Message,
			Details: appErr.Details,
		})
	}

	var fiberErr *fiber.Error
	if errors.As(err, &fiberErr) {
		return c.Status(fiberErr.Code).JSON(model.ErrorResponse{
			Success: false,
			Code:    "HTTP_ERROR",
			Message: fiberErr.Message,
		})
	}

	slog.Error("unhandled error",
		slog.String("request_id", helper.GetRequestID(c)),
		slog.String("method", c.Method()),
		slog.String("path", c.Path()),
		slog.String("error", err.Error()),
	)

	return c.Status(http.StatusInternalServerError).JSON(model.ErrorResponse{
		Success: false,
		Code:    "INTERNAL_ERROR",
		Message: "terjadi kesalahan pada server",
	})
}
