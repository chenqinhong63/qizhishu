package handler

import (
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/Tencent/WeKnora/internal/application/repository"
	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/middleware"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// MeetingHandler serves /api/v1/meetings: transcript in, structured minutes
// out, human review, then archive into a knowledge base. It is a thin HTTP
// layer: validation, the state machine and every tenant check live in
// interfaces.MeetingService.
//
// Authorisation is split in two. The router gates the tenant role and the
// "creator or admin" rule (see MeetingCreatorLookup). The archive endpoint
// additionally resolves the caller's write grant on the target knowledge base
// here, because that grant is carried in the request context and the service
// refuses to run without it.
type MeetingHandler struct {
	service     interfaces.MeetingService
	kbService   interfaces.KnowledgeBaseService
	kbShares    interfaces.KBShareService
	agentShares interfaces.AgentShareService
}

// NewMeetingHandler builds the handler.
func NewMeetingHandler(
	service interfaces.MeetingService,
	kbService interfaces.KnowledgeBaseService,
	kbShares interfaces.KBShareService,
	agentShares interfaces.AgentShareService,
) *MeetingHandler {
	return &MeetingHandler{
		service:     service,
		kbService:   kbService,
		kbShares:    kbShares,
		agentShares: agentShares,
	}
}

// MeetingCreatorLookup resolves the :id of the request to the meeting's
// creator for middleware.RequireOwnershipOrRole. A meeting that does not exist
// (or belongs to another tenant: the service lookup is tenant scoped) maps to
// middleware.ErrResourceNotFound so the handler answers the 404 itself.
func (h *MeetingHandler) MeetingCreatorLookup(c *gin.Context) (string, error) {
	m, err := h.service.GetMeeting(c.Request.Context(), c.Param("id"))
	if err != nil {
		if errors.Is(err, types.ErrMeetingNotFound) {
			return "", middleware.ErrResourceNotFound
		}
		return "", err
	}
	if m == nil {
		return "", middleware.ErrResourceNotFound
	}
	return m.CreatedBy, nil
}

// fail maps a service error onto the API error contract: 404 for missing
// resources, 400 for bad input, 409 for state-machine conflicts, an AppError
// as it is, and a generic 500 for anything else (details go to the log only).
func (h *MeetingHandler) fail(c *gin.Context, err error) {
	_ = c.Error(meetingHTTPError(c, err))
}

func meetingHTTPError(c *gin.Context, err error) *apperrors.AppError {
	var appErr *apperrors.AppError
	switch {
	case errors.As(err, &appErr):
		return appErr
	case errors.Is(err, types.ErrMeetingNotFound),
		errors.Is(err, types.ErrMeetingActionItemNotFound),
		errors.Is(err, types.ErrMeetingRiskNotFound):
		return apperrors.NewNotFoundError(err.Error())
	case errors.Is(err, types.ErrMeetingInvalidInput),
		errors.Is(err, types.ErrMeetingTranscriptEmpty),
		errors.Is(err, types.ErrMeetingTranscriptTooLong):
		return apperrors.NewBadRequestError(err.Error())
	case errors.Is(err, types.ErrMeetingInvalidState),
		errors.Is(err, types.ErrMeetingGenerating),
		errors.Is(err, types.ErrMeetingArchiving),
		errors.Is(err, types.ErrMeetingNotConfirmed),
		errors.Is(err, types.ErrMeetingHasManualEdits),
		errors.Is(err, types.ErrMeetingStaleGeneration):
		return apperrors.NewConflictError(err.Error())
	}
	logger.ErrorWithFields(c.Request.Context(), err, map[string]interface{}{
		"method": c.Request.Method,
		"path":   c.FullPath(),
	})
	return apperrors.NewInternalServerError("meeting request failed")
}

// bindMeetingJSON decodes a mandatory JSON body.
func bindMeetingJSON(c *gin.Context, dst any) bool {
	if err := c.ShouldBindJSON(dst); err != nil {
		_ = c.Error(apperrors.NewBadRequestError("invalid request body: " + err.Error()))
		return false
	}
	return true
}

// bindOptionalMeetingJSON decodes a body that may be absent or empty.
func bindOptionalMeetingJSON(c *gin.Context, dst any) bool {
	if c.Request.Body == nil || c.Request.ContentLength == 0 {
		return true
	}
	if err := c.ShouldBindJSON(dst); err != nil && !errors.Is(err, io.EOF) {
		_ = c.Error(apperrors.NewBadRequestError("invalid request body: " + err.Error()))
		return false
	}
	return true
}

func meetingOK(c *gin.Context, status int, data any) {
	c.JSON(status, gin.H{"success": true, "data": data})
}

// CreateMeeting POST /api/v1/meetings
func (h *MeetingHandler) CreateMeeting(c *gin.Context) {
	var req types.CreateMeetingRequest
	if !bindMeetingJSON(c, &req) {
		return
	}
	m, err := h.service.CreateMeeting(c.Request.Context(), &req)
	if err != nil {
		h.fail(c, err)
		return
	}
	meetingOK(c, http.StatusCreated, m)
}

// ListMeetings GET /api/v1/meetings
func (h *MeetingHandler) ListMeetings(c *gin.Context) {
	var filter types.MeetingListFilter
	if err := c.ShouldBindQuery(&filter); err != nil {
		_ = c.Error(apperrors.NewBadRequestError("invalid query: " + err.Error()))
		return
	}
	res, err := h.service.ListMeetings(c.Request.Context(), &filter)
	if err != nil {
		h.fail(c, err)
		return
	}
	items := res.Items
	if items == nil {
		items = []*types.MeetingListItem{}
	}
	c.JSON(http.StatusOK, gin.H{
		"success":   true,
		"data":      items,
		"total":     res.Total,
		"page":      res.Page,
		"page_size": res.PageSize,
	})
}

// GetMeeting GET /api/v1/meetings/:id
func (h *MeetingHandler) GetMeeting(c *gin.Context) {
	m, err := h.service.GetMeeting(c.Request.Context(), c.Param("id"))
	if err != nil {
		h.fail(c, err)
		return
	}
	meetingOK(c, http.StatusOK, m)
}

// UpdateMeeting PUT /api/v1/meetings/:id
func (h *MeetingHandler) UpdateMeeting(c *gin.Context) {
	var req types.UpdateMeetingRequest
	if !bindMeetingJSON(c, &req) {
		return
	}
	m, err := h.service.UpdateMeeting(c.Request.Context(), c.Param("id"), &req)
	if err != nil {
		h.fail(c, err)
		return
	}
	meetingOK(c, http.StatusOK, m)
}

// DeleteMeeting DELETE /api/v1/meetings/:id
func (h *MeetingHandler) DeleteMeeting(c *gin.Context) {
	if err := h.service.DeleteMeeting(c.Request.Context(), c.Param("id")); err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true})
}

