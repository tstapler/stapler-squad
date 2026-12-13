module github.com/tstapler/stapler-squad

go 1.26.6

// CGO_ENABLED=1 (Makefile) is required for the cgo-only go-sqlite3 driver, but on
// Darwin it also switches net's default resolver to the cgo-based one (getaddrinfo
// via libSystem). That resolver spawns OS threads that can hold a libc lock at the
// exact moment another goroutine calls os/exec (git, tmux, ...), deadlocking the
// forked child before it execs — see TestReviewGateRunner_BranchDrift_BlocksReviewWithConflictDetails_When_AutoSyncConflicts,
// which hung indefinitely under CGO_ENABLED=1 and passed immediately under
// CGO_ENABLED=0 or with this godebug forcing the pure-Go resolver. This app has no
// dependency on cgo-specific resolver behavior (mDNS/NSS), so force pure-Go DNS
// unconditionally rather than risk the same deadlock in production subprocess calls.
godebug netdns=go

require (
	connectrpc.com/connect v1.20.0
	connectrpc.com/otelconnect v0.8.0
	entgo.io/ent v0.14.5
	github.com/DATA-DOG/go-sqlmock v1.5.0
	github.com/Netflix/go-expect v0.0.0-20220104043353-73e0943537d2
	github.com/SherClockHolmes/webpush-go v1.4.0
	github.com/atotto/clipboard v0.1.4
	github.com/bmatcuk/doublestar/v4 v4.10.0
	github.com/bufbuild/buf v1.57.2
	github.com/bufbuild/connect-go v1.10.0
	github.com/creack/pty v1.1.24
	github.com/edsrzf/mmap-go v1.2.0
	github.com/fsnotify/fsnotify v1.10.1
	github.com/gliderlabs/ssh v0.3.8
	github.com/go-git/go-git/v5 v5.19.3
	github.com/go-python/gpython v0.2.0
	github.com/go-webauthn/webauthn v0.16.1
	github.com/gofrs/flock v0.13.0
	github.com/google/uuid v1.6.0
	github.com/gorilla/websocket v1.5.4-0.20250319132907-e064f32e3674
	github.com/kevinburke/ssh_config v1.2.0
	github.com/klauspost/compress v1.20.3
	github.com/linkdata/deadlock v0.5.5
	github.com/mattn/go-sqlite3 v1.14.40 // indirect
	github.com/oklog/ulid/v2 v2.1.2
	github.com/pelletier/go-toml/v2 v2.4.3
	github.com/puzpuzpuz/xsync/v4 v4.5.0
	github.com/robfig/cron/v3 v3.0.1
	github.com/sergi/go-diff v1.4.0
	github.com/shirou/gopsutil/v4 v4.26.5
	github.com/skip2/go-qrcode v0.0.0-20200617195104-da1b6568686e
	github.com/spaolacci/murmur3 v1.1.0
	github.com/spf13/cobra v1.10.2
	github.com/stretchr/testify v1.12.1
	github.com/tstapler/tymux/clients/go v0.1.1-0.20261108220042-88be0a434cfc
	github.com/xeipuuv/gojsonschema v1.2.0
	github.com/zalando/go-keyring v0.2.8
	go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp v0.70.0
	go.opentelemetry.io/otel v1.46.0
	go.opentelemetry.io/otel/exporters/otlp/otlpmetric/otlpmetricgrpc v1.44.0
	go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracegrpc v1.44.0
	go.opentelemetry.io/otel/sdk v1.46.0
	go.opentelemetry.io/otel/sdk/metric v1.46.0
	go.opentelemetry.io/otel/trace v1.46.0
	go.opentelemetry.io/otelc/pkg v0.0.0
	go.uber.org/goleak v1.3.0
	golang.org/x/net v0.58.0
	golang.org/x/sys v0.47.0
	golang.org/x/term v0.45.0
	golang.org/x/time v0.15.0
	google.golang.org/protobuf v1.36.12
	gopkg.in/natefinch/lumberjack.v2 v2.2.1
	gopkg.in/yaml.v3 v3.0.1
	modernc.org/sqlite v1.56.0
	mvdan.cc/sh/v3 v3.13.0
	tailscale.com v1.102.4
)

