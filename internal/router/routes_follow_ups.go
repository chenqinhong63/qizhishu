package router

import (
	"github.com/gin-gonic/gin"

	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/Tencent/WeKnora/internal/middleware"
	"github.com/Tencent/WeKnora/internal/types"
)

// OwnedFollowUpOrAdmin gates mutations on one follow-up: its author or
// any Admin+. Same matrix as OwnedMeetingOrAdmin; the follow_ups table
// has an author_id column, so the handler lookup returns the author.
// Defined here, not in rbac.go, so this lane does not touch the shared
// file; the merge step may move it next to OwnedCustomerOrAdmin.
func (g *rbacGuards) OwnedFollowUpOrAdmin(lookup middleware.CreatorLookup) gin.HandlerFunc {
	return middleware.RequireOwnershipOrRole(types.TenantRoleAdmin, lookup, g.cfg)
}

// RegisterFollowUpRoutes registers the follow-up flow, a sub-resource of
// customers (not a standalone module group).
//
//   - Listing and detail are Viewer+: a salesperson reads the follow-ups
//     of a customer they can see; the service scopes every row to the
//     caller's tenant and customer.
//   - Creating is Contributor+: there is no owned resource yet, so only
//     the role can gate it. The service defaults an empty author to the
//     caller, and the repository verifies the parent customer exists in
//     the same tenant before inserting.
//   - Updating and deleting are OwnedFollowUpOrAdmin: the author or any
//     Admin+. A missing or foreign-tenant follow-up answers 404, never
//     403, so cross-tenant existence is not revealed.
//
// None of these routes is declared for API keys, so the API-key gate
// denies them by default: a follow-up belongs to a signed-in person.
func RegisterFollowUpRoutes(r *gin.RouterGroup, h *handler.FollowUpHandler, g *rbacGuards) {
	if h == nil {
		return
	}
	owned := g.OwnedFollowUpOrAdmin(h.FollowUpCreatorLookup)
	followUps := r.Group("/customers/:customerId/follow-ups")
	{
		followUps.POST("", g.Contributor(), h.CreateFollowUp)
		followUps.GET("", g.Viewer(), h.ListFollowUps)
		followUps.GET("/:id", g.Viewer(), h.GetFollowUp)
		followUps.PUT("/:id", owned, h.UpdateFollowUp)
		followUps.DELETE("/:id", owned, h.DeleteFollowUp)
	}
}
