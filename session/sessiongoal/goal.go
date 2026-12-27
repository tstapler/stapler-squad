// Package sessiongoal holds a session's goal and task tree, and the cached copy a live
// session serves. session/instance holds a State by value and hands it out from Goal().
// It never imports session/instance or server.
package sessiongoal

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/tstapler/stapler-squad/session/ptyio"
)

// Goal and task status constants.
const (
	GoalStatusIdle    = "idle"
	GoalStatusWorking = "working"
	GoalStatusBlocked = "blocked"
	GoalStatusDone    = "done"

	TaskStatusPending    = "pending"
	TaskStatusInProgress = "in_progress"
	TaskStatusDone       = "done"
	TaskStatusBlocked    = "blocked"

	maxGoalTasks = 50
	maxTaskDepth = 3
)

// TaskNode represents a single task in the goal's task tree.
type TaskNode struct {
	ID       string     `json:"id"`
	Title    string     `json:"title"`
	Status   string     `json:"status"`
	Children []TaskNode `json:"children,omitempty"`
}

// SessionGoalData holds the goal state for a session, including the task tree.
type SessionGoalData struct {
	UUID        string     `json:"uuid"`
	SessionUUID string     `json:"session_uuid"`
	Goal        string     `json:"goal"`
	Status      string     `json:"status"`
	Tasks       []TaskNode `json:"tasks,omitempty"`
	SetBy       string     `json:"set_by,omitempty"`
	UpdatedAt   time.Time  `json:"updated_at"`
}

// State is one session's cached goal, held by value on the session. The zero value has no goal.
type State struct {
	cache ptyio.Locked[*SessionGoalData]
}

// Get returns a thread-safe shallow copy of the cached SessionGoalData (nil if not set).
// A copy is returned so callers cannot mutate the shared struct.
func (s *State) Get() *SessionGoalData {
	var result *SessionGoalData
	s.cache.Read(func(g *SessionGoalData) {
		if g != nil {
			goalCopy := *g // shallow copy — Tasks slice is immutable after set
			result = &goalCopy
		}
	})
	return result
}

// SetCached atomically replaces the cached goal; it does not persist.
func (s *State) SetCached(g *SessionGoalData) {
	s.cache.Write(func(sg **SessionGoalData) {
		*sg = g
	})
}

// TasksTotal returns the total count of all tasks (including nested children) in the goal.
func (g *SessionGoalData) TasksTotal() int { return countTasksTotal(g.Tasks) }

// TasksDone returns the count of all tasks with status "done" (including nested children).
func (g *SessionGoalData) TasksDone() int { return countTasksDone(g.Tasks) }

func countTasksTotal(nodes []TaskNode) int {
	n := len(nodes)
	for _, t := range nodes {
		n += countTasksTotal(t.Children)
	}
	return n
}

func countTasksDone(nodes []TaskNode) int {
	n := 0
	for _, t := range nodes {
		if t.Status == TaskStatusDone {
			n++
		}
		n += countTasksDone(t.Children)
	}
	return n
}

// ValidateTaskDepth validates that the task tree does not exceed maxTaskDepth (3)
// and that all task statuses are valid enum values. Total task count is checked
// separately by validateTaskCount (both are called from validateTasks).
func ValidateTaskDepth(tasks []TaskNode, depth int) error {
	if depth > maxTaskDepth {
		return fmt.Errorf("task depth exceeds maximum of %d", maxTaskDepth)
	}
	for _, t := range tasks {
		if !IsValidTaskStatus(t.Status) {
			return fmt.Errorf("invalid task status %q: must be one of pending, in_progress, done, blocked", t.Status)
		}
		if err := ValidateTaskDepth(t.Children, depth+1); err != nil {
			return err
		}
	}
	return nil
}

// validateTaskCount checks total task count does not exceed maxGoalTasks.
func validateTaskCount(tasks []TaskNode) error {
	if countTasksTotal(tasks) > maxGoalTasks {
		return fmt.Errorf("task count exceeds maximum of %d", maxGoalTasks)
	}
	return nil
}

// validateTasks runs all validation checks on a task tree.
func ValidateTasks(tasks []TaskNode) error {
	if err := validateTaskCount(tasks); err != nil {
		return err
	}
	return ValidateTaskDepth(tasks, 1)
}

// IsValidTaskStatus returns true if s is a recognized task status value.
func IsValidTaskStatus(s string) bool {
	switch s {
	case TaskStatusPending, TaskStatusInProgress, TaskStatusDone, TaskStatusBlocked:
		return true
	}
	return false
}

// EncodeTasks serializes a task tree to a JSON string.
func EncodeTasks(tasks []TaskNode) (string, error) {
	if len(tasks) == 0 {
		return "[]", nil
	}
	b, err := json.Marshal(tasks)
	if err != nil {
		return "", fmt.Errorf("failed to encode tasks: %w", err)
	}
	return string(b), nil
}

// DecodeTasks deserializes a JSON string to a task tree.
func DecodeTasks(s string) ([]TaskNode, error) {
	if s == "" || s == "[]" {
		return []TaskNode{}, nil
	}
	var tasks []TaskNode
	if err := json.Unmarshal([]byte(s), &tasks); err != nil {
		return nil, fmt.Errorf("failed to decode tasks: %w", err)
	}
	return tasks, nil
}

// findAndUpdateTask walks the task tree and updates the status of the task with the given ID.
// Returns true if the task was found and updated.
func FindAndUpdateTask(tasks []TaskNode, taskID, newStatus string) ([]TaskNode, bool) {
	for i, t := range tasks {
		if t.ID == taskID {
			tasks[i].Status = newStatus
			return tasks, true
		}
		if len(t.Children) > 0 {
			children, found := FindAndUpdateTask(t.Children, taskID, newStatus)
			if found {
				tasks[i].Children = children
				return tasks, true
			}
		}
	}
	return tasks, false
}
