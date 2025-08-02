package repositories

import (
	"context"
	"fmt"
	"time"

	"github.com/pyairtable/webhook-service/internal/models"
	"gorm.io/gorm"
)

// WebhookRepositoryInterface defines the webhook repository contract
type WebhookRepositoryInterface interface {
	Create(ctx context.Context, webhook *models.Webhook) error
	GetByID(ctx context.Context, id uint) (*models.Webhook, error)
	GetByTenantID(ctx context.Context, tenantID string, req models.ListWebhooksRequest) ([]models.Webhook, int64, error)
	Update(ctx context.Context, webhook *models.Webhook) error
	Delete(ctx context.Context, id uint) error
	GetActiveWebhooksByEvent(ctx context.Context, eventType models.WebhookEvent) ([]models.Webhook, error)
	UpdateLastPing(ctx context.Context, id uint, pingTime time.Time) error
	UpdateDeliveryStats(ctx context.Context, id uint, success bool) error
	UpdateLastError(ctx context.Context, id uint, errorMsg string) error
}

// WebhookRepository implements WebhookRepositoryInterface
type WebhookRepository struct {
	db *gorm.DB
}

// NewWebhookRepository creates a new webhook repository
func NewWebhookRepository(db *gorm.DB) WebhookRepositoryInterface {
	return &WebhookRepository{db: db}
}

// Create creates a new webhook
func (r *WebhookRepository) Create(ctx context.Context, webhook *models.Webhook) error {
	return r.db.WithContext(ctx).Create(webhook).Error
}

// GetByID retrieves a webhook by ID
func (r *WebhookRepository) GetByID(ctx context.Context, id uint) (*models.Webhook, error) {
	var webhook models.Webhook
	err := r.db.WithContext(ctx).First(&webhook, id).Error
	if err != nil {
		return nil, err
	}
	return &webhook, nil
}

// GetByTenantID retrieves webhooks by tenant ID with pagination and filtering
func (r *WebhookRepository) GetByTenantID(ctx context.Context, tenantID string, req models.ListWebhooksRequest) ([]models.Webhook, int64, error) {
	var webhooks []models.Webhook
	var total int64

	query := r.db.WithContext(ctx).Model(&models.Webhook{}).Where("tenant_id = ?", tenantID)

	// Apply filters
	if req.Status != "" {
		query = query.Where("status = ?", req.Status)
	}

	if req.EventType != "" {
		query = query.Where("JSON_CONTAINS(events, ?)", fmt.Sprintf(`"%s"`, req.EventType))
	}

	if req.Search != "" {
		query = query.Where("name ILIKE ? OR description ILIKE ? OR url ILIKE ?", 
			"%"+req.Search+"%", "%"+req.Search+"%", "%"+req.Search+"%")
	}

	// Count total records
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	// Apply pagination
	offset := (req.Page - 1) * req.PageSize
	if err := query.Offset(offset).Limit(req.PageSize).Order("created_at DESC").Find(&webhooks).Error; err != nil {
		return nil, 0, err
	}

	return webhooks, total, nil
}

// Update updates an existing webhook
func (r *WebhookRepository) Update(ctx context.Context, webhook *models.Webhook) error {
	return r.db.WithContext(ctx).Save(webhook).Error
}

// Delete soft deletes a webhook
func (r *WebhookRepository) Delete(ctx context.Context, id uint) error {
	return r.db.WithContext(ctx).Delete(&models.Webhook{}, id).Error
}

// GetActiveWebhooksByEvent retrieves active webhooks subscribed to a specific event
func (r *WebhookRepository) GetActiveWebhooksByEvent(ctx context.Context, eventType models.WebhookEvent) ([]models.Webhook, error) {
	var webhooks []models.Webhook
	err := r.db.WithContext(ctx).
		Where("status = ? AND JSON_CONTAINS(events, ?)", 
			models.WebhookStatusActive, 
			fmt.Sprintf(`"%s"`, eventType)).
		Find(&webhooks).Error
	return webhooks, err
}

// UpdateLastPing updates the last ping time for a webhook
func (r *WebhookRepository) UpdateLastPing(ctx context.Context, id uint, pingTime time.Time) error {
	return r.db.WithContext(ctx).Model(&models.Webhook{}).
		Where("id = ?", id).
		Update("last_ping_at", pingTime).Error
}

// UpdateDeliveryStats updates delivery statistics for a webhook
func (r *WebhookRepository) UpdateDeliveryStats(ctx context.Context, id uint, success bool) error {
	updates := map[string]interface{}{
		"delivery_count": gorm.Expr("delivery_count + 1"),
	}
	
	if !success {
		updates["failure_count"] = gorm.Expr("failure_count + 1")
	}
	
	return r.db.WithContext(ctx).Model(&models.Webhook{}).
		Where("id = ?", id).
		Updates(updates).Error
}

// UpdateLastError updates the last error for a webhook
func (r *WebhookRepository) UpdateLastError(ctx context.Context, id uint, errorMsg string) error {
	updates := map[string]interface{}{
		"last_error":    errorMsg,
		"last_error_at": time.Now(),
	}
	
	return r.db.WithContext(ctx).Model(&models.Webhook{}).
		Where("id = ?", id).
		Updates(updates).Error
}