package handler

import (
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
)

func TestEmployeeAgentSummariesOnlyListsOpenedAgentsWithDisplayFieldsOnly(t *testing.T) {
	agents := []*types.CustomAgent{
		nil,
		{ID: "private", Name: "Internal"},
		{
			ID: "open", Name: "FAQ", Description: "ask me", Avatar: "bot",
			Config: types.CustomAgentConfig{
				EmployeeRunnable: true,
				AgentMode:        "quick-answer",
				SystemPrompt:     "secret prompt",
				KnowledgeBases:   []string{"kb-1"},
			},
		},
	}
	got := employeeAgentSummaries(agents)
	require.Equal(t, []EmployeeAgentSummary{
		{ID: "open", Name: "FAQ", Description: "ask me", Avatar: "bot", AgentMode: "quick-answer"},
	}, got)
	require.NotNil(t, employeeAgentSummaries(nil), "an empty list must serialise as [] not null")
}
