package unit

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/suite"

	"github.com/pyairtable/webhook-service/internal/config"
	"github.com/pyairtable/webhook-service/internal/models"
	"github.com/pyairtable/webhook-service/internal/services"
	pkglogger "github.com/pyairtable/webhook-service/pkg/logger"
)

// MockWebhookRepository is a mock implementation of WebhookRepositoryInterface
type MockWebhookRepository struct {
	mock.Mock
}

func (m *MockWebhookRepository) Create(ctx context.Context, webhook *models.Webhook) error {
	args := m.Called(ctx, webhook)
	return args.Error(0)
}

func (m *MockWebhookRepository) GetByID(ctx context.Context, id uint) (*models.Webhook, error) {
	args := m.Called(ctx, id)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}
	return args.Get(0).(*models.Webhook), args.Error(1)
}

func (m *MockWebhookRepository) GetByTenantID(ctx context.Context, tenantID string, req models.ListWebhooksRequest) ([]models.Webhook, int64, error) {
	args := m.Called(ctx, tenantID, req)
	return args.Get(0).([]models.Webhook), args.Get(1).(int64), args.Error(2)
}

func (m *MockWebhookRepository) Update(ctx context.Context, webhook *models.Webhook) error {
	args := m.Called(ctx, webhook)
	return args.Error(0)
}

func (m *MockWebhookRepository) Delete(ctx context.Context, id uint) error {
	args := m.Called(ctx, id)
	return args.Error(0)
}

func (m *MockWebhookRepository) GetActiveWebhooksByEvent(ctx context.Context, eventType models.WebhookEvent) ([]models.Webhook, error) {
	args := m.Called(ctx, eventType)
	return args.Get(0).([]models.Webhook), args.Error(1)
}

func (m *MockWebhookRepository) UpdateLastPing(ctx context.Context, id uint, pingTime time.Time) error {
	args := m.Called(ctx, id, pingTime)
	return args.Error(0)
}

func (m *MockWebhookRepository) UpdateDeliveryStats(ctx context.Context, id uint, success bool) error {
	args := m.Called(ctx, id, success)
	return args.Error(0)
}

func (m *MockWebhookRepository) UpdateLastError(ctx context.Context, id uint, errorMsg string) error {
	args := m.Called(ctx, id, errorMsg)
	return args.Error(0)
}

// MockRepositories wraps all mock repositories
type MockRepositories struct {
	WebhookRepo *MockWebhookRepository
}

// WebhookServiceTestSuite defines the test suite for webhook service
type WebhookServiceTestSuite struct {
	suite.Suite
	service services.WebhookServiceInterface
	repos   *MockRepositories
	config  *config.Config
	logger  pkglogger.Logger
}

// SetupTest sets up the test suite
func (suite *WebhookServiceTestSuite) SetupTest() {
	suite.repos = &MockRepositories{
		WebhookRepo: new(MockWebhookRepository),
	}
	
	suite.config = &config.Config{
		Webhook: config.WebhookConfig{
			MaxRetries:           3,
			DefaultTimeout:       30,
			DefaultRetryInterval: 60,
		},
	}
	
	suite.logger = pkglogger.New("debug")
	
	// Create a mock repositories struct that matches the expected interface
	mockRepos := &struct {
		WebhookRepo interface{}
	}{
		WebhookRepo: suite.repos.WebhookRepo,
	}
	
	suite.service = services.NewWebhookService(mockRepos, suite.config, suite.logger)
}

// TestCreateWebhook tests webhook creation
func (suite *WebhookServiceTestSuite) TestCreateWebhook() {
	ctx := context.Background()
	tenantID := "tenant-123"
	
	req := models.CreateWebhookRequest{
		Name:        "Test Webhook",
		URL:         "https://example.com/webhook",
		Events:      []string{"record.created", "record.updated"},
		Description: "Test webhook description",
		Timeout:     30,
		MaxRetries:  3,
	}
	
	// Mock the repository call
	suite.repos.WebhookRepo.On("Create", ctx, mock.AnythingOfType("*models.Webhook")).Return(nil).Run(func(args mock.Arguments) {
		webhook := args.Get(1).(*models.Webhook)
		webhook.ID = 1
		webhook.CreatedAt = time.Now()
		webhook.UpdatedAt = time.Now()
	})
	
	// Execute the test
	response, err := suite.service.CreateWebhook(ctx, tenantID, req)
	
	// Assertions
	suite.NoError(err)
	suite.NotNil(response)
	suite.Equal(req.Name, response.Name)
	suite.Equal(req.URL, response.URL)
	suite.Equal(req.Events, response.Events)
	suite.Equal(tenantID, response.TenantID)
	suite.Equal(models.WebhookStatusActive, response.Status)
	
	suite.repos.WebhookRepo.AssertExpectations(suite.T())
}

// TestCreateWebhookInvalidURL tests webhook creation with invalid URL
func (suite *WebhookServiceTestSuite) TestCreateWebhookInvalidURL() {
	ctx := context.Background()
	tenantID := "tenant-123"
	
	req := models.CreateWebhookRequest{
		Name:   "Test Webhook",
		URL:    "invalid-url",
		Events: []string{"record.created"},
	}
	
	// Execute the test
	response, err := suite.service.CreateWebhook(ctx, tenantID, req)
	
	// Assertions
	suite.Error(err)
	suite.Nil(response)
	suite.Contains(err.Error(), "invalid URL")
}

