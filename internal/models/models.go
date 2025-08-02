package models

import (
	"database/sql/driver"
	"encoding/json"
	"errors"
	"time"

	"gorm.io/gorm"
)

// BaseModel contains common fields for all models
type BaseModel struct {
	ID        uint           `gorm:"primarykey" json:"id"`
	CreatedAt time.Time      `json:"created_at"`
	UpdatedAt time.Time      `json:"updated_at"`
	DeletedAt gorm.DeletedAt `gorm:"index" json:"deleted_at,omitempty"`
}

// WebhookStatus represents the status of a webhook
type WebhookStatus string

const (
	WebhookStatusActive   WebhookStatus = "active"
	WebhookStatusInactive WebhookStatus = "inactive"
	WebhookStatusDisabled WebhookStatus = "disabled"
)

// WebhookEvent represents the types of events a webhook can subscribe to
type WebhookEvent string

const (
	WebhookEventRecordCreated  WebhookEvent = "record.created"
	WebhookEventRecordUpdated  WebhookEvent = "record.updated"
	WebhookEventRecordDeleted  WebhookEvent = "record.deleted"
	WebhookEventTableCreated   WebhookEvent = "table.created"
	WebhookEventTableUpdated   WebhookEvent = "table.updated"
	WebhookEventTableDeleted   WebhookEvent = "table.deleted"
	WebhookEventBaseCreated    WebhookEvent = "base.created"
	WebhookEventBaseUpdated    WebhookEvent = "base.updated"
	WebhookEventBaseDeleted    WebhookEvent = "base.deleted"
)

// DeliveryStatus represents the status of a webhook delivery
type DeliveryStatus string

const (
	DeliveryStatusPending   DeliveryStatus = "pending"
	DeliveryStatusDelivered DeliveryStatus = "delivered"
	DeliveryStatusFailed    DeliveryStatus = "failed"
	DeliveryStatusRetrying  DeliveryStatus = "retrying"
	DeliveryStatusAbandoned DeliveryStatus = "abandoned"
)

// StringSlice is a custom type for handling string slices in database
type StringSlice []string

func (s StringSlice) Value() (driver.Value, error) {
	return json.Marshal(s)
}

func (s *StringSlice) Scan(value interface{}) error {
	if value == nil {
		*s = StringSlice{}
		return nil
	}

	switch v := value.(type) {
	case []byte:
		return json.Unmarshal(v, s)
	case string:
		return json.Unmarshal([]byte(v), s)
	default:
		return errors.New("cannot scan value into StringSlice")
	}
}

// FilterRule represents a filter rule for webhook events
type FilterRule struct {
	Field    string      `json:"field"`
	Operator string      `json:"operator"` // eq, ne, in, not_in, contains, etc.
	Value    interface{} `json:"value"`
}

// FilterRules is a slice of filter rules
type FilterRules []FilterRule

func (f FilterRules) Value() (driver.Value, error) {
	return json.Marshal(f)
}

func (f *FilterRules) Scan(value interface{}) error {
	if value == nil {
		*f = FilterRules{}
		return nil
	}

	switch v := value.(type) {
	case []byte:
		return json.Unmarshal(v, f)
	case string:
		return json.Unmarshal([]byte(v), f)
	default:
		return errors.New("cannot scan value into FilterRules")
	}
}

// Webhook represents a webhook configuration
type Webhook struct {
	BaseModel
	TenantID      string        `gorm:"size:255;not null;index" json:"tenant_id"`
	Name          string        `gorm:"size:255;not null" json:"name"`
	URL           string        `gorm:"size:2048;not null" json:"url"`
	Secret        string        `gorm:"size:255" json:"-"` // Don't expose in JSON
	Events        StringSlice   `gorm:"type:json" json:"events"`
	Status        WebhookStatus `gorm:"size:50;default:'active'" json:"status"`
	Description   string        `gorm:"type:text" json:"description"`
	Headers       string        `gorm:"type:json" json:"headers"` // JSON string of custom headers
	Timeout       int           `gorm:"default:30" json:"timeout"` // Timeout in seconds
	MaxRetries    int           `gorm:"default:3" json:"max_retries"`
	RetryInterval int           `gorm:"default:60" json:"retry_interval"` // Retry interval in seconds
	FilterRules   FilterRules   `gorm:"type:json" json:"filter_rules"`
	LastPingAt    *time.Time    `json:"last_ping_at"`
	LastErrorAt   *time.Time    `json:"last_error_at"`
	LastError     string        `gorm:"type:text" json:"last_error"`
	DeliveryCount int64         `gorm:"default:0" json:"delivery_count"`
	FailureCount  int64         `gorm:"default:0" json:"failure_count"`
}

