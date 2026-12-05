package ui

import (
	"os"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"unsafe"
)

// The table "What a style change costs" in docs/ui/performance.md says
// what changing each field of Style makes the engine do again. These
// are the costs it names, by what styleDiff returns for them, and whether
// the element and what is inside it paint anew with their pose (reposes).
var styleCosts = map[string]struct {
	bits   uint32
	repose bool
}{
	"Repaint":     {dirtyPaint, false},
	"Pose":        {dirtyPaint, true},
	"Text paint":  {dirtyPaint | dirtyInherit, false},
	"Layout":      {dirtyLayout | dirtyPaint, false},
	"Text layout": {dirtyText | dirtyLayout | dirtyPaint | dirtyInherit, false},
	"Visibility":  {dirtyPaint | dirtyAccess | dirtyInherit, false},
	"Resolved":    {0, false},
}

// costTable returns the rows of the cost table of a page: each row's cost
// and the fields it names.
func costTable(t *testing.T, path, heading string) (costs []string, fields [][]string) {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	doc := string(b)
	i := strings.Index(doc, "\n## "+heading+"\n")
	if i < 0 {
		t.Fatalf("%s has no section %q", path, heading)
	}
	doc = doc[i+1:]
	if j := strings.Index(doc[3:], "\n## "); j >= 0 {
		doc = doc[:j+3]
	}
	code := regexp.MustCompile("`([A-Za-z]+)`")
	header := true
	for line := range strings.SplitSeq(doc, "\n") {
		if !strings.HasPrefix(line, "|") {
			if !header {
				break // the end of the table
			}
			continue
		}
		cells := strings.Split(line, "|")
		if len(cells) < 4 || strings.HasPrefix(strings.TrimSpace(cells[1]), "---") {
			continue
		}
		if header {
			header = false // the header row
			continue
		}
		costs = append(costs, strings.Trim(strings.TrimSpace(cells[1]), "*"))
		var names []string
		for _, m := range code.FindAllStringSubmatch(cells[2], -1) {
			names = append(names, m[1])
		}
		fields = append(fields, names)
	}
	if len(costs) == 0 {
		t.Fatalf("%s: no table under %q", path, heading)
	}
	return costs, fields
}

// TestStyleCostTable: every exported field of Style is in the table once,
// with the cost the engine gives a change of it, so that the page stays
// true as fields are added; the Chinese page lists the same fields in the
// same rows.
func TestStyleCostTable(t *testing.T) {
	costs, rows := costTable(t, "../docs/ui/performance.md", "What a style change costs")
	listed := map[string]string{}
	for i, names := range rows {
		c := costs[i]
		if _, ok := styleCosts[c]; !ok {
			t.Errorf("the table names a cost %q the test does not know", c)
		}
		for _, n := range names {
			if was, ok := listed[n]; ok {
				t.Errorf("%s is listed under %s and %s", n, was, c)
			}
			listed[n] = c
		}
	}
	st := reflect.TypeFor[cstyle]()
	for i := range st.NumField() {
		f := st.Field(i)
		if !f.IsExported() {
			continue
		}
		c, ok := listed[f.Name]
		if !ok {
			t.Errorf("Style.%s is not in the cost table of docs/ui/performance.md", f.Name)
			continue
		}
		delete(listed, f.Name)
		var a, b cstyle
		if !poke(reflect.ValueOf(&b).Elem().Field(i), f.Name) {
			t.Errorf("cannot give Style.%s a value", f.Name)
			continue
		}
		want := styleCosts[c]
		if got := styleDiff(&a, &b); got != want.bits {
			t.Errorf("Style.%s is listed as %s (%#x), but a change of it marks %#x", f.Name, c, want.bits, got)
		}
		if got := reposes(&a, &b); got != want.repose {
			t.Errorf("Style.%s is listed as %s, but a change of it reposes %v", f.Name, c, got)
		}
	}
	for n := range listed {
		t.Errorf("the cost table lists %s, which Style has not", n)
	}

	zhCosts, zhRows := costTable(t, "../docs-zh/ui/performance.md", "样式改动的开销")
	if len(zhCosts) != len(costs) {
		t.Fatalf("docs-zh's cost table has %d rows, the English %d", len(zhCosts), len(costs))
	}
	for i := range rows {
		if !slices.Equal(rows[i], zhRows[i]) {
			t.Errorf("docs-zh's cost table row %d lists %v, the English %v", i+1, zhRows[i], rows[i])
		}
	}
}

// poke gives v a value other than its zero, reporting whether it could:
// the first field of a struct it can set, for one.
func poke(v reflect.Value, name string) bool {
	if !v.CanSet() {
		v = reflect.NewAt(v.Type(), unsafe.Pointer(v.UnsafeAddr())).Elem()
	}
	switch v.Kind() {
	case reflect.Bool:
		v.SetBool(true)
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		v.SetInt(1)
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		v.SetUint(1)
	case reflect.Float32, reflect.Float64:
		v.SetFloat(1)
	case reflect.String:
		v.SetString("x")
	case reflect.Pointer:
		v.Set(reflect.New(v.Type().Elem()))
	case reflect.Array:
		return v.Len() > 0 && poke(v.Index(0), name)
	case reflect.Struct:
		for i := range v.NumField() {
			if poke(v.Field(i), name) {
				return true
			}
		}
		return false
	case reflect.Interface:
		switch name {
		case "Gradient", "BorderGradient":
			v.Set(reflect.ValueOf(&LinearGradient{}))
		case "Transition":
			v.Set(reflect.ValueOf(&Transition{}))
		default:
			return false
		}
	default:
		return false
	}
	return true
}
