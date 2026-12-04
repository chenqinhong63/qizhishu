package session

import (
	"slices"

	"github.com/Tencent/WeKnora/internal/agent/tools"
	"github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
)

// Employees are question-answer-only members. They may talk to agents that the
// workspace owner explicitly marked as employee-runnable, and that is all: the
// run cannot reach beyond what that agent was configured to search, cannot
// change anything, and cannot be steered at other knowledge bases by the client.
//
// The checks live here, on the server, because the web UI hides these
// controls but a hand-made request does not have to respect the UI.

// employeeAllowedTools is the retrieval-only tool set an employee run may use.
// It deliberately leaves out document readers and listers (they return whole
// source documents), conversation search, and everything that writes: wiki
// edits, sandbox, shell, skills, MCP and database access.
var employeeAllowedTools = []string{
	tools.ToolThinking,
	tools.ToolAskUser,
	tools.ToolSearchKnowledge,
	tools.ToolQueryKnowledgeGraph,
	tools.ToolWikiReadPage,
	tools.ToolWikiSearch,
}

// isEmployee reports whether the authenticated caller holds the employee role.
func isEmployee(role types.TenantRole) bool {
	return role == types.TenantRoleEmployee
}

// sanitizeEmployeeRequest drops everything in a chat request that lets the
// client widen what the run can see or do. Knowledge scope comes only from
// the agent's own configuration.
func sanitizeEmployeeRequest(req *CreateKnowledgeQARequest) error {
	if req.AgentID == "" {
		return errors.NewBadRequestError("an agent is required")
	}
	if req.AgentSourceTenantID != 0 {
		return errors.NewForbiddenError("shared agents are not available to this role")
	}
	req.KnowledgeBaseIDs = nil
	req.KnowledgeIDs = nil
	req.TagIDs = nil
	req.MentionedItems = nil
	req.MCPServiceIDs = nil
	req.SkillNames = nil
	req.Images = nil
	req.AttachmentUploads = nil
	req.AttachmentIDs = nil
	req.LocalBrowserEnabled = false
	req.WebSearchEnabled = false
	req.SummaryModelID = ""
	req.PageContext = nil
	req.AssistantAccess = ""
	req.QuestionOrigin = nil
	req.SuggestionAttribution = nil
	return nil
}

// restrictAgentForEmployee returns the agent an employee run actually uses: a
// copy limited to retrieval, or an error when the agent is not available to
// employees. The stored agent is never modified.
func restrictAgentForEmployee(agent *types.CustomAgent) (*types.CustomAgent, error) {
	if agent == nil || !agent.Config.EmployeeRunnable {
		return nil, errors.NewForbiddenError("this agent is not available to your role")
	}
	restricted := *agent
	cfg := agent.Config

	// Keep only retrieval tools the agent already had.
	var allowed []string
	for _, name := range tools.NormalizeAllowedTools(cfg.AllowedTools) {
		if slices.Contains(employeeAllowedTools, name) && !slices.Contains(allowed, name) {
			allowed = append(allowed, name)
		}
	}
	if len(allowed) == 0 {
		// An empty allowlist means "use the defaults" elsewhere, and the
		// defaults include document readers, so never leave it empty.
		allowed = []string{tools.ToolSearchKnowledge}
	}
	cfg.AllowedTools = allowed

	cfg.MCPSelectionMode = "none"
	cfg.MCPServices = nil
	cfg.SkillsSelectionMode = "none"
	cfg.SelectedSkills = nil
	cfg.SandboxConfigID = ""
	memoryOff := false
	cfg.MemoryEnabled = &memoryOff
	cfg.AccessLevel = types.AssistantAccessReadOnly
	cfg.ImageUploadEnabled = false
	cfg.AudioUploadEnabled = false
	cfg.DataAnalysisEnabled = false

	restricted.Config = cfg
	return &restricted, nil
}
