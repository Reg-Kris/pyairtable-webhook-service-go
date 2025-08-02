package repositories

import (
	"context"
	"database/sql"
	"time"

	"github.com/pyairtable/webhook-service/internal/models"
	"gorm.io/gorm"
)

// WebhookDeliveryRepositoryInterface defines the webhook delivery repository contract
type WebhookDeliveryRepositoryInterface interface {
	Create(ctx context.Context, delivery *models.WebhookDelivery) error
	GetByID(ctx context.Context, id uint) (*models.WebhookDelivery, error)
	GetByWebhookID(ctx context.Context, webhookID uint, req models.ListDeliveriesRequest) ([]models.WebhookDelivery, int64, error)
	Update(ctx context.Context, delivery *models.WebhookDelivery) error
	GetPendingDeliveries(ctx context.Context, limit int) ([]models.WebhookDelivery, error)
	GetRetryableDeliveries(ctx context.Context, limit int) ([]models.WebhookDelivery, error)
	MarkAsDelivered(ctx context.Context, id uint, statusCode int, responseHeaders, responseBody string, duration int64) error
	MarkAsFailed(ctx context.Context, id uint, errorMsg string, nextRetryAt *time.Time) error
	GetDeliveryStats(ctx context.Context, webhookID uint, since *time.Time) (*models.WebhookStatsResponse, error)
	GetByIDs(ctx context.Context, ids []uint) ([]models.WebhookDelivery, error)
	BulkUpdateStatus(ctx context.Context, ids []uint, status models.DeliveryStatus) error
}

// WebhookDeliveryRepository implements WebhookDeliveryRepositoryInterface
type WebhookDeliveryRepository struct {
	db *gorm.DB
}

// NewWebhookDeliveryRepository creates a new webhook delivery repository
func NewWebhookDeliveryRepository(db *gorm.DB) WebhookDeliveryRepositoryInterface {
	return &WebhookDeliveryRepository{db: db}
}

// Create creates a new webhook delivery record
func (r *WebhookDeliveryRepository) Create(ctx context.Context, delivery *models.WebhookDelivery) error {
	return r.db.WithContext(ctx).Create(delivery).Error
}

// GetByID retrieves a webhook delivery by ID
func (r *WebhookDeliveryRepository) GetByID(ctx context.Context, id uint) (*models.WebhookDelivery, error) {
	var delivery models.WebhookDelivery
	err := r.db.WithContext(ctx).Preload("Webhook").First(&delivery, id).Error
	if err != nil {
		return nil, err
	}
	return &delivery, nil
}

// GetByWebhookID retrieves webhook deliveries by webhook ID with pagination and filtering
func (r *WebhookDeliveryRepository) GetByWebhookID(ctx context.Context, webhookID uint, req models.ListDeliveriesRequest) ([]models.WebhookDelivery, int64, error) {
	var deliveries []models.WebhookDelivery
	var total int64

	query := r.db.WithContext(ctx).Model(&models.WebhookDelivery{}).Where("webhook_id = ?", webhookID)

	// Apply filters
	if req.Status != "" {
		query = query.Where("status = ?", req.Status)
	}

	if req.EventType != "" {
		query = query.Where("event_type = ?", req.EventType)
	}

	if req.Since != nil {
		query = query.Where("created_at >= ?", *req.Since)
	}

	if req.Until != nil {
		query = query.Where("created_at <= ?", *req.Until)
	}

	// Count total records
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	// Apply pagination
	offset := (req.Page - 1) * req.PageSize
	if err := query.Offset(offset).Limit(req.PageSize).
		Order("created_at DESC").
		Preload("Webhook").
		Find(&deliveries).Error; err != nil {
		return nil, 0, err
	}

	return deliveries, total, nil
}

// Update updates an existing webhook delivery
func (r *WebhookDeliveryRepository) Update(ctx context.Context, delivery *models.WebhookDelivery) error {
	return r.db.WithContext(ctx).Save(delivery).Error
}

// GetPendingDeliveries retrieves pending webhook deliveries
func (r *WebhookDeliveryRepository) GetPendingDeliveries(ctx context.Context, limit int) ([]models.WebhookDelivery, error) {
	var deliveries []models.WebhookDelivery
	err := r.db.WithContext(ctx).
		Preload("Webhook").
		Where("status = ?", models.DeliveryStatusPending).
		Order("created_at ASC").
		Limit(limit).
		Find(&deliveries).Error
	return deliveries, err
}

// GetRetryableDeliveries retrieves deliveries that are ready for retry
func (r *WebhookDeliveryRepository) GetRetryableDeliveries(ctx context.Context, limit int) ([]models.WebhookDelivery, error) {
	var deliveries []models.WebhookDelivery
	now := time.Now()
	
	err := r.db.WithContext(ctx).
		Preload("Webhook").
		Where("status = ? AND next_retry_at <= ?", models.DeliveryStatusRetrying, now).
		Order("next_retry_at ASC").
		Limit(limit).
		Find(&deliveries).Error
	return deliveries, err
}

