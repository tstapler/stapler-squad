package cmdtransport

import (
	"context"
	"net"
	"strconv"
)

// SSHWArgv is the argv that makes the system ssh open a stdio tunnel to host:port through whatever
// the operator's config says (ProxyJump, ProxyCommand): `ssh [-F cfg] -W host:port -- alias`. The
// alias is last, after "--", so it can never be read as an option. argv[0] is the bare name "ssh";
// the caller resolves it to an absolute path before starting.
func SSHWArgv(configArgs []string, host string, port int, alias string) []string {
	argv := append([]string{"ssh"}, configArgs...)
	return append(argv, "-W", net.JoinHostPort(host, strconv.Itoa(port)), "--", alias)
}

// SSHWDial starts argv (from SSHWArgv, with argv[0] already absolute) as a ProcessConn. The SSH
// handshake and host-key policy stay with the caller: the final hop's key is checked by our callback,
// not by the system ssh.
func SSHWDial(ctx context.Context, argv []string, opts ConnOptions) (*ProcessConn, error) {
	return StartProcessConn(ctx, argv, opts)
}
