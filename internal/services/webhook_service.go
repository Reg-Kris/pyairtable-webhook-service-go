package services

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"net/url"
	"strings"
	"time"

	"github.com/pyairtable/webhook-service/internal/config"
	"github.com/pyairtable/webhook-service/internal/models"
	"github.com/pyairtable/webhook-service/internal/repositories"
	pkglogger "github.com/pyairtable/webhook-service/pkg/logger"
)

// WebhookServiceInterface defines the webhook service contract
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
	
	// Internal methods for webhook delivery
	ProcessWebhookEvent(ctx context.Context, eventType models.WebhookEvent, payload interface{}, tenantID string, metadata map[string]interface{}) error
	ValidateWebhookFilters(webhook *models.Webhook, eventData interface{}) bool
	GenerateWebhookPayload(eventType models.WebhookEvent, data interface{}, metadata map[string]interface{}) (*models.WebhookEventPayload, error)
	SignPayload(payload string, secret string) string
}

// WebhookService implements WebhookServiceInterface
type WebhookService struct {
	repos  *repositories.Repositories
	config *config.Config
	logger pkglogger.Logger
}

// NewWebhookService creates a new webhook service
func NewWebhookService(repos *repositories.Repositories, config *config.Config, logger pkglogger.Logger) WebhookServiceInterface {
	return &WebhookService{
		repos:  repos,
		config: config,
		logger: logger,
	}
}

// CreateWebhook creates a new webhook
func (s *WebhookService) CreateWebhook(ctx context.Context, tenantID string, req models.CreateWebhookRequest) (*models.WebhookResponse, error) {
	// Validate URL
	if _, err := url.Parse(req.URL); err != nil {
		return nil, fmt.Errorf("invalid URL: %w", err)
	}
	
	// Generate secret for webhook
	secret, err := s.generateSecret()
	if err != nil {
		return nil, fmt.Errorf("failed to generate webhook secret: %w", err)
	}
	
	// Convert headers to JSON string
	headersJSON := ""
	if req.Headers != nil {
		headersBytes, err := json.Marshal(req.Headers)
		if err != nil {
			return nil, fmt.Errorf("failed to marshal headers: %w", err)
		}
		headersJSON = string(headersBytes)
	}
	
	// Set defaults
	timeout := req.Timeout
	if timeout == 0 {
		timeout = 30
	}
	maxRetries := req.MaxRetries
	if maxRetries == 0 {
		maxRetries = 3
	}
	retryInterval := req.RetryInterval
	if retryInterval == 0 {
		retryInterval = 60
	}
	
	webhook := &models.Webhook{
		TenantID:      tenantID,
		Name:          req.Name,
		URL:           req.URL,
		Secret:        secret,
		Events:        models.StringSlice(req.Events),
		Status:        models.WebhookStatusActive,
		Description:   req.Description,
		Headers:       headersJSON,
		Timeout:       timeout,
		MaxRetries:    maxRetries,
		RetryInterval: retryInterval,
		FilterRules:   models.FilterRules(req.FilterRules),
	}
	
	if err := s.repos.WebhookRepo.Create(ctx, webhook); err != nil {
		return nil, fmt.Errorf("failed to create webhook: %w", err)
	}
	
	// Initialize health record
	health := &models.WebhookEndpointHealth{
		WebhookID:           webhook.ID,
		IsHealthy:           true,
		LastHealthCheckAt:   time.Now(),
		CircuitBreakerState: "closed",
	}
	if err := s.repos.WebhookHealthRepo.Upsert(ctx, health); err != nil {
		s.logger.Error("Failed to create webhook health record", "webhook_id", webhook.ID, "error", err)
	}
	
	// Initialize rate limit record
	rateLimit := &models.WebhookRateLimit{
		WebhookID:       webhook.ID,
		RequestsPerHour: 1000,
		RequestsPerDay:  10000,
		LastResetAt:     time.Now(),
	}
	if err := s.repos.WebhookRateLimitRepo.Upsert(ctx, rateLimit); err != nil {
		s.logger.Error("Failed to create webhook rate limit record", "webhook_id", webhook.ID, "error", err)
	}
	
	s.logger.Info("Webhook created successfully", "webhook_id", webhook.ID, "tenant_id", tenantID)
	
	return s.webhookToResponse(webhook), nil
}

// GetWebhook retrieves a webhook by ID
func (s *WebhookService) GetWebhook(ctx context.Context, tenantID string, id uint) (*models.WebhookResponse, error) {
	webhook, err := s.repos.WebhookRepo.GetByID(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("failed to get webhook: %w", err)
	}
	
	if webhook.TenantID != tenantID {
		return nil, fmt.Errorf("webhook not found")
	}
	
	return s.webhookToResponse(webhook), nil
}