// MarkAsDelivered marks a delivery as successfully delivered
func (r *WebhookDeliveryRepository) MarkAsDelivered(ctx context.Context, id uint, statusCode int, responseHeaders, responseBody string, duration int64) error {
	now := time.Now()
	updates := map[string]interface{}{
		"status":           models.DeliveryStatusDelivered,
		"http_status_code": statusCode,
		"response_headers": responseHeaders,
		"response_body":    responseBody,
		"duration":         duration,
		"delivered_at":     now,
		"updated_at":       now,
	}
	
	return r.db.WithContext(ctx).Model(&models.WebhookDelivery{}).
		Where("id = ?", id).
		Updates(updates).Error
}

// MarkAsFailed marks a delivery as failed
func (r *WebhookDeliveryRepository) MarkAsFailed(ctx context.Context, id uint, errorMsg string, nextRetryAt *time.Time) error {
	updates := map[string]interface{}{
		"error_message":  errorMsg,
		"attempt_count":  gorm.Expr("attempt_count + 1"),
		"updated_at":     time.Now(),
	}
	
	if nextRetryAt != nil {
		updates["status"] = models.DeliveryStatusRetrying
		updates["next_retry_at"] = *nextRetryAt
	} else {
		updates["status"] = models.DeliveryStatusFailed
	}
	
	return r.db.WithContext(ctx).Model(&models.WebhookDelivery{}).
		Where("id = ?", id).
		Updates(updates).Error
}

// GetDeliveryStats retrieves delivery statistics for a webhook
func (r *WebhookDeliveryRepository) GetDeliveryStats(ctx context.Context, webhookID uint, since *time.Time) (*models.WebhookStatsResponse, error) {
	var stats models.WebhookStatsResponse
	
	query := r.db.WithContext(ctx).Model(&models.WebhookDelivery{}).Where("webhook_id = ?", webhookID)
	if since != nil {
		query = query.Where("created_at >= ?", *since)
	}
	
	// Get total deliveries
	if err := query.Count(&stats.TotalDeliveries).Error; err != nil {
		return nil, err
	}
	
	// Get successful deliveries
	if err := query.Where("status = ?", models.DeliveryStatusDelivered).Count(&stats.SuccessfulDeliveries).Error; err != nil {
		return nil, err
	}
	
	// Get failed deliveries
	if err := query.Where("status IN (?)", []models.DeliveryStatus{
		models.DeliveryStatusFailed, 
		models.DeliveryStatusAbandoned,
	}).Count(&stats.FailedDeliveries).Error; err != nil {
		return nil, err
	}
	
	// Calculate success rate
	if stats.TotalDeliveries > 0 {
		stats.SuccessRate = float64(stats.SuccessfulDeliveries) / float64(stats.TotalDeliveries) * 100
	}
	
	// Get average response time
	var avgDuration sql.NullFloat64
	if err := query.Where("status = ? AND duration > 0", models.DeliveryStatusDelivered).
		Select("AVG(duration)").Scan(&avgDuration).Error; err != nil {
		return nil, err
	}
	if avgDuration.Valid {
		stats.AverageResponseTime = int64(avgDuration.Float64)
	}
	
	// Get last 24 hours stats
	last24h := time.Now().Add(-24 * time.Hour)
	query24h := r.db.WithContext(ctx).Model(&models.WebhookDelivery{}).
		Where("webhook_id = ? AND created_at >= ?", webhookID, last24h)
	
	if err := query24h.Count(&stats.Last24Hours.Deliveries).Error; err != nil {
		return nil, err
	}
	
	if err := query24h.Where("status = ?", models.DeliveryStatusDelivered).
		Count(&stats.Last24Hours.Successes).Error; err != nil {
		return nil, err
	}
	
	if err := query24h.Where("status IN (?)", []models.DeliveryStatus{
		models.DeliveryStatusFailed, 
		models.DeliveryStatusAbandoned,
	}).Count(&stats.Last24Hours.Failures).Error; err != nil {
		return nil, err
	}
	
	if stats.Last24Hours.Deliveries > 0 {
		stats.Last24Hours.SuccessRate = float64(stats.Last24Hours.Successes) / float64(stats.Last24Hours.Deliveries) * 100
	}
	
	return &stats, nil
}

// GetByIDs retrieves multiple webhook deliveries by their IDs
func (r *WebhookDeliveryRepository) GetByIDs(ctx context.Context, ids []uint) ([]models.WebhookDelivery, error) {
	var deliveries []models.WebhookDelivery
	err := r.db.WithContext(ctx).Preload("Webhook").Where("id IN (?)", ids).Find(&deliveries).Error
	return deliveries, err
}

// BulkUpdateStatus updates the status of multiple deliveries
func (r *WebhookDeliveryRepository) BulkUpdateStatus(ctx context.Context, ids []uint, status models.DeliveryStatus) error {
	updates := map[string]interface{}{
		"status":     status,
		"updated_at": time.Now(),
	}
	
	if status == models.DeliveryStatusRetrying {
		updates["next_retry_at"] = time.Now().Add(time.Minute) // Default 1 minute retry
	}
	
	return r.db.WithContext(ctx).Model(&models.WebhookDelivery{}).
		Where("id IN (?)", ids).
		Updates(updates).Error
}