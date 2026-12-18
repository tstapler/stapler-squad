// Preload for `size-limit` under Bun's isolated linker with the shared global store: size-limit's real
// path (~/.bun/install/cache/links/...) cannot see the project's @size-limit/* plugins, so retry them from the cwd.
import { registerHooks } from "node:module";
import { pathToFileURL } from "node:url";

registerHooks({
  resolve(specifier, context, nextResolve) {
    try {
      return nextResolve(specifier, context);
    } catch (err) {
      if (!specifier.startsWith("@size-limit/")) throw err;
      return nextResolve(specifier, { ...context, parentURL: pathToFileURL(`${process.cwd()}/package.json`).href });
    }
  },
});
