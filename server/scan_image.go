package server

import (
	"fmt"
	"image"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"math"
	"os"
	"path/filepath"
)

const (
	screenshotThumbMaxWidth  = 480
	screenshotThumbMaxHeight = 320
	screenshotThumbAspectW   = 16
	screenshotThumbAspectH   = 9
)

// decodeScanImage decodes the raster formats accepted by the scan artifact
// endpoint. WebP is validated by magic only; the standard library cannot
// decode it, so quality/thumbnail checks fall back to the original.
func decodeScanImage(path string) (image.Image, string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, "", err
	}
	defer f.Close()
	img, format, err := image.Decode(f)
	if err != nil {
		return nil, "", err
	}
	return img, format, nil
}

// screenshotLooksBlank rejects only clearly useless captures. A page with a
// little antialiased text is still accepted; a solid white/black page or a
// tiny placeholder is not.
func screenshotLooksBlank(img image.Image) (bool, string) {
	if img == nil {
		return true, "empty_image"
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w < 64 || h < 64 {
		return true, "too_small"
	}
	const grid = 72
	buckets := map[uint16]int{}
	total := 0
	var sum, sumSq float64
	for gy := 0; gy < grid; gy++ {
		y := b.Min.Y + (gy*h+h/2)/grid
		if y >= b.Max.Y {
			y = b.Max.Y - 1
		}
		for gx := 0; gx < grid; gx++ {
			x := b.Min.X + (gx*w+w/2)/grid
			if x >= b.Max.X {
				x = b.Max.X - 1
			}
			r, g, bl, _ := img.At(x, y).RGBA()
			r8, g8, b8 := r>>8, g>>8, bl>>8
			buckets[uint16(r8>>4)<<8|uint16(g8>>4)<<4|uint16(b8>>4)]++
			lum := 0.2126*float64(r8) + 0.7152*float64(g8) + 0.0722*float64(b8)
			sum += lum
			sumSq += lum * lum
			total++
		}
	}
	if total == 0 {
		return true, "empty_image"
	}
	if len(buckets) <= 1 {
		return true, "solid_color"
	}
	maxBucket := 0
	for _, n := range buckets {
		if n > maxBucket {
			maxBucket = n
		}
	}
	if float64(maxBucket)/float64(total) > 0.995 {
		return true, "solid_color"
	}
	mean := sum / float64(total)
	variance := sumSq/float64(total) - mean*mean
	if variance < 0 {
		variance = 0
	}
	if math.Sqrt(variance) < 1.5 {
		return true, "low_variance"
	}
	return false, ""
}

// writeScreenshotThumbnail writes a small JPEG next to the original artifact.
// The path is derived from the content-addressed original, so no database
// schema change is needed and the retention task can remove it with the
// original.
//
// JPEG is deliberate: the standard library encodes it without cgo, while a
// WebP encoder would add either cgo or a third-party pure-Go dependency for a
// marginal size win on 480x320 thumbnails.
func writeScreenshotThumbnail(img image.Image, originalPath string) (string, error) {
	if img == nil {
		return "", fmt.Errorf("empty image")
	}
	img = cropThumbnailTop(img)
	b := img.Bounds()
	sw, sh := b.Dx(), b.Dy()
	if sw <= 0 || sh <= 0 {
		return "", fmt.Errorf("invalid image bounds")
	}
	dw, dh := sw, sh
	if dw > screenshotThumbMaxWidth {
		dw = screenshotThumbMaxWidth
		dh = int(math.Round(float64(sh) * float64(dw) / float64(sw)))
	}
	if dh > screenshotThumbMaxHeight {
		dh = screenshotThumbMaxHeight
		dw = int(math.Round(float64(sw) * float64(dh) / float64(sh)))
	}
	if dw < 1 {
		dw = 1
	}
	if dh < 1 {
		dh = 1
	}
	thumb := scaleBilinear(img, dw, dh)
	thumbPath := originalPath + ".thumb.jpg"
	if err := os.MkdirAll(filepath.Dir(thumbPath), 0o755); err != nil {
		return "", err
	}
	f, err := os.Create(thumbPath)
	if err != nil {
		return "", err
	}
	if err := jpeg.Encode(f, thumb, &jpeg.Options{Quality: 82}); err != nil {
		_ = f.Close()
		_ = os.Remove(thumbPath)
		return "", err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(thumbPath)
		return "", err
	}
	return thumbPath, nil
}

// cropThumbnailTop keeps the top viewport of a full-page capture. A full-page
// screenshot can be 10k+ pixels tall; scaling the whole page into a 480x320
// thumbnail produces a few-pixel-wide strip that looks broken in the table.
func cropThumbnailTop(img image.Image) image.Image {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return img
	}
	want := int(math.Round(float64(w) * screenshotThumbAspectH / screenshotThumbAspectW))
	if want < 1 || h <= want {
		return img
	}
	cropper, ok := img.(interface {
		SubImage(image.Rectangle) image.Image
	})
	if !ok {
		return img
	}
	return cropper.SubImage(image.Rect(b.Min.X, b.Min.Y, b.Max.X, b.Min.Y+want))
}