// GenerateMeeting POST /api/v1/meetings/:id/generate answers 202: the
// extraction runs on the task queue and the client polls the meeting status.
func (h *MeetingHandler) GenerateMeeting(c *gin.Context) {
	var req types.GenerateMeetingRequest
	if !bindOptionalMeetingJSON(c, &req) {
		return
	}
	res, err := h.service.GenerateMeeting(c.Request.Context(), c.Param("id"), &req)
	if err != nil {
		h.fail(c, err)
		return
	}
	meetingOK(c, http.StatusAccepted, res)
}

// CreateActionItem POST /api/v1/meetings/:id/action-items
func (h *MeetingHandler) CreateActionItem(c *gin.Context) {
	var patch types.MeetingActionItemPatch
	if !bindMeetingJSON(c, &patch) {
		return
	}
	item, err := h.service.CreateActionItem(c.Request.Context(), c.Param("id"), &patch)
	if err != nil {
		h.fail(c, err)
		return
	}
	meetingOK(c, http.StatusCreated, item)
}

// UpdateActionItem PUT /api/v1/meetings/:id/action-items/:item_id
func (h *MeetingHandler) UpdateActionItem(c *gin.Context) {
	var patch types.MeetingActionItemPatch
	if !bindMeetingJSON(c, &patch) {
		return
	}
	item, err := h.service.UpdateActionItem(c.Request.Context(), c.Param("id"), c.Param("item_id"), &patch)
	if err != nil {
		h.fail(c, err)
		return
	}
	meetingOK(c, http.StatusOK, item)
}

