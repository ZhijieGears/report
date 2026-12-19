package typeset_test

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/ZhijieGears/gearkit/go/datapack"

	"github.com/ZhijieGears/report"
	"github.com/ZhijieGears/report/typeset"
)

// module is the engine module, installed as the report Gear installs it (its gear.yaml data, typeset.wasm).
var module = sync.OnceValues(func() ([]byte, error) {
	dir, err := os.MkdirTemp("", "typeset")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	if err := datapack.Install(dir, report.Manifest); err != nil {
		return nil, err
	}
	return os.ReadFile(filepath.Join(dir, "typeset.wasm"))
})

func engine(t *testing.T) *typeset.Engine {
	t.Helper()
	b, err := module()
	if err != nil {
		t.Fatal(err)
	}
	e, err := typeset.NewEngine(b, 1, typeset.Dictionary)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = e.Close(context.Background()) })
	return e
}
