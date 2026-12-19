package typeset

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"

	"github.com/ZhijieGears/gearkit/go/wasmpool"
)

// Engine runs the WebAssembly module typeset.wasm (data/typeset/src/lib.rs: harfrust 0.16.2 for shaping, ICU4X 2.4
// for scripts and the line breaks of Southeast Asian scripts, Unicode 18.0) on a pool of instances. Each instance takes a copy
// of a font the first time a text in it is shaped there, so memory grows with the instances times the fonts used.
type Engine struct {
	pool *wasmpool.Pool
}

// NewEngine compiles the module (through the cache of gearkit go v0.10.0 wasmpool) for up to instances calls at once.
func NewEngine(wasm []byte, instances int) (*Engine, error) {
	p, err := wasmpool.New(wasm, wasmpool.Config{
		Name: "typeset", Alloc: "ts_alloc", Free: "ts_free", FreeSized: true, Instances: instances,
		Exports: []string{"ts_out", "ts_font", "ts_shape", "ts_breaks", "ts_scripts"},
		Init:    func(context.Context, *wasmpool.Instance) error { return nil },
	})
	if err != nil {
		return nil, err
	}
	return &Engine{pool: p}, nil
}

func (e *Engine) Close(ctx context.Context) error { return e.pool.Close(ctx) }

// ErrEngine is returned when the module refuses a call: a font it cannot read, or its memory full. (data/typeset/Cargo.toml: panic abort)
var ErrEngine = errors.New("typeset: the engine failed")

type session struct {
	ctx   context.Context
	in    *wasmpool.Instance
	fonts map[*Font]int32
	text  wasmpool.Buf
	n     int
}

func (e *Engine) with(ctx context.Context, f func(*session) error) error {
	return e.pool.With(ctx, func(err error) bool { return errors.Is(err, ErrEngine) }, func(in *wasmpool.Instance) error {
		fonts, ok := in.State.(map[*Font]int32)
		if !ok {
			fonts = map[*Font]int32{}
			in.State = fonts
		}
		s := &session{ctx: ctx, in: in, fonts: fonts}
		defer s.release()
		return f(s)
	})
}

// run runs f on an instance and gives its result. When the call fails its result is not read: f may still be
// running in the background (gearkit go v0.10.0 wasmpool.Pool.With, when ctx ends first).
func run[T any](ctx context.Context, e *Engine, f func(*session) (T, error)) (T, error) {
	var out T
	if err := e.with(ctx, func(s *session) error {
		var err error
		out, err = f(s)
		return err
	}); err != nil {
		var zero T
		return zero, err
	}
	return out, nil
}

func (s *session) release() {
	if s.text.P != 0 {
		s.in.Release(s.ctx, s.text)
		s.text = wasmpool.Buf{}
	}
}

// call runs an export and reads what it wrote to ts_out: width integers for each of the items it returns the
// number of. (ts_out, data/typeset/Cargo.toml)
func (s *session) call(name string, width int32, args ...uint64) ([]int32, error) {
	res, err := s.in.Func(name).Call(s.ctx, args...)
	if err != nil {
		return nil, err
	}
	n := int32(uint32(res[0])) //nolint:gosec // the module returns an i32
	if n < 0 {
		return nil, fmt.Errorf("%w: %s", ErrEngine, name)
	}
	n *= width
	if n < 0 {
		return nil, fmt.Errorf("%w: %s", ErrEngine, name)
	}
	o, err := s.in.Func("ts_out").Call(s.ctx)
	if err != nil {
		return nil, err
	}
	raw, ok := s.in.Mod.Memory().Read(uint32(o[0]), 4*uint32(n)) //nolint:gosec // a wasm32 pointer and a count the module gave
	if !ok {
		return nil, fmt.Errorf("%w: %s wrote outside its memory", ErrEngine, name)
	}
	out := make([]int32, n)
	for i := range out {
		out[i] = int32(binary.LittleEndian.Uint32(raw[4*i:])) //nolint:gosec // i32 values
	}
	return out, nil
}

func (s *session) put(text []rune) error {
	s.release()
	b := make([]byte, 4*len(text))
	for i, r := range text {
		binary.LittleEndian.PutUint32(b[4*i:], uint32(r)) //nolint:gosec // a code point
	}
	buf, err := s.in.Put(s.ctx, b, len(b))
	if err != nil {
		return err
	}
	s.text, s.n = buf, len(text)
	return nil
}

func (s *session) font(f *Font) (int32, error) {
	if id, ok := s.fonts[f]; ok {
		return id, nil
	}
	buf, err := s.in.Put(s.ctx, f.data, len(f.data))
	if err != nil {
		return 0, err
	}
	res, err := s.in.Func("ts_font").Call(s.ctx, uint64(buf.P), uint64(len(f.data)))
	if err != nil {
		return 0, err
	}
	id := int32(uint32(res[0])) //nolint:gosec // the module returns an i32
	if id < 0 {
		return 0, fmt.Errorf("%w: font %s", ErrEngine, f.PostScript)
	}
	s.fonts[f] = id
	return id, nil
}

func (s *session) str(v string) (wasmpool.Buf, error) {
	if v == "" {
		return wasmpool.Buf{}, nil
	}
	return s.in.Put(s.ctx, []byte(v), len(v))
}

func (s *session) shape(f *Font, from, to int, dir Direction, script uint32, lang string, features string, scale int, removeIgnorables bool) ([]int32, error) {
	id, err := s.font(f)
	if err != nil {
		return nil, err
	}
	l, err := s.str(lang)
	if err != nil {
		return nil, err
	}
	ft, err := s.str(features)
	if err != nil {
		return nil, err
	}
	defer s.in.Release(s.ctx, l, ft)
	flags := uint64(0)
	if removeIgnorables {
		flags = 1
	}
	return s.call("ts_shape", 5, uint64(id), uint64(s.text.P), uint64(s.n), uint64(from), uint64(to), uint64(dir), uint64(script), //nolint:gosec // non-negative values
		uint64(l.P), uint64(len(lang)), uint64(ft.P), uint64(len(features)), uint64(scale), flags) //nolint:gosec // a non-negative scale
}
