package router

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/hibiken/asynq"

	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/middleware/asynqdl"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// newMeetingExtractHandler adapts MeetingService.RunExtraction to an asynq
// handler. Failures that retrying cannot fix are wrapped with asynq.SkipRetry
// here, not in the service: the service has already moved the meeting to
// failed for those, so another attempt would only repeat the model calls.
func newMeetingExtractHandler(svc interfaces.MeetingService) func(context.Context, *asynq.Task) error {
	return func(ctx context.Context, t *asynq.Task) error {
		var payload types.MeetingExtractPayload
		if err := json.Unmarshal(t.Payload(), &payload); err != nil {
			// An undecodable payload names no meeting, so there is nothing to
			// fail and nothing a retry could fix.
			return fmt.Errorf("unmarshal meeting extract payload: %w: %w", err, asynq.SkipRetry)
		}
		err := svc.RunExtraction(ctx, &payload)
		if err != nil && service.IsMeetingTaskPermanent(err) {
			return fmt.Errorf("%w: %w", err, asynq.SkipRetry)
		}
		return err
	}
}

// newMeetingDeadLetterFailer flips a meeting whose extraction exhausted its
// retry budget from generating to failed. Without it the meeting would stay in
// generating until the next generate request takes it over after
// MeetingGenerationStaleAfter, and the UI would poll a task that is gone.
func newMeetingDeadLetterFailer(svc interfaces.MeetingService) asynqdl.OnDeadLetter {
	if svc == nil {
		return nil
	}
	return func(ctx context.Context, t *asynq.Task, taskErr error) {
		if t == nil || taskErr == nil || t.Type() != types.TypeMeetingExtract {
			return
		}
		// A permanent failure already recorded itself before returning.
		if errors.Is(taskErr, asynq.SkipRetry) {
			return
		}
		var payload types.MeetingExtractPayload
		if err := json.Unmarshal(t.Payload(), &payload); err != nil || payload.MeetingID == "" {
			return
		}
		if err := svc.MarkExtractionFailed(ctx, &payload, taskErr.Error()); err != nil {
			logger.Warnf(ctx, "dead-letter callback: could not fail meeting %s: %v", payload.MeetingID, err)
			return
		}
		logger.Infof(ctx, "dead-letter callback: marked meeting %s generation v%d as failed",
			payload.MeetingID, payload.GenerationVersion)
	}
}

// combineDeadLetterCallbacks runs every non-nil callback in order. Each one
// filters on the task type itself, so they do not interfere.
func combineDeadLetterCallbacks(callbacks ...asynqdl.OnDeadLetter) asynqdl.OnDeadLetter {
	active := make([]asynqdl.OnDeadLetter, 0, len(callbacks))
	for _, cb := range callbacks {
		if cb != nil {
			active = append(active, cb)
		}
	}
	switch len(active) {
	case 0:
		return nil
	case 1:
		return active[0]
	}
	return func(ctx context.Context, t *asynq.Task, taskErr error) {
		for _, cb := range active {
			cb(ctx, t, taskErr)
		}
	}
}