require (
	github.com/anmitsu/go-shlex v0.0.0-20200514113438-38f4b401e2be // indirect
	github.com/coder/websocket v1.8.14 // indirect
	github.com/danieljoos/wincred v1.2.3 // indirect
	github.com/dblohm7/wingoes v0.0.0-20240119213807-a09d6be7affa // indirect
	github.com/dustin/go-humanize v1.0.1 // indirect
	github.com/ebitengine/purego v0.10.0
	github.com/go-json-experiment/json v0.0.0-20260214004413-d219187c3433 // indirect
	github.com/godbus/dbus/v5 v5.2.2 // indirect
	github.com/jsimonetti/rtnetlink v1.4.1 // indirect
	github.com/mdlayher/netlink v1.7.3-0.20250113171957-fbb4dce95f42 // indirect
	github.com/mdlayher/socket v0.5.0 // indirect
	github.com/moby/sys/atomicwriter v0.1.0 // indirect
	github.com/ncruces/go-strftime v1.0.0 // indirect
	github.com/petermattis/goid v0.0.0-20250813065127-a731cc31b4fe // indirect
	github.com/remyoudompheng/bigfft v0.0.0-20230129092748-24d4a6f8daec // indirect
	go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp v1.46.0 // indirect
	go.yaml.in/yaml/v3 v3.0.5 // indirect
	go4.org/mem v0.0.0-20240501181205-ae6ca9944745 // indirect
	go4.org/netipx v0.0.0-20231129151722-fdeea329fbba // indirect
	golang.zx2c4.com/wireguard/windows v0.5.3 // indirect
	modernc.org/libc v1.74.4 // indirect
	modernc.org/mathutil v1.7.1 // indirect
	modernc.org/memory v1.11.0 // indirect
)

require (
	github.com/grafana/pyroscope-go v1.2.8
	github.com/grafana/pyroscope-go/godeltaprof v0.1.9
	go.opentelemetry.io/otelc/instrumentation/database/sql v0.0.0-00010101000000-000000000000
	go.opentelemetry.io/otelc/instrumentation/go.opentelemetry.io/otel v0.0.0-00010101000000-000000000000
	go.opentelemetry.io/otelc/instrumentation/go.opentelemetry.io/otel/init v0.0.0-00010101000000-000000000000
	go.opentelemetry.io/otelc/instrumentation/go.opentelemetry.io/otel/sdk/trace v0.0.0-00010101000000-000000000000
	go.opentelemetry.io/otelc/instrumentation/go.opentelemetry.io/otel/trace v0.0.0-00010101000000-000000000000
	go.opentelemetry.io/otelc/instrumentation/google.golang.org/grpc/client v0.0.0-00010101000000-000000000000
	go.opentelemetry.io/otelc/instrumentation/google.golang.org/grpc/server v0.0.0-00010101000000-000000000000
	go.opentelemetry.io/otelc/instrumentation/log v0.0.0-00010101000000-000000000000
	go.opentelemetry.io/otelc/instrumentation/log/slog v0.0.0-00010101000000-000000000000
	go.opentelemetry.io/otelc/instrumentation/net/http/client v0.0.0-00010101000000-000000000000
	go.opentelemetry.io/otelc/instrumentation/net/http/server v0.0.0-00010101000000-000000000000
	go.opentelemetry.io/otelc/instrumentation/runtime v0.0.0-00010101000000-000000000000
)

