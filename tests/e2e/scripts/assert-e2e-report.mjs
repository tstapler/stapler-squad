#!/usr/bin/env node
/**
 * CI guard for a Playwright JSON report (one shard's, or the merged one): fail when the run did not
 * actually execute tests: a server that never started, a global-setup error, or zero executed tests
 * each once produced a green shard that ran nothing. Raw test failures are not a failure by default
 * (e2e-full.yml's shards are report-only; the baseline comparator judges them). A caller with no
 * comparator passes --fail-on-unexpected; flaky tests (passed on retry) still pass.
 *
 *   node assert-e2e-report.mjs <report.json> [--label "<name>"] [--fail-on-unexpected]
 */
import fs from 'node:fs';

function checkReport(report, failOnUnexpected) {
  const problems = [];
  const stats = report?.stats ?? {};
  const executed = (stats.expected ?? 0) + (stats.unexpected ?? 0) + (stats.flaky ?? 0);
  if (executed === 0) problems.push('zero tests executed');
  if (failOnUnexpected && (stats.unexpected ?? 0) > 0) problems.push(`${stats.unexpected} test(s) failed`);
  // Playwright reports a --global-timeout cut-off as these two runner errors (see run-ci-shard.sh).
  const cutOff = /Timed out waiting \d+s for the (teardown for )?test suite to run/;
  for (const err of report?.errors ?? []) {
    const line = (err.message ?? JSON.stringify(err)).replace(/\u001b\[[0-9;]*m/g, '').split('\n')[0].slice(0, 300);
    problems.push(cutOff.test(line) ? `shard hit its global timeout and was cut off (${line})` : `runner error: ${line}`);
  }
  return { executed, stats, problems };
}

function main(argv) {
  const file = argv[2];
  const label = argv.includes('--label') ? argv[argv.indexOf('--label') + 1] : file;
  if (!file || !fs.existsSync(file)) {
    console.error(`::error::${label}: Playwright JSON report missing (${file}); the run did not reach reporting`);
    return 1;
  }
  let report;
  try {
    report = JSON.parse(fs.readFileSync(file, 'utf8'));
  } catch (err) {
    console.error(`::error::${label}: Playwright JSON report unreadable (${err.message})`);
    return 1;
  }
  const { executed, stats, problems } = checkReport(report, argv.includes('--fail-on-unexpected'));
  const summary = `${label}: executed=${executed} expected=${stats.expected ?? 0} unexpected=${stats.unexpected ?? 0} flaky=${stats.flaky ?? 0} skipped=${stats.skipped ?? 0}`;
  if (problems.length > 0) {
    console.error(`::error::${summary}; ${problems.join('; ')}`);
    return 1;
  }
  console.log(summary);
  return 0;
}

process.exit(main(process.argv));