// DeleteActionItem DELETE /api/v1/meetings/:id/action-items/:item_id
func (h *MeetingHandler) DeleteActionItem(c *gin.Context) {
	if err := h.service.DeleteActionItem(c.Request.Context(), c.Param("id"), c.Param("item_id")); err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true})
}

// CreateRisk POST /api/v1/meetings/:id/risks
func (h *MeetingHandler) CreateRisk(c *gin.Context) {
	var patch types.MeetingRiskPatch
	if !bindMeetingJSON(c, &patch) {
		return
	}
	risk, err := h.service.CreateRisk(c.Request.Context(), c.Param("id"), &patch)
	if err != nil {
		h.fail(c, err)
		return
	}
	meetingOK(c, http.StatusCreated, risk)
}

// UpdateRisk PUT /api/v1/meetings/:id/risks/:risk_id
func (h *MeetingHandler) UpdateRisk(c *gin.Context) {
	var patch types.MeetingRiskPatch
	if !bindMeetingJSON(c, &patch) {
		return
	}
	risk, err := h.service.UpdateRisk(c.Request.Context(), c.Param("id"), c.Param("risk_id"), &patch)
	if err != nil {
		h.fail(c, err)
		return
	}
	meetingOK(c, http.StatusOK, risk)
}

// DeleteRisk DELETE /api/v1/meetings/:id/risks/:risk_id
func (h *MeetingHandler) DeleteRisk(c *gin.Context) {
	if err := h.service.DeleteRisk(c.Request.Context(), c.Param("id"), c.Param("risk_id")); err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true})
}

// ConfirmMeeting POST /api/v1/meetings/:id/confirm
func (h *MeetingHandler) ConfirmMeeting(c *gin.Context) {
	var req types.ConfirmMeetingRequest
	if !bindOptionalMeetingJSON(c, &req) {
		return
	}
	res, err := h.service.ConfirmMeeting(c.Request.Context(), c.Param("id"), &req)
	if err != nil {
		h.fail(c, err)
		return
	}
	meetingOK(c, http.StatusOK, res)
}

// UnconfirmMeeting POST /api/v1/meetings/:id/unconfirm
func (h *MeetingHandler) UnconfirmMeeting(c *gin.Context) {
	m, err := h.service.UnconfirmMeeting(c.Request.Context(), c.Param("id"))
	if err != nil {
		h.fail(c, err)
		return
	}
	meetingOK(c, http.StatusOK, m)
}

// ArchiveMeeting POST /api/v1/meetings/:id/archive
//
// The caller must hold at least the editor grant on the target knowledge base.
// It is resolved here (own KB, org share or shared agent) and attached to the
// request context; the service then re-checks it fail-closed. A KB that does
// not exist or belongs to another tenant answers 404.
func (h *MeetingHandler) ArchiveMeeting(c *gin.Context) {
	var req types.ArchiveMeetingRequest
	if !bindMeetingJSON(c, &req) {
		return
	}
	req.KnowledgeBaseID = strings.TrimSpace(req.KnowledgeBaseID)

	// A meeting is only archived into a knowledge base of the caller's own
	// tenant (the service enforces it too). A KB of another tenant answers 404,
	// exactly like a missing one, so the answer never confirms that an id exists
	// elsewhere (the generic 403 below would).
	if req.KnowledgeBaseID != "" {
		kb, err := h.kbService.GetKnowledgeBaseByID(c.Request.Context(), req.KnowledgeBaseID)
		switch {
		case errors.Is(err, repository.ErrKnowledgeBaseNotFound):
			_ = c.Error(apperrors.NewNotFoundError("knowledge base not found"))
			return
		case err != nil:
			h.fail(c, err)
			return
		case kb == nil || kb.TenantID != middleware.KBAccessRequest(c).Caller.TenantID:
			_ = c.Error(apperrors.NewNotFoundError("knowledge base not found"))
			return
		}
	}

	grant, err := resolveHandlerKBAccessFor(c, req.KnowledgeBaseID, h.kbService, h.kbShares, h.agentShares, types.OrgRoleEditor)
	if err != nil {
		_ = c.Error(err)
		return
	}
	ctx := grant.WithGrant(c.Request.Context())

	res, err := h.service.ArchiveMeeting(ctx, c.Param("id"), &req)
	if err != nil {
		h.fail(c, err)
		return
	}
	meetingOK(c, http.StatusOK, res)
}
