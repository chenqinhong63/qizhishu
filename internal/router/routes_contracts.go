package router

import (
	"github.com/gin-gonic/gin"

	"github.com/Tencent/WeKnora/internal/handler"
)

// RegisterContractRoutes registers the contract ledger endpoints.
//
//   - Reading (list, detail) is open to every tenant member (Viewer+); the
//     data is the workspace's own, the service scopes every query by tenant.
//   - Creating needs Contributor+ (entry point: no resource exists yet).
//   - Every mutation on /:id is "owner or Admin+" (OwnedContractOrAdmin):
//     the contract's owner (responsible person; Create defaults an empty
//     owner to the caller) edits it, everyone else needs Admin+.
//   - Listing defaults to end_date ascending, so the nearest expiry comes
//     first; the T-30/T-7/T-1 reminder points are computed from end_date by
//     the service (see types.ContractReminderStage).
//
// None of these routes is declared for API keys, so the API-key gate denies
// them by default: a contract belongs to a signed-in person.
func RegisterContractRoutes(r *gin.RouterGroup, h *handler.ContractHandler, g *rbacGuards) {
	if h == nil {
		return
	}
	owned := g.OwnedContractOrAdmin(h.ContractCreatorLookup)

	contracts := r.Group("/contracts")
	{
		contracts.POST("", g.Contributor(), h.CreateContract)
		contracts.GET("", g.Viewer(), h.ListContracts)
		contracts.GET("/:id", g.Viewer(), h.GetContract)
		contracts.PUT("/:id", owned, h.UpdateContract)
		contracts.DELETE("/:id", owned, h.DeleteContract)
	}
}
