// @feature remote:create-command, settings-remotes
/**
 * Story 5.1.4: the "SSH via command" kind of the Add Remote form, against a fake wrapper.
 *
 * The wrapper is `nc <host> <port>` pointed at the real e2e sshd: it speaks SSH over its stdin and
 * stdout exactly as a real wrapper (a tunnelling CLI) would, so the host-key trust, probe and
 * status paths all run for real. Each server is an opt-in instance reached through its TestServer
 * object (see helpers/local-sign-in.ts), never through baseUrl().
 */
import { test, expect } from "@playwright/test";
import { execFileSync } from "child_process";
import { axeAaViolations } from "./helpers/a11y";
import { dismissTours, signInThroughLink, startTokenModeServer } from "./helpers/local-sign-in";
import { TestServer } from "./helpers/test-server";
import { TestSSHD } from "./helpers/test-sshd";
import { RemotesSettingsPage } from "./pages/RemotesSettingsPage";

const SERVER_BOOT_TIMEOUT_MS = 240_000;
const TEST_TIMEOUT_MS = 120_000;
const COMMAND_REMOTES_FLAG = { ssh_command_remotes: true };

function ncPath(): string | null {
  try {
    return execFileSync("which", ["nc"], { encoding: "utf8" }).trim() || null;
  } catch {
    return null;
  }
}

test.describe("command remote form", () => {
  test.describe.configure({ mode: "serial", timeout: TEST_TIMEOUT_MS });

  let sshd: TestSSHD;
  let signedInServer: TestServer;
  let anonymousServer: TestServer;
  const wrapper = ncPath();

  test.beforeAll(async () => {
    test.setTimeout(SERVER_BOOT_TIMEOUT_MS);
    test.skip(wrapper === null, "the fake wrapper needs nc on PATH");
    sshd = new TestSSHD();
    await sshd.start({ allowNoneAuth: true });
    signedInServer = await startTokenModeServer("remote-command", undefined, COMMAND_REMOTES_FLAG);
    anonymousServer = new TestServer({ port: 0, testDir: `/tmp/stapler-squad-test-remote-command-open-${process.pid}`, seedSessions: 0, liveSeedSessions: 0, featureFlags: COMMAND_REMOTES_FLAG });
    await anonymousServer.start();
  });

  test.afterAll(async () => {
    await anonymousServer?.stop();
    await signedInServer?.stop();
    await sshd?.stop();
  });

  test.beforeEach(async ({ context }) => {
    await dismissTours(context);
  });

  test("addCommandRemote_should_ShowConnected_When_SignedInAndWrapperReachesSshd", async ({ page }) => {
    const name = `e2e-cmd-${Date.now()}`;
    await signInThroughLink(page, signedInServer);
    const remotes = new RemotesSettingsPage(page);
    await remotes.gotoOn(signedInServer.getBaseUrl());
    await remotes.clickAddRemote();

    await expect(remotes.commandKindRadio()).toBeEnabled({ timeout: 15000 });
    await remotes.fillCommandRemoteForm({
      name,
      argv: [wrapper!, sshd.getHost(), String(sshd.getPort())],
      target: "e2e-workspace",
      basePath: sshd.getBasePath(),
    });
    expect(await axeAaViolations(page, '[data-testid="add-remote-form"]')).toEqual([]);

    await remotes.submitTestConnection();
    await remotes.trustHostKey();
    await remotes.finishCommandRemote();

    await remotes.expectRemoteRowVisible(name);
    await remotes.expectStatus(name, "Connected");
    expect(await axeAaViolations(page, `[data-testid="remote-row-${name}"]`)).toEqual([]);
  });

  test("addCommandRemote_should_DisableTheCommandKindWithTheSignInReason_When_AuthIsOff", async ({ page }) => {
    const remotes = new RemotesSettingsPage(page);
    await remotes.gotoOn(anonymousServer.getBaseUrl());
    await remotes.clickAddRemote();

    await expect(remotes.commandKindReason()).toContainText("needs authentication", { timeout: 15000 });
    await expect(remotes.commandKindRadio()).toBeDisabled();
    await expect(page.getByTestId(/^remote-row-/)).toHaveCount(0);
  });
});
