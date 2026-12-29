# Update visual-regression snapshots

Regenerate the PNGs for `tests/e2e/visual-regression.spec.ts` after an intentional UI change.
Always render them in the CI Playwright image: fonts and SwiftShader differ on a developer host.
Run every command from the repo root, on a Linux x86_64 host (the binaries run inside the container).

## 1. Build the binaries

The same Bazel targets CI builds, copied to a directory you can mount:

```bash
bazelisk build --config=ci --stamp --workspace_status_command=tools/bzl/workspace_status.sh \
  //:stapler-squad //server/web:dist_staged //tests/demo/seed //tests/e2e/seed-hidden //tests/e2e/sshd
BIN=$(mktemp -d)
cp -L bazel-bin/stapler-squad "$BIN/stapler-squad"
cp -L bazel-bin/tests/demo/seed/seed_/seed "$BIN/seed-demo"
cp -L bazel-bin/tests/e2e/seed-hidden/seed-hidden_/seed-hidden "$BIN/seed-hidden"
cp -L bazel-bin/tests/e2e/sshd/sshd_/sshd "$BIN/e2e-sshd"
```

## 2. Build the image

CI uses `mcr.microsoft.com/playwright:v<version>-noble` and installs `tmux`, `unzip` and Bun on top.

```bash
PW_VERSION=$(grep -oE '"@playwright/test@[0-9]+\.[0-9]+\.[0-9]+"' tests/e2e/bun.lock | head -1 | grep -oE '[0-9]+\.[0-9]+\.[0-9]+')
docker build -t ssq-e2e-noble - <<EOF
FROM oven/bun:$(cat .bun-version) AS bun
FROM mcr.microsoft.com/playwright:v${PW_VERSION}-noble
RUN apt-get update -qq && apt-get install -y -qq --no-install-recommends tmux unzip git
COPY --from=bun /usr/local/bin/bun /usr/local/bin/bun
EOF
```

## 3. Regenerate, then verify

`--user` keeps the written files owned by you.

```bash
visual() {
  docker run --rm --init --ipc=host --user "$(id -u):$(id -g)" -e HOME=/tmp -e CI=true \
    -v "$PWD:/work" -v "$BIN:/bin-e2e:ro" -w /work/tests/e2e \
    -e TEST_SERVER_BINARY=/bin-e2e/stapler-squad -e TEST_SEED_DEMO=/bin-e2e/seed-demo \
    -e TEST_SEED_HIDDEN=/bin-e2e/seed-hidden -e TEST_SSHD_BINARY=/bin-e2e/e2e-sshd \
    ssq-e2e-noble bash -c 'bun install --frozen-lockfile && npx playwright test visual-regression.spec.ts "$@"' _ "$@"
}
projects=(--project=chromium --project=chromium-dom
  --project=visual-matrix --project=visual-cyberpunk77 --project=visual-grimdark --project=visual-clean)
visual "${projects[@]}" --update-snapshots=all
visual "${projects[@]}" --retries=0 --repeat-each=3
```

For this spec CI runs `chromium` and `chromium-dom` (see `tests/e2e/scripts/run-ci-shard.sh`); the `visual-*`
theme projects are local, but regenerate them too so they stay usable.

Use `--update-snapshots=all`. The default rewrites only shots that fail the comparison, and the 1%
tolerance is loose on a dark theme: a session list with 9 sessions and an empty one differ by 0.73%.
Open each changed PNG before committing it, and assert anything that matters in the spec.

The generated `tests/e2e/fixtures/*-theme*.json` files are gitignored; do not force-add them.

## 4. Update the baseline classes

Two gates read `tests/e2e/baseline/next-e2e-baseline.json`:

- **PR `e2e` job** (`bazel-e2e.yml`): any selected test that fails every attempt fails the job. Class
  `fail` tests are skipped unless the PR changes their spec. This job renders on an `ubuntu-24.04`
  runner, **not** in the Noble image, so check that it passes too.
- **`e2e (full)`** (`e2e-full.yml`, Noble image): `scripts/e2e-baseline-compare.ts` fails on `pass`
  tests, on `flaky` tests that fail in 2/3 or more of runs, and on failing tests missing from the
  baseline. `fail` and `skipped` entries do not gate.

After a new or repaired shot passes step 3, set `class` to `pass` on its `spec`, `project` and `title`
entry. Leave `runs` as recorded. `bun-expected-diff.json` should not list this spec.

## Keeping shots stable

`tests/e2e/pages/VisualBaselinePage.ts` answers the list reads with empty messages, pins the
feature flags and silences the `Watch*` streams. If a shot drifts with server state, stub that read there.
