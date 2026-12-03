package router

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"

	"github.com/hibiken/asynq"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

type fakeMeetingTaskService struct {
	interfaces.MeetingService
	runErr    error
	runCalls  []*types.MeetingExtractPayload
	failCalls []string
	failErr   error
}

func (f *fakeMeetingTaskService) RunExtraction(_ context.Context, p *types.MeetingExtractPayload) error {
	f.runCalls = append(f.runCalls, p)
	return f.runErr
}

func (f *fakeMeetingTaskService) MarkExtractionFailed(_ context.Context, p *types.MeetingExtractPayload, reason string) error {
	f.failCalls = append(f.failCalls, p.MeetingID+"|"+reason)
	return f.failErr
}

func meetingTask(t *testing.T, p types.MeetingExtractPayload) *asynq.Task {
	t.Helper()
	body, err := json.Marshal(p)
	require.NoError(t, err)
	return asynq.NewTask(types.TypeMeetingExtract, body)
}

func TestMeetingExtractHandler_WrapsPermanentFailuresWithSkipRetry(t *testing.T) {
	payload := types.MeetingExtractPayload{TenantID: 7, MeetingID: "m-1", GenerationVersion: 2, ModelID: "model"}

	t.Run("success passes the decoded payload through", func(t *testing.T) {
		svc := &fakeMeetingTaskService{}
		require.NoError(t, newMeetingExtractHandler(svc)(context.Background(), meetingTask(t, payload)))
		require.Len(t, svc.runCalls, 1)
		assert.Equal(t, payload.MeetingID, svc.runCalls[0].MeetingID)
		assert.Equal(t, uint64(7), svc.runCalls[0].TenantID)
		assert.Equal(t, 2, svc.runCalls[0].GenerationVersion)
	})

	t.Run("a permanent failure must not be retried", func(t *testing.T) {
		permanent := fmt.Errorf("%w: %w", service.ErrMeetingTaskPermanent, service.ErrMeetingExtractTruncated)
		svc := &fakeMeetingTaskService{runErr: permanent}
		err := newMeetingExtractHandler(svc)(context.Background(), meetingTask(t, payload))
		require.Error(t, err)
		assert.ErrorIs(t, err, asynq.SkipRetry)
		assert.ErrorIs(t, err, service.ErrMeetingExtractTruncated, "the cause stays visible in the queue UI")
	})

	t.Run("a transient failure is retried", func(t *testing.T) {
		svc := &fakeMeetingTaskService{runErr: errors.New("429 rate limited")}
		err := newMeetingExtractHandler(svc)(context.Background(), meetingTask(t, payload))
		require.Error(t, err)
		assert.NotErrorIs(t, err, asynq.SkipRetry)
	})

	t.Run("an undecodable payload is dropped without retry", func(t *testing.T) {
		svc := &fakeMeetingTaskService{}
		err := newMeetingExtractHandler(svc)(context.Background(), asynq.NewTask(types.TypeMeetingExtract, []byte("{not json")))
		require.Error(t, err)
		assert.ErrorIs(t, err, asynq.SkipRetry)
		assert.Empty(t, svc.runCalls)
	})
}

func TestMeetingDeadLetterFailer(t *testing.T) {
	payload := types.MeetingExtractPayload{TenantID: 7, MeetingID: "m-1", GenerationVersion: 2}

	t.Run("fails the meeting after the retry budget is spent", func(t *testing.T) {
		svc := &fakeMeetingTaskService{}
		cb := newMeetingDeadLetterFailer(svc)
		require.NotNil(t, cb)
		cb(context.Background(), meetingTask(t, payload), errors.New("503 upstream"))
		assert.Equal(t, []string{"m-1|503 upstream"}, svc.failCalls)
	})

	t.Run("ignores other task types, skipped retries and bad payloads", func(t *testing.T) {
		svc := &fakeMeetingTaskService{}
		cb := newMeetingDeadLetterFailer(svc)
		body, _ := json.Marshal(payload)
		cb(context.Background(), asynq.NewTask(types.TypeMemoryExtract, body), errors.New("x"))
		cb(context.Background(), meetingTask(t, payload), fmt.Errorf("permanent: %w", asynq.SkipRetry))
		cb(context.Background(), asynq.NewTask(types.TypeMeetingExtract, []byte("{bad")), errors.New("x"))
		cb(context.Background(), asynq.NewTask(types.TypeMeetingExtract, []byte(`{"tenant_id":7}`)), errors.New("x"))
		cb(context.Background(), nil, errors.New("x"))
		cb(context.Background(), meetingTask(t, payload), nil)
		assert.Empty(t, svc.failCalls)
	})

	t.Run("a failing callback never panics the worker", func(t *testing.T) {
		svc := &fakeMeetingTaskService{failErr: errors.New("db down")}
		cb := newMeetingDeadLetterFailer(svc)
		assert.NotPanics(t, func() { cb(context.Background(), meetingTask(t, payload), errors.New("x")) })
	})

	t.Run("no service means no callback", func(t *testing.T) {
		assert.Nil(t, newMeetingDeadLetterFailer(nil))
	})
}

func TestCombineDeadLetterCallbacks(t *testing.T) {
	assert.Nil(t, combineDeadLetterCallbacks())
	assert.Nil(t, combineDeadLetterCallbacks(nil, nil))

	var order []string
	a := func(context.Context, *asynq.Task, error) { order = append(order, "a") }
	b := func(context.Context, *asynq.Task, error) { order = append(order, "b") }

	single := combineDeadLetterCallbacks(nil, a, nil)
	require.NotNil(t, single)
	single(context.Background(), nil, nil)
	assert.Equal(t, []string{"a"}, order)

	order = nil
	both := combineDeadLetterCallbacks(a, nil, b)
	require.NotNil(t, both)
	both(context.Background(), nil, nil)
	assert.Equal(t, []string{"a", "b"}, order, "every callback runs, in order")
}
