package session

import (
	"github.com/tstapler/stapler-squad/session/artifacts"
	"github.com/tstapler/stapler-squad/session/instance"
)

// FindInstanceByHistoryPath returns the title of the session whose JSONL
// history file matches filePath. Returns ("", false) if not found.
// Reads each instance's published snapshot: the HistoryLinker and other writers change
// HistoryFilePath and Title from other goroutines.
func FindInstanceByHistoryPath(instances []*instance.Instance, filePath string) (string, bool) {
	for _, inst := range instances {
		if snap := inst.Snapshot(); snap.HistoryFilePath == filePath {
			return snap.Title, true
		}
	}
	return "", false
}

// InstanceInfoSlice converts a slice of live Instances to the lightweight
// InstanceInfo type used by ArtifactExtractor.SeedOffsets.
func InstanceInfoSlice(instances []*instance.Instance) []artifacts.InstanceInfo {
	out := make([]artifacts.InstanceInfo, 0, len(instances))
	for _, inst := range instances {
		snap := inst.Snapshot()
		out = append(out, artifacts.InstanceInfo{
			Title:           snap.Title,
			HistoryFilePath: snap.HistoryFilePath,
		})
	}
	return out
}