// ListWebhooks retrieves webhooks for a tenant with pagination and filtering
func (s *WebhookService) ListWebhooks(ctx context.Context, tenantID string, req models.ListWebhooksRequest) (*models.WebhookListResponse, error) {
	// Set defaults for pagination
	if req.Page <= 0 {
		req.Page = 1
	}
	if req.PageSize <= 0 {
		req.PageSize = 20
	}
	if req.PageSize > 100 {
		req.PageSize = 100
	}
	
	webhooks, total, err := s.repos.WebhookRepo.GetByTenantID(ctx, tenantID, req)
	if err != nil {
		return nil, fmt.Errorf("failed to list webhooks: %w", err)
	}
	
	responses := make([]models.WebhookResponse, len(webhooks))
	for i, webhook := range webhooks {
		responses[i] = *s.webhookToResponse(&webhook)
	}
	
	totalPages := int(math.Ceil(float64(total) / float64(req.PageSize)))
	
	return &models.WebhookListResponse{
		Webhooks:   responses,
		Total:      total,
		Page:       req.Page,
		PageSize:   req.PageSize,
		TotalPages: totalPages,
	}, nil
}

// UpdateWebhook updates an existing webhook
func (s *WebhookService) UpdateWebhook(ctx context.Context, tenantID string, id uint, req models.UpdateWebhookRequest) (*models.WebhookResponse, error) {
	webhook, err := s.repos.WebhookRepo.GetByID(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("failed to get webhook: %w", err)
	}
	
	if webhook.TenantID != tenantID {
		return nil, fmt.Errorf("webhook not found")
	}
	
	// Update fields if provided
	if req.Name != nil {
		webhook.Name = *req.Name
	}
	if req.URL != nil {
		if _, err := url.Parse(*req.URL); err != nil {
			return nil, fmt.Errorf("invalid URL: %w", err)
		}
		webhook.URL = *req.URL
	}
	if req.Events != nil {
		webhook.Events = models.StringSlice(req.Events)
	}
	if req.Status != nil {
		webhook.Status = *req.Status
	}
	if req.Description != nil {
		webhook.Description = *req.Description
	}
	if req.Headers != nil {
		headersBytes, err := json.Marshal(req.Headers)
		if err != nil {
			return nil, fmt.Errorf("failed to marshal headers: %w", err)
		}
		webhook.Headers = string(headersBytes)
	}
	if req.Timeout != nil {
		webhook.Timeout = *req.Timeout
	}
	if req.MaxRetries != nil {
		webhook.MaxRetries = *req.MaxRetries
	}
	if req.RetryInterval != nil {
		webhook.RetryInterval = *req.RetryInterval
	}
	if req.FilterRules != nil {
		webhook.FilterRules = models.FilterRules(req.FilterRules)
	}
	
	if err := s.repos.WebhookRepo.Update(ctx, webhook); err != nil {
		return nil, fmt.Errorf("failed to update webhook: %w", err)
	}
	
	s.logger.Info("Webhook updated successfully", "webhook_id", webhook.ID, "tenant_id", tenantID)
	
	return s.webhookToResponse(webhook), nil
}

// DeleteWebhook deletes a webhook
func (s *WebhookService) DeleteWebhook(ctx context.Context, tenantID string, id uint) error {
	webhook, err := s.repos.WebhookRepo.GetByID(ctx, id)
	if err != nil {
		return fmt.Errorf("failed to get webhook: %w", err)
	}
	
	if webhook.TenantID != tenantID {
		return fmt.Errorf("webhook not found")
	}
	
	if err := s.repos.WebhookRepo.Delete(ctx, id); err != nil {
		return fmt.Errorf("failed to delete webhook: %w", err)
	}
	
	s.logger.Info("Webhook deleted successfully", "webhook_id", id, "tenant_id", tenantID)
	
	return nil
}

