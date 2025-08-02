package repositories

import (
	"context"
	"time"

	"github.com/pyairtable/webhook-service/internal/models"
	"gorm.io/gorm"
)

// WebhookRateLimitRepositoryInterface defines the webhook rate limit repository contract
type WebhookRateLimitRepositoryInterface interface {
	GetByWebhookID(ctx context.Context, webhookID uint) (*models.WebhookRateLimit, error)
	Upsert(ctx context.Context, rateLimit *models.WebhookRateLimit) error
	IncrementHourlyCount(ctx context.Context, webhookID uint) error
	IncrementDailyCount(ctx context.Context, webhookID uint) error
	ResetHourlyCount(ctx context.Context, webhookID uint) error
	ResetDailyCount(ctx context.Context, webhookID uint) error
	CheckRateLimit(ctx context.Context, webhookID uint) (bool, error)
	BlockWebhook(ctx context.Context, webhookID uint, duration time.Duration) error
	UnblockWebhook(ctx context.Context, webhookID uint) error
	GetBlockedWebhooks(ctx context.Context) ([]models.WebhookRateLimit, error)
	CleanupExpiredBlocks(ctx context.Context) error
}

// WebhookRateLimitRepository implements WebhookRateLimitRepositoryInterface
type WebhookRateLimitRepository struct {
	db *gorm.DB
}

// NewWebhookRateLimitRepository creates a new webhook rate limit repository
func NewWebhookRateLimitRepository(db *gorm.DB) WebhookRateLimitRepositoryInterface {
	return &WebhookRateLimitRepository{db: db}
}

// GetByWebhookID retrieves rate limit by webhook ID
func (r *WebhookRateLimitRepository) GetByWebhookID(ctx context.Context, webhookID uint) (*models.WebhookRateLimit, error) {
	var rateLimit models.WebhookRateLimit
	err := r.db.WithContext(ctx).Where("webhook_id = ?", webhookID).First(&rateLimit).Error
	if err != nil {
		return nil, err
	}
	return &rateLimit, nil
}

// Upsert creates or updates webhook rate limit record
func (r *WebhookRateLimitRepository) Upsert(ctx context.Context, rateLimit *models.WebhookRateLimit) error {
	return r.db.WithContext(ctx).Save(rateLimit).Error
}

// IncrementHourlyCount increments the hourly request count
func (r *WebhookRateLimitRepository) IncrementHourlyCount(ctx context.Context, webhookID uint) error {
	now := time.Now()
	
	// First, check if we need to reset hourly count (new hour)
	var existing models.WebhookRateLimit
	if err := r.db.WithContext(ctx).Where("webhook_id = ?", webhookID).First(&existing).Error; err == nil {
		if now.Hour() != existing.LastResetAt.Hour() || now.Day() != existing.LastResetAt.Day() {
			// Reset hourly count for new hour
			updates := map[string]interface{}{
				"current_hour_count": 1,
				"last_reset_at":      now,
			}
			return r.db.WithContext(ctx).Model(&models.WebhookRateLimit{}).
				Where("webhook_id = ?", webhookID).
				Updates(updates).Error
		}
	}
	
	// Increment hourly count
	return r.db.WithContext(ctx).Model(&models.WebhookRateLimit{}).
		Where("webhook_id = ?", webhookID).
		Update("current_hour_count", gorm.Expr("current_hour_count + 1")).Error
}

// IncrementDailyCount increments the daily request count
func (r *WebhookRateLimitRepository) IncrementDailyCount(ctx context.Context, webhookID uint) error {
	now := time.Now()
	
	// First, check if we need to reset daily count (new day)
	var existing models.WebhookRateLimit
	if err := r.db.WithContext(ctx).Where("webhook_id = ?", webhookID).First(&existing).Error; err == nil {
		if now.Day() != existing.LastResetAt.Day() || now.Month() != existing.LastResetAt.Month() {
			// Reset daily count for new day
			updates := map[string]interface{}{
				"current_day_count":  1,
				"current_hour_count": 1,
				"last_reset_at":      now,
			}
			return r.db.WithContext(ctx).Model(&models.WebhookRateLimit{}).
				Where("webhook_id = ?", webhookID).
				Updates(updates).Error
		}
	}
	
	// Increment daily count
	return r.db.WithContext(ctx).Model(&models.WebhookRateLimit{}).
		Where("webhook_id = ?", webhookID).
		Update("current_day_count", gorm.Expr("current_day_count + 1")).Error
}

