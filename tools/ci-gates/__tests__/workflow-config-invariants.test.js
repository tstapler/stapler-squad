'use strict';

// AC #7: this item's comment-gating changes must not affect any existing
// blocking check. Parses the real workflow YAML (not a copy) and asserts on
// the specific steps AC #7 names, so a future edit that accidentally loosens
// one of these is caught here instead of only by a human re-reading a diff.

const { test } = require('node:test');
const assert = require('node:assert/strict');
const fs = require('fs');
const path = require('path');
const yaml = require('js-yaml');

const WORKFLOWS_DIR = path.join(__dirname, '..', '..', '..', '.github', 'workflows');

function loadWorkflow(name) {
  return yaml.load(fs.readFileSync(path.join(WORKFLOWS_DIR, name), 'utf8'));
}

function findStep(doc, jobName, stepName) {
  const job = doc.jobs[jobName];
  assert.ok(job, `job "${jobName}" not found`);
  const step = (job.steps || []).find((s) => s.name === stepName);
  assert.ok(step, `step "${stepName}" not found in job "${jobName}"`);
  return step;
}

test('uxAnalysis_AxeStep_should_NotHaveContinueOnError_When_ParsedFromRealYAML', () => {
  const doc = loadWorkflow('ux-analysis.yml');
  const step = findStep(doc, 'ux-analysis', 'Run Axe accessibility tests');
  assert.notEqual(step['continue-on-error'], true);
});

test('e2eFull_E2eGateSteps_should_UseBash_InPlaywrightContainer', () => {
  const source = fs.readFileSync(path.join(WORKFLOWS_DIR, 'e2e-full.yml'), 'utf8');
  const duplicateDefaults = source.replace('    defaults:', '    defaults: {}\n    defaults:');
  assert.throws(() => yaml.load(duplicateDefaults), /duplicated mapping key/);
  const job = loadWorkflow('e2e-full.yml').jobs.e2e;
  assert.ok(job.container);
  assert.equal(job.defaults?.run?.shell, 'bash');
  for (const step of job.steps.filter((step) => step.run)) {
    assert.equal(step.shell ?? job.defaults.run.shell, 'bash', step.name);
  }
});

test('lint_CheckNewRPCsHaveTestsStep_should_NotHaveContinueOnError_When_ParsedFromRealYAML', () => {
  // build.yml's test-affected carried this check until it was retired (S10); gates runs it on PRs and pushes.
  const doc = loadWorkflow('lint.yml');
  const step = findStep(doc, 'lint', 'Check new RPCs have tests');
  assert.notEqual(step['continue-on-error'], true);
});

// S9 (ci-cutover-plan.md): the PR e2e check is blocking, and the legacy full suite left the PR path.
test('bazelE2e_E2eJob_should_BeBlockingUnlessBazelAdvisoryIsTrue', () => {
  const job = loadWorkflow('bazel-e2e.yml').jobs.e2e;
  assert.equal(job.name, 'e2e');
  assert.equal(job['continue-on-error'], "${{ vars.BAZEL_ADVISORY == 'true' }}");
  const shards = loadWorkflow('bazel-e2e.yml').jobs['e2e-shard'];
  assert.equal(shards['continue-on-error'], job['continue-on-error']);
  assert.ok(job.needs.includes('e2e-shard'), 'the e2e status must depend on the shards');
});

test('e2eFull_ShouldRunOnPushAndCalls_But_NotOnPullRequests', () => {
  const on = loadWorkflow('e2e-full.yml').on;
  assert.ok(!('pull_request' in on));
  assert.ok('push' in on && 'workflow_dispatch' in on && 'workflow_call' in on);
});

test('e2eFull_BinaryJob_should_BuildWithBazel_NotMakeOrNativeGo', () => {
  const job = loadWorkflow('e2e-full.yml').jobs['e2e-binary'];
  const scripts = job.steps.map((step) => step.run || '').join('\n');
  assert.match(scripts, /bazel build --config=ci --stamp/);
  assert.doesNotMatch(scripts, /\bmake\b|\bbuf\b|go build/);
});

test('nightly_E2eFullChromium_should_CallE2eFullWorkflow_InItsOwnNonCancellingGroup', () => {
  const job = loadWorkflow('nightly.yml').jobs['e2e-full-chromium'];
  assert.equal(job.uses, './.github/workflows/e2e-full.yml');
  assert.equal(job.with['secondary-browsers'], true);
  assert.deepEqual(job.concurrency, { group: 'e2e-full-nightly', 'cancel-in-progress': false });
});

test('uxAnalysis_should_RunOnPullRequestsOnlyWhenLabelled', () => {
  const doc = loadWorkflow('ux-analysis.yml');
  assert.deepEqual(doc.on.pull_request.types, ['labeled']);
  assert.ok(doc.on.schedule && doc.on.push);
  assert.match(doc.jobs['ux-analysis'].if, /run-ux-analysis/);
});

// main has required checks, so GitHub refuses a direct push (GH006): ten nightly rows were lost that way in December 2026.
test('nightlyFlake_should_RecordItsRowOnTheLedgerBranch_NotOnMain', () => {
  const step = findStep(loadWorkflow('bazel-nightly-flake.yml'), 'flake', 'Append the run to the soak ledger');
  assert.match(step.run, /push-data-branch\.sh \$\{DRY_RUN:\+"\$DRY_RUN"\} ci-soak-ledger /);
  assert.doesNotMatch(step.run, /git push/);
  assert.equal(step.env.DRY_RUN, "${{ github.ref != 'refs/heads/main' && '--dry-run' || '' }}");
  assert.equal(step['continue-on-error'], undefined, 'a lost row must turn the run red');
});
