package handler

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/Tencent/WeKnora/internal/application/access"
	"github.com/Tencent/WeKnora/internal/application/repository"
	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/middleware"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// mhService is a MeetingService that records what the handler passed in and
// answers with canned values. Methods the test does not exercise panic through
// the nil embedded interface, which flags an unexpected call.
type mhService struct {
	interfaces.MeetingService

	err error // returned by every method when set

	lastCtx   context.Context
	lastID    string
	lastSub   string
	lastGen   *types.GenerateMeetingRequest
	lastConf  *types.ConfirmMeetingRequest
	lastArch  *types.ArchiveMeetingRequest
	lastList  *types.MeetingListFilter
	lastPatch any
	calls     int

	meeting *types.Meeting
	list    *types.MeetingListResult
}

func (s *mhService) enter(ctx context.Context, id string) {
	s.calls++
	s.lastCtx, s.lastID = ctx, id
}

func (s *mhService) CreateMeeting(ctx context.Context, _ *types.CreateMeetingRequest) (*types.Meeting, error) {
	s.enter(ctx, "")
	return s.meeting, s.err
}

func (s *mhService) ListMeetings(ctx context.Context, f *types.MeetingListFilter) (*types.MeetingListResult, error) {
	s.enter(ctx, "")
	s.lastList = f
	return s.list, s.err
}

func (s *mhService) GetMeeting(ctx context.Context, id string) (*types.Meeting, error) {
	s.enter(ctx, id)
	return s.meeting, s.err
}

func (s *mhService) UpdateMeeting(ctx context.Context, id string, _ *types.UpdateMeetingRequest) (*types.Meeting, error) {
	s.enter(ctx, id)
	return s.meeting, s.err
}

func (s *mhService) DeleteMeeting(ctx context.Context, id string) error {
	s.enter(ctx, id)
	return s.err
}

func (s *mhService) GenerateMeeting(ctx context.Context, id string, r *types.GenerateMeetingRequest) (*types.GenerateMeetingResult, error) {
	s.enter(ctx, id)
	s.lastGen = r
	if s.err != nil {
		return nil, s.err
	}
	return &types.GenerateMeetingResult{MeetingID: id, Status: types.MeetingStatusGenerating, GenerationVersion: 1}, nil
}

func (s *mhService) CreateActionItem(ctx context.Context, id string, p *types.MeetingActionItemPatch) (*types.MeetingActionItem, error) {
	s.enter(ctx, id)
	s.lastPatch = p
	if s.err != nil {
		return nil, s.err
	}
	return &types.MeetingActionItem{ID: "a1"}, nil
}

func (s *mhService) UpdateActionItem(ctx context.Context, id, item string, p *types.MeetingActionItemPatch) (*types.MeetingActionItem, error) {
	s.enter(ctx, id)
	s.lastSub, s.lastPatch = item, p
	if s.err != nil {
		return nil, s.err
	}
	return &types.MeetingActionItem{ID: item}, nil
}

func (s *mhService) DeleteActionItem(ctx context.Context, id, item string) error {
	s.enter(ctx, id)
	s.lastSub = item
	return s.err
}

func (s *mhService) CreateRisk(ctx context.Context, id string, p *types.MeetingRiskPatch) (*types.MeetingRisk, error) {
	s.enter(ctx, id)
	s.lastPatch = p
	if s.err != nil {
		return nil, s.err
	}
	return &types.MeetingRisk{ID: "r1"}, nil
}

func (s *mhService) UpdateRisk(ctx context.Context, id, risk string, p *types.MeetingRiskPatch) (*types.MeetingRisk, error) {
	s.enter(ctx, id)
	s.lastSub, s.lastPatch = risk, p
	if s.err != nil {
		return nil, s.err
	}
	return &types.MeetingRisk{ID: risk}, nil
}

func (s *mhService) DeleteRisk(ctx context.Context, id, risk string) error {
	s.enter(ctx, id)
	s.lastSub = risk
	return s.err
}

