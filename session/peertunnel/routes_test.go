package peertunnel

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestRoutes_should_RoundTripAndRemove_When_SavedAndLookedUp(t *testing.T) {
	t.Parallel()
	r := NewRoutes(t.TempDir())
	if _, ok := r.Lookup("h1"); ok {
		t.Fatal("empty store must have no route")
	}
	want := []string{"work", "ssh", "ws", "--", "bridge"}
	if err := r.Save("h1", want); err != nil {
		t.Fatal(err)
	}
	got, ok := r.Lookup("h1")
	if !ok || !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v ok=%v", got, ok)
	}
	if err := r.Save("h1", nil); err != nil {
		t.Fatal(err)
	}
	if _, ok := r.Lookup("h1"); ok {
		t.Fatal("route must be removed")
	}
}

func TestRoutes_should_ReadAsNoRoute_When_FileIsCorrupt(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, routesFileName), []byte("{nope"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, ok := NewRoutes(dir).Lookup("h1"); ok {
		t.Fatal("corrupt file must not yield a route")
	}
}
