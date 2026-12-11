package route

import (
	"context"
	"time"

	"bakeorder/app/model"
	"bakeorder/app/service"
	"bakeorder/helper"
	"bakeorder/middleware"

	"github.com/gofiber/fiber/v2"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

type Dependencies struct {
	PGPool         *pgxpool.Pool
	MongoClient    *mongo.Client
	JWT            *helper.JWTManager
	Permissions    *service.PermissionSet
	AuthService    *service.AuthService
	CatalogService      *service.CatalogService
	ReviewService       *service.ReviewService
	NotificationService *service.NotificationService
}

func SetupRoutes(app *fiber.App, deps Dependencies) {
	api := app.Group("/api/v1")

	api.Get("/health", func(c *fiber.Ctx) error {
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
	})

	if deps.AuthService != nil {
		auth := api.Group("/auth", middleware.RequireJSON())
		auth.Post("/register", deps.AuthService.Register)
		auth.Post("/login", middleware.LoginRateLimiter(10, time.Minute), deps.AuthService.Login)
		auth.Post("/refresh", deps.AuthService.Refresh)
	}

	if deps.CatalogService != nil {
		api.Get("/categories", deps.CatalogService.Categories)
		api.Get("/products", deps.CatalogService.Products)
	}

	if deps.ReviewService != nil {
		api.Get("/products/:id/reviews", deps.ReviewService.List)
		api.Post("/products/:id/reviews",
			middleware.RequireAuth(deps.JWT),
			middleware.RequirePermission(deps.Permissions, "review:create"),
			middleware.RequireJSON(),
			deps.ReviewService.Create,
		)
	}

	if deps.NotificationService != nil {
		api.Get("/notifications/mine",
			middleware.RequireAuth(deps.JWT),
			deps.NotificationService.Mine,
		)
	}
}
