package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/ZhijieGears/barcode"
	"github.com/ZhijieGears/calendar"
	gearkit "github.com/ZhijieGears/gearkit/go"
	"github.com/ZhijieGears/gearkit/go/datapack"
	"github.com/ZhijieGears/gearkit/go/datapack/build"

	"github.com/ZhijieGears/devkit/go/bench"

	"github.com/ZhijieGears/report"
	"github.com/ZhijieGears/report/data"
)

func main() {
	dir, err := installed()
	if err == nil {
		err = installNeeds()
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	bench.Load(func(lazy bool) (bench.Units, error) {
		c := gearkit.LoadModes()["eager"]
		if lazy {
			c = gearkit.LoadModes()["lazy"]
		}
		c.Needs = needs
		_, units, err := report.New(dir, c)
		return units, err
	})
}

// needs are the data directories of the Gears of gear.yaml needs, as setup installs them (launchpad gears/README.md
// section 3.3).
var needs = map[string]gearkit.Needed{}

func installNeeds() error {
	cache, err := os.UserCacheDir()
	if err != nil {
		return err
	}
	for name, m := range map[string][]byte{"barcode": barcode.Manifest, "calendar": calendar.Manifest} {
		dir := filepath.Join(cache, "gears", "load", "report-needs", name)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
		if err := datapack.Install(dir, m); err != nil {
			return err
		}
		needs[name] = gearkit.Needed{Data: dir}
	}
	return nil
}

func installed() (string, error) {
	cache, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(cache, "gears", "load", "report")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	if err := datapack.Install(dir, report.Manifest); err != nil {
		return "", err
	}
	m, err := datapack.ParseManifest(report.Manifest)
	if err != nil {
		return "", err
	}
	for _, p := range m.Provided {
		csv := filepath.Join("..", "tests", "data", p.Name+".csv")
		if err := build.Run(report.Manifest, data.Recipes(), []string{"csv", p.Name, csv, dir}, io.Discard); err != nil {
			return "", fmt.Errorf("the table %s the project provides, from the sample rows %s: %w", p.Name, csv, err)
		}
	}
	return dir, nil
}
