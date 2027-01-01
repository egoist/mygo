package keepstate

import (
	"encoding/json"
	"math"
	"net/url"
	"reflect"
	"runtime/debug"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/internal/reactive"
	"github.com/egoist/mygo/internal/scene"
	"golang.org/x/net/html"
)

func init() {
	ownModule = "this test's types are an app's" // not the framework's world
	var none []string
	appModulesOverride = &none // only this test package unless a test sets it
}

type inner struct {
	Name  string
	count int
}

type thing struct {
	tab     int
	name    string
	on      bool
	ratio   float64
	big     int64
	rows    []string
	byName  map[string]int
	byID    map[int]inner
	in      inner
	when    time.Time
	took    time.Duration
	next    *inner
	empty   []int
	arr     [2]int
	mu      sync.Mutex
	fn      func()
	ch      chan int
	foreign *scene.Image
	any     any
	nan     float64
}

// A struct of an app's comes back whole, unexported fields and all.
func TestRoundTrip(t *testing.T) {
	when := time.Date(2026, 11, 2, 12, 0, 0, 5, time.UTC)
	a := &thing{
		tab: 3, name: "中文 😀", on: true, ratio: 0.25, big: math.MaxInt64 - 1,
		rows: []string{"a", "b"}, byName: map[string]int{"x": 1}, byID: map[int]inner{7: {"seven", 7}},
		in: inner{"in", 2}, when: when, took: time.Minute, next: &inner{"next", 9}, arr: [2]int{4, 5},
		nan: math.NaN(),
	}
	data, err := Encode(a)
	if err != nil {
		t.Fatal(err)
	}
	var b thing
	if err := Decode(data, &b); err != nil {
		t.Fatal(err)
	}
	if b.tab != 3 || b.name != a.name || !b.on || b.ratio != 0.25 || b.big != a.big {
		t.Errorf("scalars: %d %q %v", b.tab, b.name, b.ratio)
	}
	if !reflect.DeepEqual(b.rows, a.rows) || !reflect.DeepEqual(b.byName, a.byName) || !reflect.DeepEqual(b.byID, a.byID) {
		t.Errorf("collections: %v %v %v", b.rows, b.byName, b.byID)
	}
	if b.in != a.in || !b.when.Equal(when) || b.took != time.Minute || b.next == nil || *b.next != *a.next || b.arr != a.arr {
		t.Errorf("structs: %+v, %v", b.in, b.next)
	}
}

