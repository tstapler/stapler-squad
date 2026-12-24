// Structural assertions on .github/workflows/deploy-website.yml and
// website-ci.yml: the PR gate must run the same checks as the deploy, and the
// deploy must record clips without committing anything. Parsed with js-yaml.
import { test } from 'vitest';
import assert from 'node:assert/strict';
import { spawnSync } from 'node:child_process';
import { existsSync, mkdirSync, mkdtempSync, readdirSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import os from 'node:os';
import { fileURLToPath } from 'node:url';
import path from 'node:path';
import yaml from 'js-yaml';

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const repoRoot = path.resolve(__dirname, '../../..');

const DEPLOY_WEBSITE_WORKFLOW_PATH = path.join(repoRoot, '.github/workflows/deploy-website.yml');
const UTF8 = 'utf8';

/** Raw body lines of a top-level (column-0) `key:` block, up to the next column-0 line. */
function extractTopLevelBlock(yamlText: string, key: string): string[] {
  const lines = yamlText.split('\n');
  const startIndex = lines.findIndex((line) => line.startsWith(`${key}:`));
  if (startIndex === -1) {
    throw new Error(`No top-level "${key}:" block found`);
  }
  const body: string[] = [];
  for (let i = startIndex + 1; i < lines.length; i++) {
    const line = lines[i];
    if (line.trim() === '' || line.trim().startsWith('#')) continue;
    if (!/^\s/.test(line)) break; // next column-0 key ends the block
    body.push(line);
  }
  return body;
}

function extractOnTriggerKeys(yamlText: string): string[] {
  const body = extractTopLevelBlock(yamlText, 'on');
  return body
    .filter((line) => /^\s{2}\S/.test(line)) // first indent level only
    .map((line) => line.trim().replace(/:.*$/, ''));
}

type Step = WorkflowStep & {
  id?: string;
  if?: string;
  env?: Record<string, string>;
  with?: Record<string, unknown>;
  'continue-on-error'?: boolean | string;
};
type Job = {
  needs?: string | string[];
  if?: string;
  steps: Step[];
  permissions?: Record<string, string>;
  'timeout-minutes'?: number;
  strategy?: { matrix?: unknown };
};
type Workflow = { on: Record<string, unknown>; jobs: Record<string, Job> };

const loadDeploy = (): Workflow => yaml.load(readFileSync(DEPLOY_WEBSITE_WORKFLOW_PATH, UTF8)) as Workflow;
const needsOf = (job: Job): string[] => (Array.isArray(job.needs) ? job.needs : job.needs ? [job.needs] : []);
const stepNamed = (job: Job, name: string): Step => {
  const step = job.steps.find((candidate) => candidate.name === name);
  assert.ok(step, `missing step "${name}"`);
  return step;
};

// Media is recorded in a shard matrix and ships in the Pages artifact; nothing
// may be committed back by CI. Shards merge in the build job.
test('deployWorkflow_should_RecordShardsAndShipMediaWithoutCommitting_When_YamlParsed', () => {
  const text = readFileSync(DEPLOY_WEBSITE_WORKFLOW_PATH, UTF8);
  const doc = loadDeploy();

  const record = doc.jobs.record;
  assert.ok(record, 'deploy must have a record job');
  assert.ok(record.steps.some((step) => step.run?.includes('scripts/record-website-demos.sh')));
  assert.ok(record.steps.some((step) => step.run?.includes('--only')), 'each shard records only its tours');
  assert.match(String(record.strategy?.matrix), /fromJSON\(needs\.decide\.outputs\.matrix\)/, 'matrix comes from mediatool shard-plan');
  assert.ok(doc.jobs.decide.steps.some((step) => step.run?.includes('mediatool" shard-plan')), 'decide runs shard-plan');
  assert.ok(needsOf(record).includes('binary'), 'the binary is built once and passed to the shards');
  assert.ok(doc.jobs.build.steps.some((step) => step.uses?.includes('download-artifact') && step.with?.pattern === 'media-shard-*' && step.with?.['merge-multiple'] === true));
  assert.ok(needsOf(doc.jobs.build).includes('record'));

  const checkout = record.steps.find((step) => step.uses?.includes('actions/checkout'));
  assert.ok(checkout && !('lfs' in (checkout.with ?? {})), 'no lfs in the record checkout (it would mask the media guard)');

  const steps = doc.jobs.build.steps;
  const download = steps.findIndex((step) => step.name === 'Download media shards');
  const regenerate = steps.findIndex((step) => step.name === 'Regenerate features.json with the clips');
  const build = steps.findIndex((step) => step.name === 'Build site');
  assert.ok(download !== -1 && download < regenerate && regenerate < build, 'download -> regenerate -> build order');
  assert.equal(steps[download]['continue-on-error'], true, 'a failed shard must not stop the build while freshness is report-only');

  assert.ok(!/git (commit|push)/.test(text), 'deploy must not commit anything back');
  assert.ok(!/gh release (upload|create)/.test(text), 'media ships in the Pages artifact, not a release');
});

// freshnessEnforce lives in .github/promo-flags.json and is read by mediatool;
// the old warn-and-fallback step stays beside it until Task 5.1.2a.
test('deployWorkflow_should_RunFreshnessBesideLegacyFallback_When_YamlParsed', () => {
  const text = readFileSync(DEPLOY_WEBSITE_WORKFLOW_PATH, UTF8);
  const doc = loadDeploy();
  const labels = doc.jobs.build.steps.map((step) => step.name ?? '');

  assert.ok(labels.indexOf('Freshness precheck (mediatool fresh)') !== -1);
  assert.ok(labels.indexOf('Freshness precheck (mediatool fresh)') < labels.indexOf('Warn when no clips were shipped'));
  assert.match(text, /# REMOVE IN 5\.1\.2/, 'legacy fallback is marked for removal by Task 5.1.2a');

  assert.ok(doc.jobs.mediafresh.steps.some((step) => step.run?.includes('mediatool" fresh')), 'mediafresh job holds the dist-level check');
  assert.ok(doc.jobs['termcheck-dist'].steps.some((step) => step.run?.includes('-mode=dist')));
  assert.ok(doc.jobs.record.steps.some((step) => step.run?.includes('-mode=media-text')), 'record scans its media text');
  const upload = doc.jobs.record.steps.findIndex((step) => step.name === 'Upload shard media');
  const domScan = doc.jobs.record.steps.findIndex((step) => step.name === 'Scan DOM text for banned terms');
  assert.ok(domScan !== -1 && domScan < upload, 'DOM-text scan runs before the shard upload');
  assert.equal(doc.jobs.record.steps[domScan]['continue-on-error'], undefined, 'DOM-text hits block');

  // Deploy waits for both post-build gates; flag-driven enforcement makes them fail the job.
  assert.deepEqual(needsOf(doc.jobs.deploy).sort(), ['build', 'decide', 'mediafresh', 'record', 'termcheck-dist']);
  assert.ok(!/PROMO_FRESHNESS_ENFORCE/.test(text), 'flags live in git, not repo variables');
});

// The record job generates no ent or proto code, so `go run ./tests/demo/seed` cannot compile there.
test('deployWorkflow_should_HandRecordShardsABuiltSeeder_When_YamlParsed', () => {
  const doc = loadDeploy();
  assert.ok(doc.jobs.binary.steps.some((step) => step.run?.includes('go build -o seed-demo ./tests/demo/seed')), 'binary job builds the seeder');
  const record = doc.jobs.record.steps.find((step) => step.run?.includes('scripts/record-website-demos.sh'));
  assert.match(String(record?.env?.SSQ_SEED_BIN), /seed-demo$/, 'record uses the built seeder');
});

// Task 2.4.1h: the OCR step is blocking (no continue-on-error), emits Tesseract TSV for the
// confidence rule, and runs before the shard upload (the upload's condition is tested below).
test('OCR step runs before the upload and feeds the confidence rule', () => {
  const steps = loadDeploy().jobs.record.steps;
  const ocr = steps.findIndex((step) => step.name === 'OCR the shots and scan for banned terms');
  const upload = steps.findIndex((step) => step.name === 'Upload shard media');
  assert.ok(ocr !== -1 && ocr < upload, 'OCR scan runs before the shard upload');
  assert.equal(steps[ocr]['continue-on-error'], undefined, 'OCR hits block, independent of freshnessEnforce');
  assert.match(steps[ocr].run ?? '', /ocr-scan-media\.sh "\$RUNNER_TEMP\/promo-plan\/termcheck" "\$RUNNER_TEMP\/media-out\/ocr-text" \d+ \\\n\s+"\$RUNNER_TEMP\/media-out\/shots" "\$RUNNER_TEMP\/media-out\/clips"/, 'shots and clip frames go through the shared OCR script');
  assert.match(readFileSync(OCR_SCRIPT_PATH, UTF8), /tesseract .* tsv/, 'TSV output carries word confidence');
});

// Validation R16: notify covers every failure source and the flag-age reminder.
test('deployWorkflow_should_NotifyOnEveryFailureSource_When_YamlParsed', () => {
  const doc = loadDeploy();
  const needs = needsOf(doc.jobs.notify);
  for (const job of ['record', 'mediafresh', 'termcheck-dist', 'build', 'deploy']) {
    assert.ok(needs.includes(job), `notify must need ${job}`);
  }
  const flagAge = doc.jobs.notify.steps.find((step) => step.name?.startsWith('Remind about flags still false'));
  assert.ok(flagAge, 'notify has a flag-age step');
  assert.match(flagAge.run ?? '', /promo-flags\.json/);
  assert.match(flagAge.run ?? '', /\bjq\b/, 'flags are read with jq');
  assert.match(flagAge.run ?? '', /-ge 14/);
  assert.match(flagAge.if ?? '', /schedule/);
});

// G4: last-known-good is a named, retained, looked-up artifact, never a silent skip.
test('deployWorkflow_should_KeepLastKnownGoodAsNamedArtifact_When_YamlParsed', () => {
  const text = readFileSync(DEPLOY_WEBSITE_WORKFLOW_PATH, UTF8);
  const doc = loadDeploy();

  const upload = doc.jobs['publish-lkg'].steps.find((step) => step.with?.name === 'promo-media-lkg');
  assert.ok(upload?.uses?.includes('upload-artifact'));
  assert.ok(Number(upload.with?.['retention-days']) >= 35, 'retention covers the 28-day age bound');
  assert.match(doc.jobs['publish-lkg'].if ?? '', /mode == 'record'/, 'a reuse run uploads no new LKG');
  assert.match(doc.jobs['publish-lkg'].if ?? '', /lkg_used != 'true'/);
  assert.match(doc.jobs['publish-lkg'].if ?? '', /clean == 'true'/, 'only a fully fresh run becomes LKG');
  assert.ok(needsOf(doc.jobs['publish-lkg']).includes('deploy'));

  for (const jobName of ['decide', 'build']) {
    assert.equal(doc.jobs[jobName].permissions?.actions, 'read', `${jobName} looks the artifact up with gh`);
  }
  const reuse = stepNamed(doc.jobs.build, 'Download last-known-good media (reuse)');
  const fallback = stepNamed(doc.jobs.build, 'Use last-known-good media (scheduled fallback)');
  for (const step of [reuse, fallback]) {
    assert.equal(step['continue-on-error'], undefined, `${step.name} must hard-fail when the artifact is missing`);
    assert.match(step.run ?? '', /mediatool" lkg/);
  }
  assert.match(fallback.if ?? '', /github\.event_name == 'schedule'/, 'push and dispatch never use last-known-good');
  assert.match(fallback.run ?? '', /-max-age-days 28/);
  assert.ok(!/uses:\s*actions\/cache(\/restore)?@/.test(text), 'LKG does not rely on actions/cache (7-day idle eviction)');
});

// Content-only pushes reuse the LKG media; schedule and dispatch always record.
test('deployWorkflow_should_DecideReuseOnlyForPushes_When_YamlParsed', () => {
  const doc = loadDeploy();
  const decide = stepNamed(doc.jobs.decide, 'Decide record or reuse');
  assert.match(decide.run ?? '', /GITHUB_EVENT_NAME" = push/);
  assert.match(decide.run ?? '', /fresh -decide-reuse/);
  assert.match(doc.jobs.record.if ?? '', /mode == 'record'/);
  assert.match(doc.jobs.binary.if ?? '', /mode == 'record'/);
  assert.match(stepNamed(doc.jobs.mediafresh, 'Freshness and budgets (mediatool fresh)').env?.MODE ?? '', /decide\.outputs\.mode/);
});

// The record ceiling is 30 min (budgets.json); the job timeout adds cold-cache setup only.
test('deployWorkflow_should_BoundJobRuntimes_When_YamlParsed', () => {
  const doc = loadDeploy();
  assert.ok((doc.jobs.record['timeout-minutes'] ?? 0) > 30 && (doc.jobs.record['timeout-minutes'] ?? 0) <= 45);
  for (const [name, job] of Object.entries(doc.jobs)) {
    if (name !== 'deploy') assert.ok(job['timeout-minutes'], `${name} needs a timeout-minutes cap`);
  }
});

// Legacy publishing is retired: no demo-publish workflow and no demo-gifs-latest release reference.
test('workflows_should_NotReferenceRetiredDemoPublish_When_Scanned', () => {
  const dir = path.join(repoRoot, '.github/workflows');
  assert.ok(!existsSync(path.join(dir, 'demo-publish.yml')), 'demo-publish.yml must be deleted');
  for (const file of readdirSync(dir)) {
    const text = readFileSync(path.join(dir, file), UTF8);
    assert.ok(!/(?<!website-)demo-gifs-latest/.test(text), `${file} references the retired demo-gifs-latest release`);
  }
});

// Phase 6, Story 6.3.1: deploy-website.yml's build job must run its
// blocking checks in the exact dependency order plan.md specifies --
// sync-content verify (before anything reads the CuratedDocs it checks) ->
// build (before any check needs dist/) -> check-internal-links ->
// check-readme-links -> Lighthouse CI -> upload the artifact only once every
// earlier gate has passed. Uses js-yaml (unlike the raw-text block
// extraction above) because this job has many more steps in a deeper,
// list-of-maps structure than the simple top-level on:/env: blocks those
// older tests were written against -- real parsing is less brittle here
// than another ad hoc indentation-counting walk.
type WorkflowStep = { name?: string; uses?: string; run?: string };

/** Ordered list of the build job's step labels (name, falling back to uses/run). */
function extractBuildStepLabels(yamlText: string): string[] {
  const doc = yaml.load(yamlText) as { jobs: { build: { steps: WorkflowStep[] } } };
  return doc.jobs.build.steps.map((step) => step.name ?? step.uses ?? step.run ?? '(unnamed step)');
}

/**
 * Asserts every label in `requiredInOrder` appears in `stepLabels`, in that
 * relative order (other steps may appear between/around them). Returns the
 * missing label's text on failure, or null if the whole sequence is present
 * and ordered correctly.
 */
function findOrderViolation(stepLabels: string[], requiredInOrder: string[]): string | null {
  let searchFrom = 0;
  for (const required of requiredInOrder) {
    const foundAt = stepLabels.findIndex(
      (label, i) => i >= searchFrom && label.includes(required),
    );
    if (foundAt === -1) {
      return `missing step (or out of order): "${required}"`;
    }
    searchFrom = foundAt + 1;
  }
  return null;
}

const REQUIRED_BUILD_STEP_ORDER = [
  'Verify content sync',
  'Build site',
  'Check internal links',
  'Check README links',
  'Lighthouse CI (desktop)',
  'Lighthouse CI (mobile)',
  'Upload Pages artifact',
];

test('deployWorkflow_should_RunChecksInDependencyOrder_When_YamlParsed', () => {
  const stepLabels = extractBuildStepLabels(readFileSync(DEPLOY_WEBSITE_WORKFLOW_PATH, UTF8));

  assert.equal(
    findOrderViolation(stepLabels, REQUIRED_BUILD_STEP_ORDER),
    null,
    `deploy-website.yml step order was: ${JSON.stringify(stepLabels)}`,
  );
});

test('deployWorkflow_should_FlagMissingStep_When_ReadmeLinkCheckStepRemoved', () => {
  const stepLabels = extractBuildStepLabels(readFileSync(DEPLOY_WEBSITE_WORKFLOW_PATH, UTF8));
  const tampered = stepLabels.filter((label) => !label.includes('Check README links'));

  const violation = findOrderViolation(tampered, REQUIRED_BUILD_STEP_ORDER);
  assert.ok(
    violation && violation.includes('Check README links'),
    'removing the README link check step must be caught by the same order check',
  );
});

// Story 1.1.2: deploy-website.yml must never trigger on pull_request -- the
// repo's `github-pages` environment branch policy rejects anything but main,
// so a stray PR trigger would only fail at deploy time. push-to-main is the
// content trigger; schedule/workflow_dispatch redeploy without a content
// change (website-ci.yml gates PRs instead). Uses js-yaml (not the raw-text
// extractOnTriggerKeys() helper) since it parses this file's unquoted `on:`
// key as the string "on", not a YAML-1.1 boolean.
test('deployWorkflow_should_NeverTriggerOnPullRequest_When_YamlParsed', () => {
  const doc = yaml.load(readFileSync(DEPLOY_WEBSITE_WORKFLOW_PATH, UTF8)) as {
    on: Record<string, unknown>;
  };

  assert.deepEqual(Object.keys(doc.on).sort(), ['push', 'schedule', 'workflow_dispatch']);
  assert.deepEqual((doc.on.push as { branches: string[] }).branches, ['main']);
});

const WEBSITE_CI_WORKFLOW_PATH = path.join(repoRoot, '.github/workflows/website-ci.yml');

// The PR gate must run every check the deploy runs, byte-for-byte, or a PR can
// go green and still break the Pages deploy after merge (which is how the site
// went 25 deploys without publishing). Intentional differences are named below.
const DEPLOY_ONLY = [
  'Download demo clips',
  'Download promo plan',
  'Make promo tools executable',
  'Download media shards',
  'Stage shard media and merge manifests',
  'Download last-known-good media (reuse)',
  'Freshness precheck (mediatool fresh)',
  'Use last-known-good media (scheduled fallback)',
  'Warn when no clips were shipped',
  'Regenerate features.json with the clips',
  'Install OCR tools',
  'OCR the committed website media',
];
const CI_ONLY_PREFIX = 'Smoke: ';

/** Drops TOURS_MEDIA_MODE from a step's env so the one intentional env difference does not fail equality. */
function withoutMediaMode(step: Step): Step {
  if (!step.env || !('TOURS_MEDIA_MODE' in step.env)) return step;
  const { TOURS_MEDIA_MODE: _mode, ...rest } = step.env;
  const copy: Step = { ...step };
  if (Object.keys(rest).length > 0) copy.env = rest;
  else delete copy.env;
  return copy;
}

test('websiteCiWorkflow_should_RunTheSameChecksAsDeploy_When_YamlParsed', () => {
  const deploy = loadDeploy();
  const ci = yaml.load(readFileSync(WEBSITE_CI_WORKFLOW_PATH, UTF8)) as Workflow;

  assert.deepEqual(Object.keys(ci.on), ['pull_request'], 'website-ci.yml must trigger only on pull_request');

  const publishAt = deploy.jobs.build.steps.findIndex((step) => step.name === 'Configure Pages');
  assert.notEqual(publishAt, -1, 'deploy-website.yml must have a "Configure Pages" step');
  const deployChecks = deploy.jobs.build.steps
    .slice(0, publishAt)
    .filter((step) => !DEPLOY_ONLY.includes(step.name ?? ''));
  assert.ok(deployChecks.some((step) => step.name === 'Stop preview server'));
  // The CI jobs split the deploy's build job, so compare the set of checks, not one job's sequence.
  // `wait-all` only joins background steps; it is not a check.
  const ciSteps = Object.values(ci.jobs).flatMap((job) => job.steps).filter((step) => !('wait-all' in step));
  const key = (step: Step): string => {
    const { if: _if, background: _bg, ...rest } = withoutMediaMode(step) as Step & { if?: string; background?: boolean };
    // `if` differs only by the matrix leg that runs a browser suite; "Stop preview server" keeps deploy's always().
    return JSON.stringify(step.name === 'Stop preview server' ? withoutMediaMode(step) : rest);
  };
  const ciChecks = new Set(ciSteps.filter((step) => !step.name?.startsWith(CI_ONLY_PREFIX)).map(key));
  assert.deepEqual([...ciChecks].sort(), [...new Set(deployChecks.map(key))].sort());
  assert.ok(ciSteps.some((step) => step.name?.startsWith(CI_ONLY_PREFIX)), 'smoke steps exist');
  for (const suite of (ci.jobs.browser as Job & { strategy: { matrix: { suite: string[] } } }).strategy.matrix.suite) {
    assert.ok(ciSteps.some((step) => (step as Step & { if?: string }).if === `matrix.suite == '${suite}'`), `${suite} runs a step`);
  }
  assert.deepEqual([...(ci.jobs.checks as Job & { needs: string[] }).needs].sort(), Object.keys(ci.jobs).filter((id) => id !== 'checks').sort());
});

// Cross-cutting 6c: TOURS_MEDIA_MODE=smoke is set only by website-ci, on the site build and the e2e step that derives its expectations from it.
test('websiteCiWorkflow_should_SmokeRecordOneClipAgainstItsOwnBinary_When_YamlParsed', () => {
  const ciText = readFileSync(WEBSITE_CI_WORKFLOW_PATH, UTF8);
  const ci = yaml.load(ciText) as Workflow & { on: { pull_request: { paths: string[] } } };

  const ciSteps = Object.values(ci.jobs).flatMap((job) => job.steps);
  const withMode = ciSteps.filter((step) => step.env?.TOURS_MEDIA_MODE !== undefined);
  assert.deepEqual(withMode.map((step) => step.name), ['Build site', 'Check README links', 'E2E UX acceptance tests']);
  assert.ok(withMode.every((step) => step.env?.TOURS_MEDIA_MODE === 'smoke'));
  assert.ok(!/TOURS_MEDIA_MODE/.test(readFileSync(DEPLOY_WEBSITE_WORKFLOW_PATH, UTF8)), 'deploy builds in the default deploy mode');

  const record = ciSteps.find((step) => step.name === 'Smoke: record the dashboard-lifecycle clip');
  assert.ok(record, 'smoke record step exists');
  assert.match(record.run ?? '', /--only dashboard-lifecycle --smoke/);
  assert.match(record.run ?? '', /--scenario all/, 'smoke runs the same seeder scenarios as deploy');
  assert.ok(ciSteps.some((step) => step.run?.includes('go build -o stapler-squad')), 'binary is built from the PR');
  const downloads = ciSteps.filter((step) => step.uses?.includes('download-artifact')).map((step) => step.with?.name);
  assert.deepEqual(downloads, ['website-smoke-site'], 'only this run\'s own site: no 1-day-retention binary download');

  for (const trigger of ['website/**', 'tests/e2e/website-demos/**', 'tests/demo/**']) {
    assert.ok(ci.on.pull_request.paths.includes(trigger), `smoke trigger path ${trigger}`);
  }
  assert.deepEqual(Object.keys(ci.jobs), ['site', 'browser', 'checks'], 'website-ci check budget: five checks');
  for (const job of Object.values(ci.jobs)) assert.ok((job['timeout-minutes'] ?? 0) <= 30);
});

// Story 1.1.2: the deploy job needs id-token: write to mint the OIDC token
// actions/deploy-pages requires. Named for the failure mode this test is
// designed to catch (a YAML missing that permission) -- it's written against
// the real file's current state, which already has it, so this passes today
// and would fail the moment the permission is removed.
test('deployWorkflow_should_RequestIdTokenWritePermission_When_YamlMissingPermissionsBlock', () => {
  const doc = yaml.load(readFileSync(DEPLOY_WEBSITE_WORKFLOW_PATH, UTF8)) as {
    permissions: Record<string, string>;
  };

  assert.equal(doc.permissions['id-token'], 'write');
});

test('deployWorkflow_should_RetireTheReleaseAssetHealthCheck_When_YamlParsed', () => {
  for (const file of ['deploy-website.yml', 'website-ci.yml']) {
    const text = readFileSync(path.join(repoRoot, '.github/workflows', file), UTF8);
    assert.ok(!/check-asset-health|demo-gifs-latest/.test(text), `${file} no longer runs the release-URL health check`);
  }
});

// Every id the recorder can run must reach a shard: tours and shotlists by glob in shard-plan,
// legacy clips (clips.ts, not files) through -extra.
test('deployWorkflow_should_PlanEveryRecordableId_When_ShardPlanRuns', () => {
  const plan = yaml.load(readFileSync(DEPLOY_WEBSITE_WORKFLOW_PATH, UTF8)) as Workflow;
  const run = plan.jobs.decide.steps.find((step) => step.name === 'Plan shards')?.run ?? '';
  const extras = [...run.matchAll(/-extra\s+(\S+)/g)].map((m) => m[1]).sort();
  const clips = readFileSync(path.join(repoRoot, 'tests/e2e/website-demos/clips.ts'), UTF8);
  const legacy = [...clips.matchAll(/^\s{4}name: '([^']+)'/gm)].map((m) => m[1]).sort();
  assert.ok(legacy.length > 0, 'clips.ts names were parsed');
  assert.deepEqual(extras, legacy, 'legacy clips in clips.ts must be passed to shard-plan with -extra');
  assert.ok(!/-shotlists-dir/.test(run), 'shotlists/ is planned from its default directory');
  assert.ok(readdirSync(path.join(repoRoot, 'tests/e2e/website-demos/shotlists')).length > 0);
});

// docscoverage must never fall back to its merge-base default in CI: each event names its base
// (Task 4.1.4a). github.event.before is the push base here; pull requests run it in the always-run
// pr-guards job with HEAD^1 (see the guard-workflow tests below).
test('lintWorkflow_should_PassExplicitBasePerEvent_When_DocsCoverageStepParsed', () => {
  const build = yaml.load(readFileSync(path.join(repoRoot, '.github/workflows/lint.yml'), UTF8)) as Workflow;
  const steps = Object.values(build.jobs).flatMap((job) => job.steps ?? []);
  const step = steps.find((candidate) => candidate.name?.startsWith('Docs coverage'));
  assert.ok(step, 'lint.yml has a Docs coverage step');
  const run = String((step as Step & { run?: string }).run);

  assert.equal(step.if, "${{ github.event_name != 'pull_request' }}", 'PRs run docs coverage in pr-guards, not lint.yml');
  assert.ok(!/pull_request\)/.test(run), 'no pull_request arm: that case lives in pr-guards');
  assert.match(run, /push\)\s*BASE="\$EVENT_BEFORE"/);
  assert.match(run, /\*\)\s*BASE=none/);
  assert.match(run, /docscoverage -base "\$BASE"/);
  assert.match(run, /docscoverage enforce -base "\$BASE"/, 'the enforce flag is read from the base blob, not the PR tree');
  assert.ok(!/promo-flags\.json/.test(run), 'the step does not read the flags file from the working tree');
  assert.equal(step.env?.EVENT_BEFORE, '${{ github.event.before }}');
});

// Task 4.1.4b: lint.yml uploads the trend artifact on push; the weekly notify run reads it.
test('workflows_should_ProduceAndConsumeDocsCoverageTrend_When_YamlParsed', () => {
  const build = yaml.load(readFileSync(path.join(repoRoot, '.github/workflows/lint.yml'), UTF8)) as Workflow;
  const upload = Object.values(build.jobs)
    .flatMap((job) => job.steps ?? [])
    .find((step) => step.name === 'Upload docs-coverage trend');
  assert.ok(upload, 'lint.yml uploads the trend artifact');
  assert.equal(upload.with?.name, 'docs-coverage-trend');

  const trend = loadDeploy().jobs.notify.steps.find((step) => step.name === 'Docs coverage trend check');
  assert.ok(trend, 'notify has a trend step');
  assert.match(String(trend.if), /schedule/);
  assert.match(String((trend as Step & { run?: string }).run), /docscoverage trend/);
});

// ---------------------------------------------------------------------------------------------
// backlog-scaffolding-guard.yml: the always-run PR guard workflow (Tasks 1.1.4b0, 1.1.4b, 2.1.1b, 2.1.1c).

const GUARD_WORKFLOW_PATH = path.join(repoRoot, '.github/workflows/backlog-scaffolding-guard.yml');
// One job holds the diff guards, the promo guards and the Bazel guards (ci-cutover-plan.md S5).
const PROMO_GUARD_JOB_ID = 'pr-guards';
const loadGuard = (): Workflow => yaml.load(readFileSync(GUARD_WORKFLOW_PATH, UTF8)) as Workflow;
const runOf = (step: Step): string => String((step as Step & { run?: string }).run ?? '');

test('guardWorkflow_should_HaveNoPathFilterAndNeverUsePullRequestTarget_When_Parsed', () => {
  const text = readFileSync(GUARD_WORKFLOW_PATH, UTF8);
  const pr = loadGuard().on.pull_request as Record<string, unknown>;
  assert.ok(pr, 'runs on pull_request');
  assert.ok(!('paths' in pr) && !('paths-ignore' in pr), 'a path filter would leave a docs-only PR with no result');
  assert.ok(!/^[^#\n]*pull_request_target/m.test(text), 'pull_request_target would run PR code with write-scoped secrets');
  assert.deepEqual(pr.types, ['opened', 'synchronize', 'reopened', 'edited', 'labeled', 'unlabeled']);
  assert.equal(loadGuard().on.pull_request_target, undefined);
});

test('guardWorkflow_should_GiveTheJobReadOnlyPermissionsAndNoOtherJobs_When_Parsed', () => {
  const doc = loadGuard();
  assert.deepEqual(Object.keys(doc.jobs), [PROMO_GUARD_JOB_ID], 'pr-guards is the only job');
  assert.deepEqual(doc.jobs[PROMO_GUARD_JOB_ID]?.permissions, { contents: 'read', 'pull-requests': 'read', issues: 'read' });
});

test('guardWorkflow_should_NotRerunScaffoldingChecksOnUnrelatedLabelEvents_When_Parsed', () => {
  const job = loadGuard().jobs[PROMO_GUARD_JOB_ID];
  assert.match(String(job.if), /github\.event\.label\.name == 'allow-media'/);
  for (const name of ['Check PR diff for backlog scaffolding files', 'Check PR diff for committed generated protobuf files', 'PR title is a Conventional Commit']) {
    const step = job.steps.find((candidate) => candidate.name === name);
    assert.ok(step, `${name} exists`);
    assert.match(String(step.if), /^\$\{\{ !cancelled\(\) && github\.event\.action != 'labeled' && github\.event\.action != 'unlabeled' \}\}$/, name);
  }
});

test('guardWorkflow_should_RunEveryStepAfterAnEarlierFailure_When_Parsed', () => {
  const job = loadGuard().jobs[PROMO_GUARD_JOB_ID];
  for (const step of job.steps.slice(1)) {
    if (step.uses || /^(Fetch base and head)/.test(step.name ?? '')) continue; // setup steps: a failure there fails the job anyway
    assert.match(String(step.if), /!cancelled\(\)/, `${step.name} must not skip after an earlier failure`);
  }
});

test('guardWorkflow_should_BuildAPrebuiltBinaryOnADepthTwoCheckout_When_PromoGuardsParsed', () => {
  const job = loadGuard().jobs[PROMO_GUARD_JOB_ID];
  assert.ok(job, `job ${PROMO_GUARD_JOB_ID} exists`);
  assert.ok(job['timeout-minutes'] && job['timeout-minutes'] >= 20, 'timeout covers the Bazel analysis step');
  const checkout = job.steps.find((step) => step.uses?.includes('actions/checkout'));
  assert.equal(checkout?.with?.['fetch-depth'], 2, 'depth 2 from the start: merge commit plus its base parent');
  assert.equal(checkout?.if, undefined, 'unconditional: the Bazel guards need the tree on every PR');
  assert.ok(job.steps.some((step) => step.uses?.includes('setup-go-cached')), 'Go module and build cache restore');
  const build = job.steps.find((step) => runOf(step).includes('go build -o'));
  assert.match(runOf(build as Step), /promoguard/);
  assert.equal(job.steps[0].id, 'scope', 'first step decides relevance so the check always reports');
});

test('guardWorkflow_should_ReadEveryGateInputFromTheBaseBlob_When_PromoGuardsParsed', () => {
  const job = loadGuard().jobs[PROMO_GUARD_JOB_ID];
  const term = job.steps.find((step) => step.name?.startsWith('Banned-term scan'));
  const media = job.steps.find((step) => step.name?.startsWith('Binary media guard'));
  const flagsStep = job.steps.find((step) => step.id === 'flags');
  assert.match(runOf(term as Step), /termcheck -mode=source -base HEAD\^1/);
  assert.match(runOf(media as Step), /mediaguard -base HEAD\^1/);
  assert.match(runOf(media as Step), /-events-json/, 'override authority is judged from the issue events');
  assert.match(runOf(flagsStep as Step), /promoguard" flags -base HEAD\^1/, 'kill switch from the base blob');
  for (const step of [term, media]) {
    assert.match(String(step?.['continue-on-error']), /steps\.flags\.outputs\.enforce != 'true'/, 'guardsEnforce kill switch');
  }
  const docs = job.steps.find((step) => step.name?.startsWith('Docs coverage'));
  assert.match(runOf(docs as Step), /docscoverage" -base HEAD\^1/);
  for (const step of job.steps) {
    assert.ok(!/promo-flags\.json|CODEOWNERS|allowlist\.txt/.test(runOf(step)), 'no step reads a gate input from the PR tree');
  }
});

// ---------------------------------------------------------------------------------------------
// Publication runs only after scans succeed.

/**
 * Evaluates a `${{ }}` job or step condition built from !, &&, ||, ==, !=, parentheses, string
 * literals, cancelled() and `needs.*` / `steps.*` references; anything else throws. A condition with no
 * status function gets GitHub's implicit success(), taken here as "no listed result failed or was skipped".
 */
function evaluateCondition(
  condition: string,
  context: { needs?: object; steps?: object; github?: object; cancelled?: boolean; implicitSuccess?: boolean },
): boolean {
  const body = condition.trim().replace(/^\$\{\{/, '').replace(/\}\}$/, '');
  const js = body
    .replace(/\b(needs|steps)\.([\w-]+)((?:\.[\w-]+)+)/g, (_m, root: string, id: string, rest: string) =>
      `${root}?.['${id}']${rest.split('.').slice(1).map((key) => `?.['${key}']`).join('')}`,
    );
  assert.ok(context.implicitSuccess || /\b(cancelled|always|success|failure)\(\)/.test(js), `condition has no status function: ${condition}`);
  const run = new Function('needs', 'steps', 'github', 'cancelled', `"use strict"; return Boolean(${js});`) as (
    needs: object, steps: object, github: object, cancelled: () => boolean,
  ) => boolean;
  return run(context.needs ?? {}, context.steps ?? {}, context.github ?? {}, () => context.cancelled ?? false);
}

type Results = { mode: string; decide: string; record: string; build: string; mediafresh: string; distcheck: string };
const needsFor = (r: Results) => ({
  decide: { result: r.decide, outputs: { mode: r.mode } },
  record: { result: r.record },
  build: { result: r.build },
  mediafresh: { result: r.mediafresh },
  'termcheck-dist': { result: r.distcheck },
});
const green = { decide: 'success', build: 'success', mediafresh: 'success', distcheck: 'success' };
const fullRun: Results = { ...green, mode: 'record', record: 'success' };
const reuseRun: Results = { ...green, mode: 'reuse', record: 'skipped' };

test('deployCondition_should_AllowOnlyRunsWhereEveryApplicableScanSucceeded', () => {
  const condition = String(loadDeploy().jobs.deploy.if);
  const deploys = (r: Results, cancelled = false) => evaluateCondition(condition, { needs: needsFor(r), cancelled });

  // A scheduled last-known-good fallback is a record run with the same results as a full one.
  assert.equal(deploys(fullRun), true, 'full run');
  assert.equal(deploys(reuseRun), true, 'reuse run: record is skipped by design');
  assert.equal(deploys(fullRun, true), false, 'cancelled run');
  for (const record of ['failure', 'cancelled', 'skipped']) {
    assert.equal(deploys({ ...fullRun, record }), false, `record mode with record ${record}`);
  }
  assert.equal(deploys({ ...reuseRun, record: 'failure' }), false);
  assert.equal(deploys({ ...fullRun, mode: '' }), false, 'unknown mode');
  for (const base of [fullRun, reuseRun]) {
    for (const key of ['decide', 'build', 'mediafresh', 'distcheck'] as const) {
      for (const result of ['failure', 'cancelled', 'skipped']) {
        assert.equal(deploys({ ...base, [key]: result }), false, `${base.mode}: ${key} ${result}`);
      }
    }
  }
  for (const job of ['decide', 'record', 'build', 'mediafresh', 'termcheck-dist']) {
    assert.ok(needsOf(loadDeploy().jobs.deploy).includes(job), `deploy needs ${job} to read its result`);
  }
});

test('shardUpload_should_RunOnlyWhenBothScansSucceeded', () => {
  const record = loadDeploy().jobs.record;
  const condition = String(stepNamed(record, 'Upload shard media').if);
  const uploads = (dom: string, ocr: string) =>
    evaluateCondition(condition, { steps: { dom_scan: { outcome: dom }, ocr_scan: { outcome: ocr } } });

  assert.equal(uploads('success', 'success'), true, 'kept even when recording failed partway');
  for (const outcome of ['failure', 'cancelled', 'skipped', '']) {
    assert.equal(uploads(outcome, 'success'), false, `DOM-text scan ${outcome || 'not run'}`);
    assert.equal(uploads('success', outcome), false, `OCR scan ${outcome || 'not run'}`);
  }
  for (const [name, id] of [['Scan DOM text for banned terms', 'dom_scan'], ['OCR the shots and scan for banned terms', 'ocr_scan']]) {
    const scan = stepNamed(record, name);
    assert.equal(scan.id, id);
    assert.equal(scan['continue-on-error'], undefined, `${name} must fail the job`);
  }
  assert.equal(record['continue-on-error' as keyof Job], undefined);
});

test('buildJob_should_ScanTheSiteBeforeEitherUpload', () => {
  const steps = loadDeploy().jobs.build.steps;
  const scan = steps.findIndex((step) => step.name === 'Scan the built site before it is uploaded');
  assert.notEqual(scan, -1, 'build scans the site');
  assert.match(runOf(steps[scan]), /termcheck" -redact -mode=dist -dir website\/dist$/);
  assert.equal(steps[scan]['continue-on-error'], undefined);
  assert.equal(steps[scan].if, undefined);
  assert.ok(steps.findIndex((step) => step.name === 'Build site') < scan);
  const uploads = steps.filter((step) => /upload-(pages-)?artifact@/.test(step.uses ?? ''));
  assert.equal(uploads.length, 2);
  for (const upload of uploads) {
    assert.ok(steps.indexOf(upload) > scan, `${upload.name} runs after the scan`);
    assert.equal(upload.if, undefined, `${upload.name} keeps the default success() condition`);
  }
});

test('deployWorkflow_should_HaveNoUnreviewedUploadSteps', () => {
  const uploads = Object.entries(loadDeploy().jobs).flatMap(([job, { steps }]) =>
    (steps ?? []).filter((step) => /upload|actions\/cache|release/.test(step.uses ?? '')).map((step) => `${job}: ${step.name}`),
  );
  // A new entry that can carry media needs the same gating as the ones here.
  assert.deepEqual(uploads.sort(), [
    'binary: Upload binary',
    'build: Upload Pages artifact',
    'build: Upload site dist for the post-build gates',
    'decide: Upload promo plan',
    'publish-lkg: Upload last-known-good media',
    'record: Upload shard media',
    'record: Cache Playwright browsers',
  ].sort());
});

test('publishLkg_should_RequireASuccessfulRecordJob', () => {
  const job = loadDeploy().jobs['publish-lkg'];
  assert.ok(needsOf(job).includes('record'));
  assert.match(job.if ?? '', /needs\.record\.result == 'success'/);
  assert.ok(!/always\(\)|cancelled\(\)|failure\(\)/.test(job.if ?? ''), 'keeps the implicit success()');
});

/**
 * Runs a record-job scan step the way the runner does (`bash -e`) against stub tools. `termcheck` is the
 * stub's shell body ($4 is the scanned directory); ffmpeg and tesseract only create the expected files.
 * Each file's content is its own path.
 */
function runScanStep(name: string, files: string[], termcheck: string): number | null {
  const root = mkdtempSync(path.join(os.tmpdir(), 'scan-step-'));
  try {
    const stub = (file: string, body: string) => {
      mkdirSync(path.dirname(file), { recursive: true });
      writeFileSync(file, `#!/bin/sh\n${body}\n`, { mode: 0o755 });
    };
    stub(path.join(root, 'promo-plan/termcheck'), termcheck);
    stub(path.join(root, 'bin/ffmpeg'), 'for a; do out=$a; done; : > "$out"');
    stub(path.join(root, 'bin/tesseract'), ': > "$2.tsv"');
    for (const file of files) {
      mkdirSync(path.dirname(path.join(root, 'media-out', file)), { recursive: true });
      writeFileSync(path.join(root, 'media-out', file), file);
    }
    const script = runOf(stepNamed(loadDeploy().jobs.record, name));
    return spawnSync('bash', ['-e', '-c', script], {
      cwd: repoRoot,
      env: { ...process.env, RUNNER_TEMP: root, PATH: `${path.join(root, 'bin')}:${process.env.PATH}` },
    }).status;
  } finally {
    rmSync(root, { recursive: true, force: true });
  }
}

test('scanSteps_should_FailWhenTheScanFailsOrCannotRun', () => {
  const dom = 'Scan DOM text for banned terms';
  const ocr = 'OCR the shots and scan for banned terms';
  const media = ['clips/a.webm', 'clips/a.mp4', 'dom-text/a.txt', 'shots/a-poster.webp'];

  const [pass, finding] = ['exit 0', 'exit 1'];
  assert.equal(runScanStep(dom, media, pass), 0);
  assert.equal(runScanStep(ocr, media, pass), 0);
  assert.notEqual(runScanStep(dom, media, finding), 0, 'DOM-text finding');
  assert.notEqual(runScanStep(ocr, media, finding), 0, 'OCR finding');
  assert.notEqual(runScanStep(dom, ['clips/a.webm'], pass), 0, 'clip with no DOM text at all');
  assert.notEqual(runScanStep(dom, [...media, 'clips/b.mp4'], pass), 0, 'one clip without its DOM text');
  const transcript = [...media, 'clips/a.transcript.json'];
  assert.notEqual(runScanStep(dom, transcript, '! grep -rq transcript.json "$4"'), 0, 'the transcript is among the scanned files');
});

// ---------------------------------------------------------------------------------------------
// Gate lines that no other test pinned: each of these can be deleted or loosened without a red build.

const OCR_SCRIPT_PATH = path.join(repoRoot, 'scripts/ocr-scan-media.sh');

test('termcheckSteps_should_RedactTheTermsTheyScan', () => {
  const doc = loadDeploy();
  const scans = [
    stepNamed(doc.jobs.build, 'Scan the built site before it is uploaded'),
    stepNamed(doc.jobs['termcheck-dist'], 'Scan the built site for banned terms'),
    stepNamed(doc.jobs.record, 'Scan DOM text for banned terms'),
  ];
  for (const scan of scans) {
    const termchecks = runOf(scan).split('\n').filter((line) => line.includes('termcheck" -'));
    assert.ok(termchecks.length > 0, `${scan.name} runs termcheck`);
    for (const line of termchecks) assert.match(line, / -redact /, `${scan.name}: CI logs are public, ${line.trim()}`);
  }
});

test('recordJob_should_RunTheLeakPatternsOverTheDomText', () => {
  const dom = runOf(stepNamed(loadDeploy().jobs.record, 'Scan DOM text for banned terms'));
  assert.match(dom, /termcheck" -redact -patterns=leak -leak-ignore \/Users\/dev\/ -dir "\$RUNNER_TEMP\/media-out\/dom-text"/);
});

test('scanSteps_should_NeverContinueOnError_And_ScanJobsShouldBlockDeploy', () => {
  const doc = loadDeploy();
  for (const name of ['termcheck-dist', 'mediafresh', 'build', 'record']) {
    assert.equal(doc.jobs[name]['continue-on-error' as keyof Job], undefined, `${name} job must fail the run`);
  }
  const scans: Array<[string, string]> = [
    ['termcheck-dist', 'Scan the built site for banned terms'],
    ['mediafresh', 'Freshness and budgets (mediatool fresh)'],
    ['build', 'Scan the built site before it is uploaded'],
    ['build', 'OCR the committed website media'],
  ];
  for (const [job, step] of scans) {
    assert.equal(stepNamed(doc.jobs[job], step)['continue-on-error'], undefined, `${job}: ${step}`);
  }
});

test('shardUpload_should_CarryOnlyClipsShotsAndTheManifest', () => {
  const upload = stepNamed(loadDeploy().jobs.record, 'Upload shard media');
  const paths = String(upload.with?.path)
    .split('\n')
    .map((line) => line.trim())
    .filter(Boolean);
  assert.deepEqual(
    paths,
    ['${{ runner.temp }}/media-out/clips', '${{ runner.temp }}/media-out/shots', '${{ runner.temp }}/media-out/manifest-${{ matrix.shard }}.json'],
    'dom-text, ocr-text and the rest of media-out stay out of the artifact',
  );
});

test('publishLkg_should_PublishOnlyFromMainAfterACleanFreshnessCheck', () => {
  const condition = String(loadDeploy().jobs['publish-lkg'].if);
  const publishes = (over: { ref?: string; mode?: string; record?: string; lkg?: string; clean?: string }) =>
    evaluateCondition(condition, {
      implicitSuccess: true,
      github: { ref: over.ref ?? 'refs/heads/main' },
      needs: {
        decide: { outputs: { mode: over.mode ?? 'record' } },
        record: { result: over.record ?? 'success' },
        build: { outputs: { lkg_used: over.lkg ?? '' } },
        mediafresh: { outputs: { clean: over.clean ?? 'true' } },
      },
    });
  assert.equal(publishes({}), true);
  assert.equal(publishes({ ref: 'refs/heads/some-branch' }), false, 'a branch run never publishes last-known-good');
  assert.equal(publishes({ ref: 'refs/pull/1/merge' }), false);
  assert.equal(publishes({ mode: 'reuse' }), false);
  assert.equal(publishes({ record: 'failure' }), false);
  assert.equal(publishes({ lkg: 'true' }), false, 'a fallback deploy is not a new known-good');
  assert.equal(publishes({ clean: 'false' }), false);
});

test('buildJob_should_OcrEveryCommittedMediaFileUnderWebsitePublic', () => {
  const step = stepNamed(loadDeploy().jobs.build, 'OCR the committed website media');
  const ci = yaml.load(readFileSync(WEBSITE_CI_WORKFLOW_PATH, UTF8)) as Workflow;
  const scanned = (run: string) => run.match(/ocr-scan-media\.sh .*? 50 (.+)$/m)?.[1].split(/\s+/) ?? [];
  const ciStep = stepNamed(ci.jobs.site, 'Smoke: OCR the committed website media');
  assert.deepEqual(scanned(runOf(ciStep)), scanned(runOf(step)), 'the PR gate scans what deploy scans');

  const media = /\.(png|webp|jpe?g|gif|webm|mp4)$/i;
  const walk = (dir: string): string[] =>
    readdirSync(dir, { withFileTypes: true }).flatMap((entry) =>
      entry.isDirectory() ? walk(path.join(dir, entry.name)) : [path.join(dir, entry.name)],
    );
  // Icons carry no text; everything else committed there is published and must be read.
  const icons = new Set(['apple-touch-icon.png', 'favicon-32.png']);
  for (const file of walk(path.join(repoRoot, 'website/public')).filter((f) => media.test(f) && !icons.has(path.basename(f)))) {
    const rel = path.relative(repoRoot, file);
    assert.ok(
      scanned(runOf(step)).some((root) => rel === root || rel.startsWith(`${root}/`)),
      `${rel} is committed media that no OCR scan reads`,
    );
  }
});

/** Runs scripts/ocr-scan-media.sh against stub ffmpeg, tesseract and termcheck; returns the exit status and what tesseract was asked to read. */
function runOcrScript(opts: { files: string[]; tesseract?: string }) {
  const root = mkdtempSync(path.join(os.tmpdir(), 'ocr-script-'));
  try {
    const stub = (file: string, body: string) => {
      mkdirSync(path.dirname(file), { recursive: true });
      writeFileSync(file, `#!/bin/sh\n${body}\n`, { mode: 0o755 });
    };
    const read = path.join(root, 'tesseract-reads');
    const termcheckArgs = path.join(root, 'termcheck-args');
    stub(
      path.join(root, 'bin/ffmpeg'),
      'for a; do out=$a; done; case "$out" in *%03d*) : > "$(echo "$out" | sed "s/%03d/001/")"; : > "$(echo "$out" | sed "s/%03d/002/")";; *) : > "$out";; esac',
    );
    stub(path.join(root, 'bin/tesseract'), opts.tesseract ?? `echo "$2" >> "${read}"; : > "$2.tsv"`);
    stub(path.join(root, 'bin/termcheck'), `echo "$@" >> "${termcheckArgs}"`);
    const media = path.join(root, 'media');
    for (const file of opts.files) {
      mkdirSync(path.dirname(path.join(media, file)), { recursive: true });
      writeFileSync(path.join(media, file), file);
    }
    const result = spawnSync('bash', [OCR_SCRIPT_PATH, path.join(root, 'bin/termcheck'), path.join(root, 'out'), '50', media], {
      env: { ...process.env, PATH: `${path.join(root, 'bin')}:${process.env.PATH}` },
      encoding: 'utf8',
    });
    return {
      status: result.status,
      stderr: result.stderr,
      reads: existsSync(read) ? readFileSync(read, UTF8).trim().split('\n').map((line) => path.basename(line)) : [],
      termcheckArgs: existsSync(termcheckArgs) ? readFileSync(termcheckArgs, UTF8).trim() : '',
    };
  } finally {
    rmSync(root, { recursive: true, force: true });
  }
}

test('ocrScript_should_ReadPngAndWebpStillsAndEveryClipFrame', () => {
  const run = runOcrScript({ files: ['shots/a.webp', 'shots/b.png', 'clips/c.webm', 'clips/d.mp4'] });
  assert.equal(run.status, 0, run.stderr);
  // 2 stills, plus 2 stub frames for each of the 2 clips.
  assert.equal(run.reads.length, 6, run.reads.join(','));
  assert.ok(run.reads.includes('media__shots__b--png'), 'a .png still is read');
  assert.ok(run.reads.includes('media__clips__c--webm--frame-001'), 'clip frames are read');
  assert.match(run.termcheckArgs, /-redact -mode=media-text -min-words 50 -min-words-per-source 5 -dir /);
  assert.match(run.termcheckArgs, /^-redact -patterns=leak -leak-ignore Users\/dev -dir \S+$/m, 'the leak patterns run over the OCR text');
});

test('ocrScript_should_FailWhenOcrProducesNoOutputOrThereIsNothingToRead', () => {
  const none = runOcrScript({ files: ['shots/a.png'], tesseract: ':' });
  assert.notEqual(none.status, 0);
  assert.match(none.stderr, /OCR produced no output/);
  assert.equal(none.termcheckArgs, '', 'termcheck must not run on an empty OCR directory');

  const nothing = runOcrScript({ files: ['notes.txt'] });
  assert.notEqual(nothing.status, 0, 'a directory with no image or video');
  assert.match(nothing.stderr, /no images or videos/);

  assert.notEqual(runOcrScript({ files: ['shots/a.png'], tesseract: 'exit 1' }).status, 0, 'a tesseract failure fails the scan');
});

test('ocrScans_should_RequireAtLeastFiftyRecognisedWords_Everywhere', () => {
  const doc = loadDeploy();
  const ci = yaml.load(readFileSync(WEBSITE_CI_WORKFLOW_PATH, UTF8)) as Workflow;
  const runs = [
    runOf(stepNamed(doc.jobs.record, 'OCR the shots and scan for banned terms')),
    runOf(stepNamed(doc.jobs.build, 'OCR the committed website media')),
    runOf(stepNamed(ci.jobs.site, 'Smoke: OCR the committed website media')),
  ];
  for (const run of runs) {
    const minWords = Number(run.replace(/\\\n/g, ' ').match(/ocr-scan-media\.sh\s+\S+\s+\S+\s+(\d+)\s/)?.[1]);
    assert.ok(minWords >= 50, `min-words is ${minWords} in: ${run.trim().split('\n').pop()}`);
  }
});

test('mediaWorkflows_should_ShareOneToolboxPin_And_NotAptInstallItsTools_When_YamlParsed', () => {
  const deploy = loadDeploy();
  const ci = yaml.load(readFileSync(WEBSITE_CI_WORKFLOW_PATH, UTF8)) as Workflow;
  const toolbox = (steps: Step[]) => steps.filter((step) => step.uses?.startsWith('tstapler/bazel-toolbox/setup-tools@'));
  const record = toolbox(deploy.jobs.record.steps);
  const smoke = toolbox(Object.values(ci.jobs).flatMap((job) => job.steps));
  assert.equal(record.length, 1);
  assert.equal(smoke.length, 1);
  // A PR smoke run must record with the same tools as the deploy.
  for (const step of smoke) assert.deepEqual(step.with, record[0].with);
  const build = toolbox(deploy.jobs.build.steps);
  const video = yaml.load(readFileSync(path.join(path.dirname(WEBSITE_CI_WORKFLOW_PATH), 'e2e-video.yml'), UTF8)) as Workflow;
  const gifs = toolbox(Object.values(video.jobs).flatMap((job) => job.steps ?? []));
  assert.equal(gifs.length, 1);
  const all = [...record, ...smoke, ...build, ...gifs];
  assert.equal(new Set(all.map((step) => step.uses)).size, 1, 'one toolbox commit across the media workflows');
  assert.match(all[0].uses ?? '', /@[0-9a-f]{40}$/);
  // Everything these jobs run must come from the toolbox pin, not the runner's package index.
  for (const step of [...Object.values(deploy.jobs), ...Object.values(ci.jobs)].flatMap((job) => job.steps)) {
    assert.doesNotMatch((step.run ?? '').replace(/\\\n/g, ' '), /\bapt(-get)?\b.*\binstall\b/, step.name);
  }
  const has = (steps: Step[], tool: string) => steps.some((step) => String(step.with?.tools).split(' ').includes(tool));
  for (const tool of ['ffmpeg', 'ffprobe']) assert.ok(has(record, tool) && has(gifs, tool), tool);
  assert.ok(has(build, 'ffmpeg'), 'the build job OCRs the committed videos');
});
