package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"bakeorder/app/model"
	"bakeorder/app/service"
	"bakeorder/helper"

	"github.com/gofiber/fiber/v2"
)

func newTestAppWithAuth(jwtMgr *helper.JWTManager, perms *service.PermissionSet) *fiber.App {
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

	app.Get("/orders",
		RequireAuth(jwtMgr),
		RequirePermission(perms, "order:list"),
		func(c *fiber.Ctx) error {
			uid, _ := helper.GetUserID(c)
			role, _ := helper.GetRole(c)
			return helper.Success(c, map[string]any{"user_id": uid, "role": role})
		},
	)

	// Uji posisi middleware terbalik (tanpa RequireAuth) harus tetap 401.
	app.Get("/broken-order",
		RequirePermission(perms, "order:list"),
		func(c *fiber.Ctx) error {
			return c.SendStatus(http.StatusOK)
		},
	)

	return app
}

func TestRequireAuthAndRequirePermission(t *testing.T) {
	jwtMgr, err := helper.NewJWTManager("test-secret", 15*time.Minute)
	if err != nil {
		t.Fatalf("NewJWTManager error: %v", err)
	}

	perms := service.NewPermissionSet(map[string][]string{
		model.RoleStaff:    {"order:list"},
		model.RoleCustomer: {"order:create"},
	})
	app := newTestAppWithAuth(jwtMgr, perms)

	staffTok, _ := jwtMgr.GenerateAccessToken(model.AuthUser{
		UserID: 2, Username: "kasir", Role: model.RoleStaff,
	})
	custTok, _ := jwtMgr.GenerateAccessToken(model.AuthUser{
		UserID: 5, Username: "budi", Role: model.RoleCustomer,
	})

	tests := []struct {
		name       string
		path       string
		authHeader string
		wantStatus int
	}{
		{name: "missing header returns 401", path: "/orders", wantStatus: http.StatusUnauthorized},
		{name: "bad token returns 401", path: "/orders", authHeader: "Bearer invalid", wantStatus: http.StatusUnauthorized},
		{name: "customer forbidden 403", path: "/orders", authHeader: "Bearer " + custTok, wantStatus: http.StatusForbidden},
		{name: "staff allowed 200", path: "/orders", authHeader: "Bearer " + staffTok, wantStatus: http.StatusOK},
		{name: "missing RequireAuth gives 401 not 403", path: "/broken-order", authHeader: "Bearer " + staffTok, wantStatus: http.StatusUnauthorized},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, tc.path, nil)
			if tc.authHeader != "" {
				req.Header.Set("Authorization", tc.authHeader)
			}
			resp, err := app.Test(req)
			if err != nil {
				t.Fatalf("app.Test error: %v", err)
			}
			if resp.StatusCode != tc.wantStatus {
				t.Fatalf("status = %d, want %d", resp.StatusCode, tc.wantStatus)
			}
		})
	}
}
