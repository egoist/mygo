package editor

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
)

// An inlay has a regular face even where it sits at the end of a
// styled token. An inline object keeps its exact width. Seeking or
// reusing scratch must preserve even a zero-end first face.
func TestFacesOfDisplayOverlays(t *testing.T) {
	v := view{tabSize: 4, styled: true, lineHeight: 16}
	v.faces[TokenKeyword] = 1
	v.faces[TokenString] = 2
	v.inlays = []inlay{{at: 3, text: "+", suffix: true}}
	v.repls = []Replacement{{Start: 4, End: 7, Width: 12, Content: func(ui.Element, Replacement) {}}}
	for _, end := range []int{3, 0} {
		l := lineLayout{text: "abc def ghi", toks: []Token{{End: end, Kind: TokenKeyword}, {End: 7, Kind: TokenText}, {End: 11, Kind: TokenString}}}
		v.display(&l)
		want := []faceRun{{end: end, face: 1}, {end: 5}, {end: 8, obj: 12}, {end: 12, face: 2}}
		for _, capacity := range []int{0, 32} {
			scratch := make([]faceRun, 0, capacity)
			for range 3 {
				scratch = v.facesOf(&l, scratch[:0])
				if !slices.Equal(scratch, want) {
					t.Fatalf("end %d, initial capacity %d: faces %+v, want %+v", end, capacity, scratch, want)
				}
			}
		}
	}
}
