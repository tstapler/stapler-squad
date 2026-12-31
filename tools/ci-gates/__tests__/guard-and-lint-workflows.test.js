'use strict';

// Assertions on workflows other than deploy-website.yml and website-ci.yml. They live here, not in
// website/tests, because lint.yml runs this suite on every .github/workflows/** change. In website/tests they ran
// only when website files changed, so #2230's lint.yml edit passed its PR and failed the next site deploy.

const { test } = require('node:test');
const assert = require('node:assert/strict');
const fs = require('fs');
const path = require('path');
const yaml = require('js-yaml');

const WORKFLOWS_DIR = path.join(__dirname, '..', '..', '..', '.github', 'workflows');
const loadWorkflow = (name) => yaml.load(fs.readFileSync(path.join(WORKFLOWS_DIR, name), 'utf8'));

// Legacy publishing is retired: no demo-publish workflow and no demo-gifs-latest release reference.
test('workflows_should_NotReferenceRetiredDemoPublish_When_Scanned', () => {
  assert.ok(!fs.existsSync(path.join(WORKFLOWS_DIR, 'demo-publish.yml')), 'demo-publish.yml must be deleted');
  for (const file of fs.readdirSync(WORKFLOWS_DIR)) {
    const text = fs.readFileSync(path.join(WORKFLOWS_DIR, file), 'utf8');
    assert.ok(!/(?<!website-)demo-gifs-latest/.test(text), `${file} references the retired demo-gifs-latest release`);
  }
});

// docscoverage must never fall back to its merge-base default in CI: each event names its base
// (Task 4.1.4a). github.event.before is the push base here; pull requests run it in the always-run
// pr-guards job with HEAD^1 (see the guard-workflow tests below).
test('lintWorkflow_should_PassExplicitBasePerEvent_When_DocsCoverageStepParsed', () => {
  const build = loadWorkflow('lint.yml');
  const steps = Object.values(build.jobs).flatMap((job) => job.steps ?? []);
  const step = steps.find((candidate) => candidate.name?.startsWith('Docs coverage'));
  assert.ok(step, 'lint.yml has a Docs coverage step');
  const run = String(step.run);

  assert.equal(step.if, "${{ !cancelled() && github.event_name != 'pull_request' }}", 'PRs run docs coverage in pr-guards, not lint.yml');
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
  const build = loadWorkflow('lint.yml');
  const upload = Object.values(build.jobs)
    .flatMap((job) => job.steps ?? [])
    .find((step) => step.name === 'Upload docs-coverage trend');
  assert.ok(upload, 'lint.yml uploads the trend artifact');
  assert.equal(upload.with?.name, 'docs-coverage-trend');

  const trend = loadWorkflow('deploy-website.yml').jobs.notify.steps.find((step) => step.name === 'Docs coverage trend check');
  assert.ok(trend, 'notify has a trend step');
  assert.match(String(trend.if), /schedule/);
  assert.match(String(trend.run), /docscoverage trend/);
});

// ---------------------------------------------------------------------------------------------
// backlog-scaffolding-guard.yml: the always-run PR guard workflow (Tasks 1.1.4b0, 1.1.4b, 2.1.1b, 2.1.1c).

// One job holds the diff guards, the promo guards and the Bazel guards (ci-cutover-plan.md S5).
const PROMO_GUARD_JOB_ID = 'pr-guards';
const loadGuard = () => loadWorkflow('backlog-scaffolding-guard.yml');
const runOf = (step) => String(step.run ?? '');

test('guardWorkflow_should_HaveNoPathFilterAndNeverUsePullRequestTarget_When_Parsed', () => {
  const text = fs.readFileSync(path.join(WORKFLOWS_DIR, 'backlog-scaffolding-guard.yml'), 'utf8');
  const pr = loadGuard().on.pull_request;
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
  assert.match(runOf(build), /promoguard/);
  assert.equal(job.steps[0].id, 'scope', 'first step decides relevance so the check always reports');
});

test('guardWorkflow_should_ReadEveryGateInputFromTheBaseBlob_When_PromoGuardsParsed', () => {
  const job = loadGuard().jobs[PROMO_GUARD_JOB_ID];
  const term = job.steps.find((step) => step.name?.startsWith('Banned-term scan'));
  const media = job.steps.find((step) => step.name?.startsWith('Binary media guard'));
  const flagsStep = job.steps.find((step) => step.id === 'flags');
  assert.match(runOf(term), /termcheck -mode=source -base HEAD\^1/);
  assert.match(runOf(media), /mediaguard -base HEAD\^1/);
  assert.match(runOf(media), /-events-json/, 'override authority is judged from the issue events');
  assert.match(runOf(flagsStep), /promoguard" flags -base HEAD\^1/, 'kill switch from the base blob');
  for (const step of [term, media]) {
    assert.match(String(step?.['continue-on-error']), /steps\.flags\.outputs\.enforce != 'true'/, 'guardsEnforce kill switch');
  }
  const docs = job.steps.find((step) => step.name?.startsWith('Docs coverage'));
  assert.match(runOf(docs), /docscoverage" -base HEAD\^1/);
  for (const step of job.steps) {
    assert.ok(!/promo-flags\.json|CODEOWNERS|allowlist\.txt/.test(runOf(step)), 'no step reads a gate input from the PR tree');
  }
});