// TableName sets the table name for Webhook
func (Webhook) TableName() string {
	return "webhooks"
}

// WebhookDelivery represents a webhook delivery attempt
type WebhookDelivery struct {
	BaseModel
	WebhookID       uint           `gorm:"not null;index" json:"webhook_id"`
	Webhook         Webhook        `gorm:"foreignKey:WebhookID" json:"webhook,omitempty"`
	EventID         string         `gorm:"size:255;not null;index" json:"event_id"`
	EventType       WebhookEvent   `gorm:"size:100;not null" json:"event_type"`
	Payload         string         `gorm:"type:text;not null" json:"payload"`
	Status          DeliveryStatus `gorm:"size:50;default:'pending'" json:"status"`
	HTTPStatusCode  int            `json:"http_status_code"`
	ResponseHeaders string         `gorm:"type:json" json:"response_headers"`
	ResponseBody    string         `gorm:"type:text" json:"response_body"`
	ErrorMessage    string         `gorm:"type:text" json:"error_message"`
	AttemptCount    int            `gorm:"default:0" json:"attempt_count"`
	NextRetryAt     *time.Time     `json:"next_retry_at"`
	DeliveredAt     *time.Time     `json:"delivered_at"`
	Duration        int64          `json:"duration"` // Duration in milliseconds
}

// TableName sets the table name for WebhookDelivery
func (WebhookDelivery) TableName() string {
	return "webhook_deliveries"
}

// WebhookLog represents audit logs for webhook operations
type WebhookLog struct {
	BaseModel
	WebhookID   uint   `gorm:"not null;index" json:"webhook_id"`
	Action      string `gorm:"size:100;not null" json:"action"` // created, updated, deleted, tested, etc.
	Description string `gorm:"type:text" json:"description"`
	UserID      string `gorm:"size:255" json:"user_id"`
	IPAddress   string `gorm:"size:45" json:"ip_address"`
	UserAgent   string `gorm:"type:text" json:"user_agent"`
	Metadata    string `gorm:"type:json" json:"metadata"`
}

// TableName sets the table name for WebhookLog
func (WebhookLog) TableName() string {
	return "webhook_logs"
}

// WebhookEndpointHealth represents health status of webhook endpoints
type WebhookEndpointHealth struct {
	BaseModel
	WebhookID            uint      `gorm:"not null;uniqueIndex" json:"webhook_id"`
	Webhook              Webhook   `gorm:"foreignKey:WebhookID" json:"webhook,omitempty"`
	IsHealthy            bool      `gorm:"default:true" json:"is_healthy"`
	LastHealthCheckAt    time.Time `json:"last_health_check_at"`
	ConsecutiveFailures  int       `gorm:"default:0" json:"consecutive_failures"`
	CircuitBreakerState  string    `gorm:"size:50;default:'closed'" json:"circuit_breaker_state"` // closed, open, half-open
	LastSuccessAt        *time.Time `json:"last_success_at"`
	LastFailureAt        *time.Time `json:"last_failure_at"`
	AverageResponseTime  int64     `json:"average_response_time"` // in milliseconds
	SuccessRate          float64   `json:"success_rate"`
}

// TableName sets the table name for WebhookEndpointHealth
func (WebhookEndpointHealth) TableName() string {
	return "webhook_endpoint_health"
}

// WebhookRateLimit represents rate limiting configuration per webhook
type WebhookRateLimit struct {
	BaseModel
	WebhookID        uint      `gorm:"not null;uniqueIndex" json:"webhook_id"`
	RequestsPerHour  int       `gorm:"default:1000" json:"requests_per_hour"`
	RequestsPerDay   int       `gorm:"default:10000" json:"requests_per_day"`
	CurrentHourCount int       `gorm:"default:0" json:"current_hour_count"`
	CurrentDayCount  int       `gorm:"default:0" json:"current_day_count"`
	LastResetAt      time.Time `json:"last_reset_at"`
	IsBlocked        bool      `gorm:"default:false" json:"is_blocked"`
	BlockedUntil     *time.Time `json:"blocked_until"`
}

// TableName sets the table name for WebhookRateLimit
func (WebhookRateLimit) TableName() string {
	return "webhook_rate_limits"
}