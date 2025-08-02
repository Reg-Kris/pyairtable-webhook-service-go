package services

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/pyairtable/webhook-service/internal/config"
	"github.com/pyairtable/webhook-service/internal/models"
	pkglogger "github.com/pyairtable/webhook-service/pkg/logger"
	"github.com/segmentio/kafka-go"
)

// EventBusServiceInterface defines the event bus service contract
type EventBusServiceInterface interface {
	Start(ctx context.Context) error
	Stop() error
	PublishEvent(ctx context.Context, event *models.WebhookEventPayload) error
	SubscribeToEvents(ctx context.Context, topics []string) error
}

// EventBusService handles event publishing and consumption via Kafka
type EventBusService struct {
	config         *config.Config
	logger         pkglogger.Logger
	webhookService WebhookServiceInterface
	writer         *kafka.Writer
	reader         *kafka.Reader
	stopChan       chan struct{}
}

// NewEventBusService creates a new event bus service
func NewEventBusService(
	config *config.Config,
	logger pkglogger.Logger,
	webhookService WebhookServiceInterface,
) EventBusServiceInterface {
	return &EventBusService{
		config:         config,
		logger:         logger,
		webhookService: webhookService,
		stopChan:       make(chan struct{}),
	}
}

// Start starts the event bus service
func (s *EventBusService) Start(ctx context.Context) error {
	// Initialize Kafka writer for publishing events
	s.writer = &kafka.Writer{
		Addr:         kafka.TCP(s.config.Kafka.Brokers...),
		Balancer:     &kafka.LeastBytes{},
		BatchTimeout: 10 * time.Millisecond,
		BatchSize:    100,
		Async:        true, // Async for better performance
		ErrorLogger:  kafka.LoggerFunc(func(msg string, args ...interface{}) {
			s.logger.Error("Kafka writer error", "message", fmt.Sprintf(msg, args...))
		}),
	}

	// Initialize Kafka reader for consuming events
	s.reader = kafka.NewReader(kafka.ReaderConfig{
		Brokers:     s.config.Kafka.Brokers,
		GroupID:     "webhook-service",
		Topic:       s.config.Kafka.Topic,
		MinBytes:    10e3, // 10KB
		MaxBytes:    10e6, // 10MB
		MaxWait:     1 * time.Second,
		StartOffset: kafka.LastOffset,
		ErrorLogger: kafka.LoggerFunc(func(msg string, args ...interface{}) {
			s.logger.Error("Kafka reader error", "message", fmt.Sprintf(msg, args...))
		}),
	})

	// Start event consumer goroutine
	go s.eventConsumer(ctx)

	s.logger.Info("Event bus service started", "brokers", s.config.Kafka.Brokers, "topic", s.config.Kafka.Topic)
	return nil
}

// Stop stops the event bus service
func (s *EventBusService) Stop() error {
	s.logger.Info("Stopping event bus service")
	
	close(s.stopChan)
	
	if s.writer != nil {
		if err := s.writer.Close(); err != nil {
			s.logger.Error("Failed to close Kafka writer", "error", err)
		}
	}
	
	if s.reader != nil {
		if err := s.reader.Close(); err != nil {
			s.logger.Error("Failed to close Kafka reader", "error", err)
		}
	}
	
	s.logger.Info("Event bus service stopped")
	return nil
}

// PublishEvent publishes an event to Kafka
func (s *EventBusService) PublishEvent(ctx context.Context, event *models.WebhookEventPayload) error {
	if s.writer == nil {
		return fmt.Errorf("event bus service not started")
	}

	// Serialize event to JSON
	eventData, err := json.Marshal(event)
	if err != nil {
		return fmt.Errorf("failed to marshal event: %w", err)
	}

	// Create Kafka message
	message := kafka.Message{
		Key:   []byte(event.ID),
		Value: eventData,
		Headers: []kafka.Header{
			{Key: "event_type", Value: []byte(event.Event)},
			{Key: "tenant_id", Value: []byte(event.Metadata.TenantID)},
			{Key: "source", Value: []byte(event.Metadata.Source)},
			{Key: "timestamp", Value: []byte(event.CreatedAt.Format(time.RFC3339))},
		},
	}

	// Publish message
	if err := s.writer.WriteMessages(ctx, message); err != nil {
		return fmt.Errorf("failed to publish event: %w", err)
	}

	s.logger.Debug("Event published to Kafka", "event_id", event.ID, "event_type", event.Event, "tenant_id", event.Metadata.TenantID)
	return nil
}

