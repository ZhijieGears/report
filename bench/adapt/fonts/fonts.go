// Package fonts gives the bench the Gear's bundled fonts by their file names in the raw files, installed by
// gearkit from gear.yaml into the user cache directory, and the repository's root. (./gear.yaml, data)
package fonts

import (
	"archive/tar"
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"

	"github.com/ZhijieGears/gearkit/go/datapack"

	"github.com/ZhijieGears/report"
	"github.com/ZhijieGears/report/ops"
	"github.com/ZhijieGears/report/typeset"
)

func Root() string {
	dir, _ := os.Getwd()
	for {
		if _, err := os.Stat(filepath.Join(dir, "gear.yaml")); err == nil {
			return dir
		}
		up := filepath.Dir(dir)
		if up == dir {
			return "."
		}
		dir = up
	}
}

// Files gives the fonts of the raw files by their names in the archives, and the engine module as typeset.wasm. (./gear.yaml data)
var Files = sync.OnceValues(func() (map[string][]byte, error) {
	cache, err := os.UserCacheDir()
	if err != nil {
		return nil, err
	}
	dir := filepath.Join(cache, "gears", "load", "report")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	if err := datapack.Install(dir, report.Manifest); err != nil {
		return nil, err
	}
	out := map[string][]byte{}
	if out["typeset.wasm"], err = os.ReadFile(filepath.Join(dir, "typeset.wasm")); err != nil {
		return nil, err
	}
	for _, name := range ops.FontFiles {
		b, err := os.ReadFile(filepath.Join(dir, name+".tar"))
		if err != nil {
			return nil, err
		}
		r := tar.NewReader(bytes.NewReader(b))
		for {
			h, err := r.Next()
			if errors.Is(err, io.EOF) {
				break
			}
			if err != nil {
				return nil, err
			}
			if filepath.Ext(h.Name) == ".ttf" {
				if out[h.Name], err = io.ReadAll(r); err != nil {
					return nil, err
				}
			}
		}
	}
	return out, nil
})

var parsed sync.Map

func Font(name string) (*typeset.Font, error) {
	if f, ok := parsed.Load(name); ok {
		return f.(*typeset.Font), nil //nolint:forcetypeassert // the map holds only fonts
	}
	files, err := Files()
	if err != nil {
		return nil, err
	}
	f, err := typeset.ParseFont(files[name])
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	parsed.Store(name, f)
	return f, nil
}

// Engine is the Gear's typesetting engine (typeset.wasm), one instance, as the bench calls it from one goroutine. (gearkit go v0.10.0 wasmpool)
var Engine = sync.OnceValues(func() (*typeset.Engine, error) {
	files, err := Files()
	if err != nil {
		return nil, err
	}
	return typeset.NewEngine(files["typeset.wasm"], 1)
})
