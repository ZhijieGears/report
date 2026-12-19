package data

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path"
	"slices"
	"time"

	"github.com/ZhijieGears/gearkit/go/datapack/build"
)

// Recipes are the Gear's raw files (launchpad gears/README.md section 3.3): the fonts it lays out, measures and
// embeds text with, one load unit each. All are TrueType (glyf) fonts, which the Gear subsets to embed (ISO 32000-1
// 9.9, FontFile2). liberation, noto-sans-sc, noto-sans-arabic and noto-sans-hebrew are byte for byte the raw files
// of the same names of the chart and pdf Gears (github.com/ZhijieGears/chart and github.com/ZhijieGears/pdf
// data/recipes.go). Each input is pinned by the sha256 of the file its URL served; the two new ones on 2026-12-19.
func Recipes() map[string]build.Recipe {
	return map[string]build.Recipe{
		"liberation": {File: &build.File{
			Name: "liberation.tar", Version: "2.1.5", License: "OFL-1.1",
			Attribution: "Liberation Sans, Serif and Mono 2.1.5 (https://github.com/liberationfonts/liberation-fonts, SIL Open Font License 1.1; Digitized data copyright (c) 2010 Google Corporation with Reserved Font Arimo, Tinos and Cousine; Copyright (c) 2012 Red Hat, Inc. with Reserved Font Name Liberation)",
			Inputs: []build.Input{{
				Name: "fonts", URL: "https://github.com/liberationfonts/liberation-fonts/files/7261482/liberation-fonts-ttf-2.1.5.tar.gz",
				SHA256: "7191c669bf38899f73a2094ed00f7b800553364f90e2637010a69c0e268f25d0",
			}},
			Build: func(in map[string]string, out string) error {
				return tgzTar(in["fonts"], out, func(name string) bool {
					return path.Ext(name) == ".ttf" || path.Base(name) == "LICENSE"
				})
			},
			SHA256: "3c6d7ca85d408008be1646eee1065657ca5c2a7296abcce613b12b9a03789f99",
		}},
	}
}

func tgzTar(file, out string, keep func(string) bool) error {
	f, err := os.Open(file) //nolint:gosec // an input gearkit fetched and checked by sha256
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	z, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	files := map[string][]byte{}
	r := tar.NewReader(z)
	for {
		h, err := r.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return err
		}
		if h.Typeflag != tar.TypeReg || !keep(h.Name) {
			continue
		}
		if files[path.Base(h.Name)], err = io.ReadAll(io.LimitReader(r, 64<<20)); err != nil {
			return err
		}
	}
	if len(files) == 0 {
		return fmt.Errorf("%s: no file to keep", file)
	}
	return writeTar(out, files)
}

// writeTar writes an uncompressed ustar archive (IEEE Std 1003.1 (2017)) with the files in name order and no times
// or owners: the same inputs give the same bytes, and the Gear reads each font in place in the mapped file.
func writeTar(out string, files map[string][]byte) error {
	var buf bytes.Buffer
	w := tar.NewWriter(&buf)
	for _, name := range slices.Sorted(maps.Keys(files)) {
		h := &tar.Header{Name: name, Mode: 0o644, Size: int64(len(files[name])), ModTime: time.Unix(0, 0), Format: tar.FormatUSTAR, Typeflag: tar.TypeReg}
		if err := w.WriteHeader(h); err != nil {
			return err
		}
		if _, err := w.Write(files[name]); err != nil {
			return err
		}
	}
	if err := w.Close(); err != nil {
		return err
	}
	return os.WriteFile(out, buf.Bytes(), 0o600)
}
