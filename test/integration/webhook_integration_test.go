package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gofiber/fiber/v3"
	"github.com/stretchr/testify/suite"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"github.com/pyairtable/webhook-service/internal/config"
	"github.com/pyairtable/webhook-service/internal/handlers"
	"github.com/pyairtable/webhook-service/internal/models"
	"github.com/pyairtable/webhook-service/internal/repositories"
	"github.com/pyairtable/webhook-service/internal/services"
	pkglogger "github.com/pyairtable/webhook-service/pkg/logger"
)

// WebhookIntegrationTestSuite defines the integration test suite
type WebhookIntegrationTestSuite struct {
	suite.Suite
	app     *fiber.App
	db      *gorm.DB
	repos   *repositories.Repositories
	services *services.Services
	handlers *handlers.Handlers
	logger  pkglogger.Logger
}

// SetupSuite sets up the test suite
func (suite *WebhookIntegrationTestSuite) SetupSuite() {
	// Setup in-memory SQLite database
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	suite.Require().NoError(err)
	
	// Run migrations
	err = db.AutoMigrate(
		&models.Webhook{},
		&models.WebhookDelivery{},
		&models.WebhookLog{},
		&models.WebhookEndpointHealth{},
		&models.WebhookRateLimit{},
	)
	suite.Require().NoError(err)
	
	suite.db = db
	suite.logger = pkglogger.New("debug")
	
	// Initialize repositories
	suite.repos = repositories.New(db, nil) // No Redis for integration tests
	
	// Initialize config
	cfg := &config.Config{
		Webhook: config.WebhookConfig{
			MaxRetries:           3,
			DefaultTimeout:       30,
			DefaultRetryInterval: 60,
		},
		JWT: config.JWTConfig{
			Secret: "test-secret",
		},
	}
	
	// Initialize services
	suite.services = services.New(suite.repos, cfg, suite.logger)
	
	// Initialize handlers
	suite.handlers = handlers.New(suite.services, suite.logger)
	
	// Setup Fiber app
	suite.app = fiber.New()
	suite.setupRoutes()
}

// setupRoutes sets up the test routes
func (suite *WebhookIntegrationTestSuite) setupRoutes() {
	api := suite.app.Group("/api/v1")
	
	// Add tenant middleware for testing
	api.Use(func(c fiber.Ctx) error {
		c.Locals("tenantID", "test-tenant")
		return c.Next()
	})
	
	webhooks := api.Group("/webhooks")
	webhooks.Post("/", suite.handlers.WebhookHandlers.CreateWebhook)
	webhooks.Get("/", suite.handlers.WebhookHandlers.ListWebhooks)
	webhooks.Get("/:id", suite.handlers.WebhookHandlers.GetWebhook)
	webhooks.Put("/:id", suite.handlers.WebhookHandlers.UpdateWebhook)
	webhooks.Delete("/:id", suite.handlers.WebhookHandlers.DeleteWebhook)
	webhooks.Post("/:id/test", suite.handlers.WebhookHandlers.TestWebhook)
}

// TearDownSuite cleans up after tests
func (suite *WebhookIntegrationTestSuite) TearDownSuite() {
	sqlDB, _ := suite.db.DB()
	sqlDB.Close()
}

// TestCreateWebhook tests webhook creation via HTTP
func (suite *WebhookIntegrationTestSuite) TestCreateWebhook() {
	payload := models.CreateWebhookRequest{
		Name:        "Integration Test Webhook",
		URL:         "https://example.com/webhook",
		Events:      []string{"record.created", "record.updated"},
		Description: "Test webhook for integration testing",
		Timeout:     30,
		MaxRetries:  3,
	}
	
	payloadBytes, err := json.Marshal(payload)
	suite.Require().NoError(err)
	
	req := httptest.NewRequest("POST", "/api/v1/webhooks", bytes.NewReader(payloadBytes))
	req.Header.Set("Content-Type", "application/json")
	
	resp, err := suite.app.Test(req)
	suite.Require().NoError(err)
	defer resp.Body.Close()
	
	// Assertions
	suite.Equal(http.StatusCreated, resp.StatusCode)
	
	var response models.WebhookResponse
	err = json.NewDecoder(resp.Body).Decode(&response)
	suite.Require().NoError(err)
	
	suite.Equal(payload.Name, response.Name)
	suite.Equal(payload.URL, response.URL)
	suite.Equal(payload.Events, response.Events)
	suite.Equal("test-tenant", response.TenantID)
	suite.Equal(models.WebhookStatusActive, response.Status)
}

// TestListWebhooks tests webhook listing via HTTP
func (suite *WebhookIntegrationTestSuite) TestListWebhooks() {
	// First create a webhook
	webhook := &models.Webhook{
		TenantID:    "test-tenant",
		Name:        "Test List Webhook",
		URL:         "https://example.com/list-webhook",
		Events:      models.StringSlice{"record.created"},
		Status:      models.WebhookStatusActive,
		Description: "Test webhook for listing",
	}
	
	err := suite.repos.WebhookRepo.Create(context.Background(), webhook)
	suite.Require().NoError(err)
	
	// Test listing
	req := httptest.NewRequest("GET", "/api/v1/webhooks", nil)
	resp, err := suite.app.Test(req)
	suite.Require().NoError(err)
	defer resp.Body.Close()
	
	// Assertions
	suite.Equal(http.StatusOK, resp.StatusCode)
	
	var response models.WebhookListResponse
	err = json.NewDecoder(resp.Body).Decode(&response)
	suite.Require().NoError(err)
	
	suite.GreaterOrEqual(len(response.Webhooks), 1)
	suite.GreaterOrEqual(response.Total, int64(1))
}

