package router

import (
	"github.com/gin-gonic/gin"

	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/Tencent/WeKnora/internal/middleware"
	"github.com/Tencent/WeKnora/internal/types"
)

// OwnedCustomerOrAdmin gates mutations on a customer: its owner (the
// responsible salesperson, still a Contributor or above) or any Admin+.
// It mirrors OwnedMeetingOrAdmin and lives in this file so the customer
// module does not touch the shared rbac.go; the merge step may move it
// there next to the other Owned*OrAdmin guards.
func (g *rbacGuards) OwnedCustomerOrAdmin(lookup middleware.CreatorLookup) gin.HandlerFunc {
	return middleware.RequireOwnershipOrRole(types.TenantRoleAdmin, lookup, g.cfg)
}

// RegisterCustomerRoutes registers the customer / pipeline flow.
//
//   - Listing and detail are Viewer+: a salesperson reads the customers
//     they can see; the service scopes every row to the caller's tenant,
//     and a salesperson who is not the owner still cannot mutate the row.
//   - Creating is Contributor+: there is no owned resource yet, so only
//     the role can gate it. The service defaults an empty owner to the
//     caller.
//   - Updating and deleting are OwnedCustomerOrAdmin: the owner or any
//     Admin+. A missing or foreign-tenant customer answers 404, never
//     403, so cross-tenant existence is not revealed.
//
// None of these routes is declared for API keys, so the API-key gate
// denies them by default: a customer belongs to a signed-in person.
func RegisterCustomerRoutes(r *gin.RouterGroup, h *handler.CustomerHandler, g *rbacGuards) {
	if h == nil {
		return
	}
	owned := g.OwnedCustomerOrAdmin(h.CustomerCreatorLookup)
	customers := r.Group("/customers")
	{
		customers.POST("", g.Contributor(), h.CreateCustomer)
		customers.GET("", g.Viewer(), h.ListCustomers)
		customers.GET("/:id", g.Viewer(), h.GetCustomer)
		customers.PUT("/:id", owned, h.UpdateCustomer)
		customers.DELETE("/:id", owned, h.DeleteCustomer)
	}
}
