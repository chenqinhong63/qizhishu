package router

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/handler"
	sessionhandler "github.com/Tencent/WeKnora/internal/handler/session"
	"github.com/Tencent/WeKnora/internal/middleware"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

// employeeOpenRoutes is the complete list of role-guarded routes a
// question-answer-only member may reach. Anything not listed here must answer
// 403 for the employee role; adding a route to this list is a deliberate
// decision about what employees can do.
var employeeOpenRoutes = []string{
	// Plain chat and the member's own conversations.
	"POST /api/v1/sessions",
	"DELETE /api/v1/sessions/batch",
	"GET /api/v1/sessions",
	"GET /api/v1/sessions/:id",
	"PUT /api/v1/sessions/:id",
	"DELETE /api/v1/sessions/:id",
	"POST /api/v1/sessions/:session_id/generate_title",
	"POST /api/v1/sessions/:session_id/stop",
	"POST /api/v1/sessions/:session_id/pin",
	"DELETE /api/v1/sessions/:id/pin",
	"GET /api/v1/sessions/continue-stream/:session_id",
	"POST /api/v1/knowledge-chat/:session_id",
	"POST /api/v1/agent-chat/:session_id",
	"GET /api/v1/messages/:session_id/load",
	// Proposing content for review. Approving, listing everyone's and
	// choosing the target knowledge base stay Admin+.
	"GET /api/v1/contributions/config",
	"POST /api/v1/contributions",
	"GET /api/v1/contributions/mine",
	"POST /api/v1/contributions/:id/withdraw",
	// Agents opened to employees.
	"GET /api/v1/employee/agents",
	// Self-service routes that carry no role guard by design: they only
	// touch the caller's own account (a new personal workspace, the list of
	// workspaces the caller belongs to) or finish an OAuth round trip whose
	// state token is validated by the handler.
	"POST /api/v1/tenants",
	"GET /api/v1/tenants",
	"GET /api/v1/mcp-oauth/callback",
}

// ownedMeetingService answers every meeting lookup with a meeting created by
// the test caller, so only the role floor of the ownership guard decides.
type ownedMeetingService struct{ interfaces.MeetingService }

func (ownedMeetingService) GetMeeting(context.Context, string) (*types.Meeting, error) {
	return &types.Meeting{CreatedBy: "u1"}, nil
}

// registerGuardedRoutesForTest registers every role-guarded surface with
// zero-value handlers. Handlers are never reached for a role that is turned
// away, which is exactly what this test checks.
func registerGuardedRoutesForTest(engine *gin.Engine) {
	enforce := true
	cfg := &config.Config{Tenant: &config.TenantConfig{EnableRBAC: &enforce}}
	g := newRBACGuards(cfg, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil)
	// Resource lookups report the caller as the creator, so only the role
	// floor of the ownership guards decides the outcome.
	owner := func(*gin.Context) (string, error) { return "u1", nil }
	g.kbCreator, g.agentCreator, g.kbCreatorFromKbIDParam = owner, owner, owner
	g.knowledgeKBCreator, g.chunkKBCreator, g.chunkKBCreatorFromID, g.wikiKBCreator = owner, owner, owner, owner
	v1 := engine.Group("/api/v1")

	RegisterTenantRoutes(v1, &handler.TenantHandler{}, &handler.TenantMemberHandler{},
		&handler.TenantInvitationHandler{}, &handler.AuditLogHandler{}, g)
	RegisterKnowledgeBaseRoutes(v1, &handler.KnowledgeBaseHandler{}, g)
	RegisterImageAttrRoutes(v1, &handler.KnowledgeBaseHandler{}, g)
	RegisterKnowledgeBaseActivityRoutes(v1, &handler.AuditLogHandler{}, g)
	RegisterKnowledgeTagRoutes(v1, &handler.TagHandler{}, g)
	RegisterKnowledgeRoutes(v1, &handler.KnowledgeHandler{}, g)
	RegisterGraphSearchRoutes(v1, &handler.GraphSearchHandler{}, g)
	RegisterFAQRoutes(v1, &handler.FAQHandler{}, g)
	RegisterChunkRoutes(v1, &handler.ChunkHandler{}, g)
	RegisterSessionRoutes(v1, &sessionhandler.Handler{}, &handler.MessageSuggestionHandler{}, g)
	RegisterChatRoutes(v1, &sessionhandler.Handler{}, g)
	RegisterMessageRoutes(v1, &handler.MessageHandler{}, g)
	RegisterModelRoutes(v1, &handler.ModelHandler{}, &handler.ModelCredentialsHandler{}, g)
	RegisterSandboxConfigRoutes(v1, &handler.SandboxConfigHandler{}, &handler.SandboxSkillHandler{}, g)
	RegisterEvaluationRoutes(v1, &handler.EvaluationHandler{}, g)
	RegisterInitializationRoutes(v1, &handler.InitializationHandler{}, g)
	RegisterSystemRoutes(v1, &handler.SystemHandler{}, g)
	RegisterSystemAdminRoutes(v1, &handler.SystemHandler{}, &handler.AuditLogHandler{}, g)
	RegisterMCPServiceRoutes(v1, &handler.MCPServiceHandler{}, &handler.MCPCredentialsHandler{},
		&handler.MCPOAuthHandler{}, g)
	RegisterWebSearchRoutes(v1, &handler.WebSearchHandler{}, g)
	RegisterWebSearchProviderRoutes(v1, &handler.WebSearchProviderHandler{},
		&handler.WebSearchProviderCredentialsHandler{}, g)
	RegisterVectorStoreRoutes(v1, &handler.VectorStoreHandler{}, g)
	RegisterStorageBackendRoutes(v1, &handler.StorageBackendHandler{}, g)
	RegisterCustomAgentRoutes(v1, &handler.CustomAgentHandler{}, g)
	RegisterUserFavoriteRoutes(v1, &handler.UserResourceFavoriteHandler{}, g)
	RegisterSkillRoutes(v1, &handler.SkillHandler{}, g)
	RegisterOrganizationRoutes(v1, &handler.OrganizationHandler{}, g)
	RegisterIMChannelRoutes(v1, &handler.IMHandler{}, g)
	RegisterEmbedChannelRoutes(v1, &handler.EmbedChannelHandler{}, g)
	RegisterMCPEndpointRoutes(v1, &handler.MCPEndpointHandler{}, g)
	RegisterDataSourceRoutes(v1, &handler.DataSourceHandler{}, &handler.DataSourceCredentialsHandler{}, g)
	RegisterWeKnoraCloudRoutes(v1, &handler.WeKnoraCloudHandler{}, g)
	RegisterWikiPageRoutes(v1, &handler.WikiPageHandler{}, g)
	RegisterMemoryRoutes(v1, &handler.MemoryHandler{}, g)
	RegisterAutomationRoutes(v1, &handler.AutomationHandler{}, g)
	RegisterContributionRoutes(v1, &handler.ContributionHandler{}, g)
	RegisterOverviewRoutes(v1, &handler.OverviewHandler{}, g)
	RegisterOperatingRoutes(v1, &handler.OperatingHandler{}, g)
	RegisterMeetingRoutes(v1, handler.NewMeetingHandler(ownedMeetingService{}, nil, nil, nil), &handler.OperatingHandler{}, g)
	RegisterChunkerDebugRoutes(v1, g)
}

