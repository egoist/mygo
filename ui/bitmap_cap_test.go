package ui

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"strings"
	"testing"
)

// An interlaced PNG the streaming decoder declines must not fall
// back to a full decode sized by its header alone: 75 bytes claiming
// 16384x16384 would allocate over a gigabyte before the truncated
// data is noticed, past the streaming path's own allocation cap.
func TestDecodeBitmapScaledInterlacedTooLarge(t *testing.T) {
	var idat bytes.Buffer
	zw := zlib.NewWriter(&idat)
	zw.Write([]byte{0, 0, 0, 0, 255})
	zw.Close()

	ihdr := make([]byte, 13)
	binary.BigEndian.PutUint32(ihdr, 16384)
	binary.BigEndian.PutUint32(ihdr[4:], 16384)
	ihdr[8], ihdr[9], ihdr[12] = 8, 6, 1

	var b bytes.Buffer
	b.Write(pngSignature)
	writeChunk(&b, "IHDR", ihdr)
	writeChunk(&b, "IDAT", idat.Bytes())
	writeChunk(&b, "IEND", nil)

	_, err := DecodeBitmapScaled(b.Bytes(), 200)
	if err == nil || !strings.Contains(err.Error(), "too large") {
		t.Errorf("DecodeBitmapScaled(huge interlaced) err = %v, want a too-large refusal", err)
	}
}