func (s *mhService) ConfirmMeeting(ctx context.Context, id string, r *types.ConfirmMeetingRequest) (*types.ConfirmMeetingResult, error) {
	s.enter(ctx, id)
	s.lastConf = r
	if s.err != nil {
		return nil, s.err
	}
	return &types.ConfirmMeetingResult{Meeting: s.meeting}, nil
}

func (s *mhService) UnconfirmMeeting(ctx context.Context, id string) (*types.Meeting, error) {
	s.enter(ctx, id)
	return s.meeting, s.err
}

func (s *mhService) ArchiveMeeting(ctx context.Context, id string, r *types.ArchiveMeetingRequest) (*types.ArchiveMeetingResult, error) {
	s.enter(ctx, id)
	s.lastArch = r
	if s.err != nil {
		return nil, s.err
	}
	return &types.ArchiveMeetingResult{MeetingID: id, Status: types.MeetingStatusArchived}, nil
}

// mhEnv wires the handler to the fakes behind a minimal engine that seeds the
// caller the way the auth middleware does (tenant 1, contributor).
type mhEnv struct {
	svc    *mhService
	kbs    map[string]*types.KnowledgeBase
	shares *handlerKBShareStub
	engine *gin.Engine
}

func newMHEnv(t *testing.T) *mhEnv {
	t.Helper()
	gin.SetMode(gin.TestMode)
	env := &mhEnv{
		svc:    &mhService{meeting: &types.Meeting{ID: "m1", CreatedBy: "alice"}},
		kbs:    map[string]*types.KnowledgeBase{},
		shares: &handlerKBShareStub{},
	}
	kbSvc := &stubKBOnlyService{getByID: func(_ context.Context, id string) (*types.KnowledgeBase, error) {
		if kb, ok := env.kbs[id]; ok {
			return kb, nil
		}
		return nil, repository.ErrKnowledgeBaseNotFound
	}}
	h := NewMeetingHandler(env.svc, kbSvc, env.shares, nil)

	r := gin.New()
	r.Use(middleware.ErrorHandler(), func(c *gin.Context) {
		ctx := context.WithValue(c.Request.Context(), types.TenantIDContextKey, uint64(1))
		ctx = context.WithValue(ctx, types.TenantRoleContextKey, types.TenantRoleContributor)
		ctx = context.WithValue(ctx, types.UserIDContextKey, "alice")
		c.Request = c.Request.WithContext(ctx)
		c.Next()
	})
	r.POST("/meetings", h.CreateMeeting)
	r.GET("/meetings", h.ListMeetings)
	r.GET("/meetings/:id", h.GetMeeting)
	r.PUT("/meetings/:id", h.UpdateMeeting)
	r.DELETE("/meetings/:id", h.DeleteMeeting)
	r.POST("/meetings/:id/generate", h.GenerateMeeting)
	r.POST("/meetings/:id/confirm", h.ConfirmMeeting)
	r.POST("/meetings/:id/unconfirm", h.UnconfirmMeeting)
	r.POST("/meetings/:id/archive", h.ArchiveMeeting)
	r.POST("/meetings/:id/action-items", h.CreateActionItem)
	r.PUT("/meetings/:id/action-items/:item_id", h.UpdateActionItem)
	r.DELETE("/meetings/:id/action-items/:item_id", h.DeleteActionItem)
	r.POST("/meetings/:id/risks", h.CreateRisk)
	r.PUT("/meetings/:id/risks/:risk_id", h.UpdateRisk)
	r.DELETE("/meetings/:id/risks/:risk_id", h.DeleteRisk)
	r.GET("/lookup/:id", func(c *gin.Context) {
		creator, err := h.MeetingCreatorLookup(c)
		c.JSON(http.StatusOK, gin.H{"creator": creator, "err": fmt.Sprint(err)})
	})
	env.engine = r
	return env
}

func (e *mhEnv) do(method, path, body string) *httptest.ResponseRecorder {
	var req *http.Request
	if body == "" {
		req = httptest.NewRequest(method, path, nil)
	} else {
		req = httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
	}
	w := httptest.NewRecorder()
	e.engine.ServeHTTP(w, req)
	return w
}

func mhJSON(t *testing.T, w *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var out map[string]any
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &out), w.Body.String())
	return out
}