// TestGetWebhook tests webhook retrieval
func (suite *WebhookServiceTestSuite) TestGetWebhook() {
	ctx := context.Background()
	tenantID := "tenant-123"
	webhookID := uint(1)
	
	expectedWebhook := &models.Webhook{
		BaseModel: models.BaseModel{
			ID:        webhookID,
			CreatedAt: time.Now(),
			UpdatedAt: time.Now(),
		},
		TenantID:    tenantID,
		Name:        "Test Webhook",
		URL:         "https://example.com/webhook",
		Events:      models.StringSlice{"record.created"},
		Status:      models.WebhookStatusActive,
		Description: "Test webhook",
	}
	
	// Mock the repository call
	suite.repos.WebhookRepo.On("GetByID", ctx, webhookID).Return(expectedWebhook, nil)
	
	// Execute the test
	response, err := suite.service.GetWebhook(ctx, tenantID, webhookID)
	
	// Assertions
	suite.NoError(err)
	suite.NotNil(response)
	suite.Equal(expectedWebhook.ID, response.ID)
	suite.Equal(expectedWebhook.Name, response.Name)
	suite.Equal(expectedWebhook.URL, response.URL)
	suite.Equal(expectedWebhook.TenantID, response.TenantID)
	
	suite.repos.WebhookRepo.AssertExpectations(suite.T())
}

// TestGetWebhookWrongTenant tests webhook retrieval with wrong tenant
func (suite *WebhookServiceTestSuite) TestGetWebhookWrongTenant() {
	ctx := context.Background()
	tenantID := "tenant-123"
	wrongTenantID := "tenant-456"
	webhookID := uint(1)
	
	expectedWebhook := &models.Webhook{
		BaseModel: models.BaseModel{ID: webhookID},
		TenantID:  wrongTenantID, // Different tenant
		Name:      "Test Webhook",
	}
	
	// Mock the repository call
	suite.repos.WebhookRepo.On("GetByID", ctx, webhookID).Return(expectedWebhook, nil)
	
	// Execute the test
	response, err := suite.service.GetWebhook(ctx, tenantID, webhookID)
	
	// Assertions
	suite.Error(err)
	suite.Nil(response)
	suite.Contains(err.Error(), "webhook not found")
	
	suite.repos.WebhookRepo.AssertExpectations(suite.T())
}

// TestValidateWebhookFilters tests webhook filter validation
func (suite *WebhookServiceTestSuite) TestValidateWebhookFilters() {
	webhook := &models.Webhook{
		FilterRules: models.FilterRules{
			{Field: "table_id", Operator: "eq", Value: "tbl123"},
			{Field: "record.name", Operator: "contains", Value: "test"},
		},
	}
	
	// Test data that matches filters
	matchingData := map[string]interface{}{
		"table_id": "tbl123",
		"record": map[string]interface{}{
			"name": "test record",
		},
	}
	
	// Test data that doesn't match filters
	nonMatchingData := map[string]interface{}{
		"table_id": "tbl456",
		"record": map[string]interface{}{
			"name": "production record",
		},
	}
	
	// Execute tests
	matchResult := suite.service.ValidateWebhookFilters(webhook, matchingData)
	nonMatchResult := suite.service.ValidateWebhookFilters(webhook, nonMatchingData)
	
	// Assertions
	suite.True(matchResult, "Should match filters")
	suite.False(nonMatchResult, "Should not match filters")
}

// TestSignPayload tests payload signing
func (suite *WebhookServiceTestSuite) TestSignPayload() {
	payload := `{"event":"record.created","data":{"id":"rec123"}}`
	secret := "test-secret"
	
	signature := suite.service.SignPayload(payload, secret)
	
	// Verify signature format
	suite.True(len(signature) > 0)
	suite.True(signature[:7] == "sha256=")
	
	// Verify signature is consistent
	signature2 := suite.service.SignPayload(payload, secret)
	suite.Equal(signature, signature2)
	
	// Verify different payload produces different signature
	differentPayload := `{"event":"record.updated","data":{"id":"rec123"}}`
	differentSignature := suite.service.SignPayload(differentPayload, secret)
	suite.NotEqual(signature, differentSignature)
}

// TestGenerateWebhookPayload tests webhook payload generation
func (suite *WebhookServiceTestSuite) TestGenerateWebhookPayload() {
	eventType := models.WebhookEventRecordCreated
	data := map[string]interface{}{
		"id":   "rec123",
		"name": "Test Record",
	}
	metadata := map[string]interface{}{
		"tenant_id": "tenant-123",
		"user_id":   "user-456",
		"source":    "api",
		"version":   "1.0",
	}
	
	payload, err := suite.service.GenerateWebhookPayload(eventType, data, metadata)
	
	// Assertions
	suite.NoError(err)
	suite.NotNil(payload)
	suite.Equal(eventType, payload.Event)
	suite.Equal(data, payload.Data)
	suite.Equal("tenant-123", payload.Metadata.TenantID)
	suite.Equal("user-456", payload.Metadata.UserID)
	suite.Equal("api", payload.Metadata.Source)
	suite.Equal("1.0", payload.Metadata.Version)
	suite.NotEmpty(payload.ID)
}

// TestWebhookServiceTestSuite runs the test suite
func TestWebhookServiceTestSuite(t *testing.T) {
	suite.Run(t, new(WebhookServiceTestSuite))
}

// Individual test functions for running specific tests
func TestCreateWebhook(t *testing.T) {
	suite := new(WebhookServiceTestSuite)
	suite.SetupTest()
	suite.TestCreateWebhook()
}

func TestSignPayload(t *testing.T) {
	suite := new(WebhookServiceTestSuite)
	suite.SetupTest()
	suite.TestSignPayload()
}