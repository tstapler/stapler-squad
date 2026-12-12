package movebundle

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

// FuzzExtract feeds arbitrary bytes to Extract. It must never panic, never leave
// a file behind on error, and never write outside the area it is given.
func FuzzExtract(f *testing.F) {
	var good bytes.Buffer
	if _, err := Build(&good, testHeader(), []Source{
		bytesSource(KindInstance, "", []byte(`{"k":1}`)),
		bytesSource(KindSidecarFile, "a/b", []byte("x")),
	}, DefaultLimits()); err != nil {
		f.Fatal(err)
	}
	f.Add(good.Bytes())
	for _, tc := range corpus() {
		f.Add(tc.bundle(f))
	}
	f.Add([]byte{})
	f.Add([]byte(magic))

	f.Fuzz(func(t *testing.T, data []byte) {
		parent := t.TempDir()
		area := filepath.Join(parent, "area")
		if err := os.Mkdir(area, 0o700); err != nil {
			t.Fatal(err)
		}
		lim := DefaultLimits()
		lim.MaxDecodedTotal, lim.MaxMemberBytes, lim.MaxCompressedTotal = 1<<20, 1<<20, 1<<20
		dest := filepath.Join(area, "out")
		_, err := Extract(bytes.NewReader(data), dest, lim)
		entries, _ := os.ReadDir(area)
		if err != nil && len(entries) != 0 {
			t.Fatalf("error %v left %d entries behind", err, len(entries))
		}
		if siblings, _ := os.ReadDir(parent); len(siblings) != 1 {
			t.Fatalf("unexpected entries outside area: %d", len(siblings))
		}
	})
}
