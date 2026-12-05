package router

import (
	"github.com/gin-gonic/gin"

	"github.com/Tencent/WeKnora/internal/handler"
)

// RegisterOperatingRoutes registers admin gap and daily-report endpoints.
// Meeting action items are registered with the meeting routes so /action-items
// is matched before /:id.
func RegisterOperatingRoutes(r *gin.RouterGroup, h *handler.OperatingHandler, g *rbacGuards) {
	if h == nil {
		return
	}
	gaps := r.Group("/gaps")
	{
		gaps.GET("", g.Admin(), h.ListGaps)
		gaps.GET("/pending-count", g.Admin(), h.GapCount)
		gaps.POST("/:key/draft", g.Admin(), h.DraftGap)
		gaps.POST("/:key/assign", g.Admin(), h.AssignGap)
		gaps.POST("/:key/ignore", g.Admin(), h.IgnoreGap)
	}
	r.GET("/embed-channels/:channel_id/engagement", g.Viewer(), h.EmbedEngagementStats)
	r.GET("/usage", g.Admin(), h.GetUsage)
	r.PUT("/usage/prices", g.Admin(), h.SaveUsagePrice)
	report := r.Group("/daily-report")
	{
		report.GET("", g.Admin(), h.GetReport)
		report.PUT("", g.Admin(), h.SaveReport)
		report.GET("/preview", g.Admin(), h.PreviewReport)
		report.POST("/send", g.Admin(), h.SendReport)
	}
}
