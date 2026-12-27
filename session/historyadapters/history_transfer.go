package historyadapters

import (
	"context"
	"fmt"

	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/session/historyregistry"
	"github.com/tstapler/stapler-squad/session/instance"
)

// PostExporter is an optional HistoryAdapter hook run after a successful Export so the
// target CLI's own post-switch bookkeeping lives with its adapter, not in PortSessionHistory.
type PostExporter interface {
	AfterExport(ctx context.Context, inst *instance.Instance) error
}

// PortSessionHistory translates and syncs history between Claude Code and Antigravity CLI.
func PortSessionHistory(ctx context.Context, oldProgram, newProgram string, i *instance.Instance) error {
	srcAdapter, srcOK := i.HistoryRegistry().Resolve(oldProgram)
	dstAdapter, dstOK := i.HistoryRegistry().Resolve(newProgram)

	if !srcOK || !dstOK {
		return historyregistry.ErrNoAdapter
	}
	if srcAdapter.Name() == dstAdapter.Name() {
		return nil
	}

	// 1. Import turns to canonical format from source adapter
	turns, err := srcAdapter.Import(ctx, i)
	if err != nil {
		return fmt.Errorf("failed to import session history from %s: %w", srcAdapter.Name(), err)
	}

	// 2. Apply Stapler Squad Inhibition Engine to redact secrets
	inhibition := NewInhibitionEngine()
	sanitizedTurns := inhibition.SanitizeTurns(turns)

	// 3. Export sanitized turns in target adapter format
	if err := dstAdapter.Export(ctx, sanitizedTurns, i); err != nil {
		return fmt.Errorf("failed to export session history to %s: %w", dstAdapter.Name(), err)
	}

	// 4. Run the target adapter's post-switch bookkeeping (history.jsonl, session data)
	if pe, ok := dstAdapter.(PostExporter); ok {
		if err := pe.AfterExport(ctx, i); err != nil {
			return err
		}
	}

	log.Info("PortSessionHistory: ported session history using canonical formats", "from", srcAdapter.Name(), "to", dstAdapter.Name(), "session", i.Snapshot().Title)
	return nil
}

// Shim functions to keep backward compatibility with existing tests and server code.
func portClaudeToAgy(i *instance.Instance) error {
	return PortSessionHistory(context.Background(), "claude", "agy", i)
}

func init() { instance.HistoryPorterHook = PortSessionHistory }
