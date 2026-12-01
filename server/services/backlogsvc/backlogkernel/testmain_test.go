package backlogkernel

import (
	"os"
	"testing"

	"github.com/tstapler/stapler-squad/server/services/internal/svctest"
)

func TestMain(m *testing.M) {
	os.Exit(svctest.Main(m, func() {}))
}
