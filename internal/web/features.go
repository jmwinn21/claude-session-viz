package web

// Feature is a view or a section of one that Settings can hide (config.toml: hide = ["cost.hours"]).
// Every front end reads the list from /api/settings, the terminal UI from the config.
type Feature struct {
	ID    string `json:"id"`
	View  string `json:"view"`
	Label string `json:"label"`
}

var Features = []Feature{
	{"sessions.heatmap", "Sessions", "Activity heatmap"},
	{"sessions.model", "Sessions", "Model and skills in the list"},
	{"sessions.task", "Sessions", "Task type in the list and the Session view"},
	{"sessions.search", "Sessions", "Search prompts as you type (3+ letters)"},
	{"session.cost", "Session", "Cost of each prompt"},
	{"session.context", "Session", "Context and cost chart"},
	{"session.replay", "Session", "Replay slider"},
	{"session.related", "Session", "Topics and related sessions"},
	{"note.totals", "Note", "Time and cost totals"},
	{"view.live", "Live", "Live view"},
	{"live.burn", "Live", "Burn rate"},
	{"view.cost", "Cost", "Cost view"},
	{"cost.day", "Cost", "Cost per day"},
	{"cost.cache", "Cost", "Cache hits per day"},
	{"cost.hours", "Cost", "Cost by hour of the week"},
	{"cost.project", "Cost", "Cost per project"},
	{"cost.model", "Cost", "Cost per model"},
	{"cost.prompts", "Cost", "Most expensive prompts"},
	{"cost.top", "Cost", "Most expensive sessions"},
	{"view.tools", "Tools", "Tools view"},
	{"tools.skills", "Tools", "Skills and slash commands"},
	{"tools.flow", "Tools", "Tool flow"},
	{"tools.bash", "Tools", "Most-run shell commands and most-touched files"},
	{"view.explore", "Explore", "Explore view"},
	{"explore.lanes", "Explore", "Project swimlanes"},
	{"explore.compare", "Explore", "Compare two sessions"},
	{"view.insights", "Insights", "Insights view"},
	{"insights.trends", "Insights", "This week against last week"},
	{"insights.tasks", "Insights", "Task types and unclassified sessions"},
	{"insights.repeats", "Insights", "Prompts worth a skill"},
	{"insights.allow", "Insights", "Permission allowlist suggestions"},
	{"insights.failures", "Insights", "Failing tool calls"},
	{"view.graph", "Graph", "Graph view"},
	{"range.presets", "Dates", "Quick ranges: 7, 30, 90 days, this month"},
	{"range.url", "Dates", "Keep the dates in the page address (browser and desktop)"},
	{"ui.press", "Look", "Buttons shrink a little when pressed (browser and desktop)"},
}
