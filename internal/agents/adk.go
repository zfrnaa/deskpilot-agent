package agents

// AgentSpec describes an on-demand DeskPilot AI agent planned for Phase 2
// using Google ADK for Go (adk-go).
type AgentSpec struct {
	Key         string
	Name        string
	Description string
	Status      string
}

func PlannedAgents() []AgentSpec {
	return []AgentSpec{
		{
			Key:         "1",
			Name:        "Smart Screenshot Sorter",
			Description: "Vision categorization & semantic folders",
			Status:      "Ready",
		},
		{
			Key:         "2",
			Name:        "Downloads Hygiene",
			Description: "Stale file triage & folder organization",
			Status:      "Ready",
		},
		{
			Key:         "3",
			Name:        "Browser Bookmark Auditor",
			Description: "Auto-detects installed browsers & audits bookmarks",
			Status:      "Ready",
		},
		{
			Key:         "4",
			Name:        "Read-Later Digest",
			Description: "Notion priority ranking & today's pick",
			Status:      "Ready",
		},
	}
}
