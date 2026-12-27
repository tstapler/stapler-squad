import importlib.util
import pathlib
import sys
import unittest
from datetime import datetime, timedelta, timezone

_spec = importlib.util.spec_from_file_location(
    "prune", pathlib.Path(__file__).with_name("prune-actions-caches.py"))
prune = importlib.util.module_from_spec(_spec)
sys.modules["prune"] = prune
_spec.loader.exec_module(prune)

NOW = datetime(2026, 11, 10, tzinfo=timezone.utc)
MAIN = "refs/heads/main"
_ids = iter(range(1, 1000))


def cache(key, ref=MAIN, mb=100, age_days=0, used_days=0):
    return prune.Cache(next(_ids), key, ref, int(mb * 1e6),
                       NOW - timedelta(days=age_days), NOW - timedelta(days=used_days))


def run(caches, closed=()):
    return {c.id: why for c, why in prune.plan(caches, NOW, MAIN, lambda n: n in closed)}


class PruneTest(unittest.TestCase):
    def test_family_strips_hash_date_and_run_id(self):
        f = prune.family_of
        self.assertEqual(f("go-test-ubuntu24-x64-20261109"), "go-test-ubuntu24-x64")
        self.assertEqual(f("bun-Linux-" + "ab" * 32), "bun-Linux")
        self.assertEqual(f("setup-go-Linux-x64-ubuntu24-go-1.26.6-" + "f8" * 32),
                         "setup-go-Linux-x64-ubuntu24-go-1.26.6")
        self.assertEqual(f("bench-tier1-42587397140"), "bench-tier1")
        self.assertEqual(f("tmux-3.8-Linux-v1"), "tmux-3.8-Linux-v1")

    def test_keeps_only_the_newest_go_entry_per_family(self):
        rows = [cache(f"go-test-ubuntu24-x64-2026110{d}", age_days=10 - d) for d in range(1, 4)]
        self.assertEqual(sorted(run(rows)), [rows[0].id, rows[1].id])

    def test_keeps_only_the_newest_module_cache(self):
        rows = [cache("gomod-Linux-x64-" + str(d) * 64, age_days=10 - d, used_days=0) for d in range(1, 3)]
        self.assertEqual(sorted(run(rows)), [rows[0].id])

    def test_keeps_newest_two_per_family_and_never_the_newest(self):
        rows = [cache(f"web-node-modules-Linux-2026110{d}", age_days=10 - d) for d in range(1, 6)]
        doomed = run(rows)
        self.assertEqual(sorted(doomed), [rows[0].id, rows[1].id, rows[2].id])
        self.assertNotIn(rows[4].id, doomed)

    def test_closed_pr_and_stale_pr_entries_go_but_open_fresh_ones_stay(self):
        closed = cache("setup-go-x", ref="refs/pull/7/merge", mb=1100)
        stale = cache("go-test-a", ref="refs/pull/8/merge", used_days=4)
        fresh = cache("go-test-b", ref="refs/pull/9/merge", used_days=1)
        doomed = run([closed, stale, fresh], closed={7})
        self.assertEqual(set(doomed), {closed.id, stale.id})

    def test_size_cap_drops_oldest_used_but_spares_newest_main_and_bench(self):
        newest = cache("go-test-ubuntu24-x64-20261109", mb=5000)
        older = cache("go-test-ubuntu24-x64-20261108", mb=5000, age_days=1, used_days=1)
        bench = cache("bench-tier1-42", mb=5000)
        doomed = run([newest, older, bench])
        self.assertEqual(set(doomed), {older.id})

    def test_idle_family_newest_entry_is_pruned_but_active_one_is_kept(self):
        idle = cache("ghostty-wasm-" + "a" * 32, used_days=9, age_days=9)
        active = cache("buf-1.41.0-Linux-X64", used_days=0, age_days=20)
        self.assertEqual(set(run([idle, active])), {idle.id})

    def test_proxy_chain_packs_are_not_a_family_and_survive_the_per_family_cap(self):
        packs = [cache(f"bazel-main-pack-50914560980-1-6bd6b76f-f1-{i}", used_days=1) for i in range(25)]
        manifest = cache("bazel-main-manifest-50914560980-1-6bd6b76f-f1", used_days=1)
        self.assertEqual(run(packs + [manifest]), {})

    def test_idle_proxy_chain_entries_expire_and_go_last_under_the_size_cap(self):
        idle = cache("bazel-main-pack-1-1-ab12-f1-0", used_days=8)
        pack = cache("bazel-main-pack-2-1-cd34-f1-0", mb=2000, used_days=6)
        other = cache("web-node-modules-Linux-20261101", mb=5000, age_days=5, used_days=5)
        newest = cache("web-node-modules-Linux-20261109", mb=3000)
        self.assertEqual(set(run([idle, pack, other, newest])), {idle.id, other.id})

    def chain(self, stamp, n, age_days, mb=700, manifest="", prefix="bazel-main"):
        rows = [cache(f"{prefix}-pack-{stamp}-{i}", mb=mb, age_days=age_days) for i in range(n)]
        if manifest is not None:
            rows.append(cache(f"{prefix}-manifest-{stamp}{manifest}", mb=0.004, age_days=age_days))
        return rows

    def test_full_manifest_supersedes_every_earlier_entry_but_no_later_one(self):
        old = self.chain("1-1-ab-f1", 2, age_days=3)
        orphan = self.chain("1-1-ab-f2", 1, age_days=3, manifest=None)
        new = self.chain("2-1-cd-f1", 2, age_days=2, manifest="-full-a1")
        later = self.chain("2-1-cd-f2", 1, age_days=1, manifest=None)
        race = self.chain("2-1-99-f1", 1, age_days=4, prefix="bazel-main-race")
        self.assertEqual(prune.superseded_chain_ids(old + orphan + new + later + race),
                         {c.id for c in old + orphan})

    def test_nothing_is_superseded_without_a_full_newest_manifest(self):
        old = self.chain("1-1-ab-f1", 2, age_days=3, manifest="-full")
        for label, newer in {
            "large append or partial rewrite": self.chain("2-1-cd-f1", 9, age_days=1),
            "orphan shutdown flush": self.chain("2-1-cd-f2", 20, age_days=1, manifest=None),
        }.items():
            with self.subTest(label):
                self.assertEqual(prune.superseded_chain_ids(old + newer), set())

    def test_in_flight_peer_packs_uploaded_just_before_the_rewrite_are_kept(self):
        old = self.chain("1-1-ab-f1", 2, age_days=3)
        peer = self.chain("2-1-ee-f1", 2, age_days=1.001, manifest=None)
        new = self.chain("3-1-cd-f1", 2, age_days=1, manifest="-full")
        self.assertEqual(prune.superseded_chain_ids(old + peer + new), {c.id for c in old})

    def test_tagged_packs_and_retried_manifests_belong_to_their_flush(self):
        old = self.chain("1-1-ab-f1", 2, age_days=3)
        tagged = [cache(f"bazel-main-pack-2-1-cd-f1{tag}-0", age_days=1) for tag in ("c1", "a")]
        manifest = cache("bazel-main-manifest-2-1-cd-f1r1-full", mb=0.004, age_days=1)
        self.assertEqual(prune.superseded_chain_ids(old + tagged + [manifest]), {c.id for c in old})

    def test_an_empty_manifest_supersedes_nothing(self):
        old = self.chain("1-1-ab-f1", 2, age_days=3)
        empty = cache("bazel-main-manifest-2-1-cd-f1-full", mb=0, age_days=1)
        self.assertEqual(prune.superseded_chain_ids(old + [empty]), set())

    def test_size_cap_drops_superseded_entries_before_a_less_recently_used_live_chain(self):
        old = self.chain("1-1-ab-f1", 3, age_days=2, mb=1000)
        new = self.chain("2-1-cd-f1", 3, age_days=1, manifest="-full")
        race = cache("bazel-main-race-pack-2-1-99-f1-0", mb=1200, age_days=1, used_days=1)
        doomed = prune.plan(old + new + [race], NOW, MAIN, lambda n: False, int(3.5e9))
        self.assertTrue({c.id for c, _ in doomed} <= {c.id for c in old})
        self.assertGreaterEqual(sum(c.size for c, _ in doomed), 1800e6)

    def test_empty(self):
        self.assertEqual(run([]), {})


if __name__ == "__main__":
    unittest.main()
