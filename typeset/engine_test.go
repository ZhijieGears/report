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
// engine module typeset.wasm and the font archives.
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

// tarFont parses the font of a font archive whose name ends in suffix.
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
