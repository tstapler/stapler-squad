// Preload for `size-limit` under Bun's isolated linker with the shared global store: size-limit's real
// path (~/.bun/install/cache/links/...) cannot see the project's @size-limit/* plugins, so retry them from the cwd.
import * as nodeModule from "node:module";
import { pathToFileURL } from "node:url";

if (typeof nodeModule.registerHooks !== "function") {
  throw new Error("size-limit-resolve.mjs needs Node >= 22.15 (module.registerHooks); upgrade Node or use CI's npx size-limit");
}

nodeModule.registerHooks({
  resolve(specifier, context, nextResolve) {
    try {
      return nextResolve(specifier, context);
    } catch (err) {
      if (!specifier.startsWith("@size-limit/")) throw err;
      return nextResolve(specifier, { ...context, parentURL: pathToFileURL(`${process.cwd()}/package.json`).href });
    }
  },
});
