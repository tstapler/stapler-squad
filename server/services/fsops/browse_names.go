package fsops

import (
	"os/user"
	"path/filepath"
	"slices"
	"strings"

	"github.com/tstapler/stapler-squad/pkg/credfiles"
)

// homeDotAllowed are the dot entries directly under home that may be browsed; every
// other one is closed.
var homeDotAllowed = [][]string{{".dotfiles"}, {".vim"}}

// homeClosedNames are non-dot entries directly under home that hold application data.
var homeClosedNames = []string{"Library", "AppData"}

// systemTrees and sharedDirs are never accepted as session roots: nothing under the
// first, nor the second themselves (a project inside them is fine).
var (
	systemTrees = []string{
		"/etc", "/proc", "/sys", "/dev", "/usr", "/bin", "/sbin", "/lib", "/lib32", "/lib64", "/boot", "/root", "/run",
		"/var/log", "/var/lib", "/var/spool", "/var/mail", "/var/run", "/var/lock", "/var/cache", "/var/db", "/var/root",
		"/private/etc", "/private/var/log", "/private/var/db", "/private/var/root",
	}
	sharedDirs = []string{
		"/", "/tmp", "/var", "/var/tmp", "/home", "/Users", "/mnt", "/media", "/opt", "/srv", "/Volumes",
		"/private", "/private/tmp", "/private/var",
	}
	// defaultUserTrees hold other users' homes; the targets of links under home may not lead there.
	defaultUserTrees = []string{"/home", "/Users"}
)

// removableMediaTrees are the mount points of the current user's removable and external
// disks (udisks, desktop automounters). They sit under /run or /media, which are system
// or shared areas, and are exempt from both the system-tree refusal and the ownership
// rule, since the file systems on them (NTFS, exFAT, SMB, NFS) often report another owner.
func removableMediaTrees() []string {
	u, err := user.Current()
	if err != nil {
		return nil
	}
	return mediaTreesFor(u.Username)
}

// mediaTreesFor names the mount points of one user; a name that could stand for another path is none.
func mediaTreesFor(name string) []string {
	if name == "" || name == "." || name == ".." || strings.ContainsAny(name, `/\`) {
		return nil
	}
	return []string{filepath.Join("/run/media", name), filepath.Join("/media", name)}
}

// homeEntryClosed reports whether the first entry under home (comps are the
// components below it) is closed.
func homeEntryClosed(comps []string) bool {
	if len(comps) == 0 {
		return false
	}
	folded := make([]string, len(comps))
	for i, c := range comps {
		folded[i] = credfiles.Fold(c)
	}
	if slices.ContainsFunc(homeClosedNames, func(n string) bool { return credfiles.Fold(n) == folded[0] }) {
		return true
	}
	if !strings.HasPrefix(folded[0], ".") {
		return false
	}
	return !slices.ContainsFunc(homeDotAllowed, func(allowed []string) bool {
		return len(folded) >= len(allowed) && slices.Equal(allowed, folded[:len(allowed)])
	})
}
