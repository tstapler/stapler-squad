/**
 * Client-side mirrors of the server's argv/workspace/env checks for the
 * `stdio` remote kind. The server stays authoritative; these only give
 * field-level feedback before a round trip.
 */

/** Splits a pasted command line on whitespace. No quote or escape handling: argv is never a shell string. */
export function splitCommandLine(text: string): string[] {
  return text.split(/\s+/).filter((part) => part !== "");
}

export function hasWhitespace(element: string): boolean {
  return /\s/.test(element);
}

const KNOWN_PLACEHOLDERS = new Set(["{name}", "{target}"]);

/** Returns the unknown `{...}` tokens in an argv element; the placeholder set is closed. */
export function unknownPlaceholders(element: string): string[] {
  return (element.match(/\{[^}]*\}/g) ?? []).filter((token) => !KNOWN_PLACEHOLDERS.has(token));
}

/** Per-element error, or null when the element is acceptable. */
export function argvElementError(element: string): string | null {
  if (element === "") return "Enter an argument or remove this row.";
  if (hasWhitespace(element)) return "This argument contains a space. Each row is one argument.";
  const unknown = unknownPlaceholders(element);
  if (unknown.length > 0) return `Unknown placeholder ${unknown[0]}. Use {name} or {target}.`;
  return null;
}

export function argvError(argv: string[]): string | null {
  if (argv.length === 0) return "Add the command to run, for example the wrapper program.";
  const bad = argv.findIndex((element) => argvElementError(element) !== null);
  return bad === -1 ? null : `Argument ${bad + 1}: ${argvElementError(argv[bad])}`;
}

const TARGET_PATTERN = /^[A-Za-z0-9][A-Za-z0-9._@:/-]{0,127}$/;

export function targetError(target: string): string | null {
  const value = target.trim();
  if (value === "") return "Enter the workspace the wrapper should connect to.";
  if (!TARGET_PATTERN.test(value) || value.split("/").includes("..")) {
    return "Use letters, digits and . _ @ : / - (up to 128 characters, starting with a letter or digit, no .. segment).";
  }
  return null;
}

const ENV_NAME_PATTERN = /^[A-Za-z_][A-Za-z0-9_]*$/;

/** Parses comma- or space-separated variable names; names only, never values. */
export function parseEnvNames(text: string): string[] {
  return text.split(/[\s,]+/).filter((name) => name !== "");
}

export function envNamesError(text: string): string | null {
  const bad = parseEnvNames(text).find((name) => !ENV_NAME_PATTERN.test(name));
  return bad ? `"${bad}" is not a valid variable name. Enter names only, not values.` : null;
}

/** Expands `{name}` and `{target}` for display; leaves a placeholder visible while its value is empty. */
export function previewArgv(argv: string[], name: string, target: string): string[] {
  return argv.map((element) =>
    element
      .split("{target}")
      .join(target.trim() || "{target}")
      .split("{name}")
      .join(name.trim() || "{name}")
  );
}
