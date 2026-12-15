package route

import (
	"context"
	"time"

	"bakeorder/app/model"
	"bakeorder/app/service"
	"bakeorder/helper"
	"bakeorder/middleware"

	_ "bakeorder/docs"

	"github.com/gofiber/fiber/v2"
	fiberSwagger "github.com/gofiber/swagger"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

type Dependencies struct {
	PGPool              *pgxpool.Pool
	MongoClient         *mongo.Client
	JWT                 *helper.JWTManager
	Permissions         *service.PermissionSet
	AuthService         *service.AuthService
	CatalogService      *service.CatalogService
	ReviewService       *service.ReviewService
	NotificationService *service.NotificationService
	OrderService        *service.OrderService
	UploadDir           string
	MaxUploadSizeMB     int64
	SwaggerEnabled      bool
}

// healthCheck memeriksa koneksi PostgreSQL dan MongoDB.
func healthCheck(deps Dependencies) fiber.Handler {
	return func(c *fiber.Ctx) error {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		postgresStatus := "connected"
		mongoStatus := "connected"
		httpStatus := fiber.StatusOK

		if deps.PGPool == nil || deps.PGPool.Ping(ctx) != nil {
			postgresStatus = "disconnected"
			httpStatus = fiber.StatusServiceUnavailable
		}

		if deps.MongoClient == nil || deps.MongoClient.Ping(ctx, nil) != nil {
			mongoStatus = "disconnected"
			httpStatus = fiber.StatusServiceUnavailable
		}

		data := map[string]string{
			"postgres": postgresStatus,
			"mongodb":  mongoStatus,
		}

		if httpStatus == fiber.StatusOK {
			return helper.Success(c, data, "BakeOrder API health check")
		}

		return c.Status(httpStatus).JSON(model.WebResponse{
			Success: false,
			Message: "BakeOrder API health check",
			Data:    data,
		})
	}
}

// requireOrderCreatePermission membedakan pesanan online pelanggan
// dan pesanan walk-in yang dibuat staff/admin.
func requireOrderCreatePermission(perms *service.PermissionSet) fiber.Handler {
	return func(c *fiber.Ctx) error {
		role, ok := helper.GetRole(c)
		if !ok {
			return helper.Unauthorized("autentikasi diperlukan")
		}

		var permission string

		switch role {
		case "customer":
			permission = "order:create"
		case "staff", "admin":
			permission = "order:create:walkin"
		default:
			return helper.Forbidden("role tidak memiliki akses membuat pesanan")
		}

		if !perms.Can(role, permission) {
			return helper.Forbidden("tidak memiliki izin membuat pesanan")
		}

		return c.Next()
	}
}

func SetupRoutes(app *fiber.App, deps Dependencies) {
	if deps.SwaggerEnabled {
		app.Get("/swagger/*", fiberSwagger.HandlerDefault)
	}

	api := app.Group("/api/v1")

	api.Get("/health", healthCheck(deps))

	// Authentication
	if deps.AuthService != nil {
		auth := api.Group("/auth", middleware.RequireJSON())
		auth.Post("/register", deps.AuthService.Register)
		auth.Post(
			"/login",
			middleware.LoginRateLimiter(10, time.Minute),
			deps.AuthService.Login,
		)
		auth.Post("/refresh", deps.AuthService.Refresh)
	}

	// Catalog
	if deps.CatalogService != nil {
		api.Get("/categories", deps.CatalogService.Categories)
		api.Get("/products", deps.CatalogService.Products)
	}

	// Reviews
	if deps.ReviewService != nil {
		api.Get("/products/:id/reviews", deps.ReviewService.List)
		api.Post(
			"/products/:id/reviews",
			middleware.RequireAuth(deps.JWT),
			middleware.RequirePermission(deps.Permissions, "review:create"),
			middleware.RequireJSON(),
			deps.ReviewService.Create,
		)
	}

	// Notifications
	if deps.NotificationService != nil {
		api.Get(
			"/notifications/mine",
			middleware.RequireAuth(deps.JWT),
			deps.NotificationService.Mine,
		)
	}

	// Orders
	if deps.OrderService != nil {
		deps.OrderService.SetUploadConfig(
			deps.UploadDir,
			deps.MaxUploadSizeMB,
		)
		orders := api.Group("/orders")

		// Estimasi hanya dapat diakses pengguna yang sudah login.
		orders.Post(
			"/estimate",
			middleware.RequireAuth(deps.JWT),
			middleware.RequireJSON(),
			deps.OrderService.EstimateHandler,
		)

		// Customer membuat pesanan online.
		// Staff/admin membuat pesanan walk-in.
		orders.Post(
			"",
			middleware.RequireAuth(deps.JWT),
			requireOrderCreatePermission(deps.Permissions),
			deps.OrderService.CreateHandler,
		)

		// Riwayat pesanan milik customer.
		orders.Get(
			"/mine",
			middleware.RequireAuth(deps.JWT),
			middleware.RequirePermission(deps.Permissions, "order:read:own"),
			deps.OrderService.MineHandler,
		)

		// Daftar seluruh pesanan untuk staff/admin.
		orders.Get(
			"",
			middleware.RequireAuth(deps.JWT),
			middleware.RequirePermission(deps.Permissions, "order:list"),
			deps.OrderService.ListHandler,
		)

		// Perubahan status pesanan untuk staff/admin.
		orders.Patch(
			"/:id/status",
			middleware.RequireAuth(deps.JWT),
			middleware.RequirePermission(deps.Permissions, "order:update:status"),
			middleware.RequireJSON(),
			deps.OrderService.UpdateStatusHandler,
		)

		// Konfirmasi pembayaran untuk staff/admin.
		orders.Patch(
			"/:id/payment",
			middleware.RequireAuth(deps.JWT),
			middleware.RequirePermission(deps.Permissions, "order:confirm:payment"),
			middleware.RequireJSON(),
			deps.OrderService.ConfirmPaymentHandler,
		)

		// Pembatalan pesanan milik customer.
		orders.Post(
			"/:id/cancel",
			middleware.RequireAuth(deps.JWT),
			middleware.RequirePermission(deps.Permissions, "order:cancel:own"),
			deps.OrderService.CancelHandler,
		)
	}
}
