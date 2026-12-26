package historyadapters

import (
	"github.com/tstapler/stapler-squad/session/historyregistry"
	"github.com/tstapler/stapler-squad/session/instance"
)

// DefaultHistoryAdapters returns the built-in registry. A new agent is a new adapter file
// plus one entry here.
func DefaultHistoryAdapters() *historyregistry.Registry[instance.HistoryAdapter] {
	r, err := historyregistry.New[instance.HistoryAdapter](
		NewClaudeAdapter(),
		NewAgyAdapter(),
		NewOpencodeAdapter(),
		NewGeminiAdapter(),
		NewPiAdapter(),
	)
	if err != nil {
		panic(err) // unreachable while the list above is non-empty
	}
	return r
}

// defaultHistoryRegistry is shared: adapters are stateless and the registry is read-only.
var defaultHistoryRegistry = DefaultHistoryAdapters()

func init() { instance.HistoryRegistryHook = defaultHistoryRegistry }
