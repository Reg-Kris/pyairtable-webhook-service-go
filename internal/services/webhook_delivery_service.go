package services

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sync"
	"time"

	"github.com/pyairtable/webhook-service/internal/config"
	"github.com/pyairtable/webhook-service/internal/models"
	"github.com/pyairtable/webhook-service/internal/repositories"
	pkglogger "github.com/pyairtable/webhook-service/pkg/logger"
	"github.com/sony/gobreaker"
)

// WebhookDeliveryServiceInterface defines the webhook delivery service contract
type WebhookDeliveryServiceInterface interface {
	Start(ctx context.Context) error
	Stop() error
	DeliverWebhook(ctx context.Context, delivery *models.WebhookDelivery) error
	ProcessPendingDeliveries(ctx context.Context) error
	ProcessRetryableDeliveries(ctx context.Context) error
	GetCircuitBreaker(webhookID uint) *gobreaker.CircuitBreaker
}

// WebhookDeliveryService handles webhook delivery with circuit breaker and retry logic
type WebhookDeliveryService struct {
	repos           *repositories.Repositories
	config          *config.Config
	logger          pkglogger.Logger
	webhookService  WebhookServiceInterface
	httpClient      *http.Client
	circuitBreakers map[uint]*gobreaker.CircuitBreaker
	cbMutex         sync.RWMutex
	workers         int
	stopChan        chan struct{}
	wg              sync.WaitGroup
}

// NewWebhookDeliveryService creates a new webhook delivery service
func NewWebhookDeliveryService(
	repos *repositories.Repositories,
	config *config.Config,
	logger pkglogger.Logger,
	webhookService WebhookServiceInterface,
) WebhookDeliveryServiceInterface {
	return &WebhookDeliveryService{
		repos:           repos,
		config:          config,
		logger:          logger,
		webhookService:  webhookService,
		httpClient:      &http.Client{Timeout: 30 * time.Second},
		circuitBreakers: make(map[uint]*gobreaker.CircuitBreaker),
		workers:         10, // Default 10 workers
		stopChan:        make(chan struct{}),
	}
}

// Start starts the webhook delivery workers
func (s *WebhookDeliveryService) Start(ctx context.Context) error {
	s.logger.Info("Starting webhook delivery service", "workers", s.workers)
	
	// Start worker goroutines
	for i := 0; i < s.workers; i++ {
		s.wg.Add(1)
		go s.worker(ctx, i)
	}
	
	// Start cleanup goroutine
	s.wg.Add(1)
	go s.cleanupWorker(ctx)
	
	return nil
}

// Stop stops the webhook delivery service
func (s *WebhookDeliveryService) Stop() error {
	s.logger.Info("Stopping webhook delivery service")
	
	close(s.stopChan)
	s.wg.Wait()
	
	s.logger.Info("Webhook delivery service stopped")
	return nil
}

// worker processes webhook deliveries
func (s *WebhookDeliveryService) worker(ctx context.Context, workerID int) {
	defer s.wg.Done()
	
	ticker := time.NewTicker(5 * time.Second) // Check every 5 seconds
	defer ticker.Stop()
	
	s.logger.Info("Webhook delivery worker started", "worker_id", workerID)
	
	for {
		select {
		case <-ctx.Done():
			return
		case <-s.stopChan:
			return
		case <-ticker.C:
			// Process pending deliveries
			if err := s.ProcessPendingDeliveries(ctx); err != nil {
				s.logger.Error("Failed to process pending deliveries", "worker_id", workerID, "error", err)
			}
			
			// Process retryable deliveries
			if err := s.ProcessRetryableDeliveries(ctx); err != nil {
				s.logger.Error("Failed to process retryable deliveries", "worker_id", workerID, "error", err)
			}
		}
	}
}

// cleanupWorker handles periodic cleanup tasks
func (s *WebhookDeliveryService) cleanupWorker(ctx context.Context) {
	defer s.wg.Done()
	
	ticker := time.NewTicker(1 * time.Hour) // Cleanup every hour
	defer ticker.Stop()
	
	for {
		select {
		case <-ctx.Done():
			return
		case <-s.stopChan:
			return
		case <-ticker.C:
			// Cleanup expired rate limit blocks
			if err := s.repos.WebhookRateLimitRepo.CleanupExpiredBlocks(ctx); err != nil {
				s.logger.Error("Failed to cleanup expired blocks", "error", err)
			}
		}
	}
}

