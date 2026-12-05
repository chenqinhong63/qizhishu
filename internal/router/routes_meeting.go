package router

import (
	"github.com/gin-gonic/gin"

	"github.com/Tencent/WeKnora/internal/handler"
)

// RegisterMeetingRoutes registers the meeting-minutes endpoints.
//
//   - Reading (list, detail) is open to every tenant member (Viewer+); the
//     data is the workspace's own, the service scopes every query by tenant.
//   - Creating needs Contributor+ (entry point: no resource exists yet).
//   - Every mutation on /:id is "creator or Admin+" (OwnedMeetingOrAdmin): a
//     Contributor edits only the meetings they created.
//   - Archive adds the knowledge-base write grant, which the handler resolves
//     itself because it depends on the request body.
//
// None of these routes is declared for API keys, so the API-key gate denies
// them by default: a meeting belongs to a signed-in creator.
func RegisterMeetingRoutes(r *gin.RouterGroup, h *handler.MeetingHandler, board *handler.OperatingHandler, g *rbacGuards) {
	if h == nil {
		return
	}
	owned := g.OwnedMeetingOrAdmin(h.MeetingCreatorLookup)

	meetings := r.Group("/meetings")
	{
		meetings.POST("", g.Contributor(), h.CreateMeeting)
		meetings.GET("", g.Viewer(), h.ListMeetings)
		if board != nil {
			meetings.GET("/action-items", g.Viewer(), board.ListActionItems)
		}
		meetings.GET("/:id", g.Viewer(), h.GetMeeting)
		meetings.PUT("/:id", owned, h.UpdateMeeting)
		meetings.DELETE("/:id", owned, h.DeleteMeeting)

		meetings.POST("/:id/generate", owned, h.GenerateMeeting)
		meetings.POST("/:id/confirm", owned, h.ConfirmMeeting)
		meetings.POST("/:id/unconfirm", owned, h.UnconfirmMeeting)
		meetings.POST("/:id/archive", owned, h.ArchiveMeeting)

		meetings.POST("/:id/action-items", owned, h.CreateActionItem)
		meetings.PUT("/:id/action-items/:item_id", owned, h.UpdateActionItem)
		meetings.DELETE("/:id/action-items/:item_id", owned, h.DeleteActionItem)

		meetings.POST("/:id/risks", owned, h.CreateRisk)
		meetings.PUT("/:id/risks/:risk_id", owned, h.UpdateRisk)
		meetings.DELETE("/:id/risks/:risk_id", owned, h.DeleteRisk)
	}
}
