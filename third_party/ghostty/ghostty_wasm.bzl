"""Rule that runs Ghostty's own `zig build` with the pinned Zig toolchain.

Ghostty's build.zig is the real build graph, so Bazel wraps it instead of re-describing it with
rules_zig. Inputs (source archive, Zig tarball) are all sha256-pinned in MODULE.bazel,
which makes the action cacheable by Bazel's local and remote caches.

Not fully hermetic: `zig build` fetches Ghostty's own Zig dependencies (build.zig.zon, content
hashed by Zig) over the network, hence `requires-network`. Vendoring those as Bazel repos is
the follow-up that would make the action network-free.
"""

def _impl(ctx):
    out = ctx.actions.declare_file(ctx.attr.name + (".wasm" if ctx.attr.mode == "wasm" else ".log"))
    ctx.actions.run_shell(
        mnemonic = "GhosttyZig" + ctx.attr.mode.capitalize(),
        progress_message = "zig build (%s) of pinned Ghostty" % ctx.attr.mode,
        inputs = depset(ctx.files.srcs + ctx.files.zig_lib + [ctx.file.zig, ctx.file._script]),
        outputs = [out],
        command = 'exec /bin/bash "$@"',
        arguments = [
            ctx.file._script.path,
            ctx.file.zig.path,
            ctx.file.build_zig.dirname,
            ctx.attr.mode,
            out.path,
            ctx.attr.test_filter,
        ],
        env = {"LC_ALL": "C", "TZ": "UTC", "PATH": "/usr/bin:/bin"},
        use_default_shell_env = False,
        # tag-reason: the Zig build fetches its package deps, which are hash-pinned by the Ghostty build.zig.zon; no per-issue tracker yet, placeholder (#1423)
        execution_requirements = {"requires-network": "1"},
    )
    return [DefaultInfo(files = depset([out]))]

ghostty_zig = rule(
    implementation = _impl,
    attrs = {
        "build_zig": attr.label(allow_single_file = True, mandatory = True),
        "mode": attr.string(values = ["wasm", "test"], mandatory = True),
        "srcs": attr.label(mandatory = True),
        "test_filter": attr.string(default = ""),
        "zig": attr.label(allow_single_file = True, mandatory = True),
        "zig_lib": attr.label(mandatory = True),
        "_script": attr.label(allow_single_file = True, default = "//third_party/ghostty:zig_action.sh"),
    },
)
