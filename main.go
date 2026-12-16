package main

import (
	"context"
	"flag"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"bakeorder/app/repository"
	"bakeorder/app/service"
	"bakeorder/config"
	"bakeorder/database"
	"bakeorder/helper"
	"bakeorder/route"

	"github.com/gofiber/fiber/v2"
)

// @title        BakeOrder API
// @version      1.0
// @description  Backend REST API toko kue made-to-order (pre-order) dengan Smart Dynamic Lead Time.
// @BasePath     /api/v1

// @securityDefinitions.apikey  BearerAuth
// @in                          header
// @name                        Authorization
// @description                 Isi dengan: Bearer <access_token>
func main() {
	if err := run(); err != nil {
		slog.Error("Aplikasi gagal dijalankan", "error", err)
		os.Exit(1)
	}
}

func run() error {
	roleFlag := flag.String("role", "", "Mode aplikasi: api, worker, atau all")
	flag.Parse()

	cfg, err := config.LoadConfig()
	if err != nil {
		return err
	}

	if *roleFlag != "" {
		cfg.AppRole = *roleFlag
	}

	if cfg.AppRole != "api" && cfg.AppRole != "worker" && cfg.AppRole != "all" {
		return fiber.NewError(fiber.StatusBadRequest, "Role harus api, worker, atau all")
	}

	logger := config.NewLogger(cfg.LogLevel)
	slog.SetDefault(logger)

	logger.Info("Memulai aplikasi BakeOrder", "role", cfg.AppRole)

	ctx, stop := signal.NotifyContext(
		context.Background(),
		os.Interrupt,
		syscall.SIGTERM,
	)
	defer stop()

	dbCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	pgPool, err := database.NewPostgresPool(dbCtx, cfg)
	if err != nil {
		return err
	}
	defer pgPool.Close()

	if cfg.AppRole == "worker" {
		stopWorker := startWorker(ctx, cfg, logger, pgPool)
		if stopWorker == nil {
			return fiber.NewError(fiber.StatusInternalServerError, "gagal menyalakan worker")
		}
		defer stopWorker()

		<-ctx.Done()
		return nil
	}

	jwtMgr, err := helper.NewJWTManager(cfg.JWTSecret, cfg.JWTAccessTTL)
	if err != nil {
		return err
	}

	mongoClient, err := database.NewMongoClient(dbCtx, cfg)
	if err != nil {
		return err
	}
	defer func() {
		disconnectCtx, disconnectCancel := context.WithTimeout(
			context.Background(),
			5*time.Second,
		)
		defer disconnectCancel()

		if err := mongoClient.Disconnect(disconnectCtx); err != nil {
			logger.Error("Gagal memutus koneksi MongoDB", "error", err)
		}
	}()

	roleRepo := repository.NewRoleRepository(pgPool)
	grants, err := roleRepo.LoadPermissions(dbCtx)
	if err != nil {
		return err
	}
	perms := service.NewPermissionSet(grants)

userRepo := repository.NewUserRepository(pgPool)
tokenRepo := repository.NewRefreshTokenRepository(pgPool)
authSvc := service.NewAuthService(userRepo, tokenRepo, jwtMgr, cfg.JWTRefreshTTL)

catalogRepo := repository.NewCatalogRepository(pgPool)
catalogSvc := service.NewCatalogService(catalogRepo)

reviewRepo := repository.NewReviewRepository(mongoClient.Database(cfg.MongoDatabase))
if err := reviewRepo.EnsureIndexes(dbCtx); err != nil {
    return err
}
reviewSvc := service.NewReviewService(reviewRepo, catalogRepo)

notifRepo := repository.NewNotificationRepository(pgPool)
notifSvc := service.NewNotificationService(notifRepo)

// Inisialisasi Order
orderRepo := repository.NewPostgresOrderRepository(pgPool)
txManager := repository.NewTxManager(pgPool)
outboxRepo := repository.NewOutboxRepository(pgPool)
orderSvc := service.NewOrderService(orderRepo, txManager)
orderSvc.SetOutbox(outboxRepo)

if cfg.AppRole == "all" {
    if stopWorker := startWorker(ctx, cfg, logger, pgPool); stopWorker != nil {
        defer stopWorker()
    }
}

app := config.NewApp(cfg)

route.SetupRoutes(app, route.Dependencies{
    PGPool:            pgPool,
    MongoClient:       mongoClient,
    JWT:               jwtMgr,
    Permissions:       perms,
    AuthService:       authSvc,
    CatalogService:    catalogSvc,
    ReviewService:     reviewSvc,
    NotificationService: notifSvc,
    OrderService:      orderSvc,
    UploadDir:         cfg.UploadDir,
    MaxUploadSizeMB:   cfg.MaxUploadSizeMB,
    SwaggerEnabled:    cfg.SwaggerEnabled,
})

	go func() {
		<-ctx.Done()
		logger.Info("Mematikan server BakeOrder")

		shutdownCtx, shutdownCancel := context.WithTimeout(
			context.Background(),
			10*time.Second,
		)
		defer shutdownCancel()

		if err := app.ShutdownWithContext(shutdownCtx); err != nil {
			logger.Error("Gagal mematikan server dengan baik", "error", err)
		}
	}()

	logger.Info("Server berjalan", "port", cfg.AppPort)

	if err := app.Listen(":" + cfg.AppPort); err != nil {
		if ctx.Err() != nil {
			return nil
		}
		return err
	}

	return nil
}