// SubscribeToEvents subscribes to specific topics (not implemented in this basic version)
func (s *EventBusService) SubscribeToEvents(ctx context.Context, topics []string) error {
	// This would be implemented to dynamically subscribe to additional topics
	// For now, we use a single configured topic
	s.logger.Info("Dynamic topic subscription not implemented, using configured topic", "topics", topics)
	return nil
}

// eventConsumer consumes events from Kafka and processes them
func (s *EventBusService) eventConsumer(ctx context.Context) {
	s.logger.Info("Starting event consumer")

	for {
		select {
		case <-ctx.Done():
			return
		case <-s.stopChan:
			return
		default:
			// Read message from Kafka
			msg, err := s.reader.ReadMessage(ctx)
			if err != nil {
				s.logger.Error("Failed to read Kafka message", "error", err)
				time.Sleep(5 * time.Second) // Wait before retry
				continue
			}

			// Process the message
			if err := s.processKafkaMessage(ctx, &msg); err != nil {
				s.logger.Error("Failed to process Kafka message", "error", err, "partition", msg.Partition, "offset", msg.Offset)
			}
		}
	}
}

// processKafkaMessage processes a single Kafka message
func (s *EventBusService) processKafkaMessage(ctx context.Context, msg *kafka.Message) error {
	// Parse event from message
	var event models.WebhookEventPayload
	if err := json.Unmarshal(msg.Value, &event); err != nil {
		return fmt.Errorf("failed to unmarshal event: %w", err)
	}

	// Extract metadata from headers
	for _, header := range msg.Headers {
		switch string(header.Key) {
		case "event_type":
			event.Event = models.WebhookEvent(header.Value)
		case "tenant_id":
			event.Metadata.TenantID = string(header.Value)
		case "source":
			event.Metadata.Source = string(header.Value)
		}
	}

	s.logger.Debug("Processing Kafka event", "event_id", event.ID, "event_type", event.Event, "tenant_id", event.Metadata.TenantID)

	// Process the webhook event
	metadata := map[string]interface{}{
		"tenant_id": event.Metadata.TenantID,
		"user_id":   event.Metadata.UserID,
		"source":    event.Metadata.Source,
		"version":   event.Metadata.Version,
	}

	return s.webhookService.ProcessWebhookEvent(ctx, event.Event, event.Data, event.Metadata.TenantID, metadata)
}

// KafkaConfig represents Kafka configuration
type KafkaConfig struct {
	Brokers []string `json:"brokers" env:"KAFKA_BROKERS" env-separator:","`
	Topic   string   `json:"topic" env:"KAFKA_TOPIC" env-default:"webhook-events"`
}

// EventMessage represents a standardized event message
type EventMessage struct {
	ID        string                 `json:"id"`
	Type      models.WebhookEvent    `json:"type"`
	Source    string                 `json:"source"`
	TenantID  string                 `json:"tenant_id"`
	UserID    string                 `json:"user_id,omitempty"`
	Timestamp time.Time              `json:"timestamp"`
	Data      map[string]interface{} `json:"data"`
	Metadata  map[string]interface{} `json:"metadata,omitempty"`
}

// PublishStandardEvent publishes a standardized event
func (s *EventBusService) PublishStandardEvent(ctx context.Context, eventType models.WebhookEvent, tenantID, userID, source string, data map[string]interface{}) error {
	eventID, err := s.generateEventID()
	if err != nil {
		return fmt.Errorf("failed to generate event ID: %w", err)
	}

	event := &EventMessage{
		ID:        eventID,
		Type:      eventType,
		Source:    source,
		TenantID:  tenantID,
		UserID:    userID,
		Timestamp: time.Now(),
		Data:      data,
	}

	// Convert to webhook event payload
	webhookPayload := &models.WebhookEventPayload{
		ID:        event.ID,
		Event:     event.Type,
		CreatedAt: event.Timestamp,
		Data:      event.Data,
		Metadata: struct {
			TenantID string `json:"tenant_id"`
			UserID   string `json:"user_id,omitempty"`
			Source   string `json:"source"`
			Version  string `json:"version"`
		}{
			TenantID: event.TenantID,
			UserID:   event.UserID,
			Source:   event.Source,
			Version:  "1.0",
		},
	}

	return s.PublishEvent(ctx, webhookPayload)
}

// Helper methods

func (s *EventBusService) generateEventID() (string, error) {
	// Use the same event ID generation as webhook service
	if ws, ok := s.webhookService.(*WebhookService); ok {
		return ws.generateEventID()
	}
	
	// Fallback to timestamp-based ID
	return fmt.Sprintf("evt_%d", time.Now().UnixNano()), nil
}