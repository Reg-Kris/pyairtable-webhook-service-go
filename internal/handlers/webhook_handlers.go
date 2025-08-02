package handlers

import (
	"context"
	"strconv"

	"github.com/gofiber/fiber/v3"
	"github.com/pyairtable/webhook-service/internal/models"
	"github.com/pyairtable/webhook-service/internal/services"
	pkglogger "github.com/pyairtable/webhook-service/pkg/logger"
)

// WebhookHandlers handles webhook-related HTTP requests
type WebhookHandlers struct {
	webhookService WebhookServiceInterface
	logger         pkglogger.Logger
}

// WebhookServiceInterface for dependency injection
type WebhookServiceInterface interface {
	CreateWebhook(ctx context.Context, tenantID string, req models.CreateWebhookRequest) (*models.WebhookResponse, error)
	GetWebhook(ctx context.Context, tenantID string, id uint) (*models.WebhookResponse, error)
	ListWebhooks(ctx context.Context, tenantID string, req models.ListWebhooksRequest) (*models.WebhookListResponse, error)
	UpdateWebhook(ctx context.Context, tenantID string, id uint, req models.UpdateWebhookRequest) (*models.WebhookResponse, error)
	DeleteWebhook(ctx context.Context, tenantID string, id uint) error
	TestWebhook(ctx context.Context, tenantID string, id uint, req models.TestWebhookRequest) (*models.TestWebhookResponse, error)
	GetWebhookDeliveries(ctx context.Context, tenantID string, webhookID uint, req models.ListDeliveriesRequest) (*models.WebhookDeliveryListResponse, error)
	RetryDeliveries(ctx context.Context, tenantID string, webhookID uint, req models.RetryDeliveryRequest) (*models.RetryDeliveryResponse, error)
	GetWebhookStats(ctx context.Context, tenantID string, webhookID uint) (*models.WebhookStatsResponse, error)
}

// NewWebhookHandlers creates new webhook handlers
func NewWebhookHandlers(services *services.Services, logger pkglogger.Logger) *WebhookHandlers {
	return &WebhookHandlers{
		webhookService: services.WebhookService,
		logger:         logger,
	}
}

// CreateWebhook handles POST /webhooks
func (h *WebhookHandlers) CreateWebhook(c fiber.Ctx) error {
	tenantID := h.getTenantID(c)
	if tenantID == "" {
		return c.Status(fiber.StatusBadRequest).JSON(models.ErrorResponse{
			Error:   "missing_tenant",
			Message: "Tenant ID is required",
		})
	}
	
	var req models.CreateWebhookRequest
	if err := c.Bind().JSON(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(models.ErrorResponse{
			Error:   "invalid_request",
			Message: "Invalid request body",
		})
	}
	
	// Validate request
	if err := h.validateCreateWebhookRequest(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(models.ErrorResponse{
			Error:   "validation_error",
			Message: err.Error(),
		})
	}
	
	webhook, err := h.webhookService.CreateWebhook(c.Context(), tenantID, req)
	if err != nil {
		h.logger.Error("Failed to create webhook", "error", err, "tenant_id", tenantID)
		return c.Status(fiber.StatusInternalServerError).JSON(models.ErrorResponse{
			Error:   "creation_failed",
			Message: "Failed to create webhook",
		})
	}
	
	return c.Status(fiber.StatusCreated).JSON(webhook)
}

// ListWebhooks handles GET /webhooks
func (h *WebhookHandlers) ListWebhooks(c fiber.Ctx) error {
	tenantID := h.getTenantID(c)
	if tenantID == "" {
		return c.Status(fiber.StatusBadRequest).JSON(models.ErrorResponse{
			Error:   "missing_tenant",
			Message: "Tenant ID is required",
		})
	}
	
	var req models.ListWebhooksRequest
	if err := c.Bind().Query(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(models.ErrorResponse{
			Error:   "invalid_query",
			Message: "Invalid query parameters",
		})
	}
	
	// Set defaults
	if req.Page <= 0 {
		req.Page = 1
	}
	if req.PageSize <= 0 {
		req.PageSize = 20
	}
	
	response, err := h.webhookService.ListWebhooks(c.Context(), tenantID, req)
	if err != nil {
		h.logger.Error("Failed to list webhooks", "error", err, "tenant_id", tenantID)
		return c.Status(fiber.StatusInternalServerError).JSON(models.ErrorResponse{
			Error:   "list_failed",
			Message: "Failed to list webhooks",
		})
	}
	
	return c.JSON(response)
}