// TestGetWebhook tests webhook retrieval via HTTP
func (suite *WebhookIntegrationTestSuite) TestGetWebhook() {
	// First create a webhook
	webhook := &models.Webhook{
		TenantID:    "test-tenant",
		Name:        "Test Get Webhook",
		URL:         "https://example.com/get-webhook",
		Events:      models.StringSlice{"record.updated"},
		Status:      models.WebhookStatusActive,
		Description: "Test webhook for getting",
	}
	
	err := suite.repos.WebhookRepo.Create(context.Background(), webhook)
	suite.Require().NoError(err)
	
	// Test getting
	req := httptest.NewRequest("GET", "/api/v1/webhooks/"+fmt.Sprintf("%d", webhook.ID), nil)
	resp, err := suite.app.Test(req)
	suite.Require().NoError(err)
	defer resp.Body.Close()
	
	// Assertions
	suite.Equal(http.StatusOK, resp.StatusCode)
	
	var response models.WebhookResponse
	err = json.NewDecoder(resp.Body).Decode(&response)
	suite.Require().NoError(err)
	
	suite.Equal(webhook.ID, response.ID)
	suite.Equal(webhook.Name, response.Name)
	suite.Equal(webhook.URL, response.URL)
	suite.Equal(webhook.TenantID, response.TenantID)
}

// TestUpdateWebhook tests webhook update via HTTP
func (suite *WebhookIntegrationTestSuite) TestUpdateWebhook() {
	// First create a webhook
	webhook := &models.Webhook{
		TenantID:    "test-tenant",
		Name:        "Test Update Webhook",
		URL:         "https://example.com/update-webhook",
		Events:      models.StringSlice{"record.deleted"},
		Status:      models.WebhookStatusActive,
		Description: "Test webhook for updating",
	}
	
	err := suite.repos.WebhookRepo.Create(context.Background(), webhook)
	suite.Require().NoError(err)
	
	// Update the webhook
	newName := "Updated Webhook Name"
	updatePayload := models.UpdateWebhookRequest{
		Name: &newName,
	}
	
	payloadBytes, err := json.Marshal(updatePayload)
	suite.Require().NoError(err)
	
	req := httptest.NewRequest("PUT", "/api/v1/webhooks/"+fmt.Sprintf("%d", webhook.ID), bytes.NewReader(payloadBytes))
	req.Header.Set("Content-Type", "application/json")
	
	resp, err := suite.app.Test(req)
	suite.Require().NoError(err)
	defer resp.Body.Close()
	
	// Assertions
	suite.Equal(http.StatusOK, resp.StatusCode)
	
	var response models.WebhookResponse
	err = json.NewDecoder(resp.Body).Decode(&response)
	suite.Require().NoError(err)
	
	suite.Equal(webhook.ID, response.ID)
	suite.Equal(newName, response.Name)
	suite.Equal(webhook.URL, response.URL) // Should remain unchanged
}

// TestDeleteWebhook tests webhook deletion via HTTP
func (suite *WebhookIntegrationTestSuite) TestDeleteWebhook() {
	// First create a webhook
	webhook := &models.Webhook{
		TenantID:    "test-tenant",
		Name:        "Test Delete Webhook",
		URL:         "https://example.com/delete-webhook",
		Events:      models.StringSlice{"base.created"},
		Status:      models.WebhookStatusActive,
		Description: "Test webhook for deleting",
	}
	
	err := suite.repos.WebhookRepo.Create(context.Background(), webhook)
	suite.Require().NoError(err)
	
	// Delete the webhook
	req := httptest.NewRequest("DELETE", "/api/v1/webhooks/"+fmt.Sprintf("%d", webhook.ID), nil)
	resp, err := suite.app.Test(req)
	suite.Require().NoError(err)
	defer resp.Body.Close()
	
	// Assertions
	suite.Equal(http.StatusOK, resp.StatusCode)
	
	var response models.SuccessResponse
	err = json.NewDecoder(resp.Body).Decode(&response)
	suite.Require().NoError(err)
	
	suite.True(response.Success)
	
	// Verify webhook is deleted (soft delete)
	deletedWebhook, err := suite.repos.WebhookRepo.GetByID(context.Background(), webhook.ID)
	suite.Error(err) // Should return error for soft-deleted record
	suite.Nil(deletedWebhook)
}

// TestWebhookValidation tests webhook validation
func (suite *WebhookIntegrationTestSuite) TestWebhookValidation() {
	// Test with invalid URL
	payload := models.CreateWebhookRequest{
		Name:   "Invalid Webhook",
		URL:    "not-a-valid-url",
		Events: []string{"record.created"},
	}
	
	payloadBytes, err := json.Marshal(payload)
	suite.Require().NoError(err)
	
	req := httptest.NewRequest("POST", "/api/v1/webhooks", bytes.NewReader(payloadBytes))
	req.Header.Set("Content-Type", "application/json")
	
	resp, err := suite.app.Test(req)
	suite.Require().NoError(err)
	defer resp.Body.Close()
	
	// Should return bad request
	suite.Equal(http.StatusBadRequest, resp.StatusCode)
}

// TestWebhookIntegrationTestSuite runs the integration test suite
func TestWebhookIntegrationTestSuite(t *testing.T) {
	suite.Run(t, new(WebhookIntegrationTestSuite))
}

// Individual test functions
func TestCreateWebhookIntegration(t *testing.T) {
	suite := new(WebhookIntegrationTestSuite)
	suite.SetupSuite()
	defer suite.TearDownSuite()
	suite.TestCreateWebhook()
}