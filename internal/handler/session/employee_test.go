package session

import (
	"testing"

	"github.com/Tencent/WeKnora/internal/agent/tools"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
)

func TestIsEmployee(t *testing.T) {
	require.True(t, isEmployee(types.TenantRoleEmployee))
	for _, role := range []types.TenantRole{
		types.TenantRoleViewer, types.TenantRoleContributor, types.TenantRoleAdmin, types.TenantRoleOwner, "",
	} {
		require.False(t, isEmployee(role), "role %q", role)
	}
}

func TestSanitizeEmployeeRequestDropsScopeWideningFields(t *testing.T) {
	req := &CreateKnowledgeQARequest{
		Query:               "how do I file expenses?",
		AgentID:             "agent-1",
		KnowledgeBaseIDs:    []string{"kb-secret"},
		KnowledgeIDs:        []string{"k-secret"},
		TagIDs:              []string{"tag"},
		MentionedItems:      []MentionedItemRequest{{ID: "kb-secret", Type: "kb"}},
		MCPServiceIDs:       []string{"mcp"},
		SkillNames:          []string{"skill"},
		Images:              []ImageAttachment{{}},
		AttachmentUploads:   []AttachmentUpload{{FileName: "a.txt"}},
		AttachmentIDs:       []string{"att"},
		LocalBrowserEnabled: true,
		WebSearchEnabled:    true,
		SummaryModelID:      "model",
		PageContext:         &types.PageContext{},
		AssistantAccess:     types.AssistantAccessAutoWrite,
		QuestionOrigin:      &types.QuestionOrigin{},
		DisableTitle:        true,
		Channel:             "web",
	}
	require.NoError(t, sanitizeEmployeeRequest(req))

	require.Equal(t, "how do I file expenses?", req.Query)
	require.Equal(t, "agent-1", req.AgentID)
	require.True(t, req.DisableTitle)
	require.Equal(t, "web", req.Channel)
	require.Empty(t, req.KnowledgeBaseIDs)
	require.Empty(t, req.KnowledgeIDs)
	require.Empty(t, req.TagIDs)
	require.Empty(t, req.MentionedItems)
	require.Empty(t, req.MCPServiceIDs)
	require.Empty(t, req.SkillNames)
	require.Empty(t, req.Images)
	require.Empty(t, req.AttachmentUploads)
	require.Empty(t, req.AttachmentIDs)
	require.False(t, req.LocalBrowserEnabled)
	require.False(t, req.WebSearchEnabled)
	require.Empty(t, req.SummaryModelID)
	require.Nil(t, req.PageContext)
	require.Empty(t, req.AssistantAccess)
	require.Nil(t, req.QuestionOrigin)
}

func TestSanitizeEmployeeRequestRequiresOwnWorkspaceAgent(t *testing.T) {
	require.Error(t, sanitizeEmployeeRequest(&CreateKnowledgeQARequest{Query: "hi"}),
		"a run without an agent would fall back to the unrestricted default")
	require.Error(t, sanitizeEmployeeRequest(&CreateKnowledgeQARequest{AgentID: "a", AgentSourceTenantID: 9}),
		"shared agents from other workspaces are outside the employee boundary")
}

func TestRestrictAgentForEmployeeRejectsAgentsNotOpenedToEmployees(t *testing.T) {
	_, err := restrictAgentForEmployee(nil)
	require.Error(t, err)
	_, err = restrictAgentForEmployee(&types.CustomAgent{ID: "a"})
	require.Error(t, err)
}

func TestRestrictAgentForEmployeeLimitsToolsAndCapabilities(t *testing.T) {
	memoryOn := true
	stored := &types.CustomAgent{
		ID: "a",
		Config: types.CustomAgentConfig{
			EmployeeRunnable: true,
			AllowedTools: []string{
				tools.ToolSearchKnowledge, tools.ToolWikiReadPage, tools.ToolWikiWritePage,
				tools.ToolDatabaseQuery, tools.ToolSearchKnowledge, "execute_skill_script",
			},
			MCPSelectionMode:    "all",
			MCPServices:         []string{"mcp-1"},
			SkillsSelectionMode: "all",
			SelectedSkills:      []string{"s"},
			SandboxConfigID:     "sandbox",
			MemoryEnabled:       &memoryOn,
			AccessLevel:         types.AssistantAccessAutoWrite,
			ImageUploadEnabled:  true,
			AudioUploadEnabled:  true,
			DataAnalysisEnabled: true,
		},
	}

	got, err := restrictAgentForEmployee(stored)
	require.NoError(t, err)

	require.Equal(t, []string{tools.ToolSearchKnowledge, tools.ToolWikiReadPage}, got.Config.AllowedTools)
	require.Equal(t, "none", got.Config.MCPSelectionMode)
	require.Empty(t, got.Config.MCPServices)
	require.Equal(t, "none", got.Config.SkillsSelectionMode)
	require.Empty(t, got.Config.SelectedSkills)
	require.Empty(t, got.Config.SandboxConfigID)
	require.NotNil(t, got.Config.MemoryEnabled)
	require.False(t, *got.Config.MemoryEnabled)
	require.Equal(t, types.AssistantAccessReadOnly, got.Config.AccessLevel)
	require.False(t, got.Config.ImageUploadEnabled)
	require.False(t, got.Config.AudioUploadEnabled)
	require.False(t, got.Config.DataAnalysisEnabled)

	// The stored agent keeps its full configuration for the owner.
	require.Len(t, stored.Config.AllowedTools, 6)
	require.Equal(t, "all", stored.Config.MCPSelectionMode)
	require.True(t, *stored.Config.MemoryEnabled)
	require.Equal(t, types.AssistantAccessAutoWrite, stored.Config.AccessLevel)
}

func TestRestrictAgentForEmployeeNeverLeavesAnEmptyAllowlist(t *testing.T) {
	// An empty allowlist means "defaults" downstream, and the defaults are wider.
	for _, allowed := range [][]string{nil, {tools.ToolWikiWritePage, tools.ToolDatabaseQuery}} {
		got, err := restrictAgentForEmployee(&types.CustomAgent{
			Config: types.CustomAgentConfig{EmployeeRunnable: true, AllowedTools: allowed},
		})
		require.NoError(t, err)
		require.Equal(t, []string{tools.ToolSearchKnowledge}, got.Config.AllowedTools)
	}
}
