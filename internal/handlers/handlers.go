package handlers

import (
	"time"

	"github.com/gofiber/fiber/v3"

	"github.com/pyairtable/webhook-service/internal/services"
	pkglogger "github.com/pyairtable/webhook-service/pkg/logger"
)

type Handlers struct {
	services        *services.Services
	logger          pkglogger.Logger
	WebhookHandlers *WebhookHandlers
}

func New(services *services.Services, logger pkglogger.Logger) *Handlers {
	return &Handlers{
		services:        services,
		logger:          logger,
		WebhookHandlers: NewWebhookHandlers(services, logger),
	}
}

// Ping handles health check requests
func (h *Handlers) Ping(c fiber.Ctx) error {
	return c.JSON(fiber.Map{
		"status":    "ok",
		"service":   "webhook-service",
		"timestamp": time.Now(),
	})
}

// Protected is an example protected endpoint
func (h *Handlers) Protected(c fiber.Ctx) error {
	userID := c.Locals("userID")
	
	return c.JSON(fiber.Map{
		"message": "This is a protected endpoint",
		"user_id": userID,
		"service": "webhook-service",
	})
}