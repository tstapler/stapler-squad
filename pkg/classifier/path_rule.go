package classifier

// PathTarget is the part of a tool call a PathRule decides on.
type PathTarget struct {
	ToolName  string
	ToolInput map[string]interface{}
	Cwd       string
	RepoRoot  string
}

// PathRule matches a file tool call by the path it targets, for pattern syntaxes that
// need more than FilePattern's regex over tool_input["file_path"].
type PathRule struct {
	// Spec is the pattern as written, for listings and change detection.
	Spec  string
	Match func(PathTarget) bool
}

func (r Rule) matchesPath(payload PermissionRequestPayload, ctx ClassificationContext) bool {
	cwd := ctx.Cwd
	if cwd == "" {
		cwd = payload.Cwd
	}
	return r.Path.Match(PathTarget{ToolName: payload.ToolName, ToolInput: payload.ToolInput, Cwd: cwd, RepoRoot: ctx.RepoRoot})
}