// uintptr is data like the other unsigned integers, including as a map key.
func TestUintptrMapKeys(t *testing.T) {
	type state struct {
		byHandle map[uintptr]string
	}
	a := state{byHandle: map[uintptr]string{7: "seven"}}
	data, err := Encode(&a)
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"byHandle":{"7":"seven"}}`; string(data) != want {
		t.Fatalf("state = %s, want %s", data, want)
	}
	var b state
	if err := Decode(data, &b); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(b.byHandle, a.byHandle) {
		t.Errorf("handles = %v, want %v", b.byHandle, a.byHandle)
	}
}

// What it doesn't keep stays as the program made it.
func TestLeavesTheWorld(t *testing.T) {
	made := func() {}
	ch := make(chan int)
	img := &scene.Image{W: 1}
	a := &thing{tab: 1, foreign: &scene.Image{W: 9}, any: 5}
	data, err := Encode(a)
	if err != nil {
		t.Fatal(err)
	}
	b := thing{fn: made, ch: ch, foreign: img, any: "made", ratio: 2}
	if err := Decode(data, &b); err != nil {
		t.Fatal(err)
	}
	if b.fn == nil || b.ch != ch || b.foreign != img || img.W != 1 || b.any != "made" {
		t.Errorf("the world changed: %v %v", b.foreign, b.any)
	}
	if b.tab != 1 {
		t.Errorf("tab: %d", b.tab)
	}
}

// A change of the code keeps what still fits.
func TestCodeChanged(t *testing.T) {
	type before struct {
		tab   string
		kept  int
		gone  int
		rows  []int
		byKey map[string]int
	}
	type after struct {
		tab   int // another type: stays as made
		kept  int
		added string
		rows  []string // another type of element: its elements stay empty
		byKey map[int]int
	}
	data, err := Encode(&before{tab: "x", kept: 5, gone: 9, rows: []int{1}, byKey: map[string]int{"a": 1}})
	if err != nil {
		t.Fatal(err)
	}
	b := after{tab: 7, added: "made"}
	if err := Decode(data, &b); err != nil {
		t.Fatal(err)
	}
	if b.tab != 7 || b.kept != 5 || b.added != "made" {
		t.Errorf("%+v", b)
	}
}

// A pointer of the framework leads nowhere, whatever it holds: a widget's state
// may hold a handle that reaches all of a window's elements, even when the
// running binary's main module is the framework's own (such as examples/*).
func TestFrameworkPointers(t *testing.T) {
	defer func(o string, a *[]string) { ownModule, appModulesOverride = o, a }(ownModule, appModulesOverride)
	ownModule = "github.com/egoist/mygo"
	mods := []string{"example.com/myapp", "github.com/egoist/mygo"}
	appModulesOverride = &mods
	a := &inner{Name: "x"}
	type holder struct {
		in  *inner
		img *scene.Image
	}
	data, err := Encode(&holder{in: a, img: &scene.Image{W: 1}})
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "{}" {
		t.Errorf("wrote %s", data)
	}
}

func TestReadAppModules(t *testing.T) {
	got := readAppModules()
	if !slices.Contains(got, "github.com/egoist/mygo") {
		t.Fatalf("readAppModules() = %q, want it to contain %q", got, "github.com/egoist/mygo")
	}
}

func TestAppModulesFromBuildInfo(t *testing.T) {
	if got := appModulesFromBuildInfo(nil); len(got) != 0 {
		t.Fatalf("appModulesFromBuildInfo(nil) = %q, want empty", got)
	}

	bi := &debug.BuildInfo{
		Main: debug.Module{Path: "example.com/app/client", Version: "(devel)"},
		Deps: []*debug.Module{
			// Local directory replace (relative path).
			{
				Path:    "example.com/app/server",
				Version: "v0.0.0",
				Replace: &debug.Module{Path: "../server", Version: "(devel)"},
			},
			// Local directory replace (absolute path, dotless module).
			{
				Path:    "shared",
				Version: "v0.0.0",
				Replace: &debug.Module{Path: "/workspace/shared", Version: "(devel)"},
			},
			// go.work workspace module.
			{
				Path:    "example.com/app/worker",
				Version: "(devel)",
			},
			// Duplicate of main module path.
			{
				Path:    "example.com/app/client",
				Version: "(devel)",
			},
			// Downloaded versioned dependency: excluded.
			{
				Path:    "golang.org/x/net",
				Version: "v0.59.0",
				Sum:     "h1:abc",
			},
			// Vendored versioned dependency (no Sum): excluded.
			{
				Path:    "golang.org/x/text",
				Version: "v0.43.0",
			},
			// Versioned module replace (fork): excluded.
			{
				Path:    "example.com/thirdparty",
				Version: "v1.0.0",
				Replace: &debug.Module{Path: "example.com/fork", Version: "v1.0.1", Sum: "h1:def"},
			},
		},
	}

	want := []string{
		"example.com/app/client",
		"example.com/app/server",
		"shared",
		"example.com/app/worker",
	}
	if got := appModulesFromBuildInfo(bi); !slices.Equal(got, want) {
		t.Fatalf("appModulesFromBuildInfo() = %q, want %q", got, want)
	}

	// command-line-arguments main module is omitted, while local deps still count.
	cmdBI := &debug.BuildInfo{
		Main: debug.Module{Path: "command-line-arguments", Version: "(devel)"},
		Deps: []*debug.Module{
			{Path: "example.com/app/server", Version: "(devel)"},
		},
	}
	if got := appModulesFromBuildInfo(cmdBI); !slices.Equal(got, []string{"example.com/app/server"}) {
		t.Fatalf("command-line-arguments appModulesFromBuildInfo() = %q, want [example.com/app/server]", got)
	}
}

func TestInModule(t *testing.T) {
	cases := []struct {
		path, mod string
		want      bool
	}{
		{"myapp", "myapp", true},
		{"myapp/drafts", "myapp", true},
		{"myapp/internal/drafts", "myapp", true},
		{"myapp2/drafts", "myapp", false},
		{"github.com/acme/app/drafts", "github.com/acme/app", true},
		{"github.com/acme/app-extra/drafts", "github.com/acme/app", false},
		{"myapp/drafts", "", false},
		{"", "", false},
	}
	for _, tc := range cases {
		if got := inModule(tc.path, tc.mod); got != tc.want {
			t.Errorf("inModule(%q, %q) = %v, want %v", tc.path, tc.mod, got, tc.want)
		}
	}
}

// Pointers to structs in other packages of the app's own module are followed
// and kept (including slices and maps of them), while pointers to other
// modules' and the standard library's types stay as the program made them.
func TestAppModulePointers(t *testing.T) {
	defer func(a *[]string) { appModulesOverride = a }(appModulesOverride)
	mods := []string{"github.com/egoist/mygo"}
	appModulesOverride = &mods

	type state struct {
		Value   scene.Color
		Ptr     *scene.Color
		List    []*scene.Color
		ByKey   map[string]*scene.Color
		Anon    *struct{ Text string }
		Ext     *html.Attribute
		ExtList []*html.Attribute
		Std     *url.URL
	}

	c1 := scene.Color{R: 10, G: 20, B: 30, A: 255}
	c2 := scene.Color{R: 40, G: 50, B: 60, A: 255}
	c3 := scene.Color{R: 70, G: 80, B: 90, A: 255}
	c4 := scene.Color{R: 100, G: 110, B: 120, A: 255}
	src := &state{
		Value:   c1,
		Ptr:     &c2,
		List:    []*scene.Color{&c1, &c3},
		ByKey:   map[string]*scene.Color{"accent": &c4},
		Anon:    &struct{ Text string }{Text: "hi"},
		Ext:     &html.Attribute{Key: "src", Val: "ignored"},
		ExtList: []*html.Attribute{{Key: "src", Val: "ignored"}},
		Std:     &url.URL{Scheme: "https", Host: "ignored.example"},
	}
	data, err := Encode(src)
	if err != nil {
		t.Fatal(err)
	}

	madeExt := &html.Attribute{Key: "made", Val: "keep"}
	madeExtList := []*html.Attribute{madeExt}
	madeStd := &url.URL{Scheme: "https", Host: "made.example"}
	dst := &state{
		Ext:     madeExt,
		ExtList: madeExtList,
		Std:     madeStd,
	}
	if err := Decode(data, dst); err != nil {
		t.Fatal(err)
	}

	if dst.Value != c1 {
		t.Errorf("Value = %+v, want %+v", dst.Value, c1)
	}
	if dst.Ptr == nil || *dst.Ptr != c2 {
		t.Errorf("Ptr = %+v, want %+v", dst.Ptr, c2)
	}
	if len(dst.List) != 2 || dst.List[0] == nil || *dst.List[0] != c1 || dst.List[1] == nil || *dst.List[1] != c3 {
		t.Errorf("List = %+v, want [%+v %+v]", dst.List, c1, c3)
	}
	if len(dst.ByKey) != 1 || dst.ByKey["accent"] == nil || *dst.ByKey["accent"] != c4 {
		t.Errorf("ByKey = %+v, want accent=%+v", dst.ByKey, c4)
	}
	if dst.Anon == nil || dst.Anon.Text != "hi" {
		t.Errorf("Anon = %+v, want hi", dst.Anon)
	}
	if dst.Ext != madeExt || dst.Ext.Val != "keep" {
		t.Errorf("Ext changed: %+v", dst.Ext)
	}
	if len(dst.ExtList) != 1 || dst.ExtList[0] != madeExt {
		t.Errorf("ExtList changed: %+v", dst.ExtList)
	}
	if dst.Std != madeStd || dst.Std.Host != "made.example" {
		t.Errorf("Std changed: %+v", dst.Std)
	}
}

// Pointers to structs in another local module (e.g. a sibling module via
// go.work or a local directory replace) are followed too, while framework
// pointers and standard-library pointers stay untouched.
func TestLocalModulePointers(t *testing.T) {
	defer func(o string, a *[]string) { ownModule, appModulesOverride = o, a }(ownModule, appModulesOverride)
	ownModule = "github.com/egoist/mygo"
	mods := []string{"example.com/app/client", "golang.org/x/net", "github.com/egoist/mygo"}
	appModulesOverride = &mods

	type state struct {
		Value   html.Attribute
		Ptr     *html.Attribute
		List    []*html.Attribute
		ByKey   map[string]*html.Attribute
		FW      *scene.Image
		Std     *url.URL
	}

	a1 := html.Attribute{Key: "id", Val: "one"}
	a2 := html.Attribute{Key: "class", Val: "two"}
	a3 := html.Attribute{Key: "href", Val: "three"}
	a4 := html.Attribute{Key: "rel", Val: "four"}
	src := &state{
		Value: a1,
		Ptr:   &a2,
		List:  []*html.Attribute{&a1, &a3},
		ByKey: map[string]*html.Attribute{"link": &a4},
		FW:    &scene.Image{W: 9},
		Std:   &url.URL{Scheme: "https", Host: "ignored.example"},
	}
	data, err := Encode(src)
	if err != nil {
		t.Fatal(err)
	}

	madeFW := &scene.Image{W: 1}
	madeStd := &url.URL{Scheme: "https", Host: "made.example"}
	dst := &state{
		FW:  madeFW,
		Std: madeStd,
	}
	if err := Decode(data, dst); err != nil {
		t.Fatal(err)
	}

	if dst.Value != a1 {
		t.Errorf("Value = %+v, want %+v", dst.Value, a1)
	}
	if dst.Ptr == nil || *dst.Ptr != a2 {
		t.Errorf("Ptr = %+v, want %+v", dst.Ptr, a2)
	}
	if len(dst.List) != 2 || dst.List[0] == nil || *dst.List[0] != a1 || dst.List[1] == nil || *dst.List[1] != a3 {
		t.Errorf("List = %+v, want [%+v %+v]", dst.List, a1, a3)
	}
	if len(dst.ByKey) != 1 || dst.ByKey["link"] == nil || *dst.ByKey["link"] != a4 {
		t.Errorf("ByKey = %+v, want link=%+v", dst.ByKey, a4)
	}
	if dst.FW != madeFW || dst.FW.W != 1 {
		t.Errorf("FW changed: %+v", dst.FW)
	}
	if dst.Std != madeStd || dst.Std.Host != "made.example" {
		t.Errorf("Std changed: %+v", dst.Std)
	}
}

// A cycle ends.
func TestCycle(t *testing.T) {
	type node struct {
		next *node
		n    int
	}
	a := &node{n: 1}
	a.next = a
	data, err := Encode(a)
	if err != nil {
		t.Fatal(err)
	}
	var b node
	if err := Decode(data, &b); err != nil {
		t.Fatal(err)
	}
	if b.n != 1 {
		t.Errorf("n: %d", b.n)
	}
}

// Numbers that overflow what they go into stay out.
func TestOverflow(t *testing.T) {
	type big struct{ n int64 }
	type small struct{ n int8 }
	data, err := Encode(&big{n: 1000})
	if err != nil {
		t.Fatal(err)
	}
	b := small{n: 1}
	if err := Decode(data, &b); err != nil {
		t.Fatal(err)
	}
	if b.n != 1 {
		t.Errorf("n: %d", b.n)
	}
}

// Encoding a plain scalar, as a widget's local state is.
func TestScalar(t *testing.T) {
	n := 42
	data, err := Encode(&n)
	if err != nil {
		t.Fatal(err)
	}
	var m int
	if err := Decode(data, &m); err != nil || m != 42 {
		t.Errorf("%d, %v", m, err)
	}
}

// What holds many ways to the same values stays quick and small.
func TestSharedPointers(t *testing.T) {
	type node struct {
		prev, next *node
		n          int
	}
	var first, last *node
	for i := range 200 {
		x := &node{n: i, prev: last}
		if last != nil {
			last.next = x
		} else {
			first = x
		}
		last = x
	}
	data, err := Encode(first)
	if err != nil {
		t.Fatal(err)
	}
	if len(data) > 200*64 {
		t.Errorf("%d bytes for 200 nodes", len(data))
	}
	var back node
	if err := Decode(data, &back); err != nil {
		t.Fatal(err)
	}
	n := 0
	for x := &back; x != nil; x = x.next {
		if x.n != n {
			t.Fatalf("node %d says %d", n, x.n)
		}
		n++
	}
	if n != 200 {
		t.Errorf("%d of 200 nodes", n)
	}
}

// A time inside a map's struct, whose values can't be addressed.
func TestTimeInMap(t *testing.T) {
	type todo struct{ created time.Time }
	type state struct {
		exported map[string]todo
		ptr      map[string]*todo
	}
	when := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	a := state{exported: map[string]todo{"a": {when}}, ptr: map[string]*todo{"b": {when}}}
	data, err := Encode(&a)
	if err != nil {
		t.Fatal(err)
	}
	var b state
	if err := Decode(data, &b); err != nil {
		t.Fatal(err)
	}
	if !b.exported["a"].created.Equal(when) || b.ptr["b"] == nil || !b.ptr["b"].created.Equal(when) {
		t.Errorf("%v %v", b.exported, b.ptr)
	}
}

// A collection of what can't come back whole stays as the program made it, rather
// than coming back with holes.
func TestCollectionsStayWhole(t *testing.T) {
	type row struct {
		name string
		fn   func() int
	}
	type state struct {
		rows    []row
		byName  map[string]row
		any     []any
		foreign []*scene.Image
		kept    []string
	}
	img := &scene.Image{W: 3}
	fn := func() int { return 7 }
	a := state{rows: []row{{"a", fn}, {"b", fn}}, kept: []string{"x"}}
	data, err := Encode(&a)
	if err != nil {
		t.Fatal(err)
	}
	b := state{
		rows: []row{{"made", fn}}, byName: map[string]row{"m": {"made", fn}},
		any: []any{1}, foreign: []*scene.Image{img},
	}
	if err := Decode(data, &b); err != nil {
		t.Fatal(err)
	}
	if len(b.rows) != 1 || b.rows[0].name != "made" || b.rows[0].fn() != 7 || b.byName["m"].fn == nil {
		t.Errorf("rows: %+v", b.rows)
	}
	if len(b.any) != 1 || b.foreign[0] != img {
		t.Errorf("any %v, foreign %v", b.any, b.foreign)
	}
	if len(b.kept) != 1 || b.kept[0] != "x" {
		t.Errorf("kept: %v", b.kept)
	}
}

// Nil is a value: what the app emptied stays empty, whatever it starts with.
func TestNilComesBack(t *testing.T) {
	type state struct {
		items []string
		names map[string]int
		next  *int
	}
	data, err := Encode(&state{})
	if err != nil {
		t.Fatal(err)
	}
	one := 1
	b := state{items: []string{"seed"}, names: map[string]int{"seed": 1}, next: &one}
	if err := Decode(data, &b); err != nil {
		t.Fatal(err)
	}
	if b.items != nil || b.names != nil || b.next != nil {
		t.Errorf("%+v", b)
	}
}

// Too much to write every second is an error, not a stall.
func TestTooLarge(t *testing.T) {
	big := make([]int, maxNodes+10)
	if _, err := Encode(&big); err == nil {
		t.Error("no error")
	}
}

// A state of signals, as views keep theirs, is kept as the values they
// hold, read back into the signals the program made; a nil signal stays
// nil.
func TestSignals(t *testing.T) {
	defer func(m string) { ownModule = m }(ownModule)
	ownModule = "github.com/egoist/mygo"
	type state struct {
		tab   *reactive.Signal[int]
		rows  *reactive.Signal[[]string]
		in    *reactive.Signal[inner]
		none  *reactive.Signal[bool]
		same  *reactive.Signal[int]
		count int
	}
	tab := reactive.NewSignal(3)
	src := &state{tab: tab, rows: reactive.NewSignalFunc([]string{"a", "b"}, func(a, b []string) bool { return false }),
		in: reactive.NewSignal(inner{Name: "x", count: 2}), same: tab, count: 7}
	data, err := Encode(src)
	if err != nil {
		t.Fatal(err)
	}
	dst := &state{tab: reactive.NewSignal(0), rows: reactive.NewSignalFunc[[]string](nil, func(a, b []string) bool { return false }),
		in: reactive.NewSignal(inner{}), same: reactive.NewSignal(0)}
	if err := Decode(data, dst); err != nil {
		t.Fatal(err)
	}
	if dst.tab.Peek() != 3 || !reflect.DeepEqual(dst.rows.Peek(), []string{"a", "b"}) || dst.in.Peek() != (inner{Name: "x", count: 2}) ||
		dst.none != nil || dst.count != 7 {
		t.Errorf("read back %s as tab %v, rows %v, in %+v, none %v, count %v", data, dst.tab.Peek(), dst.rows.Peek(), dst.in.Peek(), dst.none, dst.count)
	}
}

func TestSignalsInCollections(t *testing.T) {
	defer func(m string) { ownModule = m }(ownModule)
	ownModule = "github.com/egoist/mygo"

	type valRow struct {
		name reactive.Signal[string]
		done reactive.Signal[bool]
	}
	type ptrRow = struct {
		name *reactive.Signal[string]
		done *reactive.Signal[bool]
	}
	type state struct {
		open    *reactive.Signal[int]
		byID    map[string]*reactive.Signal[int]
		lines   []*reactive.Signal[int]
		arr     [2]*reactive.Signal[int]
		slices  []*reactive.Signal[[]string]
		bySlice map[string]*reactive.Signal[[]string]
		ptrs    []*reactive.Signal[*int]
		rows    []*ptrRow
		valRows []valRow
		nested  *reactive.Signal[[]*ptrRow]
		cleared *reactive.Signal[[]string]
		kept    *reactive.Signal[int]
		lazy    *reactive.Signal[int]
		shared  []*reactive.Signal[int]
		nans    []*reactive.Signal[float64]
		nanFld  *reactive.Signal[float64]
		nilSl   []*reactive.Signal[int]
		emptySl []*reactive.Signal[int]
		nilMap  map[string]*reactive.Signal[int]
		emptyMp map[string]*reactive.Signal[int]
	}

	five := 5
	dup := reactive.NewSignal(7)
	src := &state{
		open: reactive.NewSignal(3),
		byID: map[string]*reactive.Signal[int]{
			"a": reactive.NewSignal(1),
			"b": nil,
		},
		lines: []*reactive.Signal[int]{reactive.NewSignal(10), nil, reactive.NewSignal(20)},
		arr:   [2]*reactive.Signal[int]{reactive.NewSignal(11), reactive.NewSignal(22)},
		slices: []*reactive.Signal[[]string]{
			reactive.NewSignalFunc([]string{"a", "b"}, nil),
			reactive.NewSignalFunc([]string{}, nil),
			reactive.NewSignalFunc[[]string](nil, nil),
			nil,
		},
		bySlice: map[string]*reactive.Signal[[]string]{
			"some":   reactive.NewSignalFunc([]string{"x"}, nil),
			"empty":  reactive.NewSignalFunc([]string{}, nil),
			"nilval": reactive.NewSignalFunc[[]string](nil, nil),
			"nilsig": nil,
		},
		ptrs: []*reactive.Signal[*int]{
			reactive.NewSignal(&five),
			reactive.NewSignal[*int](nil),
			nil,
		},
		rows: []*ptrRow{
			{name: reactive.NewSignal("first"), done: reactive.NewSignal(true)},
		},
		nested: reactive.NewSignalFunc([]*ptrRow{
			{name: reactive.NewSignal("nested"), done: reactive.NewSignal(false)},
		}, nil),
		cleared: reactive.NewSignalFunc[[]string](nil, nil),
		kept:    nil,
		lazy:    reactive.NewSignal(9),
		shared:  []*reactive.Signal[int]{dup, dup},
		nans:    []*reactive.Signal[float64]{reactive.NewSignal(1.5), reactive.NewSignal(math.NaN()), reactive.NewSignal(2.5)},
		nanFld:  reactive.NewSignal(math.NaN()),
		nilSl:   nil,
		emptySl: []*reactive.Signal[int]{},
		nilMap:  nil,
		emptyMp: map[string]*reactive.Signal[int]{},
	}
	src.valRows = make([]valRow, 1)
	src.valRows[0].name.Set("val-row")
	src.valRows[0].done.Set(true)

	data, err := Encode(src)
	if err != nil {
		t.Fatal(err)
	}

	preArr0 := reactive.NewSignal(0)
	dst := &state{
		open:    reactive.NewSignal(0),
		byID:    map[string]*reactive.Signal[int]{"seed": reactive.NewSignal(99)},
		lines:   []*reactive.Signal[int]{reactive.NewSignal(99)},
		arr:     [2]*reactive.Signal[int]{preArr0, nil},
		cleared: reactive.NewSignalFunc([]string{"seed"}, nil),
		kept:    reactive.NewSignal(42),
		nanFld:  reactive.NewSignal(3.5),
		nilSl:   []*reactive.Signal[int]{reactive.NewSignal(1)},
		nilMap:  map[string]*reactive.Signal[int]{"seed": reactive.NewSignal(1)},
	}
	if err := Decode(data, dst); err != nil {
		t.Fatal(err)
	}

	if dst.open.Peek() != 3 {
		t.Errorf("open = %d, want 3", dst.open.Peek())
	}
	if len(dst.byID) != 2 || dst.byID["a"] == nil || dst.byID["a"].Peek() != 1 {
		t.Fatalf("byID = %+v, want {a:1, b:nil}", dst.byID)
	}
	if sig, ok := dst.byID["b"]; !ok || sig != nil {
		t.Errorf("byID[b] = (%v, %v), want (nil, true)", sig, ok)
	}
	if len(dst.lines) != 3 || dst.lines[0] == nil || dst.lines[0].Peek() != 10 || dst.lines[1] != nil || dst.lines[2] == nil || dst.lines[2].Peek() != 20 {
		t.Fatalf("lines = %+v, want [10, nil, 20]", dst.lines)
	}
	if dst.arr[0] != preArr0 || dst.arr[0].Peek() != 11 || dst.arr[1] == nil || dst.arr[1].Peek() != 22 {
		t.Errorf("arr = %+v, want [preArr0(11), new(22)]", dst.arr)
	}

	// Nil signal vs non-nil signal holding nil/empty slice.
	if len(dst.slices) != 4 {
		t.Fatalf("len(slices) = %d, want 4", len(dst.slices))
	}
	if dst.slices[0] == nil || !reflect.DeepEqual(dst.slices[0].Peek(), []string{"a", "b"}) {
		t.Errorf("slices[0] = %v, want [a b]", dst.slices[0])
	}
	if dst.slices[1] == nil || dst.slices[1].Peek() == nil || len(dst.slices[1].Peek()) != 0 {
		t.Errorf("slices[1] = %v, want non-nil signal holding empty non-nil slice", dst.slices[1])
	}
	if dst.slices[2] == nil || dst.slices[2].Peek() != nil {
		t.Errorf("slices[2] = %v, want non-nil signal holding nil slice", dst.slices[2])
	}
	if dst.slices[3] != nil {
		t.Errorf("slices[3] = %v, want nil signal", dst.slices[3])
	}

	if len(dst.bySlice) != 4 {
		t.Fatalf("len(bySlice) = %d, want 4", len(dst.bySlice))
	}
	if dst.bySlice["some"] == nil || !reflect.DeepEqual(dst.bySlice["some"].Peek(), []string{"x"}) {
		t.Errorf("bySlice[some] = %v", dst.bySlice["some"])
	}
	if dst.bySlice["empty"] == nil || dst.bySlice["empty"].Peek() == nil || len(dst.bySlice["empty"].Peek()) != 0 {
		t.Errorf("bySlice[empty] = %v", dst.bySlice["empty"])
	}
	if dst.bySlice["nilval"] == nil || dst.bySlice["nilval"].Peek() != nil {
		t.Errorf("bySlice[nilval] = %v, want non-nil signal holding nil", dst.bySlice["nilval"])
	}
	if sig, ok := dst.bySlice["nilsig"]; !ok || sig != nil {
		t.Errorf("bySlice[nilsig] = (%v, %v), want (nil, true)", sig, ok)
	}

	if len(dst.ptrs) != 3 || dst.ptrs[0] == nil || dst.ptrs[0].Peek() == nil || *dst.ptrs[0].Peek() != 5 ||
		dst.ptrs[1] == nil || dst.ptrs[1].Peek() != nil || dst.ptrs[2] != nil {
		t.Errorf("ptrs = %+v", dst.ptrs)
	}

	if len(dst.rows) != 1 || dst.rows[0] == nil || dst.rows[0].name == nil || dst.rows[0].name.Peek() != "first" ||
		dst.rows[0].done == nil || !dst.rows[0].done.Peek() {
		t.Errorf("rows = %+v", dst.rows)
	}
	if len(dst.valRows) != 1 || dst.valRows[0].name.Peek() != "val-row" || !dst.valRows[0].done.Peek() {
		t.Errorf("valRows = %+v", dst.valRows)
	}
	if dst.nested == nil || len(dst.nested.Peek()) != 1 || dst.nested.Peek()[0].name.Peek() != "nested" || dst.nested.Peek()[0].done.Peek() {
		t.Errorf("nested = %+v", dst.nested)
	}

	if dst.cleared == nil || dst.cleared.Peek() != nil {
		t.Errorf("cleared = %v, want non-nil signal holding nil", dst.cleared)
	}
	if dst.kept == nil || dst.kept.Peek() != 42 {
		t.Errorf("kept = %v, want untouched 42", dst.kept)
	}
	if dst.lazy == nil || dst.lazy.Peek() != 9 {
		t.Errorf("lazy = %v, want allocated 9", dst.lazy)
	}
	if len(dst.shared) != 2 || dst.shared[0] == nil || dst.shared[0].Peek() != 7 || dst.shared[1] != nil {
		t.Errorf("shared = %+v, want [7, nil]", dst.shared)
	}
	if len(dst.nans) != 3 || dst.nans[0] == nil || dst.nans[0].Peek() != 1.5 ||
		dst.nans[1] == nil || dst.nans[1].Peek() != 0 || dst.nans[2] == nil || dst.nans[2].Peek() != 2.5 {
		t.Errorf("nans = %+v", dst.nans)
	}
	if dst.nanFld == nil || dst.nanFld.Peek() != 3.5 {
		t.Errorf("nanFld = %v, want untouched 3.5", dst.nanFld)
	}
	if dst.nilSl != nil || dst.emptySl == nil || len(dst.emptySl) != 0 {
		t.Errorf("nilSl=%v emptySl=%v", dst.nilSl, dst.emptySl)
	}
	if dst.nilMap != nil || dst.emptyMp == nil || len(dst.emptyMp) != 0 {
		t.Errorf("nilMap=%v emptyMp=%v", dst.nilMap, dst.emptyMp)
	}

	// Restored signals of comparable T compare with == (like ui.NewSignal);
	// non-comparable T wake on every Set without panicking (like ui.NewSignalFunc(v, nil)).
	root := reactive.NewRoot()
	defer root.Dispose()
	cmpRuns, sliceRuns := 0, 0
	root.Run(func() {
		reactive.NewEffect(func() {
			_ = dst.byID["a"].Get()
			cmpRuns++
		})
		reactive.NewEffect(func() {
			_ = dst.slices[0].Get()
			sliceRuns++
		})
	})
	dst.byID["a"].Set(1) // equal: must not wake
	if cmpRuns != 1 {
		t.Errorf("comparable restored signal woke on equal Set: runs = %d, want 1", cmpRuns)
	}
	dst.byID["a"].Set(2) // different: must wake
	if cmpRuns != 2 {
		t.Errorf("comparable restored signal did not wake on new Set: runs = %d, want 2", cmpRuns)
	}
	dst.slices[0].Set([]string{"a", "b"}) // non-comparable: wakes without panicking
	if sliceRuns != 2 {
		t.Errorf("non-comparable restored signal did not wake on Set: runs = %d, want 2", sliceRuns)
	}
}

func TestSignalsUnkeepableStayUntouched(t *testing.T) {
	defer func(m string) { ownModule = m }(ownModule)
	ownModule = "github.com/egoist/mygo"

	type badRow struct {
		good *reactive.Signal[int]
		bad  *reactive.Signal[func()]
	}
	type recBad struct {
		next *reactive.Signal[*recBad]
		fn   func()
	}
	type state struct {
		badSlice []*reactive.Signal[func()]
		badMap   map[string]*reactive.Signal[*scene.Image]
		badRows  []badRow
		badRec   []recBad
		badField *reactive.Signal[*scene.Image]
		badNil   *reactive.Signal[*scene.Image]
	}
	img := &scene.Image{W: 3}
	fn := func() {}
	src := &state{
		badSlice: []*reactive.Signal[func()]{reactive.NewSignalFunc(fn, nil)},
		badMap:   map[string]*reactive.Signal[*scene.Image]{"k": reactive.NewSignal(img)},
		badRows:  []badRow{{good: reactive.NewSignal(1), bad: reactive.NewSignalFunc(fn, nil)}},
		badRec:   []recBad{{fn: fn}},
		badField: reactive.NewSignal(img),
	}
	data, err := Encode(src)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "{}" {
		t.Fatalf("unkeepable signals encoded as %s, want {}", data)
	}

	madeImg := &scene.Image{W: 9}
	madeSlice := []*reactive.Signal[func()]{reactive.NewSignalFunc(fn, nil)}
	madeMap := map[string]*reactive.Signal[*scene.Image]{"m": reactive.NewSignal(madeImg)}
	madeRows := []badRow{{good: reactive.NewSignal(5), bad: reactive.NewSignalFunc(fn, nil)}}
	madeRec := []recBad{{fn: fn}}
	dst := &state{
		badSlice: madeSlice,
		badMap:   madeMap,
		badRows:  madeRows,
		badRec:   madeRec,
		badField: reactive.NewSignal(madeImg),
	}
	if err := Decode(data, dst); err != nil {
		t.Fatal(err)
	}
	if len(dst.badSlice) != 1 || dst.badSlice[0] != madeSlice[0] {
		t.Errorf("badSlice changed")
	}
	if len(dst.badMap) != 1 || dst.badMap["m"] != madeMap["m"] || dst.badMap["m"].Peek() != madeImg {
		t.Errorf("badMap changed")
	}
	if len(dst.badRows) != 1 || dst.badRows[0].good.Peek() != 5 {
		t.Errorf("badRows changed")
	}
	if len(dst.badRec) != 1 || dst.badRec[0].fn == nil {
		t.Errorf("badRec changed")
	}
	if dst.badField.Peek() != madeImg || dst.badNil != nil {
		t.Errorf("badField/badNil changed")
	}
}

func TestTopLevelAndValueSignal(t *testing.T) {
	defer func(m string) { ownModule = m }(ownModule)
	ownModule = "github.com/egoist/mygo"

	// Top-level *reactive.Signal passed directly to Encode/Decode.
	srcSig := reactive.NewSignal(42)
	srcSig.Set(99) // bumps internal version, which must not leak into JSON
	data, err := Encode(srcSig)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "99" {
		t.Fatalf("top-level signal encoded as %s, want 99", data)
	}
	dstSig := reactive.NewSignal(0)
	if err := Decode(data, dstSig); err != nil {
		t.Fatal(err)
	}
	if dstSig.Peek() != 99 {
		t.Errorf("dstSig = %d, want 99", dstSig.Peek())
	}

	// Value reactive.Signal field in a struct.
	type state struct {
		tab reactive.Signal[int]
	}
	var s state
	s.tab.Set(7)
	data, err = Encode(&s)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != `{"tab":7}` {
		t.Fatalf("value signal encoded as %s, want {\"tab\":7}", data)
	}
	var back state
	if err := Decode(data, &back); err != nil {
		t.Fatal(err)
	}
	if back.tab.Peek() != 7 {
		t.Errorf("back.tab = %d, want 7", back.tab.Peek())
	}
}

type mutualUnkeepableA struct {
	b  *mutualUnkeepableB
	fn func() int
}

type mutualUnkeepableB struct {
	a *mutualUnkeepableA
}

func TestRecursiveUnkeepableCollectionStaysWhole(t *testing.T) {
	t.Run("self-recursive", func(t *testing.T) {
		type node struct {
			next *node
			fn   func() int
		}
		type state struct {
			head *node
			rows []node
			ptrs []*node
		}
		fn := func() int { return 7 }
		src := &state{
			rows: []node{{fn: fn}},
			ptrs: []*node{{fn: fn}},
		}
		data, err := Encode(src)
		if err != nil {
			t.Fatal(err)
		}
		dst := &state{
			head: &node{fn: fn},
			rows: []node{{fn: fn}},
			ptrs: []*node{{fn: fn}},
		}
		if err := Decode(data, dst); err != nil {
			t.Fatal(err)
		}
		if len(dst.ptrs) != 1 || dst.ptrs[0] == nil || dst.ptrs[0].fn == nil || dst.ptrs[0].fn() != 7 {
			t.Fatalf("ptrs corrupted by recursive unkeepable memo: %+v", dst.ptrs)
		}
	})

	t.Run("mutually-recursive", func(t *testing.T) {
		// Mutual recursion: mutualUnkeepableA -> *mutualUnkeepableB -> *mutualUnkeepableA
		// with an unkeepable func in mutualUnkeepableA. Evaluating head/as first must not
		// poison the keepable cache for mutualUnkeepableB.
		type mutualState struct {
			head *mutualUnkeepableA
			as   []mutualUnkeepableA
			bs   []mutualUnkeepableB
		}
		fn := func() int { return 7 }
		mSrc := &mutualState{
			as: []mutualUnkeepableA{{fn: fn}},
			bs: []mutualUnkeepableB{{a: &mutualUnkeepableA{fn: fn}}},
		}
		mData, err := Encode(mSrc)
		if err != nil {
			t.Fatal(err)
		}
		if string(mData) != `{"head":null}` {
			t.Fatalf("mutually recursive unkeepable slice encoded: %s", mData)
		}
		mDst := &mutualState{
			head: &mutualUnkeepableA{fn: fn},
			as:   []mutualUnkeepableA{{fn: fn}},
			bs:   []mutualUnkeepableB{{a: &mutualUnkeepableA{fn: fn}}, {a: &mutualUnkeepableA{fn: fn}}},
		}
		if err := Decode(mData, mDst); err != nil {
			t.Fatal(err)
		}
		if len(mDst.bs) != 2 || mDst.bs[0].a == nil || mDst.bs[0].a.fn == nil || mDst.bs[0].a.fn() != 7 {
			t.Fatalf("mutually recursive unkeepable slice overwritten: %+v", mDst.bs)
		}
		// Also verify Decode refuses an externally-encoded bs when head poisoned mutualUnkeepableB.
		if err := Decode([]byte(`{"head":null,"bs":[{"a":{}}]}`), mDst); err != nil {
			t.Fatal(err)
		}
		if len(mDst.bs) != 2 || mDst.bs[0].a == nil || mDst.bs[0].a.fn == nil || mDst.bs[0].a.fn() != 7 {
			t.Fatalf("mutually recursive unkeepable slice overwritten on decode: %+v", mDst.bs)
		}
	})

	t.Run("keepable-recursive", func(t *testing.T) {
		type node struct {
			next *node
			n    int
		}
		type state struct {
			rows []node
			ptrs []*node
		}
		src := &state{
			rows: []node{{n: 1, next: &node{n: 2}}},
			ptrs: []*node{{n: 3}},
		}
		data, err := Encode(src)
		if err != nil {
			t.Fatal(err)
		}
		var dst state
		if err := Decode(data, &dst); err != nil {
			t.Fatal(err)
		}
		if len(dst.rows) != 1 || dst.rows[0].n != 1 || dst.rows[0].next == nil || dst.rows[0].next.n != 2 {
			t.Fatalf("keepable recursive rows not restored: %+v", dst.rows)
		}
		if len(dst.ptrs) != 1 || dst.ptrs[0] == nil || dst.ptrs[0].n != 3 {
			t.Fatalf("keepable recursive ptrs not restored: %+v", dst.ptrs)
		}
	})
}

type jsonCodec struct {
	val  string
	keep string // configuration not serialized, must survive restore
}

func (c *jsonCodec) MarshalJSON() ([]byte, error) {
	return json.Marshal(struct {
		Val string `json:"val"`
	}{Val: c.val})
}

func (c *jsonCodec) UnmarshalJSON(b []byte) error {
	var raw struct {
		Val string `json:"val"`
	}
	if err := json.Unmarshal(b, &raw); err != nil {
		return err
	}
	c.val = raw.Val
	return nil
}

type marshalOnlyCodec struct {
	val string
}

func (c *marshalOnlyCodec) MarshalJSON() ([]byte, error) {
	return json.Marshal(c.val)
}

// Non-nil pointers (and values) of MyGo's own types that implement both
// json.Marshaler and json.Unmarshaler (as ui.Router does) round-trip through
// them, keeping unserialized configuration.
func TestFrameworkJSON(t *testing.T) {
	defer func(m string) { ownModule = m }(ownModule)
	ownModule = "github.com/egoist/mygo"

	type state struct {
		nav   *jsonCodec
		Pub   *jsonCodec
		val   jsonCodec
		none  *jsonCodec
		same  *jsonCodec
		only  *marshalOnlyCodec
		list  []*jsonCodec
		byKey map[string]*jsonCodec
		sig   *reactive.Signal[jsonCodec]
	}

	nav := &jsonCodec{val: "/notes/42", keep: "src-config"}
	src := &state{
		nav:   nav,
		Pub:   &jsonCodec{val: "/settings"},
		val:   jsonCodec{val: "/inline", keep: "src-inline"},
		same:  nav,
		only:  &marshalOnlyCodec{val: "skip"},
		list:  []*jsonCodec{{val: "/list"}},
		byKey: map[string]*jsonCodec{"k": {val: "/map"}},
		sig:   reactive.NewSignal(jsonCodec{val: "/sig", keep: "src-sig"}),
	}
	data, err := Encode(src)
	if err != nil {
		t.Fatal(err)
	}

	dstList := []*jsonCodec{{val: "made"}}
	dstMap := map[string]*jsonCodec{"m": {val: "made"}}
	dst := &state{
		nav:   &jsonCodec{val: "/", keep: "dst-config"},
		Pub:   &jsonCodec{val: "/"},
		val:   jsonCodec{val: "/", keep: "dst-inline"},
		same:  &jsonCodec{val: "/same-made", keep: "same-cfg"},
		only:  &marshalOnlyCodec{val: "made"},
		list:  dstList,
		byKey: dstMap,
		sig:   reactive.NewSignal(jsonCodec{val: "/", keep: "dst-sig"}),
	}
	if err := Decode(data, dst); err != nil {
		t.Fatal(err)
	}
	if dst.nav.val != "/notes/42" || dst.nav.keep != "dst-config" {
		t.Errorf("nav = %+v", dst.nav)
	}
	if dst.Pub.val != "/settings" {
		t.Errorf("Pub = %+v", dst.Pub)
	}
	if dst.val.val != "/inline" || dst.val.keep != "dst-inline" {
		t.Errorf("val = %+v", dst.val)
	}
	if dst.none != nil {
		t.Errorf("none = %+v, want nil", dst.none)
	}
	if dst.same.val != "/same-made" {
		t.Errorf("same = %+v, want untouched", dst.same)
	}
	if dst.only.val != "made" {
		t.Errorf("only = %+v, want untouched", dst.only)
	}
	if len(dst.list) != 1 || dst.list[0] != dstList[0] || dst.list[0].val != "made" {
		t.Errorf("list = %+v, want untouched", dst.list)
	}
	if len(dst.byKey) != 1 || dst.byKey["m"] != dstMap["m"] || dst.byKey["m"].val != "made" {
		t.Errorf("byKey = %+v, want untouched", dst.byKey)
	}
	if got := dst.sig.Peek(); got.val != "/sig" || got.keep != "dst-sig" {
		t.Errorf("sig = %+v", got)
	}

	// Top-level pointer to a framework JSON type.
	topData, err := Encode(nav)
	if err != nil {
		t.Fatal(err)
	}
	topDst := &jsonCodec{val: "/", keep: "top-cfg"}
	if err := Decode(topData, topDst); err != nil {
		t.Fatal(err)
	}
	if topDst.val != "/notes/42" || topDst.keep != "top-cfg" {
		t.Errorf("top = %+v", topDst)
	}

	// Code change / null JSON leaves the destination untouched.
	bad := &state{nav: &jsonCodec{val: "/keep", keep: "cfg"}, Pub: &jsonCodec{val: "/keep2"}}
	if err := Decode([]byte(`{"nav":42,"Pub":null}`), bad); err != nil {
		t.Fatal(err)
	}
	if bad.nav.val != "/keep" || bad.nav.keep != "cfg" || bad.Pub.val != "/keep2" {
		t.Errorf("bad decode mutated state: nav=%+v Pub=%+v", bad.nav, bad.Pub)
	}
}

// An app's own types that happen to implement json.Marshaler/Unmarshaler are
// still walked field by field so unexported state is kept.
func TestAppJSONStillWalksFields(t *testing.T) {
	type state struct {
		ptr *jsonCodec
		val jsonCodec
	}
	src := &state{
		ptr: &jsonCodec{val: "a", keep: "secret-ptr"},
		val: jsonCodec{val: "b", keep: "secret-val"},
	}
	data, err := Encode(src)
	if err != nil {
		t.Fatal(err)
	}
	var dst state
	if err := Decode(data, &dst); err != nil {
		t.Fatal(err)
	}
	if dst.ptr == nil || dst.ptr.val != "a" || dst.ptr.keep != "secret-ptr" {
		t.Errorf("ptr = %+v", dst.ptr)
	}
	if dst.val.val != "b" || dst.val.keep != "secret-val" {
		t.Errorf("val = %+v", dst.val)
	}
}
