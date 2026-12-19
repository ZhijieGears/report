package report

import (
	"context"
	_ "embed"
	"errors"
	"net/http"
	"runtime"

	"github.com/ZhijieGears/barcode"
	barcodegen "github.com/ZhijieGears/barcode/gen"
	"github.com/ZhijieGears/calendar"
	calendargen "github.com/ZhijieGears/calendar/gen"
	gearkit "github.com/ZhijieGears/gearkit/go"
	"github.com/ZhijieGears/gearkit/go/datapack"

	"github.com/ZhijieGears/report/gen"
	"github.com/ZhijieGears/report/ops"
	"github.com/ZhijieGears/report/typeset"
)

//go:embed gear.yaml
var Manifest []byte

type Gear struct {
	// set holds the mapped raw files the fonts read in place: gearkit unmaps them when the set is unreachable. (github.com/ZhijieGears/gearkit/go v0.6.0 and later)
	set      *datapack.Set
	fonts    func() (*ops.Fonts, error)
	barcode  func() (*barcode.Gear, error)
	calendar func() (*calendar.Gear, error)
}

var _ gen.Handler = (*Gear)(nil)

// New builds the Gear on the data installed in dataDir (launchpad gears/README.md section 2.5). Its load units:
// each font raw file (gear.yaml data), parsed into fonts under the file's own name; typeset, the engine module
// compiled for up to four calls at once; fonts, the typesetter over all of them; and the two Gears of gear.yaml needs (launchpad gears/README.md section 2.2), barcode for barcodes and
// calendar for dates, each opened on its own directory and config, which c.Need gives.
func New(dataDir string, c gearkit.Config) (*Gear, *gearkit.Units, error) {
	units := gearkit.NewUnits(c)
	set, err := units.Data(dataDir, Manifest)
	if err != nil {
		return nil, nil, err
	}
	files := make([]func() ([]*typeset.Font, error), len(ops.FontFiles))
	for i, name := range ops.FontFiles {
		files[i] = gearkit.Unit(units, name, func() ([]*typeset.Font, error) {
			b, err := set.File(name)
			if err != nil {
				return nil, err
			}
			return ops.FontTar(b)
		})
	}
	bDir, bConfig, err := c.Need("barcode")
	if err != nil {
		return nil, nil, err
	}
	cDir, cConfig, err := c.Need("calendar")
	if err != nil {
		return nil, nil, err
	}
	engine := gearkit.Unit(units, "typeset", func() (*typeset.Engine, error) {
		b, err := set.File("typeset")
		if err != nil {
			return nil, err
		}
		return typeset.NewEngine(b, min(runtime.GOMAXPROCS(0), 4), typeset.Dictionary)
	})
	g := &Gear{
		set: set,
		fonts: gearkit.Unit(units, "fonts", func() (*ops.Fonts, error) {
			e, err := engine()
			if err != nil {
				return nil, err
			}
			all := make([][]*typeset.Font, len(files))
			for i, f := range files {
				fs, err := f()
				if err != nil {
					return nil, err
				}
				all[i] = fs
			}
			return ops.NewFonts(all, e), nil
		}),
		barcode: gearkit.Unit(units, "barcode", func() (*barcode.Gear, error) {
			x, _, err := barcode.New(bDir, bConfig)
			return x, err
		}),
		calendar: gearkit.Unit(units, "calendar", func() (*calendar.Gear, error) {
			x, _, err := calendar.New(cDir, cConfig)
			return x, err
		}),
	}
	if err := units.Start(); err != nil {
		return nil, nil, err
	}
	return g, units, nil
}

func Open(dataDir string, c gearkit.Config) (http.Handler, error) {
	g, _, err := New(dataDir, c)
	if err != nil {
		return nil, err
	}
	return Handler(g)
}

func Handler(g *Gear) (http.Handler, error) {
	return gen.NewServer(g,
		gen.WithErrorHandler(gearkit.ErrorHandler),
		gen.WithNotFound(gearkit.NotFound),
		gen.WithMethodNotAllowed(gearkit.MethodNotAllowed),
	)
}

func (g *Gear) env() (ops.Env, error) {
	f, err := g.fonts()
	if err != nil {
		return ops.Env{}, err
	}
	return ops.Env{Fonts: f, Barcode: barcoder{g}, Dates: dates{g}}, nil
}

func (g *Gear) RenderReport(ctx context.Context, req *gen.ReportRequest) (*gen.ReportResult, error) {
	env, err := g.env()
	if err != nil {
		return nil, err
	}
	return ops.RenderReport(ctx, env, req)
}

func (g *Gear) RenderOverprint(ctx context.Context, req *gen.OverprintRequest) (*gen.OverprintResult, error) {
	env, err := g.env()
	if err != nil {
		return nil, err
	}
	return ops.RenderOverprint(ctx, env, req)
}

func (g *Gear) NewError(ctx context.Context, err error) *gen.ProblemStatusCode {
	var p gearkit.Problem
	if re, ok := errors.AsType[*ops.RequestError](err); ok {
		p = gearkit.Problem{Status: http.StatusBadRequest, Code: re.Code, Detail: re.Detail}
	} else {
		p = gearkit.ProblemFor(ctx, err)
	}
	return &gen.ProblemStatusCode{StatusCode: p.Status, Response: gen.Problem{
		Type: "about:blank", Status: p.Status, Code: p.Code, Retryable: p.Retryable, Detail: gen.NewOptString(p.Detail),
	}}
}

// barcoder encodes through the barcode Gear in process. (launchpad gears/README.md section 2.2)
type barcoder struct{ g *Gear }

func (b barcoder) Linear(ctx context.Context, symbology, value string) (string, string, [2]int, bool, error) {
	x, err := b.g.barcode()
	if err != nil {
		return "", "", [2]int{}, false, err
	}
	res, err := x.EncodeLinear(ctx, &barcodegen.EncodeLinearRequest{Symbology: barcodegen.EncodeLinearRequestSymbology(symbology), Values: []string{value}})
	if err != nil {
		return "", "", [2]int{}, false, err
	}
	r := res.Results[0]
	if !r.Valid || len(r.QuietZone) != 2 {
		return "", "", [2]int{}, false, nil
	}
	return r.Modules.Value, r.Text.Value, [2]int{r.QuietZone[0], r.QuietZone[1]}, true, nil
}

func (b barcoder) Matrix(ctx context.Context, symbology, value string) ([]string, int, bool, error) {
	x, err := b.g.barcode()
	if err != nil {
		return nil, 0, false, err
	}
	res, err := x.EncodeMatrix(ctx, &barcodegen.EncodeMatrixRequest{Symbology: barcodegen.EncodeMatrixRequestSymbology(symbology), Values: []string{value}})
	if err != nil {
		return nil, 0, false, err
	}
	r := res.Results[0]
	if !r.Valid {
		return nil, 0, false, nil
	}
	return r.Modules, r.QuietZone.Value, true, nil
}

// dates formats through the calendar Gear in process. (launchpad gears/README.md section 2.2)
type dates struct{ g *Gear }

func (d dates) FormatDate(ctx context.Context, locale, format, value string) (string, error) {
	x, err := d.g.calendar()
	if err != nil {
		return "", err
	}
	res, err := x.FormatDateText(ctx, &calendargen.FormatDateTextRequest{Locale: calendargen.NewOptTextLocale(calendargen.TextLocale(locale)), Format: calendargen.DateTextFormat(format), Values: []string{value}})
	if err != nil {
		return "", err
	}
	return res.Results[0].Text.Value, nil
}
