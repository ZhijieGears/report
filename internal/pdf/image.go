package pdf

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"strconv"
)

// Image is an image XObject (ISO 32000-1 8.9.5), written once however often it is drawn.
type Image struct {
	r    Ref
	W, H int
}

// MaxPixels bounds the pixels of one image, so a small hostile file cannot make the writer decode a huge one.
const MaxPixels = 25_000_000

// ErrImage is returned for data that is not a PNG or JPEG image this writer takes.
var ErrImage = errors.New("pdf: not a PNG or JPEG image")

// Image writes a PNG or JPEG image (the same bytes once per document): a baseline or progressive JPEG in gray, RGB
// or CMYK as it is (DCTDecode, ISO 32000-1 7.4.8), a PNG decoded to gray or RGB samples with its transparency as a
// soft mask (ISO 32000-1 11.6.5.3).
func (d *Doc) Image(data []byte) (*Image, error) {
	key := sha256.Sum256(data)
	if im, ok := d.images[key]; ok {
		return im, nil
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || (format != "png" && format != "jpeg") {
		return nil, ErrImage
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width*cfg.Height > MaxPixels {
		return nil, fmt.Errorf("%w: %d by %d pixels", ErrImage, cfg.Width, cfg.Height)
	}
	im := &Image{r: d.Reserve(), W: cfg.Width, H: cfg.Height}
	size := "/Type/XObject/Subtype/Image/Width " + strconv.Itoa(cfg.Width) + "/Height " + strconv.Itoa(cfg.Height) + "/BitsPerComponent 8"
	if format == "jpeg" {
		space := "/DeviceRGB"
		switch cfg.ColorModel {
		case color.GrayModel:
			space = "/DeviceGray"
		case color.CMYKModel:
			// Adobe's CMYK JPEGs store inverted samples (ISO 32000-1 8.9.5.2 note); Go's decoder reads them so too.
			space = "/DeviceCMYK/Decode[1 0 1 0 1 0 1 0]"
		}
		if _, err := jpeg.Decode(bytes.NewReader(data)); err != nil {
			return nil, ErrImage
		}
		d.Stream(im.r, size+"/ColorSpace"+space+"/Filter/DCTDecode", data, false)
		d.images[key] = im
		return im, nil
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, ErrImage
	}
	b := img.Bounds()
	gray := true
	opaque := true
	for y := b.Min.Y; y < b.Max.Y && (gray || opaque); y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			c := color.NRGBAModel.Convert(img.At(x, y)).(color.NRGBA) //nolint:forcetypeassert // NRGBAModel gives NRGBA
			if c.R != c.G || c.G != c.B {
				gray = false
			}
			if c.A != 255 {
				opaque = false
			}
		}
	}
	samples := make([]byte, 0, b.Dx()*b.Dy()*3)
	alpha := make([]byte, 0, b.Dx()*b.Dy())
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			c := color.NRGBAModel.Convert(img.At(x, y)).(color.NRGBA) //nolint:forcetypeassert // as above
			if gray {
				samples = append(samples, c.R)
			} else {
				samples = append(samples, c.R, c.G, c.B)
			}
			alpha = append(alpha, c.A)
		}
	}
	dict := size + "/ColorSpace/DeviceRGB"
	if gray {
		dict = size + "/ColorSpace/DeviceGray"
	}
	if !opaque {
		mask := d.Reserve()
		d.Stream(mask, "/Type/XObject/Subtype/Image/Width "+strconv.Itoa(cfg.Width)+"/Height "+strconv.Itoa(cfg.Height)+"/BitsPerComponent 8/ColorSpace/DeviceGray", alpha, true)
		dict += "/SMask " + mask.String()
	}
	d.Stream(im.r, dict, samples, true)
	d.images[key] = im
	return im, nil
}
