package models

import "time"

// CreateWebhookRequest represents the request to create a new webhook
type CreateWebhookRequest struct {
	Name          string            `json:"name" validate:"required,min=1,max=255"`
	URL           string            `json:"url" validate:"required,url,max=2048"`
	Events        []string          `json:"events" validate:"required,min=1"`
	Description   string            `json:"description" validate:"max=1000"`
	Headers       map[string]string `json:"headers"`
	Timeout       int               `json:"timeout" validate:"min=1,max=300"`
	MaxRetries    int               `json:"max_retries" validate:"min=0,max=10"`
	RetryInterval int               `json:"retry_interval" validate:"min=1,max=3600"`
	FilterRules   []FilterRule      `json:"filter_rules"`
}

// UpdateWebhookRequest represents the request to update an existing webhook
type UpdateWebhookRequest struct {
	Name          *string            `json:"name,omitempty" validate:"omitempty,min=1,max=255"`
	URL           *string            `json:"url,omitempty" validate:"omitempty,url,max=2048"`
	Events        []string           `json:"events,omitempty" validate:"omitempty,min=1"`
	Status        *WebhookStatus     `json:"status,omitempty"`
	Description   *string            `json:"description,omitempty" validate:"omitempty,max=1000"`
	Headers       map[string]string  `json:"headers,omitempty"`
	Timeout       *int               `json:"timeout,omitempty" validate:"omitempty,min=1,max=300"`
	MaxRetries    *int               `json:"max_retries,omitempty" validate:"omitempty,min=0,max=10"`
	RetryInterval *int               `json:"retry_interval,omitempty" validate:"omitempty,min=1,max=3600"`
	FilterRules   []FilterRule       `json:"filter_rules,omitempty"`
}

// WebhookResponse represents the response for webhook operations
type WebhookResponse struct {
	ID            uint              `json:"id"`
	TenantID      string            `json:"tenant_id"`
	Name          string            `json:"name"`
	URL           string            `json:"url"`
	Events        []string          `json:"events"`
	Status        WebhookStatus     `json:"status"`
	Description   string            `json:"description"`
	Headers       map[string]string `json:"headers,omitempty"`
	Timeout       int               `json:"timeout"`
	MaxRetries    int               `json:"max_retries"`
	RetryInterval int               `json:"retry_interval"`
	FilterRules   []FilterRule      `json:"filter_rules,omitempty"`
	LastPingAt    *time.Time        `json:"last_ping_at"`
	LastErrorAt   *time.Time        `json:"last_error_at"`
	LastError     string            `json:"last_error,omitempty"`
	DeliveryCount int64             `json:"delivery_count"`
	FailureCount  int64             `json:"failure_count"`
	CreatedAt     time.Time         `json:"created_at"`
	UpdatedAt     time.Time         `json:"updated_at"`
}

// WebhookListResponse represents the response for listing webhooks
type WebhookListResponse struct {
	Webhooks   []WebhookResponse `json:"webhooks"`
	Total      int64             `json:"total"`
	Page       int               `json:"page"`
	PageSize   int               `json:"page_size"`
	TotalPages int               `json:"total_pages"`
}

// TestWebhookRequest represents the request to test a webhook
type TestWebhookRequest struct {
	EventType WebhookEvent `json:"event_type" validate:"required"`
	Payload   interface{}  `json:"payload" validate:"required"`
}

// TestWebhookResponse represents the response for testing a webhook
type TestWebhookResponse struct {
	Success        bool              `json:"success"`
	HTTPStatusCode int               `json:"http_status_code"`
	ResponseBody   string            `json:"response_body,omitempty"`
	ErrorMessage   string            `json:"error_message,omitempty"`
	Duration       int64             `json:"duration"` // Duration in milliseconds
	Headers        map[string]string `json:"headers,omitempty"`
}

