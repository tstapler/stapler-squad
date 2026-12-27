package github

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"github.com/tstapler/stapler-squad/config"
	"github.com/zalando/go-keyring"
)

// Headless hosts have no Secret Service, so every keyring write fails with a
// D-Bus error. The file store below keeps accounts working there: a 0600 JSON
// file in the config dir, consulted only when the keyring cannot answer.

const keychainFileName = "github-credentials.json"

func keychainFilePath() (string, error) {
	dir, err := config.GetConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, keychainFileName), nil
}

func readKeychainFile() (map[string]string, error) {
	path, err := keychainFilePath()
	if err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return map[string]string{}, nil
	}
	if err != nil {
		return nil, err
	}
	m := map[string]string{}
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, err
	}
	return m, nil
}

func writeKeychainFile(m map[string]string) error {
	path, err := keychainFilePath()
	if err != nil {
		return err
	}
	raw, err := json.Marshal(m)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp := path + ".tmp"
	_ = os.Remove(tmp) // WriteFile does not tighten the mode of an existing file
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		return err
	}
	// Rename keeps the temp file's 0600, but a pre-existing tmp could have
	// looser bits; enforce explicitly.
	return os.Chmod(path, 0o600)
}

func fileKey(service, key string) string { return service + "/" + key }

// fileStoreGet returns the file-stored value, or keyring.ErrNotFound.
func fileStoreGet(service, key string) (string, error) {
	m, err := readKeychainFile()
	if err != nil {
		return "", keyring.ErrNotFound
	}
	if v, ok := m[fileKey(service, key)]; ok {
		return v, nil
	}
	return "", keyring.ErrNotFound
}

func fileStoreSet(service, key, value string) error {
	m, err := readKeychainFile()
	if err != nil {
		return err
	}
	m[fileKey(service, key)] = value
	return writeKeychainFile(m)
}

// fileStoreDelete reports whether an entry was present and removed.
func fileStoreDelete(service, key string) bool {
	m, err := readKeychainFile()
	if err != nil {
		return false
	}
	if _, ok := m[fileKey(service, key)]; ok {
		delete(m, fileKey(service, key))
		return writeKeychainFile(m) == nil
	}
	return false
}
