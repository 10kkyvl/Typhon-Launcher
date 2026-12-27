package metadata

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"slices"
	"strconv"
	"testing"
)

// The quadrants, from top left in reading order, have luma 30, 90, 150, 210.
func quadrants(t *testing.T, w, h int) []byte {
	t.Helper()
	raw := image.NewRGBA(image.Rect(0, 0, w, h))
	for i, v := range []byte{30, 90, 150, 210} {
		rect := image.Rect(0, 0, w/2, h/2).Add(image.Pt(i%2*w/2, i/2*h/2))
		draw.Draw(raw, rect, image.NewUniform(color.Gray{Y: v}), image.Point{}, draw.Src)
	}
	var b bytes.Buffer
	if err := jpeg.Encode(&b, raw, nil); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func exifOrientationBytes(o uint16, order binary.ByteOrder) []byte {
	buf := make([]byte, 26)
	copy(buf, "II")
	if order == binary.BigEndian {
		copy(buf, "MM")
	}
	order.PutUint16(buf[2:], 42)
	order.PutUint32(buf[4:], 8)
	order.PutUint16(buf[8:], 1)
	order.PutUint16(buf[10:], 0x112)
	order.PutUint16(buf[12:], 3)
	order.PutUint32(buf[14:], 1)
	order.PutUint16(buf[18:], o)
	return buf
}

func jpegWithMarker(t *testing.T, src []byte, marker byte, payload []byte) []byte {
	t.Helper()
	size := len(payload) + 2
	if size < 2 || size > 65535 {
		t.Fatalf("JPEG segment size %d", size)
		return nil
	}
	header := binary.BigEndian.AppendUint16([]byte{0xff, marker}, uint16(size))
	return slices.Insert(src, 2, append(header, payload...)...)
}

func pngChunk(t *testing.T, kind string, payload []byte) []byte {
	t.Helper()
	size := len(payload)
	if size > maxImageBytes {
		t.Fatalf("PNG chunk size %d", size)
		return nil
	}
	b := binary.BigEndian.AppendUint32(nil, uint32(size))
	b = append(b, kind...)
	b = append(b, payload...)
	return binary.BigEndian.AppendUint32(b, crc32.ChecksumIEEE(b[4:]))
}

func TestVariantHonorsDisplayOrientation(t *testing.T) {
	svc, _, dir := newTestService(t, nil)
	h := mediaHandler(svc)
	for i, o := range []uint16{1, 2, 3, 4, 5, 6, 7, 8} {
		want := [...]string{"0123", "1032", "3210", "2301", "0213", "2031", "3120", "1302"}[i]
		t.Run(strconv.Itoa(i+1), func(t *testing.T) {
			var order binary.ByteOrder = binary.LittleEndian
			if i%2 == 1 {
				order = binary.BigEndian
			}
			meta := append([]byte("Exif\x00\x00"), exifOrientationBytes(o, order)...)
			body := jpegWithMarker(t, quadrants(t, 512, 256), 0xe1, append(meta, "private-data"...))
			target := putMedia(t, dir, "games/g/rotation"+strconv.Itoa(i)+".jpg", body)
			out := getMedia(t, h, target+"?w=128").Body.Bytes()
			if bytes.Contains(out, []byte("private-data")) {
				t.Fatal("copied unrelated EXIF tags")
			}
			got, err := jpeg.Decode(bytes.NewReader(out))
			if err != nil {
				t.Fatal(err)
			}
			size := got.Bounds().Size()
			height := 64
			if i >= 4 {
				height = 256
			}
			if size != image.Pt(128, height) {
				t.Fatalf("scaled size = %v", size)
			}
			for n, w := range want {
				x, y := size.X*(1+2*(n%2))/4, size.Y*(1+2*(n/2))/4
				gray, ok := color.GrayModel.Convert(got.At(x, y)).(color.Gray)
				if !ok {
					t.Fatal("grayscale conversion failed")
				}
				luma := int(gray.Y)
				expected := 30 + 60*int(w-'0')
				if luma < expected-5 || luma > expected+5 {
					t.Errorf("quadrant %d luma = %d, want around %d", n, luma, expected)
				}
			}
		})
	}
}

func TestVariantUsesDisplayWidthForPortraitPhotos(t *testing.T) {
	svc, _, dir := newTestService(t, nil)
	h := mediaHandler(svc)
	meta := append([]byte("Exif\x00\x00"), exifOrientationBytes(6, binary.LittleEndian)...)
	for _, tc := range []struct {
		w, h   int
		resize bool
	}{{100, 400, true}, {400, 100, false}} {
		body := jpegWithMarker(t, quadrants(t, tc.w, tc.h), 0xe1, meta)
		target := putMedia(t, dir, "games/g/portrait"+strconv.Itoa(tc.w)+".jpg", body)
		out := getMedia(t, h, target+"?w=128").Body.Bytes()
		if tc.resize {
			if w, h, _ := pictureSize(t, out); w != 128 || h != 32 {
				t.Errorf("got %dx%d", w, h)
			}
		} else if !bytes.Equal(out, body) {
			t.Error("upscaled the short side")
		}
	}
}

func TestVariantKeepsColorProfiles(t *testing.T) {
	svc, _, dir := newTestService(t, nil)
	h := mediaHandler(svc)
	// Opaque bytes: the scaler must not decompress or rewrite a profile.
	profile := []byte("fixture-rgb-profile")
	icc := append([]byte("ICC_PROFILE\x00\x01\x01"), profile...)
	jpg := jpegWithMarker(t, quadrants(t, 512, 256), 0xe2, icc)
	var compressed bytes.Buffer
	zw := zlib.NewWriter(&compressed)
	if _, err := zw.Write(profile); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	chunk := pngChunk(t, "iCCP", append([]byte("RGB\x00\x00"), compressed.Bytes()...))
	png := slices.Insert(pngOf(t, 512, 256, false), 33, chunk...)
	for _, tc := range []struct {
		format       string
		body, tagged []byte
	}{{"jpeg", jpg, icc}, {"png", png, chunk}} {
		target := putMedia(t, dir, "games/g/color."+tc.format, tc.body)
		out := getMedia(t, h, target+"?w=128").Body.Bytes()
		if w, _, format := pictureSize(t, out); w != 128 || format != tc.format || !bytes.Contains(out, tc.tagged) {
			t.Errorf("%s: width %d format %s, retained profile: %v", tc.format, w, format, bytes.Contains(out, tc.tagged))
		}
	}
}

func TestVariantFallsBackOnUnusableDisplayMetadata(t *testing.T) {
	svc, _, dir := newTestService(t, nil)
	h := mediaHandler(svc)
	tiff := exifOrientationBytes(6, binary.BigEndian)
	binary.BigEndian.PutUint32(tiff[4:], 0xfffffff0)
	jpg := jpegWithMarker(t, quadrants(t, 512, 256), 0xe1, append([]byte("Exif\x00\x00"), tiff...))
	png := slices.Insert(pngOf(t, 512, 256, false), 33, pngChunk(t, "iCCP", make([]byte, maxVariantMetadata))...)
	for name, body := range map[string][]byte{"offset.jpg": jpg, "oversize.png": png} {
		target := putMedia(t, dir, "games/g/"+name, body)
		if got := getMedia(t, h, target+"?w=128"); !bytes.Equal(got.Body.Bytes(), body) || got.Header().Get("Cache-Control") != "no-cache" {
			t.Errorf("failed to fall back for %s", name)
		}
	}
}

func TestVariantPNGOrientationAfterPixels(t *testing.T) {
	svc, _, dir := newTestService(t, nil)
	png := pngOf(t, 512, 256, true)
	tag := pngChunk(t, "eXIf", exifOrientationBytes(8, binary.BigEndian))
	target := putMedia(t, dir, "games/g/exif.png", slices.Insert(png, len(png)-12, tag...))
	out := getMedia(t, mediaHandler(svc), target+"?w=128").Body.Bytes()
	if w, h, f := pictureSize(t, out); w != 128 || h != 256 || f != "png" || bytes.Contains(out, tag) {
		t.Errorf("%dx%d %s", w, h, f)
	}
}