// TestWebhook tests a webhook by sending a test payload
func (s *WebhookService) TestWebhook(ctx context.Context, tenantID string, id uint, req models.TestWebhookRequest) (*models.TestWebhookResponse, error) {
	webhook, err := s.repos.WebhookRepo.GetByID(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("failed to get webhook: %w", err)
	}
	
	if webhook.TenantID != tenantID {
		return nil, fmt.Errorf("webhook not found")
	}
	
	// Generate test payload
	payload, err := s.GenerateWebhookPayload(req.EventType, req.Payload, map[string]interface{}{
		"tenant_id": tenantID,
		"source":    "webhook_test",
		"version":   "1.0",
	})
	if err != nil {
		return nil, fmt.Errorf("failed to generate payload: %w", err)
	}
	
	// TODO: Implement actual HTTP delivery
	// For now, return a mock response
	response := &models.TestWebhookResponse{
		Success:        true,
		HTTPStatusCode: 200,
		ResponseBody:   "OK",
		Duration:       250, // Mock 250ms response time
	}
	
	// Update last ping time
	if err := s.repos.WebhookRepo.UpdateLastPing(ctx, id, time.Now()); err != nil {
		s.logger.Error("Failed to update last ping time", "webhook_id", id, "error", err)
	}
	
	s.logger.Info("Webhook test completed", "webhook_id", id, "tenant_id", tenantID, "success", response.Success)
	
	return response, nil
}

// GetWebhookDeliveries retrieves delivery history for a webhook
func (s *WebhookService) GetWebhookDeliveries(ctx context.Context, tenantID string, webhookID uint, req models.ListDeliveriesRequest) (*models.WebhookDeliveryListResponse, error) {
	// Verify webhook belongs to tenant
	webhook, err := s.repos.WebhookRepo.GetByID(ctx, webhookID)
	if err != nil {
		return nil, fmt.Errorf("failed to get webhook: %w", err)
	}
	
	if webhook.TenantID != tenantID {
		return nil, fmt.Errorf("webhook not found")
	}
	
	// Set defaults for pagination
	if req.Page <= 0 {
		req.Page = 1
	}
	if req.PageSize <= 0 {
		req.PageSize = 20
	}
	if req.PageSize > 100 {
		req.PageSize = 100
	}
	
	deliveries, total, err := s.repos.WebhookDeliveryRepo.GetByWebhookID(ctx, webhookID, req)
	if err != nil {
		return nil, fmt.Errorf("failed to get deliveries: %w", err)
	}
	
	responses := make([]models.WebhookDeliveryResponse, len(deliveries))
	for i, delivery := range deliveries {
		responses[i] = *s.deliveryToResponse(&delivery)
	}
	
	totalPages := int(math.Ceil(float64(total) / float64(req.PageSize)))
	
	return &models.WebhookDeliveryListResponse{
		Deliveries: responses,
		Total:      total,
		Page:       req.Page,
		PageSize:   req.PageSize,
		TotalPages: totalPages,
	}, nil
}

// RetryDeliveries retries failed webhook deliveries
func (s *WebhookService) RetryDeliveries(ctx context.Context, tenantID string, webhookID uint, req models.RetryDeliveryRequest) (*models.RetryDeliveryResponse, error) {
	// Verify webhook belongs to tenant
	webhook, err := s.repos.WebhookRepo.GetByID(ctx, webhookID)
	if err != nil {
		return nil, fmt.Errorf("failed to get webhook: %w", err)
	}
	
	if webhook.TenantID != tenantID {
		return nil, fmt.Errorf("webhook not found")
	}
	
	deliveries, err := s.repos.WebhookDeliveryRepo.GetByIDs(ctx, req.DeliveryIDs)
	if err != nil {
		return nil, fmt.Errorf("failed to get deliveries: %w", err)
	}
	
	response := &models.RetryDeliveryResponse{
		Success: true,
		Retried: []uint{},
		Failed:  []uint{},
		NotFound: []uint{},
		Errors:  []string{},
	}
	
	// Check which deliveries exist and belong to this webhook
	deliveryMap := make(map[uint]*models.WebhookDelivery)
	for i := range deliveries {
		if deliveries[i].WebhookID == webhookID {
			deliveryMap[deliveries[i].ID] = &deliveries[i]
		}
	}
	
	for _, deliveryID := range req.DeliveryIDs {
		delivery, exists := deliveryMap[deliveryID]
		if !exists {
			response.NotFound = append(response.NotFound, deliveryID)
			continue
		}
		
		// Check if delivery can be retried
		if !req.Force && delivery.Status != models.DeliveryStatusFailed && delivery.Status != models.DeliveryStatusAbandoned {
			response.Failed = append(response.Failed, deliveryID)
			response.Errors = append(response.Errors, fmt.Sprintf("Delivery %d is not in a failed state", deliveryID))
			continue
		}
		
		// Mark for retry
		if err := s.repos.WebhookDeliveryRepo.BulkUpdateStatus(ctx, []uint{deliveryID}, models.DeliveryStatusRetrying); err != nil {
			response.Failed = append(response.Failed, deliveryID)
			response.Errors = append(response.Errors, fmt.Sprintf("Failed to update delivery %d: %v", deliveryID, err))
			continue
		}
		
		response.Retried = append(response.Retried, deliveryID)
	}
	
	if len(response.Failed) > 0 || len(response.NotFound) > 0 {
		response.Success = false
	}
	
	s.logger.Info("Delivery retry completed", "webhook_id", webhookID, "retried", len(response.Retried), "failed", len(response.Failed))
	
	return response, nil
}

