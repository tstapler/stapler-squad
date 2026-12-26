package procbackendtest

import (
	"github.com/tstapler/stapler-squad/session/proccontract"
	"github.com/tstapler/stapler-squad/session/tmux"
	"github.com/tstapler/stapler-squad/session/tymux"
)

var (
	_ tmux.TmuxManager            = (*MockTmuxManager)(nil)
	_ proccontract.ProcessManager = (*FakeLivenessProcessManager)(nil)
	_ proccontract.ProcessManager = (*FakeSendKeysProcessManager)(nil)
	_ tymux.TymuxManager          = (*FakeTymuxManagerForStartRestore)(nil)
	_ tymux.TymuxManager          = (*FakeTymuxManagerForBackendRestarted)(nil)
	_ tymux.TymuxManager          = (*FakeTymuxManagerForSetCommand)(nil)
)
