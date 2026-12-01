package display

// cdp.go drives the CDP stream manager through a session's lifecycle. The manager is
// created by InitCDP and started/stopped alongside the tmux session so each session owns
// a dedicated CDP port.
//
// Three-phase startup:
//  1. AllocateCDPPort — allocates a free TCP port and writes Chrome wrapper
//     scripts. Called BEFORE the tmux session is created so CDP_PORT and the
//     updated PATH (containing the wrapper directory) can be injected via
//     ExtraEnv at new-session time. The agent process inherits CDP_PORT from
//     the start so Chrome launches with --remote-debugging-port set correctly.
//  2. StartCDP — starts the polling/screencast goroutine. Called AFTER the
//     tmux session is live so Chrome has had a chance to start.
//  3. StopCDP — cancels goroutines and cleans up. Called on destroy.

import (
	"context"
	"fmt"
	"os"

	"github.com/tstapler/stapler-squad/config"
	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/session/cdp"
)

// BrowserPassthroughEnabled reports whether browser passthrough is on, through
// either the "browser-passthrough" feature flag or the explicit config field.
func BrowserPassthroughEnabled(appCfg *config.Config) bool {
	return appCfg.BrowserPassthrough.IsEnabled() || appCfg.GetFeatureFlag("browser-passthrough")
}

// InitCDP creates the CDPStreamManager for this session using the
// application config. Browser passthrough is enabled when either the feature
// flag or the explicit config field is set. If disabled or Chrome is not found,
// a no-op manager is returned.
func (d Display) InitCDP(appCfg *config.Config) {
	cfg := &appCfg.BrowserPassthrough
	if !BrowserPassthroughEnabled(appCfg) {
		d.state.cdp = cdp.New(cdp.CDPConfig{})
		return
	}
	deps := cdp.CheckDependencies()
	if !deps.Available {
		log.Info("cdp: Chrome not found, using noop manager",
			"reason", deps.Reason,
			"session", d.host.StableID(),
		)
		d.state.cdp = cdp.New(cdp.CDPConfig{})
		return
	}
	cdpCfg := cfg.CDP.CDPConfigOrDefault()
	d.state.cdp = cdp.New(cdp.CDPConfig{
		SessionID:           d.host.StableID(),
		ChromePath:          deps.ChromePath,
		ScreencastQuality:   cdpCfg.ScreencastQuality,
		ScreencastMaxWidth:  cdpCfg.ScreencastMaxWidth,
		ScreencastMaxHeight: cdpCfg.ScreencastMaxHeight,
		ScreencastMaxFPS:    cdpCfg.ScreencastMaxFPS,
	})
}

// CDPManager returns the CDPStreamManager for this session.
// Non-nil after InitCDP — returns a no-op manager when Chrome
// is unavailable.
func (d Display) CDPManager() cdp.CDPStreamManager {
	return d.state.cdp
}

// CDPDisplayEnv returns the extra environment variable strings to inject into
// the tmux session for CDP:
//   - "CDP_PORT=<N>" — the allocated CDP debugging port
//   - "PATH=<wrapperDir>:<original PATH>" — prepends the wrapper script dir so
//     Chrome launcher scripts resolve to our wrappers, not the real binary
//
// Returns nil if CDP is unavailable or if Allocate has not been called yet.
func (d Display) CDPDisplayEnv() []string {
	if d.state.cdp == nil {
		return nil
	}
	port := d.state.cdp.Port()
	if port == 0 {
		return nil
	}
	wrapperDir := d.state.cdp.WrapperDir()
	if wrapperDir == "" {
		return nil
	}

	var envs []string
	envs = append(envs, fmt.Sprintf("CDP_PORT=%d", port))

	// Prepend wrapper dir to PATH so any Chrome launch command in the session
	// picks up our wrapper that injects --remote-debugging-port.
	originalPath := os.Getenv("PATH")
	if originalPath != "" {
		envs = append(envs, fmt.Sprintf("PATH=%s:%s", wrapperDir, originalPath))
	} else {
		envs = append(envs, fmt.Sprintf("PATH=%s", wrapperDir))
	}
	return envs
}

// AllocateCDPPort allocates the CDP port and writes wrapper scripts.
// Called BEFORE tmuxManager.Start() so CDP_PORT can be injected into the
// new-session command via ExtraEnv. Non-fatal: logs a warning on failure.
func (d Display) AllocateCDPPort() {
	if d.state.cdp == nil {
		return
	}

	// Register the state-change callback before any transitions can fire.
	d.state.cdp.SetStateChangeCallback(func(state cdp.CDPState) {
		d.host.NotifyStateChange("cdp_state_changed")
	})

	if err := d.state.cdp.Allocate(); err != nil {
		log.Warn("failed to allocate CDP port (non-fatal)", "session", d.host.Title(), "err", err)
	}
}

// StartCDP starts the CDP polling/screencast goroutine.
// Called AFTER tmuxManager.Start() so the agent already has CDP_PORT in its
// environment from the ExtraEnv injection done in startLocked. Non-fatal.
func (d Display) StartCDP(ctx context.Context) {
	if d.state.cdp == nil {
		return
	}
	if d.state.cdp.Port() == 0 {
		// Allocate was never called or failed; nothing to start.
		return
	}

	if err := d.state.cdp.Start(ctx); err != nil {
		log.Warn("failed to start CDP stream (non-fatal)", "session", d.host.Title(), "err", err)
		return
	}

	log.Info("CDP stream started", "session", d.host.Title(), "port", d.state.cdp.Port())
}

// StopCDP stops the CDP subsystem for this session.
func (d Display) StopCDP() {
	if d.state.cdp == nil {
		return
	}
	d.state.cdp.Stop()
}