// GetWebhookStats retrieves statistics for a webhook
func (s *WebhookService) GetWebhookStats(ctx context.Context, tenantID string, webhookID uint) (*models.WebhookStatsResponse, error) {
	// Verify webhook belongs to tenant
	webhook, err := s.repos.WebhookRepo.GetByID(ctx, webhookID)
	if err != nil {
		return nil, fmt.Errorf("failed to get webhook: %w", err)
	}
	
	if webhook.TenantID != tenantID {
		return nil, fmt.Errorf("webhook not found")
	}
	
	stats, err := s.repos.WebhookDeliveryRepo.GetDeliveryStats(ctx, webhookID, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to get webhook stats: %w", err)
	}
	
	stats.TotalWebhooks = 1
	stats.ActiveWebhooks = 0
	if webhook.Status == models.WebhookStatusActive {
		stats.ActiveWebhooks = 1
	}
	
	return stats, nil
}

// ProcessWebhookEvent processes an incoming event and queues deliveries
func (s *WebhookService) ProcessWebhookEvent(ctx context.Context, eventType models.WebhookEvent, payload interface{}, tenantID string, metadata map[string]interface{}) error {
	// Get all active webhooks subscribed to this event
	webhooks, err := s.repos.WebhookRepo.GetActiveWebhooksByEvent(ctx, eventType)
	if err != nil {
		return fmt.Errorf("failed to get webhooks for event: %w", err)
	}
	
	// Filter webhooks by tenant if specified
	if tenantID != "" {
		filtered := make([]models.Webhook, 0)
		for _, webhook := range webhooks {
			if webhook.TenantID == tenantID {
				filtered = append(filtered, webhook)
			}
		}
		webhooks = filtered
	}
	
	s.logger.Info("Processing webhook event", "event_type", eventType, "webhook_count", len(webhooks), "tenant_id", tenantID)
	
	for _, webhook := range webhooks {
		// Apply filter rules
		if !s.ValidateWebhookFilters(&webhook, payload) {
			s.logger.Debug("Webhook filtered out by rules", "webhook_id", webhook.ID, "event_type", eventType)
			continue
		}
		
		// Generate webhook payload
		webhookPayload, err := s.GenerateWebhookPayload(eventType, payload, metadata)
		if err != nil {
			s.logger.Error("Failed to generate webhook payload", "webhook_id", webhook.ID, "error", err)
			continue
		}
		
		payloadJSON, err := json.Marshal(webhookPayload)
		if err != nil {
			s.logger.Error("Failed to marshal webhook payload", "webhook_id", webhook.ID, "error", err)
			continue
		}
		
		// Create delivery record
		delivery := &models.WebhookDelivery{
			WebhookID: webhook.ID,
			EventID:   webhookPayload.ID,
			EventType: eventType,
			Payload:   string(payloadJSON),
			Status:    models.DeliveryStatusPending,
		}
		
		if err := s.repos.WebhookDeliveryRepo.Create(ctx, delivery); err != nil {
			s.logger.Error("Failed to create webhook delivery", "webhook_id", webhook.ID, "error", err)
			continue
		}
		
		s.logger.Debug("Webhook delivery queued", "webhook_id", webhook.ID, "delivery_id", delivery.ID, "event_type", eventType)
	}
	
	return nil
}

// ValidateWebhookFilters validates if an event matches webhook filter rules
func (s *WebhookService) ValidateWebhookFilters(webhook *models.Webhook, eventData interface{}) bool {
	if len(webhook.FilterRules) == 0 {
		return true // No filters, allow all
	}
	
	// Convert event data to map for filter evaluation
	dataMap := make(map[string]interface{})
	if dataBytes, err := json.Marshal(eventData); err == nil {
		json.Unmarshal(dataBytes, &dataMap)
	}
	
	// Evaluate all filter rules (AND logic)
	for _, rule := range webhook.FilterRules {
		if !s.evaluateFilterRule(rule, dataMap) {
			return false
		}
	}
	
	return true
}

