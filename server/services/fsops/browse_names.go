package fsops

import (
	"slices"
	"strings"
	"unicode"
)

// credentialPaths are home-relative locations that are never browsable, session
// roots included. Files are matched by identity (os.SameFile), so a link or hard link
// to one is refused too and letter case on a case-insensitive volume does not matter.
var credentialPaths = []string{
	".ssh", ".gnupg", ".aws", ".azure", ".kube", ".docker", ".netrc", ".git-credentials",
	".npmrc", ".pypirc", ".password-store", ".claude", ".claude.json", ".codex", ".gemini",
	".vault-token", ".pgpass", ".my.cnf", ".terraform.d", ".terraformrc", ".m2/settings.xml",
	".cargo/credentials", ".cargo/credentials.toml", ".bash_history", ".zsh_history",
	".python_history", ".psql_history", ".mysql_history", ".node_repl_history",
	".config/gcloud", ".config/gh", ".config/op", ".config/1Password", ".config/rclone",
	".config/sops", ".config/opencode", ".config/google-chrome", ".config/chromium",
	".mozilla", ".local/share/keyrings", "Library/Keychains",
}

// credentialNames are file names that hold secrets wherever they are found (a session
// root, a dotfiles repository), compared after foldName.
var credentialNames = []string{
	".npmrc", ".pypirc", ".netrc", ".git-credentials", ".envrc", "credentials",
	"id_rsa", "id_dsa", "id_ecdsa", "id_ed25519",
}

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

// foldName reduces a file name the way the file systems that treat several spellings
// as one do: case, invisible format characters, an alternate-data-stream suffix and
// trailing dots and spaces do not tell names apart.
func foldName(name string) string {
	var b strings.Builder
	for _, r := range name {
		if unicode.Is(unicode.Cf, r) {
			continue
		}
		b.WriteRune(unicode.ToLower(r))
	}
	folded := b.String()
	if i := strings.IndexByte(folded, ':'); i >= 0 {
		folded = folded[:i]
	}
	return strings.TrimRight(folded, ". ")
}

// isEnvName reports whether the (folded) name is an environment file: .env, .env.local, prod.env.
func isEnvName(folded string) bool {
	return folded == ".env" || strings.HasPrefix(folded, ".env.") || strings.HasSuffix(folded, ".env")
}

// secretName reports whether a path whose components are comps names a secret file:
// an environment file anywhere along it, or a credential file name at its end.
func secretName(comps []string) bool {
	for i, comp := range comps {
		folded := foldName(comp)
		if isEnvName(folded) || (i == len(comps)-1 && slices.Contains(credentialNames, folded)) {
			return true
		}
	}
	return false
}

// homeEntryClosed reports whether the first entry under home (comps are the
// components below it) is closed.
func homeEntryClosed(comps []string) bool {
	if len(comps) == 0 {
		return false
	}
	folded := make([]string, len(comps))
	for i, c := range comps {
		folded[i] = foldName(c)
	}
	if slices.ContainsFunc(homeClosedNames, func(n string) bool { return foldName(n) == folded[0] }) {
		return true
	}
	if !strings.HasPrefix(folded[0], ".") {
		return false
	}
	return !slices.ContainsFunc(homeDotAllowed, func(allowed []string) bool {
		return len(folded) >= len(allowed) && slices.Equal(allowed, folded[:len(allowed)])
	})
}
