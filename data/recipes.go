package data

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/ZhijieGears/gearkit/go/datapack/build"
	"seehuhn.de/go/membudget"
	"seehuhn.de/go/sfnt"
)

const rustDist = "https://static.rust-lang.org/dist/"

const googleFonts = "https://raw.githubusercontent.com/google/fonts/2894aab31764f10f29c421bdfd2340d3b382d384/ofl/notosanssc/"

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
		"typeset": {File: &build.File{
			Name: "typeset.wasm", Version: "0.16.2-icu4x2.4.0", License: "MIT AND Apache-2.0 AND Unicode-3.0",
			Attribution: "harfrust 0.16.2 (https://github.com/harfbuzz/harfrust, MIT), ICU4X 2.4.0's icu_segmenter and icu_properties with their compiled data (https://github.com/unicode-org/icu4x, Unicode-3.0), and the crates of data/typeset/Cargo.lock (MIT or Apache-2.0, read-fonts and its fontations crates MIT OR Apache-2.0, the zerovec family Unicode-3.0), behind data/typeset/src/lib.rs, built for WebAssembly with Rust 1.99.1 by data/typeset/build.sh",
			Inputs:      append(rustToolchain(), crates()...),
			Build: func(inputs map[string]string, out string) error {
				args := []string{"data/typeset/build.sh", out, inputs["rustc"], inputs["cargo"], inputs["rust-std"], inputs["rust-std-wasm32-wasip1"]}
				for _, c := range crates() {
					args = append(args, inputs[c.Name])
				}
				cmd := exec.Command("bash", args...) //nolint:gosec // the recipe's script and the inputs gearkit fetched by sha256
				cmd.Stdout, cmd.Stderr = os.Stderr, os.Stderr
				return cmd.Run()
			},
			SHA256: "5b72c0048a5edcb6df27639392c831709efed9844002f3f5beca5de10bfe2682",
		}},
		"noto-sans-sc": {File: &build.File{
			Name: "noto-sans-sc.tar", Version: "2.004", License: "OFL-1.1",
			Attribution: "Noto Sans SC 2.004, Regular: the weight 400 instance of NotoSansSC[wght].ttf (https://github.com/google/fonts/tree/2894aab31764f10f29c421bdfd2340d3b382d384/ofl/notosanssc, SIL Open Font License 1.1; Copyright 2014-2021 Adobe (http://www.adobe.com/), with Reserved Font Name 'Source'), made by data/fonts.go",
			Inputs: []build.Input{
				{Name: "font", URL: googleFonts + "NotoSansSC%5Bwght%5D.ttf", SHA256: "a3041811a78c361b1de50f953c805e0244951c21c5bd412f7232ef0d899af0da"},
				{Name: "license", URL: googleFonts + "OFL.txt", SHA256: "1c05c68c34f9708415aada51f17e1b0092d2cea709bf4a94cd38114f9e73d7d9"},
			},
			Build:  buildNotoSansSC,
			SHA256: "ce768d89004ba79653c546ced8b1d8a892c4592ba8aa33846e3d820a84766b28",
		}},
		"noto-sans-arabic": {File: &build.File{
			Name: "noto-sans-arabic.tar", Version: "2.013", License: "OFL-1.1",
			Attribution: "Noto Sans Arabic 2.013, Regular and Bold (https://github.com/notofonts/arabic, SIL Open Font License 1.1; Copyright 2022 The Noto Project Authors)",
			Inputs: []build.Input{{
				Name: "zip", URL: "https://github.com/notofonts/arabic/releases/download/NotoSansArabic-v2.013/NotoSansArabic-v2.013.zip",
				SHA256: "1301aceaea84c501cf2e6dcfb3182e2328c8eae5725817fcb239672bda7154f1",
			}},
			Build: func(in map[string]string, out string) error {
				return zipTar(in["zip"], out, map[string]string{
					"NotoSansArabic/unhinted/ttf/NotoSansArabic-Regular.ttf": "NotoSansArabic-Regular.ttf",
					"NotoSansArabic/unhinted/ttf/NotoSansArabic-Bold.ttf":    "NotoSansArabic-Bold.ttf",
					"OFL.txt": "LICENSE",
				})
			},
			SHA256: "9cf8771173e3da9f843f1a277520ac62953567a6c4b1350df862f129d41f1078",
		}},
		"noto-sans-hebrew": {File: &build.File{
			Name: "noto-sans-hebrew.tar", Version: "3.001", License: "OFL-1.1",
			Attribution: "Noto Sans Hebrew 3.001, Regular and Bold (https://github.com/notofonts/hebrew, SIL Open Font License 1.1; Copyright 2022 The Noto Project Authors)",
			Inputs: []build.Input{{
				Name: "zip", URL: "https://github.com/notofonts/hebrew/releases/download/NotoSansHebrew-v3.001/NotoSansHebrew-v3.001.zip",
				SHA256: "df0a71814b4e63644cf40fcc4529111b61266b7a2dafbe95068b29a7520cc3cb",
			}},
			Build: func(in map[string]string, out string) error {
				return zipTar(in["zip"], out, map[string]string{
					"NotoSansHebrew/unhinted/ttf/NotoSansHebrew-Regular.ttf": "NotoSansHebrew-Regular.ttf",
					"NotoSansHebrew/unhinted/ttf/NotoSansHebrew-Bold.ttf":    "NotoSansHebrew-Bold.ttf",
					"OFL.txt": "LICENSE",
				})
			},
			SHA256: "80fdb85b408437e2c14ca60351b99e02fccaff3ebe8f9c4fc64a1956753b6f71",
		}},
		"noto-sans-thai": {File: &build.File{
			Name: "noto-sans-thai.tar", Version: "2.002", License: "OFL-1.1",
			Attribution: "Noto Sans Thai 2.002, Regular and Bold (https://github.com/notofonts/thai, SIL Open Font License 1.1; Copyright 2022 The Noto Project Authors)",
			Inputs: []build.Input{{
				Name: "zip", URL: "https://github.com/notofonts/thai/releases/download/NotoSansThai-v2.002/NotoSansThai-v2.002.zip",
				SHA256: "af889cc673fc714060ce5e4e088fbad32aa4c0571a19958efeaff128a22da485",
			}},
			Build: func(in map[string]string, out string) error {
				return zipTar(in["zip"], out, map[string]string{
					"NotoSansThai/unhinted/ttf/NotoSansThai-Regular.ttf": "NotoSansThai-Regular.ttf",
					"NotoSansThai/unhinted/ttf/NotoSansThai-Bold.ttf":    "NotoSansThai-Bold.ttf",
					"OFL.txt": "LICENSE",
				})
			},
			SHA256: "5280587a5ccaa37a6be14375db6ad9424bc8e4a1012cace7038bdaabdd4f943e",
		}},
		"noto-sans-lao": {File: &build.File{
			Name: "noto-sans-lao.tar", Version: "2.003", License: "OFL-1.1",
			Attribution: "Noto Sans Lao 2.003, Regular and Bold (https://github.com/notofonts/lao, SIL Open Font License 1.1; Copyright 2022 The Noto Project Authors)",
			Inputs: []build.Input{{
				Name: "zip", URL: "https://github.com/notofonts/lao/releases/download/NotoSansLao-v2.003/NotoSansLao-v2.003.zip",
				SHA256: "5a87c31b1a40ef8147c1e84437e5f0ceba2d4dbbfc0b56a65821ad29870da8c0",
			}},
			Build: func(in map[string]string, out string) error {
				return zipTar(in["zip"], out, map[string]string{
					"NotoSansLao/unhinted/ttf/NotoSansLao-Regular.ttf": "NotoSansLao-Regular.ttf",
					"NotoSansLao/unhinted/ttf/NotoSansLao-Bold.ttf":    "NotoSansLao-Bold.ttf",
					"OFL.txt": "LICENSE",
				})
			},
			SHA256: "5af5f5b7aa1f35ed77428a564aabf5fb0aa316032dbfeb0cf64e62718897f021",
		}},
		"noto-sans-khmer": {File: &build.File{
			Name: "noto-sans-khmer.tar", Version: "2.004", License: "OFL-1.1",
			Attribution: "Noto Sans Khmer 2.004, Regular and Bold (https://github.com/notofonts/khmer, SIL Open Font License 1.1; Copyright 2022 The Noto Project Authors)",
			Inputs: []build.Input{{
				Name: "zip", URL: "https://github.com/notofonts/khmer/releases/download/NotoSansKhmer-v2.004/NotoSansKhmer-v2.004.zip",
				SHA256: "19382ca97d62febea1c735ebee35a5aa4f03beca9b6ea6f6d86b7a7a0025a688",
			}},
			Build: func(in map[string]string, out string) error {
				return zipTar(in["zip"], out, map[string]string{
					"NotoSansKhmer/unhinted/ttf/NotoSansKhmer-Regular.ttf": "NotoSansKhmer-Regular.ttf",
					"NotoSansKhmer/unhinted/ttf/NotoSansKhmer-Bold.ttf":    "NotoSansKhmer-Bold.ttf",
					"OFL.txt": "LICENSE",
				})
			},
			SHA256: "16dd09ec75dd13b71ee966ef7e057a69f42ab57c1773880a1d1830ca29a31209",
		}},
		"noto-sans-myanmar": {File: &build.File{
			Name: "noto-sans-myanmar.tar", Version: "2.107", License: "OFL-1.1",
			Attribution: "Noto Sans Myanmar 2.107, Regular and Bold (https://github.com/notofonts/myanmar, SIL Open Font License 1.1; Copyright 2022 The Noto Project Authors)",
			Inputs: []build.Input{{
				Name: "zip", URL: "https://github.com/notofonts/myanmar/releases/download/NotoSansMyanmar-v2.107/NotoSansMyanmar-v2.107.zip",
				SHA256: "c4995ee97f1f267b46cf83734dbf18a3cfd431e387b6fe38e90279546f260c4b",
			}},
			Build: func(in map[string]string, out string) error {
				return zipTar(in["zip"], out, map[string]string{
					"NotoSansMyanmar/unhinted/ttf/NotoSansMyanmar-Regular.ttf": "NotoSansMyanmar-Regular.ttf",
					"NotoSansMyanmar/unhinted/ttf/NotoSansMyanmar-Bold.ttf":    "NotoSansMyanmar-Bold.ttf",
					"../OFL.txt": "LICENSE",
				})
			},
			SHA256: "ba447d60925712428e542e3cf94bf0ada988d158c923e7b320c61efe112e5f62",
		}},
		"noto-sans-devanagari": {File: &build.File{
			Name: "noto-sans-devanagari.tar", Version: "2.007", License: "OFL-1.1",
			Attribution: "Noto Sans Devanagari 2.007, Regular and Bold (https://github.com/notofonts/devanagari, SIL Open Font License 1.1; Copyright 2022 The Noto Project Authors)",
			Inputs: []build.Input{{
				Name: "zip", URL: "https://github.com/notofonts/devanagari/releases/download/NotoSansDevanagari-v2.007/NotoSansDevanagari-v2.007.zip",
				SHA256: "820c7da45b1e63562cb41c0a8cac5d9a4202312043a3a040ed1325857ef469b1",
			}},
			Build: func(in map[string]string, out string) error {
				return zipTar(in["zip"], out, map[string]string{
					"NotoSansDevanagari/unhinted/ttf/NotoSansDevanagari-Regular.ttf": "NotoSansDevanagari-Regular.ttf",
					"NotoSansDevanagari/unhinted/ttf/NotoSansDevanagari-Bold.ttf":    "NotoSansDevanagari-Bold.ttf",
					"OFL.txt": "LICENSE",
				})
			},
			SHA256: "79f91cb0fd1bbdc610e0699b878062d8dca42dc52a57701f0bcddbfe271a1bbf",
		}},
	}
}