// WebhookDeliveryResponse represents the response for webhook delivery operations
type WebhookDeliveryResponse struct {
	ID              uint             `json:"id"`
	WebhookID       uint             `json:"webhook_id"`
	EventID         string           `json:"event_id"`
	EventType       WebhookEvent     `json:"event_type"`
	Status          DeliveryStatus   `json:"status"`
	HTTPStatusCode  int              `json:"http_status_code"`
	ResponseHeaders map[string]string `json:"response_headers,omitempty"`
	ResponseBody    string           `json:"response_body,omitempty"`
	ErrorMessage    string           `json:"error_message,omitempty"`
	AttemptCount    int              `json:"attempt_count"`
	NextRetryAt     *time.Time       `json:"next_retry_at"`
	DeliveredAt     *time.Time       `json:"delivered_at"`
	Duration        int64            `json:"duration"`
	CreatedAt       time.Time        `json:"created_at"`
	UpdatedAt       time.Time        `json:"updated_at"`
}

// WebhookDeliveryListResponse represents the response for listing webhook deliveries
type WebhookDeliveryListResponse struct {
	Deliveries []WebhookDeliveryResponse `json:"deliveries"`
	Total      int64                     `json:"total"`
	Page       int                       `json:"page"`
	PageSize   int                       `json:"page_size"`
	TotalPages int                       `json:"total_pages"`
}

// RetryDeliveryRequest represents the request to retry a failed webhook delivery
type RetryDeliveryRequest struct {
	DeliveryIDs []uint `json:"delivery_ids" validate:"required,min=1"`
	Force       bool   `json:"force"` // Force retry even if not failed
}

// RetryDeliveryResponse represents the response for retrying webhook deliveries
type RetryDeliveryResponse struct {
	Success    bool     `json:"success"`
	Retried    []uint   `json:"retried"`
	Failed     []uint   `json:"failed"`
	NotFound   []uint   `json:"not_found"`
	Errors     []string `json:"errors,omitempty"`
}

// WebhookStatsResponse represents webhook statistics
type WebhookStatsResponse struct {
	TotalWebhooks     int64   `json:"total_webhooks"`
	ActiveWebhooks    int64   `json:"active_webhooks"`
	TotalDeliveries   int64   `json:"total_deliveries"`
	SuccessfulDeliveries int64 `json:"successful_deliveries"`
	FailedDeliveries  int64   `json:"failed_deliveries"`
	SuccessRate       float64 `json:"success_rate"`
	AverageResponseTime int64 `json:"average_response_time"`
	Last24Hours       struct {
		Deliveries int64   `json:"deliveries"`
		Successes  int64   `json:"successes"`
		Failures   int64   `json:"failures"`
		SuccessRate float64 `json:"success_rate"`
	} `json:"last_24_hours"`
}

// WebhookEventPayload represents the payload structure sent to webhooks
type WebhookEventPayload struct {
	ID        string       `json:"id"`
	Event     WebhookEvent `json:"event"`
	CreatedAt time.Time    `json:"created_at"`
	Data      interface{}  `json:"data"`
	Metadata  struct {
		TenantID  string `json:"tenant_id"`
		UserID    string `json:"user_id,omitempty"`
		Source    string `json:"source"`
		Version   string `json:"version"`
	} `json:"metadata"`
}

// PaginationRequest represents pagination parameters
type PaginationRequest struct {
	Page     int `query:"page" validate:"min=1"`
	PageSize int `query:"page_size" validate:"min=1,max=100"`
}

// DefaultPagination returns default pagination values
func DefaultPagination() PaginationRequest {
	return PaginationRequest{
		Page:     1,
		PageSize: 20,
	}
}

// ListWebhooksRequest represents the request parameters for listing webhooks
type ListWebhooksRequest struct {
	PaginationRequest
	Status    WebhookStatus `query:"status"`
	EventType WebhookEvent  `query:"event_type"`
	Search    string        `query:"search"`
}

// ListDeliveriesRequest represents the request parameters for listing deliveries
type ListDeliveriesRequest struct {
	PaginationRequest
	Status    DeliveryStatus `query:"status"`
	EventType WebhookEvent   `query:"event_type"`
	Since     *time.Time     `query:"since"`
	Until     *time.Time     `query:"until"`
}

// ErrorResponse represents an error response
type ErrorResponse struct {
	Error   string            `json:"error"`
	Message string            `json:"message"`
	Details map[string]string `json:"details,omitempty"`
}

// SuccessResponse represents a successful response
type SuccessResponse struct {
	Success bool   `json:"success"`
	Message string `json:"message"`
}