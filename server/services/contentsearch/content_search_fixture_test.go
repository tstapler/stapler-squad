package contentsearch

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// fixtureConfig tunes genFixtureTree; zero values mean the documented defaults.
type fixtureConfig struct {
	gitignores int
}

type fixtureOption func(*fixtureConfig)

// WithGitignores spreads n small .gitignore files across the tree (default 1).
func WithGitignores(n int) fixtureOption {
	return func(c *fixtureConfig) { c.gitignores = n }
}

// sharedFixtures holds read-only trees built once per test binary: creating and removing a
// 70k-file tree per test is pure file I/O, which took 185 s on a starved CI runner (run 49066251212).
var sharedFixtures sync.Map // key string -> *sharedFixture

type sharedFixture struct {
	once sync.Once
	root string // set only after generation succeeded
	err  string
}

// sharedFixtureTree is genFixtureTree for tests that only read the tree. The directory is
// removed by TestMain; callers must not mutate it.
func sharedFixtureTree(tb testing.TB, files int, opts ...fixtureOption) string {
	tb.Helper()
	cfg := fixtureConfig{gitignores: 1}
	for _, o := range opts {
		o(&cfg)
	}
	v, _ := sharedFixtures.LoadOrStore(fmt.Sprintf("%d/%d", files, cfg.gitignores), &sharedFixture{})
	f := v.(*sharedFixture)
	f.once.Do(func() {
		root, err := os.MkdirTemp("", "contentsearch-fixture-")
		if err != nil {
			f.err = err.Error()
			tb.Fatal(err)
		}
		// tb.Fatal inside generation exits this goroutine; the deferred check records it for later callers.
		built := false
		defer func() {
			if !built {
				f.err = "generation failed (see the first test that used this fixture)"
				_ = os.RemoveAll(root)
			}
		}()
		genFixtureTreeIn(tb, root, files, opts...)
		built = true
		f.root = root
	})
	if f.err != "" {
		tb.Fatalf("shared fixture %d files unavailable: %s", files, f.err)
	}
	return f.root
}

func TestMain(m *testing.M) {
	code := m.Run()
	sharedFixtures.Range(func(_, v any) bool {
		if root := v.(*sharedFixture).root; root != "" {
			_ = os.RemoveAll(root)
		}
		return true
	})
	os.Exit(code)
}

const (
	fixtureSeed        = 42
	fixtureDirCount    = 2000
	fixtureIgnoredFile = 20000
)

// genFixtureTree writes the genFixture tree of `files` files to a temporary directory and returns the root.
func genFixtureTree(tb testing.TB, files int, opts ...fixtureOption) string {
	tb.Helper()
	return genFixtureTreeIn(tb, tb.TempDir(), files, opts...)
}

func genFixtureTreeIn(tb testing.TB, root string, files int, opts ...fixtureOption) string {
	tb.Helper()
	genFixture(files, func(rel string) {
		mustMkdir(tb, filepath.Join(root, rel))
	}, func(rel string, data []byte) {
		writeFixtureFile(tb, filepath.Join(root, rel), data)
	}, opts...)
	return root
}

// genFixture emits a deterministic tree (seed 42) of `files` files over
// about 2,000 directories, 5% binary, plus node_modules/ holding 20,000
// ignored files and a root .gitignore. A directory is emitted before its files.
func genFixture(files int, mkdir func(rel string), write func(rel string, data []byte), opts ...fixtureOption) {
	cfg := fixtureConfig{gitignores: 1}
	for _, o := range opts {
		o(&cfg)
	}
	rng := rand.New(rand.NewSource(fixtureSeed))

	dirs := make([]string, fixtureDirCount)
	for i := range dirs {
		dirs[i] = filepath.Join(fmt.Sprintf("d%02d", i%40), fmt.Sprintf("s%03d", i))
		mkdir(dirs[i])
	}
	write(".gitignore", []byte("node_modules/\n*.log\n"))
	for i := 1; i < cfg.gitignores; i++ {
		d := dirs[(i*7)%len(dirs)]
		write(filepath.Join(d, ".gitignore"), []byte("*.tmp\nbuild/\n"))
	}

	nm := "node_modules"
	mkdir(nm)
	for i := 0; i < fixtureIgnoredFile; i++ {
		sub := filepath.Join(nm, fmt.Sprintf("pkg%03d", i%200))
		if i < 200 {
			mkdir(sub)
		}
		write(filepath.Join(sub, fmt.Sprintf("f%05d.js", i)), fixtureText(rng, 4))
	}

	for i := 0; i < files; i++ {
		d := dirs[rng.Intn(len(dirs))]
		var data []byte
		name := fmt.Sprintf("f%06d", i)
		if i%20 == 0 {
			data = make([]byte, 512+rng.Intn(2048))
			rng.Read(data)
			data[0] = 0 // NUL in the first block marks it binary
			name += ".bin"
		} else {
			data = fixtureText(rng, 5+rng.Intn(60))
			name += ".txt"
		}
		write(filepath.Join(d, name), data)
	}
}

var fixtureWords = []string{"alpha", "beta", "gamma", "delta", "func", "return", "TODO", "value", "index", "config"}

func fixtureText(rng *rand.Rand, lines int) []byte {
	var b bytes.Buffer
	for l := 0; l < lines; l++ {
		n := 3 + rng.Intn(8)
		for w := 0; w < n; w++ {
			b.WriteString(fixtureWords[rng.Intn(len(fixtureWords))])
			b.WriteByte(' ')
		}
		b.WriteByte('\n')
	}
	return b.Bytes()
}

func mustMkdir(tb testing.TB, p string) {
	tb.Helper()
	if err := os.MkdirAll(p, 0o755); err != nil {
		tb.Fatal(err)
	}
}

func writeFixtureFile(tb testing.TB, p string, data []byte) {
	tb.Helper()
	if err := os.WriteFile(p, data, 0o644); err != nil {
		tb.Fatal(err)
	}
}

// TestGenFixture_ShouldBeByteIdentical_When_RunTwiceWithSeed42 compares the emitted files without writing them:
// two 70k-file trees on disk took 286 s of the package's 300 s limit on a CI runner (run 52815710652).
func TestGenFixture_ShouldBeByteIdentical_When_RunTwiceWithSeed42(t *testing.T) {
	generate := func() (digest [32]byte, paths map[string]bool) {
		h := sha256.New()
		paths = map[string]bool{}
		genFixture(50000, func(rel string) {
			fmt.Fprintf(h, "%s/\x00", rel)
		}, func(rel string, data []byte) {
			fmt.Fprintf(h, "%s\x00%d\x00", rel, len(data))
			h.Write(data)
			paths[rel] = true
		}, WithGitignores(200))
		copy(digest[:], h.Sum(nil))
		return digest, paths
	}
	first, paths := generate()
	if second, _ := generate(); first != second {
		t.Fatal("two generations differ")
	}
	var total, bin, ignored, gi int
	for rel := range paths {
		switch {
		case filepath.Base(rel) == ".gitignore":
			gi++
		case strings.HasPrefix(rel, "node_modules/"):
			ignored++
		default:
			total++
			if filepath.Ext(rel) == ".bin" {
				bin++
			}
		}
	}
	if total != 50000 || ignored != fixtureIgnoredFile || bin != 2500 || gi != 200 {
		t.Fatalf("total=%d ignored=%d bin=%d gitignores=%d", total, ignored, bin, gi)
	}
}