// GetWebhook handles GET /webhooks/:id
func (h *WebhookHandlers) GetWebhook(c fiber.Ctx) error {
	tenantID := h.getTenantID(c)
	if tenantID == "" {
		return c.Status(fiber.StatusBadRequest).JSON(models.ErrorResponse{
			Error:   "missing_tenant",
			Message: "Tenant ID is required",
		})
	}
	
	id, err := h.getWebhookID(c)
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(models.ErrorResponse{
			Error:   "invalid_id",
			Message: "Invalid webhook ID",
		})
	}
	
	webhook, err := h.webhookService.GetWebhook(c.Context(), tenantID, id)
	if err != nil {
		h.logger.Error("Failed to get webhook", "error", err, "webhook_id", id, "tenant_id", tenantID)
		return c.Status(fiber.StatusNotFound).JSON(models.ErrorResponse{
			Error:   "not_found",
			Message: "Webhook not found",
		})
	}
	
	return c.JSON(webhook)
}

// UpdateWebhook handles PUT /webhooks/:id
func (h *WebhookHandlers) UpdateWebhook(c fiber.Ctx) error {
	tenantID := h.getTenantID(c)
	if tenantID == "" {
		return c.Status(fiber.StatusBadRequest).JSON(models.ErrorResponse{
			Error:   "missing_tenant",
			Message: "Tenant ID is required",
		})
	}
	
	id, err := h.getWebhookID(c)
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(models.ErrorResponse{
			Error:   "invalid_id",
			Message: "Invalid webhook ID",
		})
	}
	
	var req models.UpdateWebhookRequest
	if err := c.Bind().JSON(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(models.ErrorResponse{
			Error:   "invalid_request",
			Message: "Invalid request body",
		})
	}
	
	webhook, err := h.webhookService.UpdateWebhook(c.Context(), tenantID, id, req)
	if err != nil {
		h.logger.Error("Failed to update webhook", "error", err, "webhook_id", id, "tenant_id", tenantID)
		return c.Status(fiber.StatusInternalServerError).JSON(models.ErrorResponse{
			Error:   "update_failed",
			Message: "Failed to update webhook",
		})
	}
	
	return c.JSON(webhook)
}

// DeleteWebhook handles DELETE /webhooks/:id
func (h *WebhookHandlers) DeleteWebhook(c fiber.Ctx) error {
	tenantID := h.getTenantID(c)
	if tenantID == "" {
		return c.Status(fiber.StatusBadRequest).JSON(models.ErrorResponse{
			Error:   "missing_tenant",
			Message: "Tenant ID is required",
		})
	}
	
	id, err := h.getWebhookID(c)
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(models.ErrorResponse{
			Error:   "invalid_id",
			Message: "Invalid webhook ID",
		})
	}
	
	if err := h.webhookService.DeleteWebhook(c.Context(), tenantID, id); err != nil {
		h.logger.Error("Failed to delete webhook", "error", err, "webhook_id", id, "tenant_id", tenantID)
		return c.Status(fiber.StatusInternalServerError).JSON(models.ErrorResponse{
			Error:   "delete_failed",
			Message: "Failed to delete webhook",
		})
	}
	
	return c.JSON(models.SuccessResponse{
		Success: true,
		Message: "Webhook deleted successfully",
	})
}

// TestWebhook handles POST /webhooks/:id/test
func (h *WebhookHandlers) TestWebhook(c fiber.Ctx) error {
	tenantID := h.getTenantID(c)
	if tenantID == "" {
		return c.Status(fiber.StatusBadRequest).JSON(models.ErrorResponse{
			Error:   "missing_tenant",
			Message: "Tenant ID is required",
		})
	}
	
	id, err := h.getWebhookID(c)
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(models.ErrorResponse{
			Error:   "invalid_id",
			Message: "Invalid webhook ID",
		})
	}
	
	var req models.TestWebhookRequest
	if err := c.Bind().JSON(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(models.ErrorResponse{
			Error:   "invalid_request",
			Message: "Invalid request body",
		})
	}
	
	result, err := h.webhookService.TestWebhook(c.Context(), tenantID, id, req)
	if err != nil {
		h.logger.Error("Failed to test webhook", "error", err, "webhook_id", id, "tenant_id", tenantID)
		return c.Status(fiber.StatusInternalServerError).JSON(models.ErrorResponse{
			Error:   "test_failed",
			Message: "Failed to test webhook",
		})
	}
	
	return c.JSON(result)
}

