package peertunnel

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

const routesFileName = "peer_routes.json"

// Routes remembers, per paired host id, the command that reaches it, so the server dials a
// tunnelled peer the same way the operator paired it. The file lives in the config directory
// (0600): it holds a command line, not a credential.
type Routes struct {
	path string
	mu   sync.Mutex
}

// NewRoutes returns the route store under dir.
func NewRoutes(dir string) *Routes { return &Routes{path: filepath.Join(dir, routesFileName)} }

func (r *Routes) read() (map[string][]string, error) {
	raw, err := os.ReadFile(r.path)
	if errors.Is(err, os.ErrNotExist) {
		return map[string][]string{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read peer routes: %w", err)
	}
	m := map[string][]string{}
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, fmt.Errorf("decode peer routes: %w", err)
	}
	return m, nil
}

// Lookup returns the tunnel command for hostID. Unreadable files read as "no route" so a
// damaged file cannot block direct peers.
func (r *Routes) Lookup(hostID string) ([]string, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	m, err := r.read()
	if err != nil {
		return nil, false
	}
	argv, ok := m[hostID]
	return argv, ok && len(argv) > 0
}

// Save records (or with empty argv removes) the route for hostID.
func (r *Routes) Save(hostID string, argv []string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	m, err := r.read()
	if err != nil {
		return err
	}
	if len(argv) == 0 {
		delete(m, hostID)
	} else {
		m[hostID] = argv
	}
	raw, err := json.Marshal(m)
	if err != nil {
		return fmt.Errorf("encode peer routes: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(r.path), 0o700); err != nil {
		return fmt.Errorf("create routes dir: %w", err)
	}
	tmp := r.path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return fmt.Errorf("write peer routes: %w", err)
	}
	return os.Rename(tmp, r.path)
}
