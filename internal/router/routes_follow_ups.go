package router

import (
	"github.com/gin-gonic/gin"

	"github.com/Tencent/WeKnora/internal/handler"
)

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
	followUps := r.Group("/customers/:id/follow-ups")
	{
		followUps.POST("", g.Contributor(), h.CreateFollowUp)
		followUps.GET("", g.Viewer(), h.ListFollowUps)
		followUps.GET("/:followUpId", g.Viewer(), h.GetFollowUp)
		followUps.PUT("/:followUpId", owned, h.UpdateFollowUp)
		followUps.DELETE("/:followUpId", owned, h.DeleteFollowUp)
	}
}
