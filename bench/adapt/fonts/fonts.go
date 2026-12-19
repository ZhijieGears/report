// Package fonts gives the bench the Gear's bundled fonts by their file names in the raw files, installed by
// gearkit from gear.yaml into the user cache directory, and the repository's root.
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

// Root is the repository's root: the nearest directory up from the working one with gear.yaml.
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

// Files gives the bytes of every font of the raw files by file name.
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
	for _, name := range ops.FontFiles {
		b, err := os.ReadFile(filepath.Join(dir, name+".tar")) //nolint:gosec // a file datapack.Install wrote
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

// Font gives a font parsed by typeset, parsing it on its first use.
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