// routeURL turns a route template into a concrete request path.
func routeURL(template string) string {
	template = strings.Replace(template, "/api/v1/tenants/:id", "/api/v1/tenants/1", 1)
	parts := strings.Split(template, "/")
	for i, p := range parts {
		if strings.HasPrefix(p, ":") || strings.HasPrefix(p, "*") {
			parts[i] = "x"
		}
	}
	return strings.Join(parts, "/")
}

// openRoutesFor returns the route templates that let the role past the role
// guards (any answer other than the role guard's own 403).
func openRoutesFor(t *testing.T, role types.TenantRole) []string {
	t.Helper()
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	engine.Use(
		gin.CustomRecoveryWithWriter(io.Discard, func(c *gin.Context, _ any) { c.AbortWithStatus(http.StatusInternalServerError) }),
		middleware.ErrorHandler(),
		func(c *gin.Context) {
			ctx := types.WithCaller(c.Request.Context(), types.Caller{TenantID: 1, UserID: "u1", Role: role})
			ctx = context.WithValue(ctx, types.TenantIDContextKey, uint64(1))
			c.Request = c.Request.WithContext(ctx)
			c.Next()
		},
	)
	registerGuardedRoutesForTest(engine)

	var open []string
	for _, route := range engine.Routes() {
		rec := httptest.NewRecorder()
		engine.ServeHTTP(rec, httptest.NewRequest(route.Method, routeURL(route.Path), strings.NewReader("{}")))
		if rec.Code == http.StatusForbidden {
			continue
		}
		open = append(open, route.Method+" "+route.Path)
	}
	sort.Strings(open)
	return open
}

func TestEmployeeRoleReachesOnlyChatSurfaces(t *testing.T) {
	want := append([]string(nil), employeeOpenRoutes...)
	sort.Strings(want)
	require.Equal(t, want, openRoutesFor(t, types.TenantRoleEmployee),
		"the employee role must reach exactly the routes listed in employeeOpenRoutes")
}

// Viewer and above keep everything they could reach before the employee role
// existed: the chat routes opened to employees must stay open to them.
func TestViewerStillReachesEveryEmployeeRoute(t *testing.T) {
	open := map[string]bool{}
	for _, r := range openRoutesFor(t, types.TenantRoleViewer) {
		open[r] = true
	}
	for _, r := range employeeOpenRoutes {
		require.True(t, open[r], "viewer lost access to %s", r)
	}
}