require (
	github.com/beorn7/perks v1.0.1 // indirect
	github.com/dave/dst v0.27.4 // indirect
	github.com/munnerz/goautoneg v0.0.0-20191010083416-a7dc8b61c822 // indirect
	github.com/prometheus/client_golang v1.23.2 // indirect
	github.com/prometheus/client_model v0.6.2 // indirect
	github.com/prometheus/common v0.69.0 // indirect
	github.com/prometheus/otlptranslator v1.0.0 // indirect
	github.com/prometheus/procfs v0.20.1 // indirect
	github.com/urfave/cli/v3 v3.10.1 // indirect
	github.com/valyala/bytebufferpool v1.0.0 // indirect
	github.com/valyala/fasttemplate v1.2.2 // indirect
	go.opentelemetry.io/contrib/bridges/prometheus v0.69.0 // indirect
	go.opentelemetry.io/contrib/exporters/autoexport v0.69.0 // indirect
	go.opentelemetry.io/contrib/instrumentation/runtime v0.69.0 // indirect
	go.opentelemetry.io/otel/exporters/otlp/otlplog/otlploggrpc v0.20.0 // indirect
	go.opentelemetry.io/otel/exporters/otlp/otlplog/otlploghttp v0.20.0 // indirect
	go.opentelemetry.io/otel/exporters/otlp/otlpmetric/otlpmetrichttp v1.44.0 // indirect
	go.opentelemetry.io/otel/exporters/prometheus v0.66.0 // indirect
	go.opentelemetry.io/otel/exporters/stdout/stdoutlog v0.20.0 // indirect
	go.opentelemetry.io/otel/exporters/stdout/stdoutmetric v1.44.0 // indirect
	go.opentelemetry.io/otel/exporters/stdout/stdouttrace v1.45.0 // indirect
	go.opentelemetry.io/otel/log v0.20.0 // indirect
	go.opentelemetry.io/otel/sdk/log v0.20.0 // indirect
	go.opentelemetry.io/otelc/instrumentation v0.0.0-00010101000000-000000000000 // indirect
	go.opentelemetry.io/otelc/pkg/runtime v0.0.0-00010101000000-000000000000 // indirect
)

