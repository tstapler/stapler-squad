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

test('build_E2eBunRunSteps_should_UseBash_InPlaywrightContainer', () => {
  const source = fs.readFileSync(path.join(WORKFLOWS_DIR, 'build.yml'), 'utf8');
  const duplicateDefaults = source.replace('    defaults:', '    defaults: {}\n    defaults:');
  assert.throws(() => yaml.load(duplicateDefaults), /duplicated mapping key/);
  const job = loadWorkflow('build.yml').jobs['e2e-bun'];
  assert.ok(job.container);
  assert.equal(job.defaults?.run?.shell, 'bash');
  for (const step of job.steps.filter((step) => step.run)) {
    assert.equal(step.shell ?? job.defaults.run.shell, 'bash', step.name);
  }
});

test('build_CheckNewRPCsHaveTestsStep_should_NotHaveContinueOnError_When_ParsedFromRealYAML', () => {
  // Moved from the `test` job to `test-affected` (registry-validation.yml's
  // removal, folded its exact-match divergence check into this step) -- see
  // that commit's message for why the two checks were redundant.
  const doc = loadWorkflow('build.yml');
  const step = findStep(doc, 'test-affected', 'Check new RPCs have tests');
  assert.notEqual(step['continue-on-error'], true);
});

// S9 (ci-cutover-plan.md): the PR e2e check is blocking, and the legacy full suite left the PR path.
test('bazelE2e_E2eJob_should_BeBlockingUnlessBazelAdvisoryIsTrue', () => {
  const job = loadWorkflow('bazel-e2e.yml').jobs.e2e;
  assert.equal(job.name, 'e2e');
  assert.equal(job['continue-on-error'], "${{ vars.BAZEL_ADVISORY == 'true' }}");
});

test('build_ShouldRunOnPushAndCalls_But_NotOnPullRequests', () => {
  const on = loadWorkflow('build.yml').on;
  assert.deepEqual(on.pull_request.branches, ['ci-legacy-off']);
  assert.ok('push' in on && 'workflow_dispatch' in on && 'workflow_call' in on);
});

test('nightly_E2eFullChromium_should_CallBuildWorkflow_InItsOwnNonCancellingGroup', () => {
  const job = loadWorkflow('nightly.yml').jobs['e2e-full-chromium'];
  assert.equal(job.uses, './.github/workflows/build.yml');
  assert.deepEqual(job.concurrency, { group: 'e2e-full-nightly', 'cancel-in-progress': false });
});

test('uxAnalysis_should_RunOnPullRequestsOnlyWhenLabelled', () => {
  const doc = loadWorkflow('ux-analysis.yml');
  assert.deepEqual(doc.on.pull_request.types, ['labeled']);
  assert.ok(doc.on.schedule && doc.on.push);
  assert.match(doc.jobs['ux-analysis'].if, /run-ux-analysis/);
});
