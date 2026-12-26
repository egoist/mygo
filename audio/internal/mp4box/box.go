// Package mp4box reads the boxes of an MP4 file and its codec configurations.
package mp4box

import (
	"encoding/binary"
	"iter"
)

// All walks the boxes in b, giving each one's type and body.
func All(b []byte) iter.Seq2[string, []byte] {
	return func(yield func(string, []byte) bool) {
		for len(b) >= 8 {
			size, head := uint64(binary.BigEndian.Uint32(b)), uint64(8)
			typ := string(b[4:8])
			switch size {
			case 0:
				size = uint64(len(b))
			case 1:
				if len(b) < 16 {
					return
				}
				size, head = binary.BigEndian.Uint64(b[8:]), 16
			}
			if size < head || size > uint64(len(b)) {
				return
			}
			if !yield(typ, b[head:size]) {
				return
			}
			b = b[size:]
		}
	}
}
