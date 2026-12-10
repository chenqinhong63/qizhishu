package router

import (
	"github.com/gin-gonic/gin"

	"github.com/Tencent/WeKnora/internal/handler"
)

// RegisterContributionRoutes registers the contribution flow: an
// administrator proposes content, the tenant owner approves it, and
// approval writes it into the workspace's target knowledge base.
//
//   - Config (read) is open to employees: it only reports whether
//     contributions are enabled and the limits. The service scopes what
//     each role sees (the target knowledge base name is Viewer+, the
//     pending count is Admin+).
//   - Submit, "mine" and withdraw are Admin+: only an administrator may
//     propose content. The service scopes "mine" and withdraw to the caller.
//   - Listing everything, the pending badge, approve, reject and choosing
//     the target knowledge base are Owner+: only the tenant owner decides
//     what enters the knowledge base.
//
// None of these routes is declared for API keys, so the API-key gate denies
// them by default: a contribution belongs to a signed-in person.
func RegisterContributionRoutes(r *gin.RouterGroup, h *handler.ContributionHandler, g *rbacGuards) {
	if h == nil {
		return
	}
	contributions := r.Group("/contributions")
	{
		contributions.GET("/config", g.Employee(), h.GetConfig)
		contributions.PUT("/config", g.Admin(), h.UpdateConfig)

		contributions.POST("", g.Admin(), h.Submit)
		contributions.GET("/mine", g.Admin(), h.ListMine)
		contributions.POST("/:id/withdraw", g.Admin(), h.Withdraw)

		contributions.GET("", g.Owner(), h.List)
		contributions.GET("/pending-count", g.Owner(), h.PendingCount)
		contributions.POST("/:id/approve", g.Owner(), h.Approve)
		contributions.POST("/:id/reject", g.Owner(), h.Reject)
	}
}
