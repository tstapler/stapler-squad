package display

// vnc.go drives the VNC process manager through a session's lifecycle. The manager is
// created by InitVNC and started/stopped alongside the tmux session so each session owns
// a dedicated virtual display.
//
// Two-phase startup:
//   1. StartVNCDisplay — allocates the X display and starts Xvfb. Called BEFORE
//      the tmux session is created so DISPLAY=:<N> can be injected via ExtraEnv
//      at new-session time. The agent process inherits the correct DISPLAY from
//      the start rather than relying on a post-hoc `tmux setenv` call.
//   2. StartVNCServer — starts x11vnc and the window tracker. Called AFTER the
//      tmux session is live.

import (
	"context"

	"github.com/tstapler/stapler-squad/config"
	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/session/vnc"
)

// InitVNC creates the VNCProcessManager for this session using the application config.
// Browser passthrough is enabled when either the feature flag or the explicit config field is set.
// If disabled or deps are unavailable, a no-op manager is returned.
func (d Display) InitVNC(appCfg *config.Config) {
	cfg := &appCfg.BrowserPassthrough
	if !BrowserPassthroughEnabled(appCfg) {
		d.state.vnc = vnc.New(vnc.VNCConfig{})
		return
	}
	vncCfg := vnc.DefaultVNCConfig()
	vncCfg.SessionID = d.host.StableID()
	if cfg.DisplayBase > 0 {
		vncCfg.DisplayBase = cfg.DisplayBase
	}
	if cfg.DisplayRangeMax > 0 {
		vncCfg.DisplayRangeMax = cfg.DisplayRangeMax
	}
	if cfg.Resolution != "" {
		vncCfg.Resolution = cfg.Resolution
	}
	d.state.vnc = vnc.New(vncCfg)
}

// VNCManager returns the VNCProcessManager for this session.
// Non-nil after InitVNC — returns a no-op manager on unsupported platforms.
func (d Display) VNCManager() vnc.VNCProcessManager {
	return d.state.vnc
}

// VNCDisplayEnv returns the DISPLAY environment variable assignment for this
// session's display, e.g. "DISPLAY=:101" or "DISPLAY=:0". Returns "" if no
// display is available (VNC unavailable or StartDisplay not yet called).
func (d Display) VNCDisplayEnv() string {
	if d.state.vnc == nil {
		return ""
	}
	return d.state.vnc.DisplayEnv()
}

// StartVNCDisplay allocates the X display and starts Xvfb.
// Called BEFORE tmuxManager.Start() so DISPLAY can be injected into the
// new-session command via ExtraEnv. Non-fatal: logs a warning on failure.
func (d Display) StartVNCDisplay(ctx context.Context) {
	if d.state.vnc == nil {
		return
	}

	// Register the state-change callback before any state transitions can fire.
	d.state.vnc.SetStateChangeCallback(func(state vnc.VNCState) {
		d.host.NotifyStateChange("vnc_state_changed")
	})

	if err := d.state.vnc.StartDisplay(ctx); err != nil {
		log.Warn("failed to start VNC display (non-fatal)", "session", d.host.Title(), "err", err)
	}
}

// StartVNCServer starts x11vnc and the window tracker goroutine.
// Called AFTER tmuxManager.Start() so the agent already has DISPLAY in its
// environment from the new-session injection done in startLocked. Non-fatal.
func (d Display) StartVNCServer(ctx context.Context) {
	if d.state.vnc == nil {
		return
	}

	if err := d.state.vnc.StartServer(ctx); err != nil {
		log.Warn("failed to start VNC server (non-fatal)", "session", d.host.Title(), "err", err)
		return
	}

	displayN := d.state.vnc.DisplayNumber()
	log.Info("VNC server started", "session", d.host.Title(), "display", displayN)
}

// StopVNC stops the VNC subsystem for this session.
// Must be called before KillSession() so x11vnc exits before Xvfb.
func (d Display) StopVNC() {
	if d.state.vnc == nil {
		return
	}
	d.state.vnc.Stop()
}