// GenerateWebhookPayload generates a standardized webhook payload
func (s *WebhookService) GenerateWebhookPayload(eventType models.WebhookEvent, data interface{}, metadata map[string]interface{}) (*models.WebhookEventPayload, error) {
	// Generate unique event ID
	eventID, err := s.generateEventID()
	if err != nil {
		return nil, err
	}
	
	payload := &models.WebhookEventPayload{
		ID:        eventID,
		Event:     eventType,
		CreatedAt: time.Now(),
		Data:      data,
	}
	
	// Set metadata
	if tenantID, ok := metadata["tenant_id"].(string); ok {
		payload.Metadata.TenantID = tenantID
	}
	if userID, ok := metadata["user_id"].(string); ok {
		payload.Metadata.UserID = userID
	}
	if source, ok := metadata["source"].(string); ok {
		payload.Metadata.Source = source
	}
	if version, ok := metadata["version"].(string); ok {
		payload.Metadata.Version = version
	}
	
	return payload, nil
}

// SignPayload signs a webhook payload with HMAC-SHA256
func (s *WebhookService) SignPayload(payload string, secret string) string {
	h := hmac.New(sha256.New, []byte(secret))
	h.Write([]byte(payload))
	return "sha256=" + hex.EncodeToString(h.Sum(nil))
}

// Helper methods

func (s *WebhookService) webhookToResponse(webhook *models.Webhook) *models.WebhookResponse {
	var headers map[string]string
	if webhook.Headers != "" {
		json.Unmarshal([]byte(webhook.Headers), &headers)
	}
	
	return &models.WebhookResponse{
		ID:            webhook.ID,
		TenantID:      webhook.TenantID,
		Name:          webhook.Name,
		URL:           webhook.URL,
		Events:        []string(webhook.Events),
		Status:        webhook.Status,
		Description:   webhook.Description,
		Headers:       headers,
		Timeout:       webhook.Timeout,
		MaxRetries:    webhook.MaxRetries,
		RetryInterval: webhook.RetryInterval,
		FilterRules:   []models.FilterRule(webhook.FilterRules),
		LastPingAt:    webhook.LastPingAt,
		LastErrorAt:   webhook.LastErrorAt,
		LastError:     webhook.LastError,
		DeliveryCount: webhook.DeliveryCount,
		FailureCount:  webhook.FailureCount,
		CreatedAt:     webhook.CreatedAt,
		UpdatedAt:     webhook.UpdatedAt,
	}
}

func (s *WebhookService) deliveryToResponse(delivery *models.WebhookDelivery) *models.WebhookDeliveryResponse {
	var responseHeaders map[string]string
	if delivery.ResponseHeaders != "" {
		json.Unmarshal([]byte(delivery.ResponseHeaders), &responseHeaders)
	}
	
	return &models.WebhookDeliveryResponse{
		ID:              delivery.ID,
		WebhookID:       delivery.WebhookID,
		EventID:         delivery.EventID,
		EventType:       delivery.EventType,
		Status:          delivery.Status,
		HTTPStatusCode:  delivery.HTTPStatusCode,
		ResponseHeaders: responseHeaders,
		ResponseBody:    delivery.ResponseBody,
		ErrorMessage:    delivery.ErrorMessage,
		AttemptCount:    delivery.AttemptCount,
		NextRetryAt:     delivery.NextRetryAt,
		DeliveredAt:     delivery.DeliveredAt,
		Duration:        delivery.Duration,
		CreatedAt:       delivery.CreatedAt,
		UpdatedAt:       delivery.UpdatedAt,
	}
}

func (s *WebhookService) generateSecret() (string, error) {
	bytes := make([]byte, 32)
	if _, err := rand.Read(bytes); err != nil {
		return "", err
	}
	return hex.EncodeToString(bytes), nil
}

func (s *WebhookService) generateEventID() (string, error) {
	bytes := make([]byte, 16)
	if _, err := rand.Read(bytes); err != nil {
		return "", err
	}
	return hex.EncodeToString(bytes), nil
}

func (s *WebhookService) evaluateFilterRule(rule models.FilterRule, data map[string]interface{}) bool {
	value, exists := data[rule.Field]
	if !exists {
		return false
	}
	
	switch rule.Operator {
	case "eq":
		return value == rule.Value
	case "ne":
		return value != rule.Value
	case "contains":
		if str, ok := value.(string); ok {
			if searchStr, ok := rule.Value.(string); ok {
				return strings.Contains(str, searchStr)
			}
		}
	case "in":
		if list, ok := rule.Value.([]interface{}); ok {
			for _, item := range list {
				if value == item {
					return true
				}
			}
		}
	case "not_in":
		if list, ok := rule.Value.([]interface{}); ok {
			for _, item := range list {
				if value == item {
					return false
				}
			}
			return true
		}
	}
	
	return false
}