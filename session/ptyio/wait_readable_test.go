//go:build unix

package ptyio

import (
	"os"
	"testing"
	"time"
)

func TestWaitReadable_should_TimeOutWhenIdleAndReportReadyWhenDataArrives(t *testing.T) {
	t.Parallel()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.Close(); _ = w.Close() })

	start := time.Now()
	ready, err := WaitReadable(r, 50*time.Millisecond)
	if err != nil || ready {
		t.Fatalf("idle pipe: ready=%v err=%v, want not ready", ready, err)
	}
	if time.Since(start) > 2*time.Second {
		t.Fatal("WaitReadable did not honor its timeout")
	}

	if _, err := w.Write([]byte("x")); err != nil {
		t.Fatal(err)
	}
	ready, err = WaitReadable(r, 2*time.Second)
	if err != nil || !ready {
		t.Fatalf("pipe with data: ready=%v err=%v, want ready", ready, err)
	}
}