func TestMeetingHandler_StatusCodesAndEnvelope(t *testing.T) {
	cases := []struct {
		name, method, path, body string
		want                     int
		hasData                  bool
	}{
		{"create", http.MethodPost, "/meetings", `{"title":"t","raw_transcript":"x"}`, http.StatusCreated, true},
		{"get", http.MethodGet, "/meetings/m1", "", http.StatusOK, true},
		{"update", http.MethodPut, "/meetings/m1", `{"title":"t2"}`, http.StatusOK, true},
		{"delete", http.MethodDelete, "/meetings/m1", "", http.StatusOK, false},
		{"generate", http.MethodPost, "/meetings/m1/generate", `{"force_overwrite":true}`, http.StatusAccepted, true},
		{"confirm", http.MethodPost, "/meetings/m1/confirm", `{"confirm_note":"ok"}`, http.StatusOK, true},
		{"unconfirm", http.MethodPost, "/meetings/m1/unconfirm", "", http.StatusOK, true},
		{"action create", http.MethodPost, "/meetings/m1/action-items", `{"title":"a"}`, http.StatusCreated, true},
		{"action update", http.MethodPut, "/meetings/m1/action-items/a9", `{"status":"done"}`, http.StatusOK, true},
		{"action delete", http.MethodDelete, "/meetings/m1/action-items/a9", "", http.StatusOK, false},
		{"risk create", http.MethodPost, "/meetings/m1/risks", `{"title":"r"}`, http.StatusCreated, true},
		{"risk update", http.MethodPut, "/meetings/m1/risks/r9", `{"status":"resolved"}`, http.StatusOK, true},
		{"risk delete", http.MethodDelete, "/meetings/m1/risks/r9", "", http.StatusOK, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			env := newMHEnv(t)
			w := env.do(tc.method, tc.path, tc.body)
			require.Equal(t, tc.want, w.Code, w.Body.String())
			body := mhJSON(t, w)
			require.Equal(t, true, body["success"])
			if tc.hasData {
				require.NotNil(t, body["data"])
			}
			require.Equal(t, 1, env.svc.calls)
		})
	}
}

func TestMeetingHandler_PassesPathParametersAndBodies(t *testing.T) {
	env := newMHEnv(t)

	require.Equal(t, http.StatusOK, env.do(http.MethodPut, "/meetings/m7/action-items/a9", `{"title":"x"}`).Code)
	require.Equal(t, "m7", env.svc.lastID)
	require.Equal(t, "a9", env.svc.lastSub)
	require.Equal(t, "x", *env.svc.lastPatch.(*types.MeetingActionItemPatch).Title)

	require.Equal(t, http.StatusOK, env.do(http.MethodPut, "/meetings/m7/risks/r9", `{"title":"y"}`).Code)
	require.Equal(t, "r9", env.svc.lastSub)

	require.Equal(t, http.StatusAccepted, env.do(http.MethodPost, "/meetings/m7/generate", `{"model_id":"mm","force_overwrite":true}`).Code)
	require.Equal(t, "mm", env.svc.lastGen.ModelID)
	require.True(t, env.svc.lastGen.ForceOverwrite)
}

func TestMeetingHandler_OptionalBodies(t *testing.T) {
	env := newMHEnv(t)

	// generate and confirm are valid without any body (and with an empty one).
	require.Equal(t, http.StatusAccepted, env.do(http.MethodPost, "/meetings/m1/generate", "").Code)
	require.False(t, env.svc.lastGen.ForceOverwrite)
	require.Equal(t, http.StatusOK, env.do(http.MethodPost, "/meetings/m1/confirm", "").Code)
	require.Empty(t, env.svc.lastConf.ConfirmNote)

	// A malformed optional body is still the client's error.
	require.Equal(t, http.StatusBadRequest, env.do(http.MethodPost, "/meetings/m1/generate", `{bad`).Code)
	require.Equal(t, http.StatusBadRequest, env.do(http.MethodPost, "/meetings/m1/confirm", `{bad`).Code)
}