require (
	ariga.io/atlas v0.32.1-0.20250325101103-175b25e1c1b9 // indirect
	buf.build/gen/go/bufbuild/bufplugin/protocolbuffers/go v1.36.9-20250718181942-e35f9b667443.1 // indirect
	buf.build/gen/go/bufbuild/protovalidate/protocolbuffers/go v1.36.9-20250912141014-52f32327d4b0.1 // indirect
	buf.build/gen/go/bufbuild/registry/connectrpc/go v1.18.1-20250903170917-c4be0f57e197.1 // indirect
	buf.build/gen/go/bufbuild/registry/protocolbuffers/go v1.36.9-20250903170917-c4be0f57e197.1 // indirect
	buf.build/gen/go/pluginrpc/pluginrpc/protocolbuffers/go v1.36.8-20241007202033-cf42259fcbfc.1 // indirect
	buf.build/go/app v0.1.0 // indirect
	buf.build/go/bufplugin v0.9.0 // indirect
	buf.build/go/interrupt v1.1.0 // indirect
	buf.build/go/protovalidate v1.0.0 // indirect
	buf.build/go/protoyaml v0.6.0 // indirect
	buf.build/go/spdx v0.2.0 // indirect
	buf.build/go/standard v0.1.0 // indirect
	cel.dev/expr v0.25.2 // indirect
	dario.cat/mergo v1.0.1 // indirect
	github.com/Azure/go-ansiterm v0.0.0-20250102033503-faa5f7b0171c // indirect
	github.com/Microsoft/go-winio v0.6.2 // indirect
	github.com/ProtonMail/go-crypto v1.1.6 // indirect
	github.com/agext/levenshtein v1.2.3 // indirect
	github.com/antlr4-go/antlr/v4 v4.13.1 // indirect
	github.com/apparentlymart/go-textseg/v15 v15.0.0 // indirect
	github.com/bmatcuk/doublestar v1.3.4 // indirect
	github.com/bufbuild/protocompile v0.14.1 // indirect
	github.com/bufbuild/protoplugin v0.0.0-20250218205857-750e09ce93e1 // indirect
	github.com/cenkalti/backoff/v5 v5.0.3 // indirect
	github.com/cespare/xxhash/v2 v2.3.0 // indirect
	github.com/cloudflare/circl v1.6.3 // indirect
	github.com/containerd/errdefs v1.0.0 // indirect
	github.com/containerd/errdefs/pkg v0.3.0 // indirect
	github.com/containerd/stargz-snapshotter/estargz v0.18.2 // indirect
	github.com/cpuguy83/go-md2man/v2 v2.0.7 // indirect
	github.com/cyphar/filepath-securejoin v0.6.1 // indirect
	github.com/distribution/reference v0.6.0 // indirect
	github.com/docker/cli v29.4.0+incompatible // indirect
	github.com/docker/docker v28.4.0+incompatible // indirect
	github.com/docker/docker-credential-helpers v0.9.3 // indirect
	github.com/docker/go-connections v0.6.0 // indirect
	github.com/docker/go-units v0.5.0 // indirect
	github.com/emirpasic/gods v1.18.1 // indirect
	github.com/felixge/httpsnoop v1.1.0 // indirect
	github.com/fxamacker/cbor/v2 v2.9.0 // indirect
	github.com/go-chi/chi/v5 v5.2.3 // indirect
	github.com/go-git/gcfg v1.5.1-0.20230307220236-3a3c6141e376
	github.com/go-git/go-billy/v5 v5.9.2
	github.com/go-logr/logr v1.4.4 // indirect
	github.com/go-logr/stdr v1.2.2 // indirect
	github.com/go-ole/go-ole v1.3.0 // indirect
	github.com/go-openapi/inflect v0.19.0 // indirect
	github.com/go-viper/mapstructure/v2 v2.5.0 // indirect
	github.com/go-webauthn/x v0.2.2 // indirect
	github.com/golang-jwt/jwt/v5 v5.3.1 // indirect
	github.com/golang/groupcache v0.0.0-20241129210726-2c02b8208cf8 // indirect
	github.com/google/cel-go v0.26.1 // indirect
	github.com/google/go-cmp v0.7.0 // indirect
	github.com/google/go-containerregistry v0.21.5 // indirect
	github.com/google/go-tpm v0.9.8 // indirect
	github.com/google/jsonschema-go v0.4.2 // indirect
	github.com/grpc-ecosystem/grpc-gateway/v2 v2.30.0 // indirect
	github.com/hashicorp/hcl/v2 v2.18.1 // indirect
	github.com/inconshreveable/mousetrap v1.1.0 // indirect
	github.com/jbenet/go-context v0.0.0-20150711004518-d14ea06fba99 // indirect
	github.com/jdx/go-netrc v1.0.0 // indirect
	github.com/klauspost/pgzip v1.2.6 // indirect
	github.com/lufia/plan9stats v0.0.0-20211012122336-39d0f177ccd0 // indirect
	github.com/mark3labs/mcp-go v0.48.0
	github.com/mattn/go-colorable v0.1.15 // indirect
	github.com/mattn/go-isatty v0.0.24 // indirect
	github.com/mitchellh/go-homedir v1.1.0 // indirect
	github.com/mitchellh/go-wordwrap v1.0.1 // indirect
	github.com/moby/docker-image-spec v1.3.1 // indirect
	github.com/moby/term v0.5.2 // indirect
	github.com/morikuni/aec v1.0.0 // indirect
	github.com/opencontainers/go-digest v1.0.0 // indirect
	github.com/opencontainers/image-spec v1.1.1 // indirect
	github.com/pjbgf/sha1cd v0.7.0 // indirect
	github.com/pkg/browser v0.0.0-20240102092130-5ac0b6a4141c // indirect
	github.com/pkg/errors v0.9.1 // indirect
	github.com/power-devops/perfstat v0.0.0-20240221224432-82ca36839d55 // indirect
	github.com/quic-go/qpack v0.5.1 // indirect
	github.com/quic-go/quic-go v0.54.0 // indirect
	github.com/rs/cors v1.11.1 // indirect
	github.com/russross/blackfriday/v2 v2.1.0 // indirect
	github.com/segmentio/asm v1.2.0 // indirect
	github.com/segmentio/encoding v0.5.3 // indirect
	github.com/sirupsen/logrus v1.9.4 // indirect
	github.com/skeema/knownhosts v1.3.1 // indirect
	github.com/spf13/cast v1.10.0 // indirect
	github.com/spf13/pflag v1.0.10 // indirect
	github.com/stoewer/go-strcase v1.3.1 // indirect
	github.com/tetratelabs/wazero v1.9.0 // indirect
	github.com/tklauser/go-sysconf v0.3.16 // indirect
	github.com/tklauser/numcpus v0.11.0 // indirect
	github.com/vbatts/tar-split v0.12.2 // indirect
	github.com/x448/float16 v0.8.4 // indirect
	github.com/xanzy/ssh-agent v0.3.3 // indirect
	github.com/xeipuuv/gojsonpointer v0.0.0-20180127040702-4e3ac2762d5f // indirect
	github.com/xeipuuv/gojsonreference v0.0.0-20180127040603-bd5ef7bd5415 // indirect
	github.com/yosida95/uritemplate/v3 v3.0.2 // indirect
	github.com/yusufpapurcu/wmi v1.2.4 // indirect
	github.com/zclconf/go-cty v1.14.4 // indirect
	github.com/zclconf/go-cty-yaml v1.1.0 // indirect
	go.lsp.dev/jsonrpc2 v0.10.0 // indirect
	go.lsp.dev/pkg v0.0.0-20210717090340-384b27a52fb2 // indirect
	go.lsp.dev/protocol v0.12.0 // indirect
	go.lsp.dev/uri v0.3.0 // indirect
	go.opentelemetry.io/auto/sdk v1.2.1 // indirect
	go.opentelemetry.io/otel/exporters/otlp/otlptrace v1.46.0 // indirect
	go.opentelemetry.io/otel/metric v1.46.0
	go.opentelemetry.io/otelc v1.0.1 // indirect
	go.opentelemetry.io/proto/otlp v1.11.0 // indirect
	go.uber.org/mock v0.6.0 // indirect
	go.uber.org/multierr v1.11.0 // indirect
	go.uber.org/zap v1.27.0 // indirect
	golang.org/x/crypto v0.56.0
	golang.org/x/exp v0.0.0-20260410095643-746e56fc9e2f // indirect
	golang.org/x/mod v0.38.0
	golang.org/x/sync v0.22.0
	golang.org/x/text v0.41.0
	golang.org/x/tools v0.48.0
	google.golang.org/genproto/googleapis/api v0.0.0-20260819154853-08b0e4226688 // indirect
	google.golang.org/genproto/googleapis/rpc v0.0.0-20260819154853-08b0e4226688 // indirect
	google.golang.org/grpc v1.83.1 // indirect
	gopkg.in/warnings.v0 v0.1.2 // indirect
	pluginrpc.com/pluginrpc v0.5.0 // indirect
)