// ResetHourlyCount resets the hourly count
func (r *WebhookRateLimitRepository) ResetHourlyCount(ctx context.Context, webhookID uint) error {
	return r.db.WithContext(ctx).Model(&models.WebhookRateLimit{}).
		Where("webhook_id = ?", webhookID).
		Updates(map[string]interface{}{
			"current_hour_count": 0,
			"last_reset_at":      time.Now(),
		}).Error
}

// ResetDailyCount resets the daily count
func (r *WebhookRateLimitRepository) ResetDailyCount(ctx context.Context, webhookID uint) error {
	return r.db.WithContext(ctx).Model(&models.WebhookRateLimit{}).
		Where("webhook_id = ?", webhookID).
		Updates(map[string]interface{}{
			"current_day_count":  0,
			"current_hour_count": 0,
			"last_reset_at":      time.Now(),
		}).Error
}

// CheckRateLimit checks if the webhook has exceeded rate limits
func (r *WebhookRateLimitRepository) CheckRateLimit(ctx context.Context, webhookID uint) (bool, error) {
	var rateLimit models.WebhookRateLimit
	err := r.db.WithContext(ctx).Where("webhook_id = ?", webhookID).First(&rateLimit).Error
	if err != nil {
		if err == gorm.ErrRecordNotFound {
			// No rate limit record exists, allow request
			return true, nil
		}
		return false, err
	}
	
	// Check if blocked
	if rateLimit.IsBlocked {
		if rateLimit.BlockedUntil != nil && time.Now().After(*rateLimit.BlockedUntil) {
			// Block has expired, unblock automatically
			if err := r.UnblockWebhook(ctx, webhookID); err != nil {
				return false, err
			}
			return true, nil
		}
		return false, nil
	}
	
	// Check hourly and daily limits
	if rateLimit.CurrentHourCount >= rateLimit.RequestsPerHour ||
		rateLimit.CurrentDayCount >= rateLimit.RequestsPerDay {
		return false, nil
	}
	
	return true, nil
}

// BlockWebhook blocks a webhook for a specified duration
func (r *WebhookRateLimitRepository) BlockWebhook(ctx context.Context, webhookID uint, duration time.Duration) error {
	blockedUntil := time.Now().Add(duration)
	return r.db.WithContext(ctx).Model(&models.WebhookRateLimit{}).
		Where("webhook_id = ?", webhookID).
		Updates(map[string]interface{}{
			"is_blocked":    true,
			"blocked_until": blockedUntil,
		}).Error
}

// UnblockWebhook unblocks a webhook
func (r *WebhookRateLimitRepository) UnblockWebhook(ctx context.Context, webhookID uint) error {
	return r.db.WithContext(ctx).Model(&models.WebhookRateLimit{}).
		Where("webhook_id = ?", webhookID).
		Updates(map[string]interface{}{
			"is_blocked":    false,
			"blocked_until": nil,
		}).Error
}

// GetBlockedWebhooks retrieves all currently blocked webhooks
func (r *WebhookRateLimitRepository) GetBlockedWebhooks(ctx context.Context) ([]models.WebhookRateLimit, error) {
	var blocked []models.WebhookRateLimit
	err := r.db.WithContext(ctx).
		Where("is_blocked = true").
		Find(&blocked).Error
	return blocked, err
}

// CleanupExpiredBlocks removes expired blocks
func (r *WebhookRateLimitRepository) CleanupExpiredBlocks(ctx context.Context) error {
	now := time.Now()
	return r.db.WithContext(ctx).Model(&models.WebhookRateLimit{}).
		Where("is_blocked = true AND blocked_until IS NOT NULL AND blocked_until <= ?", now).
		Updates(map[string]interface{}{
			"is_blocked":    false,
			"blocked_until": nil,
		}).Error
}