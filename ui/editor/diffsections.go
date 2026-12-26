package editor

import (
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/internal/diff"
)

// DiffSection is a part of one of a diff's texts that folds as a whole, as a
// function: its name and its first and last line, counted from 0.
type DiffSection struct {
	Name       string
	Start, End int
}

// diffRegion is a section as the layout shows it: the lines it takes on both
// sides, under a bar with its name and what changed in it. Sections that one
// change runs across are one region.
type diffRegion struct {
	key, name      string
	a0, a1, b0, b1 int
	folded         bool
	added, deleted int

	first, last int // its parts, in diffParts
	owners      []sectionRef
}

type sectionRef struct{ side, index int }

// diffPart is a change as the layout walks it: a hunk, or a piece of a hunk
// of added lines that several sections share.
type diffPart struct {
	diff.Hunk
	hunk   int // in the model
	region int // in regions, or -1
}

// SetSections gives the parts of the old and of the new text that fold as a
// whole, such as their functions, or none. Those with changes show a bar above
// their first line shown, with their name and how many lines they add and
// delete, which folds and unfolds them; folded, only the bar shows. Sections of
// a text do not overlap; what is in none shows as in any diff. They are of the
// texts as they are now: set them again when a text changes. A patch shown
// without its texts (SetPatch) has none.
func (d *DiffState) SetSections(old, new []DiffSection) {
	defer d.update()
	d.sections = [2][]DiffSection{cleanSections(old), cleanSections(new)}
	d.sectionsV++
}

func cleanSections(in []DiffSection) []DiffSection {
	var out []DiffSection
	sorted := slices.Clone(in)
	slices.SortStableFunc(sorted, func(a, b DiffSection) int { return a.Start - b.Start })
	for _, s := range sorted {
		if s.Start < 0 || s.End < s.Start || len(out) > 0 && s.Start <= out[len(out)-1].End {
			continue
		}
		out = append(out, s)
	}
	return out
}

// FoldSections folds every section, or unfolds them all. Sections set later
// start that way too.
func (d *DiffState) FoldSections(folded bool) {
	defer d.update()
	d.sectionsFolded, d.sectionsToggled = folded, nil
	d.sectionsV++
}

// toggleSection folds or unfolds the region key names.
func (d *DiffState) toggleSection(key string) {
	defer d.update()
	if d.sectionsToggled == nil {
		d.sectionsToggled = map[string]bool{}
	}
	d.sectionsToggled[key] = !d.sectionsToggled[key]
	d.sectionsV++
}

// revealHunk unfolds the sections hunk i is in, so that it can be gone to.
func (d *DiffState) revealHunk(i int) {
	d.prepare()
	for _, p := range d.parts {
		if p.hunk == i && p.region >= 0 && d.regions[p.region].folded {
			d.toggleSection(d.regions[p.region].key)
		}
	}
}

// hunkFolded reports whether no line of hunk i shows, as last laid out.
func (d *DiffState) hunkFolded(i int) bool {
	if len(d.regions) == 0 {
		return false
	}
	found := false
	for _, p := range d.parts {
		if p.hunk == i {
			if p.region < 0 || !d.regions[p.region].folded {
				return false
			}
			found = true
		}
	}
	return found
}

// makeParts finds the changes as the layout walks them, and the regions of
// the sections they are in.
func (d *DiffState) makeParts(nA, nB int) {
	hunks := d.model.hunks
	d.parts, d.regions = d.parts[:0], d.regions[:0]
	if d.partial != nil || len(d.sections[0])+len(d.sections[1]) == 0 {
		for i, h := range hunks {
			d.parts = append(d.parts, diffPart{h, i, -1})
		}
		return
	}
	for i, h := range hunks {
		if h.A0 == h.A1 {
			d.splitAdded(i, h)
			continue
		}
		d.addPart(diffPart{h, i, -1}, d.sectionsOf(h))
	}
	d.boundRegions(nA, nB)
}

// sectionsAt returns the sections of a side touching lines from up to to.
func (d *DiffState) sectionsAt(side, from, to int) []sectionRef {
	list := d.sections[side]
	i, _ := slices.BinarySearchFunc(list, from, func(s DiffSection, line int) int { return s.End - line })
	var out []sectionRef
	for ; i < len(list) && list[i].Start < to; i++ {
		out = append(out, sectionRef{side, i})
	}
	return out
}

// sectionsOf returns the sections a hunk that deletes lines is in: those of
// the new text it writes to, else the one its deleted lines were in, which is
// that of the new text when lines of it are left.
func (d *DiffState) sectionsOf(h diff.Hunk) []sectionRef {
	if h.B1 > h.B0 {
		if refs := d.sectionsAt(int(DiffNew), h.B0, h.B1); len(refs) > 0 {
			return refs
		}
	}
	old := d.sectionsAt(int(DiffOld), h.A0, h.A1)
	kept := func(line int) []sectionRef { return d.sectionsAt(int(DiffNew), line, line+1) }
	if len(old) == 0 {
		before, after := kept(h.B0-1), kept(h.B1)
		if len(before) > 0 && slices.Equal(before, after) {
			return before
		}
		return nil
	}
	if d.sections[0][old[len(old)-1].index].End >= h.A1 {
		if refs := kept(h.B1); len(refs) > 0 {
			return refs
		}
	}
	if d.sections[0][old[0].index].Start < h.A0 {
		if refs := kept(h.B0 - 1); len(refs) > 0 {
			return refs
		}
	}
	return old
}

