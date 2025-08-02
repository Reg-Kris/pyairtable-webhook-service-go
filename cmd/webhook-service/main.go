package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/gofiber/fiber/v3"
	"github.com/gofiber/fiber/v3/middleware/cors"
	"github.com/gofiber/fiber/v3/middleware/helmet"
	"github.com/gofiber/fiber/v3/middleware/limiter"
	fiberlogger "github.com/gofiber/fiber/v3/middleware/logger"
	"github.com/gofiber/fiber/v3/middleware/recover"
	"github.com/gofiber/fiber/v3/middleware/requestid"
	"gorm.io/gorm"

	"github.com/pyairtable/webhook-service/internal/config"
	"github.com/pyairtable/webhook-service/internal/handlers"
	"github.com/pyairtable/webhook-service/internal/middleware"
	"github.com/pyairtable/webhook-service/internal/models"
	"github.com/pyairtable/webhook-service/internal/repositories"
	"github.com/pyairtable/webhook-service/internal/services"
	"github.com/pyairtable/webhook-service/pkg/database"
	pkglogger "github.com/pyairtable/webhook-service/pkg/logger"
	"github.com/pyairtable/webhook-service/pkg/metrics"
	pkgredis "github.com/pyairtable/webhook-service/pkg/redis"
)


func main() {
	// Load configuration
	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("Failed to load configuration: %v", err)
	}

	// Initialize logger
	logger := pkglogger.New(cfg.LogLevel)

	// Initialize database
	db, err := database.New(cfg.Database)
	if err != nil {
		logger.Error("Failed to connect to database", "error", err)
		os.Exit(1)
	}

	// Run migrations
	if err := runMigrations(db); err != nil {
		logger.Error("Failed to run migrations", "error", err)
		os.Exit(1)
	}

	// Initialize Redis
	redisClient, err := pkgredis.New(cfg.Redis)
	if err != nil {
		logger.Error("Failed to connect to Redis", "error", err)
		os.Exit(1)
	}

	// Initialize metrics
	metricsRegistry := metrics.NewRegistry()

	// Initialize repositories
	repos := repositories.New(db, redisClient)

	// Initialize services
	svcs := services.New(repos, cfg, logger)

	// Initialize handlers
	handlers := handlers.New(svcs, logger)

	// Start webhook delivery service
	if err := svcs.WebhookDeliveryService.Start(context.Background()); err != nil {
		logger.Error("Failed to start webhook delivery service", "error", err)
		os.Exit(1)
	}

	// Start event bus service if Kafka is enabled
	if cfg.Kafka.Enabled {
		if err := svcs.EventBusService.Start(context.Background()); err != nil {
			logger.Error("Failed to start event bus service", "error", err)
			os.Exit(1)
		}
	}

	// Create Fiber app
	app := fiber.New(fiber.Config{
		ErrorHandler: middleware.ErrorHandler(logger),
		ReadTimeout:  time.Second * 30,
		WriteTimeout: time.Second * 30,
		IdleTimeout:  time.Second * 60,
	})

	// Middleware
	app.Use(recover.New())
	app.Use(requestid.New())
	app.Use(fiberlogger.New(fiberlogger.Config{
		Format: "[${time}] ${status} - ${method} ${path} - ${latency}\n",
	}))
	app.Use(helmet.New())
	app.Use(cors.New(cors.Config{
		AllowOrigins:     strings.Join(cfg.CORS.GetAllowedOrigins(), ","),
		AllowMethods:     "GET,POST,PUT,DELETE,OPTIONS",
		AllowHeaders:     "Origin,Content-Type,Accept,Authorization",
		AllowCredentials: true,
	}))

	// Rate limiting
	app.Use(limiter.New(limiter.Config{
		Max:        100,
		Expiration: time.Minute,
	}))

	// Metrics middleware
	app.Use(middleware.Metrics(metricsRegistry))

	// Routes
	setupRoutes(app, handlers, cfg)

	// Health check endpoint
	app.Get("/health", func(c fiber.Ctx) error {
		return c.JSON(fiber.Map{
			"status":    "healthy",
			"service":   "webhook-service",
			"timestamp": time.Now(),
		})
	})

	// Metrics endpoint - simplified for compatibility
	app.Get("/metrics", func(c fiber.Ctx) error {
		// TODO: Implement proper Prometheus metrics endpoint
		// For now, return a basic metrics response
		return c.SendString("# TYPE http_requests_total counter\nhttp_requests_total 0\n")
	})

	// Graceful shutdown
	go func() {
		sigterm := make(chan os.Signal, 1)
		signal.Notify(sigterm, syscall.SIGINT, syscall.SIGTERM)
		<-sigterm

		logger.Info("Shutting down server...")

		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()

		// Stop services
		if err := svcs.WebhookDeliveryService.Stop(); err != nil {
			logger.Error("Failed to stop webhook delivery service", "error", err)
		}

		if cfg.Kafka.Enabled {
			if err := svcs.EventBusService.Stop(); err != nil {
				logger.Error("Failed to stop event bus service", "error", err)
			}
		}

		// Stop HTTP server
		err := app.ShutdownWithContext(ctx)
		if err != nil {
			logger.Error("Server shutdown error", "error", err)
		}
	}()

	// Start server
	port := fmt.Sprintf(":%s", cfg.Server.Port)
	logger.Info("Starting webhook-service server", "port", port)

	if err := app.Listen(port); err != nil {
		logger.Error("Server startup error", "error", err)
		os.Exit(1)
	}
}

func setupRoutes(app *fiber.App, h *handlers.Handlers, cfg *config.Config) {
	api := app.Group("/api/v1")

	// JWT middleware for protected routes
	protected := api.Use(middleware.JWT(cfg.JWT.Secret))

	// Public routes
	api.Get("/ping", h.Ping)
	
	// Protected webhook routes
	webhooks := protected.Group("/webhooks")
	webhooks.Post("/", h.WebhookHandlers.CreateWebhook)
	webhooks.Get("/", h.WebhookHandlers.ListWebhooks)
	webhooks.Get("/:id", h.WebhookHandlers.GetWebhook)
	webhooks.Put("/:id", h.WebhookHandlers.UpdateWebhook)
	webhooks.Delete("/:id", h.WebhookHandlers.DeleteWebhook)
	webhooks.Post("/:id/test", h.WebhookHandlers.TestWebhook)
	webhooks.Get("/:id/deliveries", h.WebhookHandlers.GetWebhookDeliveries)
	webhooks.Post("/:id/retry", h.WebhookHandlers.RetryWebhookDeliveries)
	webhooks.Get("/:id/stats", h.WebhookHandlers.GetWebhookStats)
	
	// Protected routes example
	protected.Get("/protected", h.Protected)
}

func runMigrations(db *gorm.DB) error {
	// Import models for auto-migration
	return db.AutoMigrate(
		&models.Webhook{},
		&models.WebhookDelivery{},
		&models.WebhookLog{},
		&models.WebhookEndpointHealth{},
		&models.WebhookRateLimit{},
	)
}