package credfiles

import (
	"regexp"
	"slices"
	"strings"
)

// Two tiers of names. In an ordinary project only the files that are secrets by name
// are hidden (an environment file, a private key, a package-manager login); under a
// dot-directory of home every credential-looking name is.
var (
	privateKeys   = []string{"id_rsa", "id_dsa", "id_ecdsa", "id_ed25519"}
	loginFiles    = []string{".netrc", "_netrc", ".npmrc", ".pypirc", ".git-credentials"}
	strictNames   = []string{".envrc", "credentials", "kubeconfig", ".pgpass"}
	backupSuffix  = []string{".bak", ".old", ".orig", ".save", ".swp", ".tmp", ".backup", "~"}
	exampleSuffix = []string{".example", ".sample", ".template", ".dist", ".defaults", ".tmpl"}
	keyExtensions = []string{".pem", ".key", ".p12", ".pfx", ".ppk", ".jks", ".keystore", ".kdbx"}
	shortName     = regexp.MustCompile(`^([^~.]{1,6})~[0-9]+(\.[^.]*)?$`)
	allShortStems = stems(append(append(slices.Clone(privateKeys), loginFiles...), ".env"))
	strictStems   = stems(strictNames)
)

// Secret reports whether one path component names a secret file. strict is for paths
// under a dot-directory of home, where every credential-looking name counts.
func Secret(component string, strict bool) bool {
	f := Fold(component)
	if f == "" {
		return false
	}
	base := stripBackups(f)
	if isExample(base) {
		return false
	}
	if isEnv(base) || isPrivateKey(base) || slices.Contains(loginFiles, base) || shortStem(f, allShortStems) {
		return true
	}
	if !strict {
		return privateByName(base)
	}
	return hasStrictName(base) || strings.HasSuffix(base, ".kubeconfig") ||
		slices.ContainsFunc(keyExtensions, func(e string) bool { return strings.HasSuffix(base, e) }) ||
		shortStem(f, strictStems)
}

// hasStrictName matches a strict name alone or followed by a suffix (credentials.json, kubeconfig-prod).
func hasStrictName(base string) bool {
	return slices.ContainsFunc(strictNames, func(n string) bool {
		return base == n || (strings.HasPrefix(base, n) && strings.ContainsRune("._-", rune(base[len(n)])))
	})
}

// SecretPath reports whether any component of a path names a secret file, so what is
// hidden in a listing is also refused when asked for by its path.
func SecretPath(components []string, strict bool) bool {
	return slices.ContainsFunc(components, func(c string) bool { return Secret(c, strict) })
}

func stripBackups(f string) string {
	for {
		trimmed := f
		for _, s := range backupSuffix {
			trimmed = strings.TrimSuffix(trimmed, s)
		}
		if trimmed == f || trimmed == "" {
			return f
		}
		f = trimmed
	}
}

func isExample(base string) bool {
	return slices.ContainsFunc(exampleSuffix, func(s string) bool { return strings.HasSuffix(base, s) })
}

// isEnv reports whether the name is an environment file: .env, .env.local, .env_local,
// .env-local, prod.env.
func isEnv(base string) bool {
	if base == ".env" || strings.HasSuffix(base, ".env") {
		return true
	}
	return strings.HasPrefix(base, ".env") && len(base) > 4 && strings.ContainsRune("._-~", rune(base[4]))
}

// isPrivateKey reports whether the name is a private key of the id_* family, with a
// backup or per-account suffix (id_rsa.bak, id_rsa_work), but not its public half.
func isPrivateKey(base string) bool {
	for _, k := range privateKeys {
		if base == k || (strings.HasPrefix(base, k) && len(base) > len(k) && strings.ContainsRune(".-_", rune(base[len(k)])) &&
			!strings.HasSuffix(base, ".pub")) {
			return true
		}
	}
	return false
}

// privateByName reports a key or certificate file that says it is private.
func privateByName(base string) bool {
	if !slices.ContainsFunc(keyExtensions, func(e string) bool { return strings.HasSuffix(base, e) }) {
		return false
	}
	return strings.Contains(base, "private") || strings.Contains(base, "privkey") || strings.Contains(base, "_priv")
}

func shortStem(f string, list []string) bool {
	m := shortName.FindStringSubmatch(f)
	return m != nil && slices.Contains(list, m[1])
}

// stems are what the 8.3 short names of names start with.
func stems(names []string) []string {
	out := make([]string, 0, len(names))
	for _, n := range names {
		s := strings.ReplaceAll(strings.TrimLeft(n, "._"), ".", "")
		out = append(out, s[:min(len(s), 6)])
	}
	return out
}
