package router

import (
	"github.com/gin-gonic/gin"

	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/Tencent/WeKnora/internal/middleware"
	"github.com/Tencent/WeKnora/internal/types"
)

// OwnedOnboardingOrAdmin gates mutations on one onboarding item: its
// owner (the responsible person; Create defaults an empty owner to the
// caller) or any Admin+. It mirrors OwnedMeetingOrAdmin and lives in
// this file so the onboarding module does not touch the shared rbac.go;
// the merge step may move it there next to the other Owned*OrAdmin
// guards.
func (g *rbacGuards) OwnedOnboardingOrAdmin(lookup middleware.CreatorLookup) gin.HandlerFunc {
	return middleware.RequireOwnershipOrRole(types.TenantRoleAdmin, lookup, g.cfg)
}

// RegisterOnboardingRoutes registers the employee-onboarding flow.
//
//   - Listing and detail are Viewer+: the service scopes every row to the
//     caller's tenant.
//   - Creating (one item, or the whole 8-item template via /checklist)
//     is Contributor+: there is no owned resource yet, so only the role
//     can gate it. The service defaults an empty owner to the caller.
//   - Updating, deleting and checking off one item are
//     OwnedOnboardingOrAdmin: the owner or any Admin+. A missing or
//     foreign-tenant item answers 404, never 403, so cross-tenant
//     existence is not revealed.
//   - /mine is Employee+: an employee sees only their own checklist;
//     the service filters by the caller's user id.
//
// /checklist and /mine are registered before /:id so neither literal
// segment is swallowed by the parameter route.
//
// None of these routes is declared for API keys, so the API-key gate
// denies them by default: an onboarding item belongs to a signed-in
// person.
func RegisterOnboardingRoutes(r *gin.RouterGroup, h *handler.OnboardingHandler, g *rbacGuards) {
	if h == nil {
		return
	}
	owned := g.OwnedOnboardingOrAdmin(h.OnboardingCreatorLookup)
	onboarding := r.Group("/employee-onboarding")
	{
		onboarding.POST("", g.Contributor(), h.Create)
		onboarding.POST("/checklist", g.Contributor(), h.CreateChecklist)
		onboarding.GET("/mine", g.Employee(), h.ListMine)
		onboarding.GET("", g.Viewer(), h.List)
		onboarding.GET("/:id", g.Viewer(), h.Get)
		onboarding.PUT("/:id", owned, h.Update)
		onboarding.POST("/:id/done", owned, h.SetDone)
		onboarding.DELETE("/:id", owned, h.Delete)
	}
}