// splitAdded divides added lines among the sections they make up. Blank lines
// between two go with the one before.
func (d *DiffState) splitAdded(i int, h diff.Hunk) {
	at := h.B0
	piece := func(to int, owners []sectionRef) {
		if to <= at {
			return
		}
		d.addPart(diffPart{diff.Hunk{A0: h.A0, A1: h.A0, B0: at, B1: to}, i, -1}, owners)
		at = to
	}
	refs := d.sectionsAt(int(DiffNew), h.B0, h.B1)
	for k, ref := range refs {
		s := d.sections[1][ref.index]
		if s.Start > at && (k > 0 || !d.blankNew(at, s.Start)) {
			piece(s.Start, nil)
		}
		end := min(s.End+1, h.B1)
		next := h.B1
		if k+1 < len(refs) {
			next = d.sections[1][refs[k+1].index].Start
		}
		if d.blankNew(end, next) {
			end = next
		}
		piece(end, []sectionRef{ref})
	}
	piece(h.B1, nil)
}

func (d *DiffState) blankNew(from, to int) bool {
	for line := from; line < to; line++ {
		if strings.TrimSpace(d.eds[1].view.text.Line(line)) != "" {
			return false
		}
	}
	return true
}

// addPart adds a change in the sections owners, to the region before when
// that has one of them.
func (d *DiffState) addPart(p diffPart, owners []sectionRef) {
	if len(owners) > 0 {
		n := len(d.regions) - 1
		if n < 0 || !slices.ContainsFunc(owners, func(o sectionRef) bool { return slices.Contains(d.regions[n].owners, o) }) {
			d.regions = append(d.regions, diffRegion{first: len(d.parts)})
			n++
		}
		r := &d.regions[n]
		for _, o := range owners {
			if !slices.Contains(r.owners, o) {
				r.owners = append(r.owners, o)
			}
		}
		// A change between two of the region, in no section, folds with it.
		for k := r.first; k < len(d.parts); k++ {
			d.parts[k].region = n
		}
		p.region = n
		r.last = len(d.parts)
	}
	d.parts = append(d.parts, p)
}

// boundRegions gives the regions their lines, names and state. A region
// reaches to the ends of its sections, but not into another change.
func (d *DiffState) boundRegions(nA, nB int) {
	seen := map[string]int{}
	for i := range d.regions {
		r := &d.regions[i]
		var names []string
		first, last := d.parts[r.first].Hunk, d.parts[r.last].Hunk
		up, down := 0, 0
		for _, o := range r.owners {
			s := d.sections[o.side][o.index]
			names = append(names, s.Name)
			if o.side == int(DiffOld) {
				up, down = max(up, first.A0-s.Start), max(down, s.End+1-last.A1)
			} else {
				up, down = max(up, first.B0-s.Start), max(down, s.End+1-last.B1)
			}
		}
		roomUp, roomDown := min(first.A0, first.B0), min(nA-last.A1, nB-last.B1)
		if r.first > 0 {
			before := d.parts[r.first-1]
			roomUp = first.B0 - before.B1
			if before.region >= 0 {
				roomUp = first.B0 - d.regions[before.region].b1
			}
		}
		if r.last+1 < len(d.parts) {
			roomDown = d.parts[r.last+1].B0 - last.B1
		}
		up, down = min(up, max(roomUp, 0)), min(down, max(roomDown, 0))
		r.a0, r.b0, r.a1, r.b1 = first.A0-up, first.B0-up, last.A1+down, last.B1+down
		for k := r.first; k <= r.last; k++ {
			r.added += d.parts[k].B1 - d.parts[k].B0
			r.deleted += d.parts[k].A1 - d.parts[k].A0
		}
		if len(names) > 3 {
			names = append(names[:3:3], "…")
		}
		r.name = strings.Join(names, ", ")
		r.key = r.name
		if seen[r.name]++; seen[r.name] > 1 {
			r.key += "#" + strconv.Itoa(seen[r.name])
		}
		r.folded = d.sectionsFolded != d.sectionsToggled[r.key]
	}
}

// diffSolid is what lies between two runs of unchanged lines: a part, or a
// folded region.
type diffSolid struct {
	diff.Hunk
	folded bool
}

func (d *DiffState) solids() []diffSolid {
	out := d.solidList[:0]
	for k := 0; k < len(d.parts); k++ {
		p := d.parts[k]
		if p.region >= 0 && d.regions[p.region].folded {
			r := &d.regions[p.region]
			out = append(out, diffSolid{diff.Hunk{A0: r.a0, A1: r.a1, B0: r.b0, B1: r.b1}, true})
			k = r.last
			continue
		}
		out = append(out, diffSolid{p.Hunk, false})
	}
	d.solidList = out
	return out
}

// sectionBar returns the block of region i's bar on a side of n lines that
// shows it at line at: above the first line of it that shows or, folded, above
// the line after it.
func (d *DiffState) sectionBar(i, at, end, n int) block {
	b := block{kind: blockSection, height: diffSeparatorHeight, hunk: i, line: at}
	if d.regions[i].folded {
		b.line, b.from, b.to = end, at, end
	}
	if b.line >= n && n > 0 {
		b.line, b.below = n-1, true
	} else if n == 0 {
		b.line = 0
	}
	return b
}

// shownFrom returns how many lines of region i before its first change are
// collapsed with those before it.
func (d *DiffState) shownFrom(i int, gaps []diffGap) int {
	r := &d.regions[i]
	if r.folded {
		return 0
	}
	first := d.parts[r.first].Hunk
	for _, g := range gaps {
		if g.hidden > 0 && g.b+g.n == first.B0 {
			return max(0, g.hideB+g.hidden-r.b0)
		}
	}
	return 0
}
