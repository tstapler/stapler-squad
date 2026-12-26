package headless

// sessionTotal is the CLI's running spend and token count for a session. It is
// stored in the session transcript and restored by --resume, so one call's cost
// is the difference from the previous total.
type sessionTotal struct {
	costUSD float64
	tokens  int64
}

// callPlan is one call's argv plus what is needed to record its outcome.
type callPlan struct {
	args         []string
	resumeID     string // "" for a call that starts a session
	base         sessionTotal
	model        string
	systemPrompt string
	settled      bool // a result event was recorded
}

// tokenCounts covers both spellings in a result event: "usage" (this call) and
// "modelUsage" (the session so far).
type tokenCounts struct {
	In         int64 `json:"input_tokens"`
	Out        int64 `json:"output_tokens"`
	CacheWrite int64 `json:"cache_creation_input_tokens"`
	CacheRead  int64 `json:"cache_read_input_tokens"`
}

type modelTokenCounts struct {
	In         int64 `json:"inputTokens"`
	Out        int64 `json:"outputTokens"`
	CacheWrite int64 `json:"cacheCreationInputTokens"`
	CacheRead  int64 `json:"cacheReadInputTokens"`
}

func (r resultEvent) sessionTotal() sessionTotal {
	t := sessionTotal{costUSD: r.CostUSD}
	for _, m := range r.ModelUsage {
		t.tokens += m.In + m.Out + m.CacheWrite + m.CacheRead
	}
	return t
}

// settle records a call's result event and returns that call's own cost. priced
// is false when the session total cannot be split: another call moved it in the
// meantime, or the CLI did not restore the earlier total.
func (p *Pool) settle(key FeatureKey, plan *callPlan, result resultEvent) (usd float64, priced bool) {
	plan.settled = true
	total := result.sessionTotal()

	p.mu.Lock()
	defer p.mu.Unlock()
	state, ok := p.sessions[key]

	if plan.resumeID == "" {
		if ok && !result.IsError && result.SessionID != "" {
			state.sessionID, state.total = result.SessionID, total
			state.model, state.systemPrompt = plan.model, plan.systemPrompt
		}
		return total.costUSD, true
	}
	if !ok || state.sessionID != plan.resumeID {
		return 0, false
	}
	if state.total != plan.base {
		state.sessionID, state.callCount = "", 0
		return 0, false
	}
	u := result.Usage
	callTokens := u.In + u.Out + u.CacheWrite + u.CacheRead
	if total.costUSD < plan.base.costUSD || total.tokens < plan.base.tokens+callTokens {
		// A total that was not restored is no baseline for the next call either.
		state.sessionID, state.callCount = "", 0
		return 0, false
	}
	state.total = total
	return total.costUSD - plan.base.costUSD, true
}

// dropSession forgets a resumed session whose call ended without a result
// event: its running total is unknown, so the next call starts a new one.
func (p *Pool) dropSession(key FeatureKey, sessionID string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if state, ok := p.sessions[key]; ok && sessionID != "" && state.sessionID == sessionID {
		state.sessionID, state.callCount = "", 0
	}
}
