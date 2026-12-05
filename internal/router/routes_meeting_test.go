package router

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/Tencent/WeKnora/internal/middleware"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// mrService is the smallest MeetingService that lets every route run to its
// end: the meeting "m1" exists and was created by "alice", "missing" does not.
type mrService struct{ interfaces.MeetingService }

func mrFind(id string) error {
	if id == "missing" {
		return types.ErrMeetingNotFound
	}
	return nil
}

func (mrService) CreateMeeting(context.Context, *types.CreateMeetingRequest) (*types.Meeting, error) {
	return &types.Meeting{ID: "m1"}, nil
}

func (mrService) ListMeetings(context.Context, *types.MeetingListFilter) (*types.MeetingListResult, error) {
	return &types.MeetingListResult{}, nil
}

func (mrService) GetMeeting(_ context.Context, id string) (*types.Meeting, error) {
	if err := mrFind(id); err != nil {
		return nil, err
	}
	return &types.Meeting{ID: id, CreatedBy: "alice"}, nil
}

func (mrService) UpdateMeeting(_ context.Context, id string, _ *types.UpdateMeetingRequest) (*types.Meeting, error) {
	return &types.Meeting{ID: id}, mrFind(id)
}

func (mrService) DeleteMeeting(_ context.Context, id string) error { return mrFind(id) }

func (mrService) GenerateMeeting(_ context.Context, id string, _ *types.GenerateMeetingRequest) (*types.GenerateMeetingResult, error) {
	return &types.GenerateMeetingResult{MeetingID: id}, mrFind(id)
}

func (mrService) CreateActionItem(context.Context, string, *types.MeetingActionItemPatch) (*types.MeetingActionItem, error) {
	return &types.MeetingActionItem{ID: "a1"}, nil
}

func (mrService) UpdateActionItem(_ context.Context, _, item string, _ *types.MeetingActionItemPatch) (*types.MeetingActionItem, error) {
	return &types.MeetingActionItem{ID: item}, nil
}

func (mrService) DeleteActionItem(context.Context, string, string) error { return nil }

func (mrService) CreateRisk(context.Context, string, *types.MeetingRiskPatch) (*types.MeetingRisk, error) {
	return &types.MeetingRisk{ID: "r1"}, nil
}

func (mrService) UpdateRisk(_ context.Context, _, risk string, _ *types.MeetingRiskPatch) (*types.MeetingRisk, error) {
	return &types.MeetingRisk{ID: risk}, nil
}

func (mrService) DeleteRisk(context.Context, string, string) error { return nil }

func (mrService) ConfirmMeeting(_ context.Context, id string, _ *types.ConfirmMeetingRequest) (*types.ConfirmMeetingResult, error) {
	return &types.ConfirmMeetingResult{Meeting: &types.Meeting{ID: id}}, nil
}

func (mrService) UnconfirmMeeting(_ context.Context, id string) (*types.Meeting, error) {
	return &types.Meeting{ID: id}, nil
}

// mrKBs knows no knowledge base: an archive that clears RBAC ends in a 404.
type mrKBs struct {
	interfaces.KnowledgeBaseService
}

func (mrKBs) GetKnowledgeBaseByID(context.Context, string) (*types.KnowledgeBase, error) {
	return nil, repository.ErrKnowledgeBaseNotFound
}

type mrRoute struct {
	method, path, body string
	mutates            bool // gated by "creator or admin"
	needsContributor   bool // POST /meetings: role floor only
}

var mrRoutes = []mrRoute{
	{method: http.MethodPost, path: "/api/v1/meetings", body: `{"title":"t","raw_transcript":"x"}`, needsContributor: true},
	{method: http.MethodGet, path: "/api/v1/meetings"},
	{method: http.MethodGet, path: "/api/v1/meetings/m1"},
	{method: http.MethodPut, path: "/api/v1/meetings/m1", body: `{"title":"t"}`, mutates: true},
	{method: http.MethodDelete, path: "/api/v1/meetings/m1", mutates: true},
	{method: http.MethodPost, path: "/api/v1/meetings/m1/generate", mutates: true},
	{method: http.MethodPost, path: "/api/v1/meetings/m1/confirm", mutates: true},
	{method: http.MethodPost, path: "/api/v1/meetings/m1/unconfirm", mutates: true},
	{method: http.MethodPost, path: "/api/v1/meetings/m1/archive", body: `{"knowledge_base_id":"kb"}`, mutates: true},
	{method: http.MethodPost, path: "/api/v1/meetings/m1/action-items", body: `{"title":"a"}`, mutates: true},
	{method: http.MethodPut, path: "/api/v1/meetings/m1/action-items/a1", body: `{"title":"a"}`, mutates: true},
	{method: http.MethodDelete, path: "/api/v1/meetings/m1/action-items/a1", mutates: true},
	{method: http.MethodPost, path: "/api/v1/meetings/m1/risks", body: `{"title":"r"}`, mutates: true},
	{method: http.MethodPut, path: "/api/v1/meetings/m1/risks/r1", body: `{"title":"r"}`, mutates: true},
	{method: http.MethodDelete, path: "/api/v1/meetings/m1/risks/r1", mutates: true},
}

