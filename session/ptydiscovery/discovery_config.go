package ptydiscovery

import "time"

// DiscoveryMode controls what instances are discovered and how they can be interacted with
type DiscoveryMode int

const (
	// DiscoveryModeManaged discovers only squad-managed sessions (default, safest)
	DiscoveryModeManaged DiscoveryMode = iota

	// DiscoveryModeExtended discovers managed + external instances in read-only mode
	DiscoveryModeExtended

	// DiscoveryModeFull discovers all instances with attach capability (power user mode)
	DiscoveryModeFull
)

func (dm DiscoveryMode) String() string {
	switch dm {
	case DiscoveryModeManaged:
		return "managed"
	case DiscoveryModeExtended:
		return "extended"
	case DiscoveryModeFull:
		return "full"
	default:
		return "unknown"
	}
}

// PTYDiscoveryConfig controls PTY discovery scope and behavior
type PTYDiscoveryConfig struct {
	// Primary tmux server socket for squad-managed sessions
	// Empty string means use the default tmux server
	PrimarySocket string

	// ExternalSockets are additional tmux servers to scan for external instances
	// Only used when Mode is Extended or Full
	ExternalSockets []string

	// Mode controls discovery scope and permissions
	Mode DiscoveryMode

	// ManagedPrefix is the tmux session prefix for squad-managed sessions
	// Default: "staplersquad_"
	ManagedPrefix string

	// DiscoverExternal enables discovery of non-prefixed Claude instances
	// Automatically enabled for Extended and Full modes
	DiscoverExternal bool

	// AllowExternalAttach permits attaching to external instances
	// Only effective in Full mode
	AllowExternalAttach bool

	// RequireConfirmation requires user confirmation for external operations
	// Recommended to keep true for safety
	RequireConfirmation bool

	// DiscoveryInterval controls how often to refresh discovery
	DiscoveryInterval time.Duration

	// ParallelDiscovery enables parallel scanning of multiple tmux servers
	ParallelDiscovery bool
}

// DefaultPTYDiscoveryConfig returns the default discovery configuration
func DefaultPTYDiscoveryConfig() PTYDiscoveryConfig {
	return PTYDiscoveryConfig{
		PrimarySocket:       "",
		ExternalSockets:     []string{},
		Mode:                DiscoveryModeManaged,
		ManagedPrefix:       "staplersquad_",
		DiscoverExternal:    false,
		AllowExternalAttach: false,
		RequireConfirmation: true,
		DiscoveryInterval:   5 * time.Second,
		ParallelDiscovery:   true,
	}
}

// ShouldDiscoverExternal returns true if external instances should be discovered
func (c *PTYDiscoveryConfig) ShouldDiscoverExternal() bool {
	return c.DiscoverExternal || c.Mode >= DiscoveryModeExtended
}

// CanAttachExternal returns true if attaching to external instances is allowed
func (c *PTYDiscoveryConfig) CanAttachExternal() bool {
	return c.AllowExternalAttach && c.Mode == DiscoveryModeFull
}
