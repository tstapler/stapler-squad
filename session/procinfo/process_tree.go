package procinfo

import (
	"bytes"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/shirou/gopsutil/v4/process"
)

// ParentPID returns the parent of pid.
func (p *ProcessInspector) ParentPID(pid int32) (int32, error) {
	// One read on Linux; gopsutil reads several files per process.
	if fields, ok := statFields(pid); ok {
		ppid, err := strconv.ParseInt(fields[1], 10, 32)
		if err == nil {
			return int32(ppid), nil
		}
	}
	proc, err := process.NewProcess(pid)
	if err != nil {
		return 0, fmt.Errorf("process %d not found: %w", pid, err)
	}
	ppid, err := proc.Ppid()
	if err != nil {
		return 0, fmt.Errorf("cannot get parent of pid %d: %w", pid, err)
	}
	return ppid, nil
}

// Environ returns pid's environment. It fails on platforms gopsutil cannot read it on (macOS).
func (p *ProcessInspector) Environ(pid int32) ([]string, error) {
	proc, err := process.NewProcess(pid)
	if err != nil {
		return nil, fmt.Errorf("process %d not found: %w", pid, err)
	}
	env, err := proc.Environ()
	if err != nil {
		return nil, fmt.Errorf("cannot read environment of pid %d: %w", pid, err)
	}
	return env, nil
}

// StartToken returns the kernel start time of pid in clock ticks since boot
// (field 22 of /proc/<pid>/stat). ok is false where there is no procfs.
func (p *ProcessInspector) StartToken(pid int32) (string, bool) {
	fields, ok := statFields(pid)
	if !ok {
		return "", false
	}
	return fields[19], true
}

// statFields returns /proc/<pid>/stat from field 3 (state) on.
func statFields(pid int32) ([]string, bool) {
	data, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return nil, false
	}
	// The command name (field 2) may contain spaces, so count from its closing paren.
	fields := strings.Fields(string(data[bytes.LastIndexByte(data, ')')+1:]))
	return fields, len(fields) >= 20
}
