package api

import (
	"context"
	"sync"
	"unicode/utf8"

	"github.com/Tencent/WeKnora/internal/types"
)

// UsageRecord is one model call handed to the meter.
type UsageRecord struct {
	Model     string
	Kind      string
	Estimated bool
	Usage     types.TokenUsage
}

var (
	usageSinkMu sync.RWMutex
	usageSink   func(context.Context, UsageRecord)
)

// SetUsageSink installs the process-wide meter. A nil sink disables recording.
func SetUsageSink(fn func(context.Context, UsageRecord)) {
	usageSinkMu.Lock()
	usageSink = fn
	usageSinkMu.Unlock()
}

// RecordUsage forwards a finished model call to the meter when one is installed.
func RecordUsage(ctx context.Context, model, kind string, estimated bool, usage *types.TokenUsage) {
	if usage == nil {
		return
	}
	usageSinkMu.RLock()
	fn := usageSink
	usageSinkMu.RUnlock()
	if fn == nil {
		return
	}
	fn(ctx, UsageRecord{Model: model, Kind: kind, Estimated: estimated, Usage: *usage})
}

// EstimateTextTokens uses the same rune/4 rule as the tracing estimate.
func EstimateTextTokens(texts []string) int {
	total := 0
	for _, text := range texts {
		runes := utf8.RuneCountInString(text)
		if runes == 0 {
			continue
		}
		total += runes/4 + 1
	}
	return total
}
