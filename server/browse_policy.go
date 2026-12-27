package server

import (
	"os"
	"path/filepath"

	"github.com/tstapler/stapler-squad/config"
	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/server/services/fsops"
	"github.com/tstapler/stapler-squad/session/instance"
)

// newBrowsePolicy opens, beyond the home directory, what the UI has to reach:
// session workspaces, attachment uploads (of every workspace, so links written under
// another one keep working) and the new-project directory.
func newBrowsePolicy(cfg *config.Config, instances func() []*instance.Instance) fsops.BrowsePolicy {
	var fixed, private []string
	if dir, err := config.GetConfigDir(); err != nil {
		log.Error("[Server] cannot resolve config dir for the browse policy", "err", err)
	} else {
		private = append(private, dir)
	}
	for _, resolve := range []func() (string, error){
		cfg.BacklogAttachmentDirOrDefault, cfg.WorkflowAttachmentDirOrDefault, cfg.NewProjectBaseDirOrDefault,
	} {
		if dir, err := resolve(); err == nil {
			fixed = append(fixed, dir)
		}
	}
	return fsops.BrowsePolicy{
		PrivateDirs: private,
		Roots: func() []string {
			return append(append(sessionDirs(instances), fixed...), attachmentDirs()...)
		},
	}
}

// attachmentDirs are the attachment directories of the default, named and numbered
// workspaces under ~/.stapler-squad.
func attachmentDirs() []string {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	state := filepath.Join(home, ".stapler-squad")
	var dirs []string
	for _, name := range []string{config.BacklogAttachmentDirName, config.WorkflowAttachmentDirName} {
		for _, pattern := range []string{
			filepath.Join(state, name),
			filepath.Join(state, "workspaces", "*", name),
			filepath.Join(state, "instances", "*", name),
		} {
			matches, _ := filepath.Glob(pattern) // the pattern is fixed, so it cannot be malformed
			dirs = append(dirs, matches...)
		}
	}
	return dirs
}

func liveInstances(deps *ServerDependencies) func() []*instance.Instance {
	if deps.ReviewQueuePoller == nil {
		return nil
	}
	return deps.ReviewQueuePoller.GetInstances
}

func sessionDirs(instances func() []*instance.Instance) []string {
	if instances == nil {
		return nil
	}
	seen := map[string]bool{"": true}
	var dirs []string
	for _, inst := range instances() {
		ws := inst.Workspace()
		for _, d := range []string{ws.RepoRoot, ws.ActiveDir, ws.WorktreeDir} {
			if !seen[d] {
				seen[d] = true
				dirs = append(dirs, d)
			}
		}
	}
	return dirs
}
