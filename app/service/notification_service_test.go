package service

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"bakeorder/app/model"
	"bakeorder/helper"

	"github.com/gofiber/fiber/v2"
)

func TestNotificationServiceMine(t *testing.T) {
	repo := newFakeNotifRepo()
	repo.byUser = []model.Notification{
		{
			ID:       1,
			OutboxID: 10,
			UserID:   5,
			Channel:  "email",
			Subject:  "Pesanan BO-001 Diterima",
			Body:     "Dijadwalkan selesai tepat waktu",
			SentAt:   time.Now(),
		},
	}

	svc := NewNotificationService(repo)
	app := fiber.New(fiber.Config{
		ErrorHandler: func(c *fiber.Ctx, err error) error {
			if appErr, ok := helper.AsAppError(err); ok {
				return c.Status(appErr.Status).JSON(model.ErrorResponse{
					Success: false,
					Code:    appErr.Code,
					Message: appErr.Message,
				})
			}
			return c.SendStatus(http.StatusInternalServerError)
		},
	})

	app.Get("/unauth", svc.Mine)
	app.Get("/mine", func(c *fiber.Ctx) error {
		helper.SetAuthUser(c, 5, model.RoleCustomer)
		return svc.Mine(c)
	})

	unauthResp, _ := app.Test(httptest.NewRequest(http.MethodGet, "/unauth", nil))
	if unauthResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 when unauthenticated, got %d", unauthResp.StatusCode)
	}

	okResp, err := app.Test(httptest.NewRequest(http.MethodGet, "/mine?limit=10", nil))
	if err != nil {
		t.Fatalf("app.Test error: %v", err)
	}
	if okResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d", okResp.StatusCode)
	}
}
