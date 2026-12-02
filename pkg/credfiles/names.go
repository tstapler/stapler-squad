package credfiles

import (
	"slices"
	"strings"
)

// Two tiers of names. In an ordinary project only the files that are secrets by name
// are hidden (an environment file, a private key, a package-manager login); under a
// credential dot-directory of home every credential-looking name is.

func privateKeys() []string { return []string{"id_rsa", "id_dsa", "id_ecdsa", "id_ed25519"} }

func loginFiles() []string {
	return []string{".netrc", "_netrc", ".npmrc", ".pypirc", ".git-credentials"}
}

func strictNames() []string { return []string{".envrc", "credentials", "kubeconfig", ".pgpass"} }

func keyExtensions() []string {
	return []string{".pem", ".key", ".p12", ".pfx", ".ppk", ".jks", ".keystore", ".kdbx"}
}

// Secret reports whether one path component names a secret file. strict is for paths
// under a credential dot-directory of home, where every credential-looking name counts.
func Secret(component string, strict bool) bool {
	f := Fold(component)
	if f == "" {
		return false
	}
	base := stripBackups(f)
	if isExample(base) {
		return false
	}
	if isEnv(base) || isPrivateKey(base) || slices.Contains(loginFiles(), base) || shortStem(f, shortStems(false)) {
		return true
	}
	if !strict {
		return privateByName(base)
	}
	return hasStrictName(base) || strings.HasSuffix(base, ".kubeconfig") || hasKeyExtension(base) ||
		shortStem(f, shortStems(true))
}

// SecretPath reports whether any component of a path names a secret file, so what is
// hidden in a listing is also refused when asked for by its path.
func SecretPath(components []string, strict bool) bool {
	return slices.ContainsFunc(components, func(c string) bool { return Secret(c, strict) })
}

func hasKeyExtension(base string) bool {
	return slices.ContainsFunc(keyExtensions(), func(e string) bool { return strings.HasSuffix(base, e) })
}

func stripBackups(f string) string {
	for {
		trimmed := f
		for _, s := range []string{".bak", ".old", ".orig", ".save", ".swp", ".tmp", ".backup", "~"} {
			trimmed = strings.TrimSuffix(trimmed, s)
		}
		if trimmed == f || trimmed == "" {
			return f
		}
		f = trimmed
	}
}

func isExample(base string) bool {
	return slices.ContainsFunc([]string{".example", ".sample", ".template", ".dist", ".defaults", ".tmpl"},
		func(s string) bool { return strings.HasSuffix(base, s) })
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
	for _, k := range privateKeys() {
		if base == k || hasSeparatedSuffix(base, k, ".-_") && !strings.HasSuffix(base, ".pub") {
			return true
		}
	}
	return false
}

func hasSeparatedSuffix(base, name, separators string) bool {
	return strings.HasPrefix(base, name) && len(base) > len(name) && strings.ContainsRune(separators, rune(base[len(name)]))
}

// hasStrictName matches a strict name alone or followed by a suffix (credentials.json, kubeconfig-prod).
func hasStrictName(base string) bool {
	return slices.ContainsFunc(strictNames(), func(n string) bool {
		return base == n || hasSeparatedSuffix(base, n, "._-")
	})
}

// privateByName reports a key or certificate file that says it is private.
func privateByName(base string) bool {
	if !hasKeyExtension(base) {
		return false
	}
	return strings.Contains(base, "private") || strings.Contains(base, "privkey") || strings.Contains(base, "_priv")
}

// shortStem recognises an 8.3 short name (NPMRC~1, ID_RSA~1.BAK) whose stem is in list.
func shortStem(f string, list []string) bool {
	stem, rest, ok := strings.Cut(f, "~")
	if !ok || stem == "" || len(stem) > 6 || strings.Contains(stem, ".") || !slices.Contains(list, stem) {
		return false
	}
	digits := strings.TrimLeft(rest, "0123456789")
	return len(digits) < len(rest) && (digits == "" || strings.HasPrefix(digits, ".") && strings.Count(digits, ".") == 1)
}

// shortStems are what the 8.3 short names of the secret names start with.
func shortStems(strict bool) []string {
	names := slices.Concat(privateKeys(), loginFiles(), []string{".env"})
	if strict {
		names = strictNames()
	}
	out := make([]string, 0, len(names))
	for _, n := range names {
		s := strings.ReplaceAll(strings.TrimLeft(n, "._"), ".", "")
		out = append(out, s[:min(len(s), 6)])
	}
	return out
}
