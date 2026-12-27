package scenario

import "github.com/tstapler/stapler-squad/tests/demo/scenario/fixtures"

// Fixture repo names; each is created under <workdir>/demo/shop/<name>.
const (
	repoCheckout   = "checkout-service"
	repoPricing    = "pricing-service"
	repoStorefront = "storefront"
	repoInfra      = "infra-modules"
	repoSearch     = "search-service"
	repoWiki       = "wiki"
)

func fixtureRepos() map[string][]fixtures.File {
	// The server drops hook settings into every session directory; ignoring them
	// keeps diffs down to the fictional change.
	ignore := fixtures.File{Path: ".gitignore", Content: ".claude/\n"}
	return map[string][]fixtures.File{
		repoCheckout: append(fixtures.FilesViewerRepo(), ignore,
			fixtures.File{Path: "store/sessions.go", Content: sessionStoreBefore}),
		repoPricing: {ignore, {Path: "pricing/cache.go", Content: pricingCacheBefore}},
		repoStorefront: {ignore,
			{Path: "README.md", Content: "# Storefront\n\nA fictional shop front used in the tours.\n"}},
		repoInfra:  {ignore, {Path: "README.md", Content: "# Infra modules\n\nFictional deployment modules.\n"}},
		repoSearch: {ignore, {Path: "README.md", Content: "# Search service\n\nA fictional product search.\n"}},
		repoWiki:   {ignore, {Path: "topics/index.md", Content: "# Topics\n\nA fictional notes wiki.\n"}},
	}
}

const sessionStoreBefore = `package store

// Sessions keeps shopper sessions in memory.
type Sessions struct {
	byID map[string]Session
}

// Get returns the session with id.
func (s *Sessions) Get(id string) (Session, bool) {
	v, ok := s.byID[id]
	return v, ok
}
`

func sessionStoreEdits() []fixtures.File {
	return []fixtures.File{
		{Path: "store/sessions.go", Content: `package store

// Repository is what callers need from a session store.
type Repository interface {
	Get(id string) (Session, bool)
	Put(s Session)
}

// Sessions keeps shopper sessions in memory.
type Sessions struct {
	byID map[string]Session
}

var _ Repository = (*Sessions)(nil)

// Get returns the session with id.
func (s *Sessions) Get(id string) (Session, bool) {
	v, ok := s.byID[id]
	return v, ok
}

// Put stores a session under its id.
func (s *Sessions) Put(v Session) {
	s.byID[v.ID] = v
}
`},
		{Path: "store/sessions_test.go", Content: `package store

import "testing"

func TestPutThenGet(t *testing.T) {
	s := &Sessions{byID: map[string]Session{}}
	s.Put(Session{ID: "a"})
	if _, ok := s.Get("a"); !ok {
		t.Fatal("session not stored")
	}
}
`},
	}
}

const pricingCacheBefore = `package pricing

// Price looks up the current price of a product.
func Price(sku string) (int, error) {
	return fetch(sku)
}
`

// The three variants answer the same prompt ("cache the price lookup") differently.
func pricingLRUEdits() []fixtures.File {
	return []fixtures.File{{Path: "pricing/cache.go", Content: `package pricing

var recent = newLRU(512)

// Price keeps the 512 most recent prices.
func Price(sku string) (int, error) {
	if v, ok := recent.Get(sku); ok {
		return v, nil
	}
	v, err := fetch(sku)
	if err == nil {
		recent.Add(sku, v)
	}
	return v, err
}
`}}
}

func pricingTTLEdits() []fixtures.File {
	return []fixtures.File{{Path: "pricing/cache.go", Content: `package pricing

import "time"

const ttl = 30 * time.Second

var cached = map[string]entry{}

// Price trusts an answer for 30 seconds.
func Price(sku string) (int, error) {
	e, ok := cached[sku]
	if ok && time.Since(e.at) < ttl {
		return e.price, nil
	}
	v, err := fetch(sku)
	if err == nil {
		cached[sku] = entry{v, time.Now()}
	}
	return v, err
}
`}}
}

func pricingSingleflightEdits() []fixtures.File {
	return []fixtures.File{{Path: "pricing/cache.go", Content: `package pricing

import "golang.org/x/sync/singleflight"

var group singleflight.Group

// Price shares one fetch between callers.
func Price(sku string) (int, error) {
	v, err, _ := group.Do(sku, func() (any, error) {
		return fetch(sku)
	})
	if err != nil {
		return 0, err
	}
	return v.(int), nil
}
`}}
}

const storefrontPage = `<!doctype html>
<html><head><meta charset="utf-8"><title>Corner Shop preview</title><style>
body{font-family:sans-serif;margin:0;background:#f6f4ef;color:#222}
header{background:#24483a;color:#fff;padding:24px 40px;font-size:30px}
main{display:flex;gap:24px;padding:40px}
article{background:#fff;border-radius:12px;padding:24px;width:260px;box-shadow:0 2px 12px #0002;font-size:22px}
h2{margin:0 0 8px}button{background:#24483a;color:#fff;border:0;border-radius:8px;padding:14px 28px;font-size:20px}
</style></head><body>
<header>Corner Shop (sample data)</header>
<main>
<article><h2>Enamel mug</h2><p>$14.00</p><button id="add-mug">Add to cart</button></article>
<article><h2>Canvas tote</h2><p>$22.00</p><button id="add-tote">Add to cart</button></article>
<article><h2>Notebook</h2><p>$9.00</p><button id="add-notebook">Add to cart</button></article>
</main></body></html>
`