replace github.com/go-git/go-git/v5 => github.com/tstapler/go-git/v5 v5.19.3-ssq.7

tool go.opentelemetry.io/otelc/tool/cmd/otelc

replace go.opentelemetry.io/otelc/instrumentation/go.opentelemetry.io/otel/trace => /home/tstapler/.stapler-squad/workspaces/d685c4b1a423cca3/worktrees/triage-438475a7-38bc-4f9e-a3f9-5e9b20f156b2_18f0d8d6ac8fd74f/.otelc-build/instrumentation/go.opentelemetry.io/otel/trace

replace go.opentelemetry.io/otelc/instrumentation/go.opentelemetry.io/otel => /home/tstapler/.stapler-squad/workspaces/d685c4b1a423cca3/worktrees/triage-438475a7-38bc-4f9e-a3f9-5e9b20f156b2_18f0d8d6ac8fd74f/.otelc-build/instrumentation/go.opentelemetry.io/otel

replace go.opentelemetry.io/otelc/instrumentation/log/slog => /home/tstapler/.stapler-squad/workspaces/d685c4b1a423cca3/worktrees/triage-438475a7-38bc-4f9e-a3f9-5e9b20f156b2_18f0d8d6ac8fd74f/.otelc-build/instrumentation/log/slog

replace go.opentelemetry.io/otelc/instrumentation/net/http/client => /home/tstapler/.stapler-squad/workspaces/d685c4b1a423cca3/worktrees/triage-438475a7-38bc-4f9e-a3f9-5e9b20f156b2_18f0d8d6ac8fd74f/.otelc-build/instrumentation/net/http/client

