package typeset_test

import (
	"archive/tar"
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/ZhijieGears/gearkit/go/datapack"

	"github.com/ZhijieGears/report"
	"github.com/ZhijieGears/report/typeset"
)

// installed reads raw files of the report Gear's data (its gear.yaml), installed as the Gear installs them: the
// engine module typeset.wasm and the font archives. (./gear.yaml data)
var installed = sync.OnceValues(func() (map[string][]byte, error) {
	dir, err := os.MkdirTemp("", "typeset")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	if err := datapack.Install(dir, report.Manifest); err != nil {
		return nil, err
	}
	out := map[string][]byte{}
	for _, f := range []string{"typeset.wasm", "noto-sans-thai.tar"} {
		if out[f], err = os.ReadFile(filepath.Join(dir, f)); err != nil {
			return nil, err
		}
	}
	return out, nil
})

func file(t *testing.T, name string) []byte {
	t.Helper()
	files, err := installed()
	if err != nil {
		t.Fatal(err)
	}
	return files[name]
}

func engine(t *testing.T) *typeset.Engine {
	t.Helper()
	e, err := typeset.NewEngine(file(t, "typeset.wasm"), 1)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = e.Close(context.Background()) })
	return e
}

func tarFont(t *testing.T, archive, suffix string) *typeset.Font {
	t.Helper()
	r := tar.NewReader(bytes.NewReader(file(t, archive)))
	for {
		h, err := r.Next()
		if errors.Is(err, io.EOF) {
			t.Fatalf("%s: no %s", archive, suffix)
		}
		if err != nil {
			t.Fatal(err)
		}
		if strings.HasSuffix(h.Name, suffix) {
			b, err := io.ReadAll(r)
			if err != nil {
				t.Fatal(err)
			}
			f, err := typeset.ParseFont(b)
			if err != nil {
				t.Fatal(err)
			}
			return f
		}
	}
}

// TestCancelledCallReturnsNothing calls the engine with a context already cancelled: the call may run on in the
// background (gearkit go v0.10.0 wasmpool.Pool.With), so Layout, Breaks and Shape return the context's error and
// nothing they would read from it (the race detector sees a read).
func TestCancelledCallReturnsNothing(t *testing.T) {
	f := tarFont(t, "noto-sans-thai.tar", "NotoSansThai-Regular.ttf")
	ts := typeset.New(typeset.NewCollection(f), engine(t))
	// Long enough that the call is still running when Pool.With returns (gearkit go v0.10.0 wasmpool).
	text := strings.Repeat("ภาษาไทยเป็นภาษาที่มีเสียงวรรณยุกต์ ", 500)
	// An idle instance, so the cancelled call gets one at once and starts (gearkit go v0.10.0 wasmpool.Pool.With).
	if _, err := ts.Layout(context.Background(), text, typeset.Style{Font: f, Size: 10}, typeset.LTR, 60); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	for range 20 {
		if got, err := ts.Layout(ctx, text, typeset.Style{Font: f, Size: 10}, typeset.LTR, 60); err == nil || len(got.Lines) != 0 {
			t.Fatalf("Layout: %v, %d lines", err, len(got.Lines))
		}
		if got, err := ts.Breaks(ctx, []rune(text)); err == nil || got != nil {
			t.Fatalf("Breaks: %v, %v", err, got)
		}
		if got, err := ts.Shape(ctx, f, []rune(text), typeset.ShapeOptions{}); err == nil || got != nil {
			t.Fatalf("Shape: %v, %v", err, got)
		}
	}
	// Waits for the slot of the call left running, so it has ended before the test does (gearkit go v0.10.0 wasmpool).
	if _, err := ts.Layout(context.Background(), "ภาษา", typeset.Style{Font: f, Size: 10}, typeset.LTR, 0); err != nil {
		t.Fatal(err)
	}
}
