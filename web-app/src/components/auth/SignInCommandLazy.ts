import { lazyComponent } from "@/lib/lazy";

/** The sign-in command UI, loaded when a surface first shows it (it is never part of first paint). */
export const SignInCommand = lazyComponent(() => import("./SignInCommand").then((m) => ({ default: m.SignInCommand })));