func mrEngine(role types.TenantRole, userID string, apiKey *types.TenantAPIKeyScope) *gin.Engine {
	gin.SetMode(gin.TestMode)
	enabled := true
	cfg := &config.Config{Tenant: &config.TenantConfig{EnableRBAC: &enabled}}
	g := &rbacGuards{cfg: cfg}

	r := gin.New()
	r.Use(middleware.ErrorHandler(), func(c *gin.Context) {
		ctx := context.WithValue(c.Request.Context(), types.TenantIDContextKey, uint64(1))
		ctx = context.WithValue(ctx, types.TenantRoleContextKey, role)
		ctx = context.WithValue(ctx, types.UserIDContextKey, userID)
		if apiKey != nil {
			ctx = types.WithTenantAPIKeyScope(ctx, *apiKey)
		}
		c.Request = c.Request.WithContext(ctx)
		c.Next()
	})
	v1 := r.Group("/api/v1")
	v1.Use(g.ensureAPIKeyAuthorizer().Middleware())
	RegisterMeetingRoutes(v1, handler.NewMeetingHandler(mrService{}, mrKBs{}, nil, nil), nil, g)
	g.assertAPIKeyPoliciesMatchRoutes(r)
	return r
}

func mrCall(r *gin.Engine, rt mrRoute) int {
	var req *http.Request
	if rt.body == "" {
		req = httptest.NewRequest(rt.method, rt.path, nil)
	} else {
		req = httptest.NewRequest(rt.method, rt.path, strings.NewReader(rt.body))
		req.Header.Set("Content-Type", "application/json")
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w.Code
}

// reached reports whether the request cleared the guards. The only route that
// cannot succeed end to end is archive (the fake KB service knows no KB): it
// answers 404 once it passes RBAC.
func mrReached(rt mrRoute, code int) bool {
	if strings.HasSuffix(rt.path, "/archive") {
		return code == http.StatusNotFound
	}
	return code < 400
}

func TestMeetingRoutes_RoleMatrix(t *testing.T) {
	cases := []struct {
		name    string
		role    types.TenantRole
		user    string
		read    bool // list + detail
		create  bool
		mutates bool // mutations on m1 (created by alice)
	}{
		{"viewer who created it", types.TenantRoleViewer, "alice", true, false, false},
		{"viewer", types.TenantRoleViewer, "bob", true, false, false},
		{"contributor, not the creator", types.TenantRoleContributor, "bob", true, true, false},
		{"contributor, the creator", types.TenantRoleContributor, "alice", true, true, true},
		{"admin, not the creator", types.TenantRoleAdmin, "bob", true, true, true},
		{"owner, not the creator", types.TenantRoleOwner, "bob", true, true, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := mrEngine(tc.role, tc.user, nil)
			for _, rt := range mrRoutes {
				want := tc.read
				switch {
				case rt.mutates:
					want = tc.mutates
				case rt.needsContributor:
					want = tc.create
				}
				code := mrCall(r, rt)
				require.Equal(t, want, mrReached(rt, code), "%s %s -> %d", rt.method, rt.path, code)
				if !want {
					require.Equal(t, http.StatusForbidden, code, "%s %s", rt.method, rt.path)
				}
			}
		})
	}
}

func TestMeetingRoutes_MissingMeetingIs404ForAnyAllowedRole(t *testing.T) {
	// The lookup lets "not found" through so a member never learns whether a
	// meeting exists in another tenant by the difference between 403 and 404.
	for _, role := range []types.TenantRole{types.TenantRoleContributor, types.TenantRoleAdmin} {
		r := mrEngine(role, "alice", nil)
		for _, rt := range []mrRoute{
			{method: http.MethodPut, path: "/api/v1/meetings/missing", body: `{"title":"t"}`},
			{method: http.MethodDelete, path: "/api/v1/meetings/missing"},
			{method: http.MethodPost, path: "/api/v1/meetings/missing/generate"},
			{method: http.MethodGet, path: "/api/v1/meetings/missing"},
		} {
			require.Equal(t, http.StatusNotFound, mrCall(r, rt), "%s %s as %s", rt.method, rt.path, role)
		}
	}
}

func TestMeetingRoutes_APIKeysAreDeniedByDefault(t *testing.T) {
	// Not even a full-access key reaches a meeting: no policy is declared, and
	// an undeclared route is default-deny for API-key principals.
	r := mrEngine(types.TenantRoleOwner, "alice", &types.TenantAPIKeyScope{FullAccess: true})
	for _, rt := range mrRoutes {
		require.Equal(t, http.StatusForbidden, mrCall(r, rt), "%s %s", rt.method, rt.path)
	}
}
