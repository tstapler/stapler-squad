package flagsvc

import (
	"github.com/tstapler/stapler-squad/config"
	"github.com/tstapler/stapler-squad/server/services/featureflags"
)

// MoveFlagReader reads the two config-only move flags from the live config on every call, so a
// config.json edit applies without rebuilding the readers that hold it. It satisfies
// sessionmove.FlagReader and peertrust.FlagReader.
type MoveFlagReader struct {
	// Config returns the current config; config.LoadConfig in production.
	Config func() *config.Config
}

// SessionMoveEnabled reports the session_move flag.
func (r MoveFlagReader) SessionMoveEnabled() bool {
	return r.Config().GetFeatureFlagWithDefault(featureflags.SessionMoveFlagName, false)
}

// PeerWriteChannelEnabled reports the peer_write_channel flag.
func (r MoveFlagReader) PeerWriteChannelEnabled() bool {
	return r.Config().GetFeatureFlagWithDefault(featureflags.PeerWriteChannelFlagName, false)
}
