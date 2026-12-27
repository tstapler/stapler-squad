"""go_test with per-package size, shard and cache-policy defaults; Gazelle emits it via `# gazelle:map_kind` (root BUILD.bazel)."""

load("@rules_go//go:def.bzl", _go_test = "go_test")

# package -> (size, shard_count). One table so server/services (20m under make) is not cut off by Bazel's default timeout.
_SIZES = {
    "server/services": ("enormous", 4),
    "session": ("large", 2),
    # Under --config=race on a 4-core runner it took 123-289s of the 300s default (PR runs 2026-12-15 to 16) and timed out once at 301s (run 49636945052).
    "server": ("large", 2),
    # ~120 CPU-s of repo building: 30-123s on a quiet runner, over 300s when starved by a cold full-graph build (run 45484212458).
    "session/unfinished": ("large", None),
}

# package -> SandboxClasses (Epic 0 census S8/S9 and test-exclusions.yaml) that make a result depend on the host.
# A ratchet: entries leave as Story 4.10 sweeps declare each test's inputs; none may be added without a census row.
_HOST_COUPLED = {
    "server/services": ["exec-host-binary"],
    "server/services/approvals": ["exec-host-binary"],
    "server/services/debuglogs": ["exec-host-binary"],  # debug snapshot tests run tmux
    "server/services/pathcomplete": ["exec-host-binary"],  # ListWorktrees tests run git, recorded under server/services
    "server/services/prs": ["exec-host-binary"],  # census rows: create_pull_request_test, recorded under server/services (gh, git)
    "server/services/sessioncreate": ["exec-host-binary"],  # creation tests run tmux and git, recorded under server/services
    "server/services/tmuxadmin": ["exec-host-binary"],  # restart tests run tmux
    "server/services/vcsstatus": ["exec-host-binary"],  # coalescing tests run git on temp repos, recorded under server/services
    "server/services/workspacerpc": ["exec-host-binary"],  # VCS status and workspace tests run git on temp repos, recorded under server/services
    "session": ["exec-host-binary", "home"],
    "session/vc": ["home"],
}

_EXTERNAL = "external"  # tag-reason: host-coupled result must rerun, never cache (pre-mortem #3) (#1423)

def go_test_defaults(package, kwargs):
    """Returns kwargs with the table's size, shard_count and cache-policy tags applied.

    Args:
      package: the Bazel package name, the key into the size and host-coupling tables.
      kwargs: the go_test keyword arguments to adjust.

    Returns:
      A copy of kwargs with size, shard_count and tags filled in.
    """
    if kwargs.get("flaky"):
        fail("the flaky attribute is banned (Task 0.2g): fix the test instead of retrying it")
    out = dict(kwargs)
    size, shards = _SIZES.get(package, (None, None))
    if size and "size" not in out:
        out["size"] = size
    if shards and "shard_count" not in out:
        out["shard_count"] = shards
    tags = list(out.get("tags", []))
    if _HOST_COUPLED.get(package) and _EXTERNAL not in tags:
        tags.append(_EXTERNAL)
    if tags:
        out["tags"] = tags
    return out

def go_test(name, **kwargs):
    _go_test(name = name, **go_test_defaults(native.package_name(), kwargs))