// ProcessPendingDeliveries processes pending webhook deliveries
func (s *WebhookDeliveryService) ProcessPendingDeliveries(ctx context.Context) error {
	deliveries, err := s.repos.WebhookDeliveryRepo.GetPendingDeliveries(ctx, 100) // Process up to 100 at a time
	if err != nil {
		return fmt.Errorf("failed to get pending deliveries: %w", err)
	}
	
	for _, delivery := range deliveries {
		if err := s.DeliverWebhook(ctx, &delivery); err != nil {
			s.logger.Error("Failed to deliver webhook", "delivery_id", delivery.ID, "webhook_id", delivery.WebhookID, "error", err)
		}
	}
	
	return nil
}

// ProcessRetryableDeliveries processes deliveries that are ready for retry
func (s *WebhookDeliveryService) ProcessRetryableDeliveries(ctx context.Context) error {
	deliveries, err := s.repos.WebhookDeliveryRepo.GetRetryableDeliveries(ctx, 50) // Process up to 50 retries at a time
	if err != nil {
		return fmt.Errorf("failed to get retryable deliveries: %w", err)
	}
	
	for _, delivery := range deliveries {
		if err := s.DeliverWebhook(ctx, &delivery); err != nil {
			s.logger.Error("Failed to retry webhook delivery", "delivery_id", delivery.ID, "webhook_id", delivery.WebhookID, "error", err)
		}
	}
	
	return nil
}

// DeliverWebhook delivers a webhook to its endpoint
func (s *WebhookDeliveryService) DeliverWebhook(ctx context.Context, delivery *models.WebhookDelivery) error {
	webhook := &delivery.Webhook
	
	// Check rate limits
	allowed, err := s.repos.WebhookRateLimitRepo.CheckRateLimit(ctx, webhook.ID)
	if err != nil {
		return fmt.Errorf("failed to check rate limit: %w", err)
	}
	if !allowed {
		s.logger.Warn("Webhook delivery rate limited", "webhook_id", webhook.ID, "delivery_id", delivery.ID)
		// Reschedule for later
		nextRetry := time.Now().Add(time.Hour) // Retry in 1 hour
		return s.repos.WebhookDeliveryRepo.MarkAsFailed(ctx, delivery.ID, "Rate limit exceeded", &nextRetry)
	}
	
	// Get circuit breaker for this webhook
	cb := s.GetCircuitBreaker(webhook.ID)
	
	// Attempt delivery through circuit breaker
	startTime := time.Now()
	
	result, err := cb.Execute(func() (interface{}, error) {
		return s.makeHTTPRequest(ctx, webhook, delivery.Payload)
	})
	
	duration := time.Since(startTime).Milliseconds()
	
	// Update rate limit counters
	s.repos.WebhookRateLimitRepo.IncrementHourlyCount(ctx, webhook.ID)
	s.repos.WebhookRateLimitRepo.IncrementDailyCount(ctx, webhook.ID)
	
	if err != nil {
		// Circuit breaker is open or request failed
		s.logger.Error("Webhook delivery failed", "delivery_id", delivery.ID, "webhook_id", webhook.ID, "error", err)
		
		// Update webhook stats
		s.repos.WebhookRepo.UpdateDeliveryStats(ctx, webhook.ID, false)
		s.repos.WebhookRepo.UpdateLastError(ctx, webhook.ID, err.Error())
		
		// Update health status
		s.repos.WebhookHealthRepo.UpdateHealthStatus(ctx, webhook.ID, false, duration)
		
		// Calculate next retry time
		nextRetry := s.calculateNextRetry(delivery.AttemptCount, webhook.RetryInterval)
		
		// Check if we've exceeded max retries
		if delivery.AttemptCount >= webhook.MaxRetries {
			// Mark as abandoned
			return s.repos.WebhookDeliveryRepo.MarkAsFailed(ctx, delivery.ID, err.Error(), nil)
		}
		
		// Mark for retry
		return s.repos.WebhookDeliveryRepo.MarkAsFailed(ctx, delivery.ID, err.Error(), &nextRetry)
	}
	
	// Delivery successful
	response := result.(*HTTPResponse)
	
	s.logger.Info("Webhook delivered successfully", "delivery_id", delivery.ID, "webhook_id", webhook.ID, "status_code", response.StatusCode, "duration", duration)
	
	// Update webhook stats
	s.repos.WebhookRepo.UpdateDeliveryStats(ctx, webhook.ID, true)
	s.repos.WebhookRepo.UpdateLastPing(ctx, webhook.ID, time.Now())
	
	// Update health status
	s.repos.WebhookHealthRepo.UpdateHealthStatus(ctx, webhook.ID, true, duration)
	
	// Mark as delivered
	return s.repos.WebhookDeliveryRepo.MarkAsDelivered(ctx, delivery.ID, response.StatusCode, response.HeadersJSON, response.Body, duration)
}

// HTTPResponse represents an HTTP response
type HTTPResponse struct {
	StatusCode  int
	Headers     map[string]string
	HeadersJSON string
	Body        string
}