// buildNotoSansSC writes noto-sans-sc.tar: Noto Sans SC Regular as a static TrueType font, the instance at weight
// 400 of the variable font Google Fonts publishes (its default instance is weight 100, Thin), made with
// seehuhn.de/go/sfnt v0.8.0 (Font.Instantiate, Font.Write), and the font's licence; the same bytes as the pdf Gear's
// raw file (github.com/ZhijieGears/pdf data/fonts.go).
func buildNotoSansSC(in map[string]string, out string) error {
	b, err := os.ReadFile(in["font"])
	if err != nil {
		return err
	}
	f, err := sfnt.Read(bytes.NewReader(b), membudget.New(1<<32))
	if err != nil {
		return err
	}
	regular, err := f.Instantiate(map[string]float64{"wght": 400})
	if err != nil {
		return err
	}
	// The instance names itself after the axis value (NotoSansSC_400wght); the name of the named instance at 400
	// in the font's fvar and STAT tables is Regular (OpenType 1.9.1, fvar table, InstanceRecord).
	regular.FontName, regular.Subfamily, regular.FullName = "NotoSansSC-Regular", "Regular", "Noto Sans SC Regular"
	var ttf bytes.Buffer
	if _, err := regular.Write(&ttf); err != nil {
		return err
	}
	license, err := os.ReadFile(in["license"])
	if err != nil {
		return err
	}
	// The font first, then its licence, with the zero type flag: the archive the pdf Gear publishes. (github.com/ZhijieGears/pdf data/fonts.go at its v0.2.0)
	var t bytes.Buffer
	w := tar.NewWriter(&t)
	for _, e := range []struct {
		name string
		data []byte
	}{{"NotoSansSC-Regular.ttf", ttf.Bytes()}, {"LICENSE", license}} {
		if err := w.WriteHeader(&tar.Header{Name: e.name, Mode: 0o644, Size: int64(len(e.data)), ModTime: time.Unix(0, 0), Format: tar.FormatUSTAR}); err != nil {
			return err
		}
		if _, err := w.Write(e.data); err != nil {
			return err
		}
	}
	if err := w.Close(); err != nil {
		return err
	}
	return os.WriteFile(out, t.Bytes(), 0o600)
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

func zipTar(file, out string, names map[string]string) error {
	z, err := zip.OpenReader(file)
	if err != nil {
		return err
	}
	defer func() { _ = z.Close() }()
	files := map[string][]byte{}
	for _, f := range z.File {
		to, ok := names[f.Name]
		if !ok {
			continue
		}
		r, err := f.Open()
		if err != nil {
			return err
		}
		b, err := io.ReadAll(io.LimitReader(r, 64<<20))
		_ = r.Close()
		if err != nil {
			return err
		}
		files[to] = b
	}
	if len(files) != len(names) {
		return fmt.Errorf("%s: %d of the %d files to keep", file, len(files), len(names))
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

// rustToolchain is Rust 1.99.1 for each host and the standard library for wasm32-wasip1; sha256 as
// https://static.rust-lang.org/dist/ publishes them beside each archive (2026-12-05; the pins of
// github.com/ZhijieGears/printcmd data/recipes.go).
func rustToolchain() []build.Input {
	hosts := []struct{ platform, triple, rustc, cargo, std string }{
		{"linux/amd64", "x86_64-unknown-linux-gnu", "2ff05ff9c08a90861e7f6e4065b40a8b87463b4576186fd613871c3e37f2091f", "53f3521949404d595efb06a55c12c5658d4ed1c75566f33d3d514eaebe70bd8a", "109b074225bf5b9ea3820890876bfdf4ed161adbfaf94b2b4b5984c85ee5d958"},
		{"linux/arm64", "aarch64-unknown-linux-gnu", "acdcdfe09ae1f103aa9a2b7f88903a9588bc2e99288af10e6fbf5514e2e49f25", "5156832e0c1254e9b49a79edabdc6d4c35f32f8fc1cf3ca700f268ff96087ab0", "e25668477083d6a9ddb87b9beb9c00742225f38233ccb4bfba3afa7a07427f52"},
		{"darwin/amd64", "x86_64-apple-darwin", "203feef2c2165d7dda1f30ccf75590f72a6abc52ce259ed1c418de84a6887698", "6636dabcec164909d1c6eb9e2c596148787c84f7d3a02ff68a141569077f80b5", "484d5b88b424ddd29df196e1eb9420c8335bb5fac90a3c37140253345a8c65c4"},
		{"darwin/arm64", "aarch64-apple-darwin", "23948a0a9c162fd2952defb3fb0462c44e8fcfd1a4ab8a274a1e1bdb2cf810a3", "685e563d94db1f003ffa5f5831439eec02569b9950b69867953c8213269c1eaf", "fe79d6ab5a0321de26463999d8c112b8ad3eafbcbcf822d66a2300b45dde1031"},
	}
	in := []build.Input{{
		Name: "rust-std-wasm32-wasip1", URL: rustDist + "rust-std-1.99.1-wasm32-wasip1.tar.xz",
		SHA256: "d498fbff3fd032f2f5fabc299e5cbf7bc9d64abac6e389fc1a315b69821b48c4",
	}}
	for _, h := range hosts {
		in = append(in,
			build.Input{Name: "rustc", Platform: h.platform, URL: rustDist + "rustc-1.99.1-" + h.triple + ".tar.xz", SHA256: h.rustc},
			build.Input{Name: "cargo", Platform: h.platform, URL: rustDist + "cargo-1.99.1-" + h.triple + ".tar.xz", SHA256: h.cargo},
			build.Input{Name: "rust-std", Platform: h.platform, URL: rustDist + "rust-std-1.99.1-" + h.triple + ".tar.xz", SHA256: h.std},
		)
	}
	return in
}

// crates gives every crate data/typeset/Cargo.lock pins from crates.io, with the checksum Cargo records: the sha256 of
// the .crate file (https://doc.rust-lang.org/cargo/reference/registry-index.html).
func crates() []build.Input {
	b, err := os.ReadFile(filepath.Join("data", "typeset", "Cargo.lock"))
	if err != nil {
		return nil
	}
	var out []build.Input
	var name, version string
	for line := range strings.Lines(string(b)) {
		k, v, ok := strings.Cut(strings.TrimSpace(line), " = ")
		if !ok {
			continue
		}
		v = strings.Trim(v, `"`)
		switch k {
		case "name":
			name = v
		case "version":
			version = v
		case "checksum":
			out = append(out, build.Input{
				Name:   "crate-" + name + "-" + version,
				URL:    "https://static.crates.io/crates/" + name + "/" + name + "-" + version + ".crate",
				SHA256: v,
			})
		}
	}
	return out
}
