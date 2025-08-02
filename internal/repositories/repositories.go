package repositories

import (
	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"
)

type Repositories struct {
	WebhookRepo        WebhookRepositoryInterface
	WebhookDeliveryRepo WebhookDeliveryRepositoryInterface
	WebhookHealthRepo  WebhookHealthRepositoryInterface
	WebhookRateLimitRepo WebhookRateLimitRepositoryInterface
	
	db    *gorm.DB
	redis *redis.Client
}

func New(db *gorm.DB, redis *redis.Client) *Repositories {
	return &Repositories{
		WebhookRepo:        NewWebhookRepository(db),
		WebhookDeliveryRepo: NewWebhookDeliveryRepository(db),
		WebhookHealthRepo:  NewWebhookHealthRepository(db),
		WebhookRateLimitRepo: NewWebhookRateLimitRepository(db),
		db:    db,
		redis: redis,
	}
}