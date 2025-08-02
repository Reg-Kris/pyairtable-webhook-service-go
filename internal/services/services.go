package services

import (
	"log/slog"

	"github.com/pyairtable/webhook-service/internal/config"
	"github.com/pyairtable/webhook-service/internal/repositories"
	pkglogger "github.com/pyairtable/webhook-service/pkg/logger"
)

type Services struct {
	WebhookService         WebhookServiceInterface
	WebhookDeliveryService WebhookDeliveryServiceInterface
	EventBusService        EventBusServiceInterface
	
	config *config.Config
	logger pkglogger.Logger
	repos  *repositories.Repositories
}

func New(repos *repositories.Repositories, config *config.Config, logger pkglogger.Logger) *Services {
	webhookService := NewWebhookService(repos, config, logger)
	webhookDeliveryService := NewWebhookDeliveryService(repos, config, logger, webhookService)
	eventBusService := NewEventBusService(config, logger, webhookService)
	
	return &Services{
		WebhookService:         webhookService,
		WebhookDeliveryService: webhookDeliveryService,
		EventBusService:        eventBusService,
		config: config,
		logger: logger,
		repos:  repos,
	}
}