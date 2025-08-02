package repositories

import (
	"context"
	"time"

	"github.com/pyairtable/webhook-service/internal/models"
	"gorm.io/gorm"
)

// WebhookHealthRepositoryInterface defines the webhook health repository contract
type WebhookHealthRepositoryInterface interface {
	GetByWebhookID(ctx context.Context, webhookID uint) (*models.WebhookEndpointHealth, error)
	Upsert(ctx context.Context, health *models.WebhookEndpointHealth) error
	UpdateHealthStatus(ctx context.Context, webhookID uint, isHealthy bool, responseTime int64) error
	UpdateCircuitBreakerState(ctx context.Context, webhookID uint, state string) error
	GetUnhealthyEndpoints(ctx context.Context, threshold int) ([]models.WebhookEndpointHealth, error)
	IncrementFailureCount(ctx context.Context, webhookID uint) error
	ResetFailureCount(ctx context.Context, webhookID uint) error
}

// WebhookHealthRepository implements WebhookHealthRepositoryInterface
type WebhookHealthRepository struct {
	db *gorm.DB
}

// NewWebhookHealthRepository creates a new webhook health repository
func NewWebhookHealthRepository(db *gorm.DB) WebhookHealthRepositoryInterface {
	return &WebhookHealthRepository{db: db}
}

// GetByWebhookID retrieves webhook health by webhook ID
func (r *WebhookHealthRepository) GetByWebhookID(ctx context.Context, webhookID uint) (*models.WebhookEndpointHealth, error) {
	var health models.WebhookEndpointHealth
	err := r.db.WithContext(ctx).Where("webhook_id = ?", webhookID).First(&health).Error
	if err != nil {
		return nil, err
	}
	return &health, nil
}

// Upsert creates or updates webhook health record
func (r *WebhookHealthRepository) Upsert(ctx context.Context, health *models.WebhookEndpointHealth) error {
	return r.db.WithContext(ctx).Save(health).Error
}

// UpdateHealthStatus updates the health status and response time
func (r *WebhookHealthRepository) UpdateHealthStatus(ctx context.Context, webhookID uint, isHealthy bool, responseTime int64) error {
	now := time.Now()
	updates := map[string]interface{}{
		"is_healthy":           isHealthy,
		"last_health_check_at": now,
		"updated_at":           now,
	}
	
	if isHealthy {
		updates["last_success_at"] = now
		updates["consecutive_failures"] = 0
		// Update average response time (simple moving average)
		updates["average_response_time"] = gorm.Expr("(average_response_time + ?) / 2", responseTime)
	} else {
		updates["last_failure_at"] = now
		updates["consecutive_failures"] = gorm.Expr("consecutive_failures + 1")
	}
	
	return r.db.WithContext(ctx).Model(&models.WebhookEndpointHealth{}).
		Where("webhook_id = ?", webhookID).
		Updates(updates).Error
}

// UpdateCircuitBreakerState updates the circuit breaker state
func (r *WebhookHealthRepository) UpdateCircuitBreakerState(ctx context.Context, webhookID uint, state string) error {
	return r.db.WithContext(ctx).Model(&models.WebhookEndpointHealth{}).
		Where("webhook_id = ?", webhookID).
		Update("circuit_breaker_state", state).Error
}

// GetUnhealthyEndpoints retrieves endpoints with consecutive failures above threshold
func (r *WebhookHealthRepository) GetUnhealthyEndpoints(ctx context.Context, threshold int) ([]models.WebhookEndpointHealth, error) {
	var unhealthy []models.WebhookEndpointHealth
	err := r.db.WithContext(ctx).
		Preload("Webhook").
		Where("consecutive_failures >= ? OR is_healthy = false", threshold).
		Find(&unhealthy).Error
	return unhealthy, err
}

// IncrementFailureCount increments the consecutive failure count
func (r *WebhookHealthRepository) IncrementFailureCount(ctx context.Context, webhookID uint) error {
	return r.db.WithContext(ctx).Model(&models.WebhookEndpointHealth{}).
		Where("webhook_id = ?", webhookID).
		Updates(map[string]interface{}{
			"consecutive_failures": gorm.Expr("consecutive_failures + 1"),
			"is_healthy":           false,
			"last_failure_at":      time.Now(),
		}).Error
}

// ResetFailureCount resets the consecutive failure count
func (r *WebhookHealthRepository) ResetFailureCount(ctx context.Context, webhookID uint) error {
	return r.db.WithContext(ctx).Model(&models.WebhookEndpointHealth{}).
		Where("webhook_id = ?", webhookID).
		Updates(map[string]interface{}{
			"consecutive_failures": 0,
			"is_healthy":           true,
			"last_success_at":      time.Now(),
		}).Error
}