// screenshotThumbnailStale reports whether an existing thumbnail was produced
// by the old full-page scaling and should be regenerated. Only extreme narrow
// thumbnails are refreshed, so the daily pass stays cheap.
func screenshotThumbnailStale(path string) bool {
	f, err := os.Open(path + ".thumb.jpg")
	if err != nil {
		return true
	}
	defer f.Close()
	cfg, _, err := image.DecodeConfig(f)
	if err != nil {
		return true
	}
	return cfg.Width < screenshotThumbMaxWidth/3 || cfg.Height > screenshotThumbMaxHeight
}

func scaleBilinear(src image.Image, dw, dh int) *image.RGBA {
	sb := src.Bounds()
	sw, sh := sb.Dx(), sb.Dy()
	dst := image.NewRGBA(image.Rect(0, 0, dw, dh))
	for y := 0; y < dh; y++ {
		fy := (float64(y)+0.5)*float64(sh)/float64(dh) - 0.5
		y0 := int(math.Floor(fy))
		wy := fy - float64(y0)
		if y0 < 0 {
			y0 = 0
			wy = 0
		}
		y1 := y0 + 1
		if y1 >= sh {
			y1 = sh - 1
		}
		for x := 0; x < dw; x++ {
			fx := (float64(x)+0.5)*float64(sw)/float64(dw) - 0.5
			x0 := int(math.Floor(fx))
			wx := fx - float64(x0)
			if x0 < 0 {
				x0 = 0
				wx = 0
			}
			x1 := x0 + 1
			if x1 >= sw {
				x1 = sw - 1
			}
			r00, g00, b00, a00 := src.At(sb.Min.X+x0, sb.Min.Y+y0).RGBA()
			r10, g10, b10, a10 := src.At(sb.Min.X+x1, sb.Min.Y+y0).RGBA()
			r01, g01, b01, a01 := src.At(sb.Min.X+x0, sb.Min.Y+y1).RGBA()
			r11, g11, b11, a11 := src.At(sb.Min.X+x1, sb.Min.Y+y1).RGBA()
			r := blend4(r00, r10, r01, r11, wx, wy)
			g := blend4(g00, g10, g01, g11, wx, wy)
			b := blend4(b00, b10, b01, b11, wx, wy)
			a := blend4(a00, a10, a01, a11, wx, wy)
			i := dst.PixOffset(x, y)
			dst.Pix[i+0] = uint8(r >> 8)
			dst.Pix[i+1] = uint8(g >> 8)
			dst.Pix[i+2] = uint8(b >> 8)
			dst.Pix[i+3] = uint8(a >> 8)
		}
	}
	return dst
}

func blend4(v00, v10, v01, v11 uint32, wx, wy float64) uint32 {
	top := float64(v00)*(1-wx) + float64(v10)*wx
	bottom := float64(v01)*(1-wx) + float64(v11)*wx
	return uint32(top*(1-wy) + bottom*wy + 0.5)
}
