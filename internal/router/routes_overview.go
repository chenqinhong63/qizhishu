package router

import (
	"github.com/gin-gonic/gin"

	"github.com/Tencent/WeKnora/internal/handler"
)

// RegisterOverviewRoutes registers the admin operating summary.
// The numbers cover tenant-wide chat traffic, so the route is Admin+.
// It is not declared for API keys.
func RegisterOverviewRoutes(r *gin.RouterGroup, h *handler.OverviewHandler, g *rbacGuards) {
	if h == nil {
		return
	}
	r.GET("/overview", g.Admin(), h.Get)
}
