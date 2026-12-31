'use strict';

// lint.yml's 'npx jest' step must run exactly the suites //web-app:jest ignores,
// so every suite runs in one of the two places.

const { test } = require('node:test');
const assert = require('node:assert/strict');
const fs = require('fs');
const path = require('path');
const yaml = require('js-yaml');

const ROOT = path.join(__dirname, '..', '..', '..');

function bazelIgnorePatterns() {
  const src = fs.readFileSync(path.join(ROOT, 'web-app', 'BUILD.bazel'), 'utf8');
  const block = /ignore_patterns\s*=\s*\[([\s\S]*?)\]/.exec(src);
  assert.ok(block, 'ignore_patterns not found in web-app/BUILD.bazel');
  // Starlark strings: "\\." is a regex `\.`.
  return [...block[1].matchAll(/"((?:[^"\\]|\\.)*)"/g)].map((m) => m[1].replace(/\\\\/g, '\\'));
}

function workflowPatterns() {
  const doc = yaml.load(fs.readFileSync(path.join(ROOT, '.github', 'workflows', 'lint.yml'), 'utf8'));
  const step = doc.jobs['web-gates'].steps.find((s) => s.name === 'npx jest');
  assert.ok(step, 'step "npx jest" not found in lint.yml');
  const m = /--testPathPatterns '([^']*)'/.exec(step.run);
  assert.ok(m, 'no --testPathPatterns in the npx jest step');
  return m[1];
}

test('lintJest_should_RunExactlyTheSuites_BazelJestIgnores', () => {
  const ignored = bazelIgnorePatterns();
  assert.ok(ignored.length > 0);
  assert.equal(workflowPatterns(), ignored.join('|'));
});

test('lintJest_should_CoverEveryJestProject_ExactlyOnce', () => {
  const cfg = fs.readFileSync(path.join(ROOT, 'web-app', 'jest.config.js'), 'utf8');
  const projects = [...cfg.matchAll(/displayName:\s*"([^"]+)"/g)].map((m) => m[1]);
  const doc = yaml.load(fs.readFileSync(path.join(ROOT, '.github', 'workflows', 'lint.yml'), 'utf8'));
  const step = doc.jobs['web-gates'].steps.find((s) => s.name === 'npx jest (non-web-app projects)');
  assert.ok(step, 'non-web-app Jest step not found');
  const m = /--selectProjects ([^\n]+)/.exec(step.run);
  assert.ok(m, 'no --selectProjects in the step');
  // //web-app:jest (tools/bzl/bun/bun.bzl) runs only `web-app`.
  assert.deepEqual(m[1].trim().split(/\s+/).sort(), projects.filter((p) => p !== 'web-app').sort());
});
