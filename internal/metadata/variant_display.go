package metadata

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"slices"
)

// Only keep the display instructions that the standard decoders discard.
// Never copy an EXIF block to a thumbnail: it may contain a location, an
// embedded preview, or stale dimensions. Leave unusual files unscaled if
// their display data cannot be carried over safely.
const maxVariantMetadata = 1 << 20

var errDisplayMetadata = errors.New("unsupported image display metadata")

type variantDisplay struct {
	orientation int
	color       []byte // JPEG ICC segments or PNG color chunks, including framing
	png         bool
}

func (d variantDisplay) withColor(encoded []byte) []byte {
	if len(d.color) == 0 {
		return encoded
	}
	at := 2 // after JPEG SOI
	if d.png {
		at = 33
	} // after PNG signature and IHDR
	return slices.Insert(encoded, at, d.color...)
}

func readDisplay(src io.ReadSeeker, format string) (variantDisplay, error) {
	if _, err := src.Seek(0, io.SeekStart); err != nil {
		return variantDisplay{}, err
	}
	r := bufio.NewReader(io.LimitReader(src, maxImageBytes))
	var d variantDisplay
	var err error
	if format == "png" {
		err = d.readPNG(r)
	} else {
		err = d.readJPEG(r)
	}
	if err != nil {
		return variantDisplay{}, fmt.Errorf("%w: display metadata: %w", errVariantSource, err)
	}
	return d, nil
}

// TIFF IFD0, tag 0x0112. Only follow the first directory offset and only
// read a single inline SHORT. Nothing here follows nested offsets.
func (d *variantDisplay) readOrientation(tiff []byte) error {
	if len(tiff) < 8 {
		return errDisplayMetadata
	}
	var order binary.ByteOrder
	switch string(tiff[:4]) {
	case "II\x2a\x00":
		order = binary.LittleEndian
	case "MM\x00\x2a":
		order = binary.BigEndian
	default:
		return errDisplayMetadata
	}
	offset := int64(order.Uint32(tiff[4:]))
	if offset < 8 || offset > int64(len(tiff))-2 {
		return errDisplayMetadata
	}
	count := int(order.Uint16(tiff[offset:]))
	entries := tiff[offset+2:]
	if count > len(entries)/12 {
		return errDisplayMetadata
	}
	for i := range count {
		entry := entries[12*i:]
		if order.Uint16(entry) != 0x112 {
			continue
		}
		if order.Uint16(entry[2:]) != 3 || order.Uint32(entry[4:]) != 1 {
			return errDisplayMetadata
		}
		value := int(order.Uint16(entry[8:]))
		if value < 1 || value > 8 || d.orientation != 0 {
			return errDisplayMetadata
		}
		d.orientation = value
	}
	return nil
}

func (d *variantDisplay) readJPEG(r *bufio.Reader) error {
	if _, err := r.Discard(2); err != nil {
		return err
	}
	for {
		prefix, err := r.ReadByte()
		if err != nil {
			return err
		}
		if prefix != 0xff {
			return errDisplayMetadata
		}
		marker := prefix
		for marker == 0xff {
			marker, err = r.ReadByte()
			if err != nil {
				return err
			}
		}
		if marker == 0xda || marker == 0xd9 {
			return nil
		} // start of scan or end of image
		var size [2]byte
		if _, err := io.ReadFull(r, size[:]); err != nil {
			return err
		}
		n := int(binary.BigEndian.Uint16(size[:])) - 2
		if n < 0 {
			return errDisplayMetadata
		}
		if marker != 0xe1 && marker != 0xe2 {
			if _, err := r.Discard(n); err != nil {
				return err
			}
			continue
		}
		body := make([]byte, n)
		if _, err := io.ReadFull(r, body); err != nil {
			return err
		}
		if marker == 0xe1 && bytes.HasPrefix(body, []byte("Exif\x00\x00")) {
			if err := d.readOrientation(body[6:]); err != nil {
				return err
			}
		}
		if marker == 0xe2 && bytes.HasPrefix(body, []byte("ICC_PROFILE\x00")) {
			if n < 14 || len(d.color)+4+n > maxVariantMetadata {
				return errDisplayMetadata
			}
			d.color = append(d.color, 0xff, marker, size[0], size[1])
			d.color = append(d.color, body...)
		}
	}
}

// Copy only color chunks. image.Decode checks their CRC before we publish
// anything. The profile stays compressed. eXIf may also follow the image.
func (d *variantDisplay) readPNG(r *bufio.Reader) error {
	if _, err := r.Discard(8); err != nil {
		return err
	}
	var header [8]byte
	var gray bool
	for {
		if _, err := io.ReadFull(r, header[:]); err != nil {
			return err
		}
		n := int64(binary.BigEndian.Uint32(header[:4]))
		if n > maxImageBytes {
			return errDisplayMetadata
		}
		kind := string(header[4:])
		switch kind {
		case "IEND":
			return nil
		case "IHDR", "iCCP", "cHRM", "gAMA", "sRGB", "cICP", "mDCV", "cLLI", "eXIf":
		default:
			if _, err := r.Discard(int(n) + 4); err != nil {
				return err
			}
			continue
		}
		if len(d.color)+int(n)+12 > maxVariantMetadata {
			return errDisplayMetadata
		}
		data := make([]byte, n+4)
		if _, err := io.ReadFull(r, data); err != nil {
			return err
		}
		switch kind {
		case "IHDR":
			if n != 13 {
				return errDisplayMetadata
			}
			gray = data[9] == 0 || data[9] == 4
		case "eXIf":
			if err := d.readOrientation(data[:n]); err != nil {
				return err
			}
		default:
			if kind == "iCCP" && gray {
				return errDisplayMetadata
			}
			d.png = true
			d.color = append(d.color, header[:]...)
			d.color = append(d.color, data...)
		}
	}
}
