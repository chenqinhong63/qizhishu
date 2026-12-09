package router

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

// Regression: the follow-up group used /api/v1/customers/:customerId
// while the customer group used /api/v1/customers/:id. Gin forbids two
// different wildcard names at the same tree position, so NewRouter
// panicked at startup and the new backend never came up (D2,
// 2026-12-10). Both groups now share :id and the follow-up's own id is
// :followUpId. Building the full router with all four enterprise
// handlers must not panic, and every enterprise path must resolve.
func TestNewRouterEnterpriseRoutesNoConflict(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := NewRouter(RouterParams{
		Config:            &config.Config{Tenant: &config.TenantConfig{}},
		SystemHandler:     &handler.SystemHandler{},
		CustomerHandler:   handler.NewCustomerHandler(nil),
		ContractHandler:   handler.NewContractHandler(nil),
		OnboardingHandler: handler.NewOnboardingHandler(nil),
		FollowUpHandler:   handler.NewFollowUpHandler(nil),
	})
	require.NotNil(t, r)
	for _, path := range []string{
		"/api/v1/customers/c1",
		"/api/v1/customers/c1/follow-ups",
		"/api/v1/customers/c1/follow-ups/f1",
		"/api/v1/contracts/k1",
		"/api/v1/employee-onboarding/o1",
	} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		// An unauthenticated request is rejected by the auth middleware
		// (401), never 404: a 404 would mean the route did not register.
		require.NotEqual(t, http.StatusNotFound, w.Code, "route %s should be registered", path)
	}
}
