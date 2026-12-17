package remoteregistry

import "errors"

// ErrKindDisabled reports that a saved remote's kind is behind a feature flag (ssh_command_remotes or
// ssh_config_remotes) that is off. The remote stays saved and listed; only connecting through it is refused.
var ErrKindDisabled = errors.New("remote kind is disabled by its feature flag")

// Errors returned by the Registry.
var (
	// ErrUnknownKind reports a remote kind with no remotespec row or no registered Factory.
	ErrUnknownKind = errors.New("unknown remote kind")
	// ErrUnknownRemote reports a remote name the registry can neither look up nor find cached.
	ErrUnknownRemote = errors.New("no such remote")
	// ErrRegistryClosed reports a lookup after CloseAll.
	ErrRegistryClosed = errors.New("remote registry is closed")
	// ErrEvictedDuringBuild reports that the remote was evicted while its transport was being built; the stale
	// build is discarded and the caller should look the remote up again.
	ErrEvictedDuringBuild = errors.New("remote was evicted while its transport was being built")
)
