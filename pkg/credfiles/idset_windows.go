//go:build windows

package credfiles

import "os"

// idSet keeps the infos themselves: Windows file identity is only comparable with os.SameFile,
// so a lookup is linear in the number of credential files (documented limit).
type idSet struct{ list []os.FileInfo }

func (s *idSet) add(info os.FileInfo) { s.list = append(s.list, info) }

func (s *idSet) has(info os.FileInfo) bool {
	for _, o := range s.list {
		if os.SameFile(info, o) {
			return true
		}
	}
	return false
}

// multiplyLinked: link counts are not read here, so every file is compared.
func multiplyLinked(os.FileInfo) bool { return true }

// deviceOf: devices are not read here, so no file is ruled out by its device.
func deviceOf(os.FileInfo) (uint64, bool) { return 0, false }