replace go.opentelemetry.io/otelc/instrumentation/net/http/server => /home/tstapler/.stapler-squad/workspaces/d685c4b1a423cca3/worktrees/triage-438475a7-38bc-4f9e-a3f9-5e9b20f156b2_18f0d8d6ac8fd74f/.otelc-build/instrumentation/net/http/server

replace go.opentelemetry.io/otelc/instrumentation/go.opentelemetry.io/otel/sdk/trace => /home/tstapler/.stapler-squad/workspaces/d685c4b1a423cca3/worktrees/triage-438475a7-38bc-4f9e-a3f9-5e9b20f156b2_18f0d8d6ac8fd74f/.otelc-build/instrumentation/go.opentelemetry.io/otel/sdk/trace

replace go.opentelemetry.io/otelc/instrumentation/google.golang.org/grpc/client => /home/tstapler/.stapler-squad/workspaces/d685c4b1a423cca3/worktrees/triage-438475a7-38bc-4f9e-a3f9-5e9b20f156b2_18f0d8d6ac8fd74f/.otelc-build/instrumentation/google.golang.org/grpc/client

replace go.opentelemetry.io/otelc/instrumentation/go.opentelemetry.io/otel/init => /home/tstapler/.stapler-squad/workspaces/d685c4b1a423cca3/worktrees/triage-438475a7-38bc-4f9e-a3f9-5e9b20f156b2_18f0d8d6ac8fd74f/.otelc-build/instrumentation/go.opentelemetry.io/otel/init

replace go.opentelemetry.io/otelc/instrumentation/runtime => /home/tstapler/.stapler-squad/workspaces/d685c4b1a423cca3/worktrees/triage-438475a7-38bc-4f9e-a3f9-5e9b20f156b2_18f0d8d6ac8fd74f/.otelc-build/instrumentation/runtime

replace go.opentelemetry.io/otelc/instrumentation/google.golang.org/grpc/server => /home/tstapler/.stapler-squad/workspaces/d685c4b1a423cca3/worktrees/triage-438475a7-38bc-4f9e-a3f9-5e9b20f156b2_18f0d8d6ac8fd74f/.otelc-build/instrumentation/google.golang.org/grpc/server

replace go.opentelemetry.io/otelc/instrumentation/log => /home/tstapler/.stapler-squad/workspaces/d685c4b1a423cca3/worktrees/triage-438475a7-38bc-4f9e-a3f9-5e9b20f156b2_18f0d8d6ac8fd74f/.otelc-build/instrumentation/log

replace go.opentelemetry.io/otelc/instrumentation/database/sql => /home/tstapler/.stapler-squad/workspaces/d685c4b1a423cca3/worktrees/triage-438475a7-38bc-4f9e-a3f9-5e9b20f156b2_18f0d8d6ac8fd74f/.otelc-build/instrumentation/database/sql

replace go.opentelemetry.io/otelc/pkg/runtime => /home/tstapler/.stapler-squad/workspaces/d685c4b1a423cca3/worktrees/triage-438475a7-38bc-4f9e-a3f9-5e9b20f156b2_18f0d8d6ac8fd74f/.otelc-build/pkg/runtime

replace go.opentelemetry.io/otelc/instrumentation => /home/tstapler/.stapler-squad/workspaces/d685c4b1a423cca3/worktrees/triage-438475a7-38bc-4f9e-a3f9-5e9b20f156b2_18f0d8d6ac8fd74f/.otelc-build/instrumentation

replace go.opentelemetry.io/otelc/pkg => /home/tstapler/.stapler-squad/workspaces/d685c4b1a423cca3/worktrees/triage-438475a7-38bc-4f9e-a3f9-5e9b20f156b2_18f0d8d6ac8fd74f/.otelc-build/pkg