// makeHTTPRequest makes the actual HTTP request to the webhook endpoint
func (s *WebhookDeliveryService) makeHTTPRequest(ctx context.Context, webhook *models.Webhook, payload string) (*HTTPResponse, error) {
	// Create request
	req, err := http.NewRequestWithContext(ctx, "POST", webhook.URL, bytes.NewBufferString(payload))
	if err != nil {
		return nil, fmt.Errorf("failed to create request: %w", err)
	}
	
	// Set headers
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "PyAirTable-Webhooks/1.0")
	
	// Add webhook secret signature
	if webhook.Secret != "" {
		signature := s.webhookService.SignPayload(payload, webhook.Secret)
		req.Header.Set("X-Webhook-Signature", signature)
	}
	
	// Add custom headers
	if webhook.Headers != "" {
		var customHeaders map[string]string
		if err := json.Unmarshal([]byte(webhook.Headers), &customHeaders); err == nil {
			for key, value := range customHeaders {
				req.Header.Set(key, value)
			}
		}
	}
	
	// Set timeout
	client := &http.Client{
		Timeout: time.Duration(webhook.Timeout) * time.Second,
	}
	
	// Make request
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("HTTP request failed: %w", err)
	}
	defer resp.Body.Close()
	
	// Read response body
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("failed to read response body: %w", err)
	}
	
	// Extract response headers
	headers := make(map[string]string)
	for key, values := range resp.Header {
		if len(values) > 0 {
			headers[key] = values[0]
		}
	}
	
	headersJSON, _ := json.Marshal(headers)
	
	response := &HTTPResponse{
		StatusCode:  resp.StatusCode,
		Headers:     headers,
		HeadersJSON: string(headersJSON),
		Body:        string(body),
	}
	
	// Check if response indicates success
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return response, fmt.Errorf("webhook returned non-success status: %d", resp.StatusCode)
	}
	
	return response, nil
}

// GetCircuitBreaker gets or creates a circuit breaker for a webhook
func (s *WebhookDeliveryService) GetCircuitBreaker(webhookID uint) *gobreaker.CircuitBreaker {
	s.cbMutex.RLock()
	cb, exists := s.circuitBreakers[webhookID]
	s.cbMutex.RUnlock()
	
	if exists {
		return cb
	}
	
	s.cbMutex.Lock()
	defer s.cbMutex.Unlock()
	
	// Double-check in case another goroutine created it
	if cb, exists := s.circuitBreakers[webhookID]; exists {
		return cb
	}
	
	// Create new circuit breaker
	settings := gobreaker.Settings{
		Name:        fmt.Sprintf("webhook-%d", webhookID),
		MaxRequests: 3,  // Allow 3 requests in half-open state
		Interval:    60 * time.Second, // Reset failure count every minute
		Timeout:     300 * time.Second, // Wait 5 minutes before trying again
		ReadyToTrip: func(counts gobreaker.Counts) bool {
			// Trip if failure ratio is >= 50% and we have at least 5 requests
			failureRatio := float64(counts.TotalFailures) / float64(counts.Requests)
			return counts.Requests >= 5 && failureRatio >= 0.5
		},
		OnStateChange: func(name string, from gobreaker.State, to gobreaker.State) {
			s.logger.Info("Circuit breaker state changed", "webhook_id", webhookID, "from", from, "to", to)
			
			// Update health record
			var state string
			switch to {
			case gobreaker.StateClosed:
				state = "closed"
			case gobreaker.StateOpen:
				state = "open"
			case gobreaker.StateHalfOpen:
				state = "half-open"
			}
			
			ctx := context.Background()
			if err := s.repos.WebhookHealthRepo.UpdateCircuitBreakerState(ctx, webhookID, state); err != nil {
				s.logger.Error("Failed to update circuit breaker state", "webhook_id", webhookID, "error", err)
			}
		},
	}
	
	cb = gobreaker.NewCircuitBreaker(settings)
	s.circuitBreakers[webhookID] = cb
	
	return cb
}

// calculateNextRetry calculates the next retry time using exponential backoff
func (s *WebhookDeliveryService) calculateNextRetry(attemptCount int, baseInterval int) time.Time {
	// Exponential backoff with jitter
	backoffSeconds := baseInterval * (1 << attemptCount) // 2^attemptCount
	if backoffSeconds > 3600 { // Cap at 1 hour
		backoffSeconds = 3600
	}
	
	// Add jitter (±20%)
	jitter := int(float64(backoffSeconds) * 0.2)
	backoffSeconds += (attemptCount % (jitter*2)) - jitter
	
	return time.Now().Add(time.Duration(backoffSeconds) * time.Second)
}