func TestMeetingHandler_BadBodyIsBadRequestAndNeverReachesTheService(t *testing.T) {
	for _, tc := range []struct{ method, path string }{
		{http.MethodPost, "/meetings"},
		{http.MethodPut, "/meetings/m1"},
		{http.MethodPost, "/meetings/m1/archive"},
		{http.MethodPost, "/meetings/m1/action-items"},
		{http.MethodPut, "/meetings/m1/action-items/a1"},
		{http.MethodPost, "/meetings/m1/risks"},
		{http.MethodPut, "/meetings/m1/risks/r1"},
	} {
		t.Run(tc.method+" "+tc.path, func(t *testing.T) {
			env := newMHEnv(t)
			w := env.do(tc.method, tc.path, `{not json`)
			require.Equal(t, http.StatusBadRequest, w.Code, w.Body.String())
			require.Zero(t, env.svc.calls)
		})
	}
}

func TestMeetingHandler_ListEnvelopeAndFilter(t *testing.T) {
	env := newMHEnv(t)
	env.svc.list = &types.MeetingListResult{Total: 0, Page: 2, PageSize: 5} // nil Items

	w := env.do(http.MethodGet, "/meetings?page=2&page_size=5&status=generated&keyword=weknora&date_from=2026-01-01", "")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	body := mhJSON(t, w)
	require.Equal(t, true, body["success"])
	require.Equal(t, []any{}, body["data"], "an empty page must serialise as [] not null")
	require.EqualValues(t, 0, body["total"])
	require.EqualValues(t, 2, body["page"])
	require.EqualValues(t, 5, body["page_size"])

	f := env.svc.lastList
	require.Equal(t, 2, f.Page)
	require.Equal(t, 5, f.PageSize)
	require.Equal(t, types.MeetingStatusGenerated, f.Status)
	require.Equal(t, "weknora", f.Keyword)
	require.Equal(t, "2026-01-01", f.DateFrom)

	require.Equal(t, http.StatusBadRequest, env.do(http.MethodGet, "/meetings?page=abc", "").Code)
}

func TestMeetingHandler_ErrorMapping(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want int
	}{
		{"meeting not found", types.ErrMeetingNotFound, http.StatusNotFound},
		{"action item not found", types.ErrMeetingActionItemNotFound, http.StatusNotFound},
		{"risk not found", types.ErrMeetingRiskNotFound, http.StatusNotFound},
		{"invalid input", fmt.Errorf("%w: title is required", types.ErrMeetingInvalidInput), http.StatusBadRequest},
		{"transcript empty", types.ErrMeetingTranscriptEmpty, http.StatusBadRequest},
		{"transcript too long", types.ErrMeetingTranscriptTooLong, http.StatusBadRequest},
		{"invalid state", types.ErrMeetingInvalidState, http.StatusConflict},
		{"generating", types.ErrMeetingGenerating, http.StatusConflict},
		{"archiving", types.ErrMeetingArchiving, http.StatusConflict},
		{"not confirmed", types.ErrMeetingNotConfirmed, http.StatusConflict},
		{"manual edits", types.ErrMeetingHasManualEdits, http.StatusConflict},
		{"stale generation", types.ErrMeetingStaleGeneration, http.StatusConflict},
		{"wrapped sentinel", fmt.Errorf("load: %w", types.ErrMeetingNotFound), http.StatusNotFound},
		{"app error passes through", apperrors.NewForbiddenError("no write access"), http.StatusForbidden},
		{"service unavailable app error", apperrors.NewServiceUnavailableError("down"), http.StatusServiceUnavailable},
		{"unknown becomes 500", errors.New("pq: connection refused host=10.0.0.5"), http.StatusInternalServerError},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			env := newMHEnv(t)
			env.svc.err = tc.err
			w := env.do(http.MethodGet, "/meetings/m1", "")
			require.Equal(t, tc.want, w.Code, w.Body.String())
			require.NotContains(t, w.Body.String(), "10.0.0.5", "internal details must not leak")
		})
	}
}

