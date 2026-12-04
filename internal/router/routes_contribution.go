package router

import (
	"github.com/gin-gonic/gin"

	"github.com/Tencent/WeKnora/internal/handler"
)

// RegisterContributionRoutes registers the employee contribution flow.
//
//   - Config (read), submit, "mine" and withdraw are open to employees: they
//     are how a question-answer-only member proposes content. The service
//     scopes "mine" and withdraw to the caller.
//   - Listing everything, the pending badge, approve, reject and choosing the
//     target knowledge base are Admin+: they decide what enters the knowledge
//     base.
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

		contributions.POST("", g.Employee(), h.Submit)
		contributions.GET("/mine", g.Employee(), h.ListMine)
		contributions.POST("/:id/withdraw", g.Employee(), h.Withdraw)

		contributions.GET("", g.Admin(), h.List)
		contributions.GET("/pending-count", g.Admin(), h.PendingCount)
		contributions.POST("/:id/approve", g.Admin(), h.Approve)
		contributions.POST("/:id/reject", g.Admin(), h.Reject)
	}
}