// GetWebhookDeliveries handles GET /webhooks/:id/deliveries
func (h *WebhookHandlers) GetWebhookDeliveries(c fiber.Ctx) error {
	tenantID := h.getTenantID(c)
	if tenantID == "" {
		return c.Status(fiber.StatusBadRequest).JSON(models.ErrorResponse{
			Error:   "missing_tenant",
			Message: "Tenant ID is required",
		})
	}
	
	id, err := h.getWebhookID(c)
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(models.ErrorResponse{
			Error:   "invalid_id",
			Message: "Invalid webhook ID",
		})
	}
	
	var req models.ListDeliveriesRequest
	if err := c.Bind().Query(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(models.ErrorResponse{
			Error:   "invalid_query",
			Message: "Invalid query parameters",
		})
	}
	
	// Set defaults
	if req.Page <= 0 {
		req.Page = 1
	}
	if req.PageSize <= 0 {
		req.PageSize = 20
	}
	
	response, err := h.webhookService.GetWebhookDeliveries(c.Context(), tenantID, id, req)
	if err != nil {
		h.logger.Error("Failed to get webhook deliveries", "error", err, "webhook_id", id, "tenant_id", tenantID)
		return c.Status(fiber.StatusInternalServerError).JSON(models.ErrorResponse{
			Error:   "deliveries_failed",
			Message: "Failed to get webhook deliveries",
		})
	}
	
	return c.JSON(response)
}

// RetryWebhookDeliveries handles POST /webhooks/:id/retry
func (h *WebhookHandlers) RetryWebhookDeliveries(c fiber.Ctx) error {
	tenantID := h.getTenantID(c)
	if tenantID == "" {
		return c.Status(fiber.StatusBadRequest).JSON(models.ErrorResponse{
			Error:   "missing_tenant",
			Message: "Tenant ID is required",
		})
	}
	
	id, err := h.getWebhookID(c)
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(models.ErrorResponse{
			Error:   "invalid_id",
			Message: "Invalid webhook ID",
		})
	}
	
	var req models.RetryDeliveryRequest
	if err := c.Bind().JSON(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(models.ErrorResponse{
			Error:   "invalid_request",
			Message: "Invalid request body",
		})
	}
	
	if len(req.DeliveryIDs) == 0 {
		return c.Status(fiber.StatusBadRequest).JSON(models.ErrorResponse{
			Error:   "missing_deliveries",
			Message: "At least one delivery ID is required",
		})
	}
	
	result, err := h.webhookService.RetryDeliveries(c.Context(), tenantID, id, req)
	if err != nil {
		h.logger.Error("Failed to retry webhook deliveries", "error", err, "webhook_id", id, "tenant_id", tenantID)
		return c.Status(fiber.StatusInternalServerError).JSON(models.ErrorResponse{
			Error:   "retry_failed",
			Message: "Failed to retry webhook deliveries",
		})
	}
	
	return c.JSON(result)
}

// GetWebhookStats handles GET /webhooks/:id/stats
func (h *WebhookHandlers) GetWebhookStats(c fiber.Ctx) error {
	tenantID := h.getTenantID(c)
	if tenantID == "" {
		return c.Status(fiber.StatusBadRequest).JSON(models.ErrorResponse{
			Error:   "missing_tenant",
			Message: "Tenant ID is required",
		})
	}
	
	id, err := h.getWebhookID(c)
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(models.ErrorResponse{
			Error:   "invalid_id",
			Message: "Invalid webhook ID",
		})
	}
	
	stats, err := h.webhookService.GetWebhookStats(c.Context(), tenantID, id)
	if err != nil {
		h.logger.Error("Failed to get webhook stats", "error", err, "webhook_id", id, "tenant_id", tenantID)
		return c.Status(fiber.StatusInternalServerError).JSON(models.ErrorResponse{
			Error:   "stats_failed",
			Message: "Failed to get webhook statistics",
		})
	}
	
	return c.JSON(stats)
}

// Helper methods

func (h *WebhookHandlers) getTenantID(c fiber.Ctx) string {
	// Try to get tenant ID from JWT token
	if tenantID := c.Locals("tenantID"); tenantID != nil {
		if id, ok := tenantID.(string); ok {
			return id
		}
	}
	
	// Fallback to header
	return c.Get("X-Tenant-ID")
}

func (h *WebhookHandlers) getWebhookID(c fiber.Ctx) (uint, error) {
	idStr := c.Params("id")
	id, err := strconv.ParseUint(idStr, 10, 32)
	if err != nil {
		return 0, err
	}
	return uint(id), nil
}

func (h *WebhookHandlers) validateCreateWebhookRequest(req *models.CreateWebhookRequest) error {
	if req.Name == "" {
		return fiber.NewError(fiber.StatusBadRequest, "name is required")
	}
	if req.URL == "" {
		return fiber.NewError(fiber.StatusBadRequest, "url is required")
	}
	if len(req.Events) == 0 {
		return fiber.NewError(fiber.StatusBadRequest, "at least one event is required")
	}
	return nil
}