func TestMeetingHandler_CreatorLookup(t *testing.T) {
	t.Run("returns the creator", func(t *testing.T) {
		env := newMHEnv(t)
		env.svc.meeting = &types.Meeting{ID: "m1", CreatedBy: "bob"}
		body := mhJSON(t, env.do(http.MethodGet, "/lookup/m1", ""))
		require.Equal(t, "bob", body["creator"])
		require.Equal(t, "<nil>", body["err"])
		require.Equal(t, "m1", env.svc.lastID)
	})
	t.Run("missing meeting maps to ErrResourceNotFound", func(t *testing.T) {
		env := newMHEnv(t)
		env.svc.err = types.ErrMeetingNotFound
		body := mhJSON(t, env.do(http.MethodGet, "/lookup/zz", ""))
		require.Equal(t, middleware.ErrResourceNotFound.Error(), body["err"])
	})
	t.Run("lookup failure is not mistaken for not found", func(t *testing.T) {
		env := newMHEnv(t)
		env.svc.err = errors.New("db down")
		body := mhJSON(t, env.do(http.MethodGet, "/lookup/m1", ""))
		require.Equal(t, "db down", body["err"])
	})
}

func TestMeetingHandler_Archive(t *testing.T) {
	const kbBody = `{"knowledge_base_id":"kb1","folder_path":"a/b","extra_tag_names":["x"]}`

	t.Run("own knowledge base: the editor grant reaches the service", func(t *testing.T) {
		env := newMHEnv(t)
		env.kbs["kb1"] = &types.KnowledgeBase{ID: "kb1", TenantID: 1}
		w := env.do(http.MethodPost, "/meetings/m1/archive", kbBody)
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		require.Equal(t, 1, env.svc.calls)
		require.Equal(t, "m1", env.svc.lastID)
		require.Equal(t, "kb1", env.svc.lastArch.KnowledgeBaseID)
		require.Equal(t, "a/b", env.svc.lastArch.FolderPath)
		require.Equal(t, []string{"x"}, env.svc.lastArch.ExtraTagNames)
		require.True(t, access.HasKBGrant(env.svc.lastCtx, "kb1", 1, types.OrgRoleEditor),
			"the service must receive the resolved KB write grant")
		require.False(t, access.HasKBGrant(env.svc.lastCtx, "other", 1, types.OrgRoleEditor),
			"the grant must be bound to the requested KB")
	})

	t.Run("blank id is a bad request", func(t *testing.T) {
		env := newMHEnv(t)
		w := env.do(http.MethodPost, "/meetings/m1/archive", `{"knowledge_base_id":"  "}`)
		require.Equal(t, http.StatusBadRequest, w.Code, w.Body.String())
		require.Zero(t, env.svc.calls)
	})

	t.Run("unknown knowledge base is 404", func(t *testing.T) {
		env := newMHEnv(t)
		w := env.do(http.MethodPost, "/meetings/m1/archive", kbBody)
		require.Equal(t, http.StatusNotFound, w.Code, w.Body.String())
		require.Zero(t, env.svc.calls)
	})

	t.Run("another tenant's knowledge base is 404, same as a missing one", func(t *testing.T) {
		env := newMHEnv(t) // the share stub even grants the caller viewer access
		env.kbs["kb1"] = &types.KnowledgeBase{ID: "kb1", TenantID: 2}
		w := env.do(http.MethodPost, "/meetings/m1/archive", kbBody)
		require.Equal(t, http.StatusNotFound, w.Code, w.Body.String())
		require.Zero(t, env.svc.calls)

		missing := env.do(http.MethodPost, "/meetings/m1/archive", `{"knowledge_base_id":"nope"}`)
		require.Equal(t, http.StatusNotFound, missing.Code)
		require.JSONEq(t, missing.Body.String(), w.Body.String(),
			"a foreign KB must be indistinguishable from a missing one")
	})

	t.Run("service conflict is 409", func(t *testing.T) {
		env := newMHEnv(t)
		env.kbs["kb1"] = &types.KnowledgeBase{ID: "kb1", TenantID: 1}
		env.svc.err = types.ErrMeetingNotConfirmed
		w := env.do(http.MethodPost, "/meetings/m1/archive", kbBody)
		require.Equal(t, http.StatusConflict, w.Code, w.Body.String())
		require.Contains(t, w.Body.String(), "confirmed")
	})
}
