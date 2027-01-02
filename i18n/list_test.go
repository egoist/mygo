package i18n

import (
	"compress/gzip"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
)

func TestFormatList(t *testing.T) {
	for _, c := range []struct {
		locale string
		items  []string
		o      ListOptions
		want   string
	}{
		{"en", nil, ListOptions{}, ""},
		{"en", []string{"one"}, ListOptions{}, "one"},
		{"en", []string{"one", "two"}, ListOptions{}, "one and two"},
		{"en", []string{"one", "two", "three"}, ListOptions{}, "one, two, and three"},
		{"en-GB", []string{"one", "two", "three"}, ListOptions{}, "one, two and three"},
		{"en", []string{"one", "two", "three"}, ListOptions{Type: ListOr}, "one, two, or three"},
		{"en", []string{"one", "two", "three"}, ListOptions{Style: ListShort}, "one, two, & three"},
		{"en", []string{"one", "two", "three"}, ListOptions{Style: ListNarrow}, "one, two, three"},
		{"en", []string{"5 feet", "3 inches"}, ListOptions{Type: ListUnit}, "5 feet, 3 inches"},
		{"en", []string{"5′", "3″"}, ListOptions{Type: ListUnit, Style: ListNarrow}, "5′ 3″"},
		{"zh", []string{"甲", "乙", "丙"}, ListOptions{}, "甲、乙和丙"},
		{"ja", []string{"甲", "乙", "丙"}, ListOptions{}, "甲、乙、丙"},
		{"de", []string{"A", "B", "C", "D", "E"}, ListOptions{}, "A, B, C, D und E"},
		{"en", []string{"", ""}, ListOptions{}, " and "},
		{"en", []string{"{0}", "{1}", " a\x00b "}, ListOptions{}, "{0}, {1}, and  a\x00b "},
		{"en_US.UTF-8", []string{"A", "B", "C"}, ListOptions{}, "A, B, and C"},
		{"unknown", []string{"A", "B", "C"}, ListOptions{}, "A, B, and C"},
		{"en-XA", []string{"A", "B", "C"}, ListOptions{}, "A, B, and C"},
		{"ht", []string{"A", "B", "C"}, ListOptions{}, "A, B et C"},
		{"ht", []string{"A", "B", "C"}, ListOptions{Type: ListOr}, "A, B ou C"},
		{"ht", []string{"A", "B", "C"}, ListOptions{Type: ListUnit, Style: ListNarrow}, "A B C"},
		{"el-polyton", []string{"A", "B", "C"}, ListOptions{}, "A, B και C"},
	} {
		before := slices.Clone(c.items)
		if got := FormatList(c.locale, c.items, c.o); got != c.want {
			t.Errorf("%s %q %+v: got %q, want %q", c.locale, c.items, c.o, got, c.want)
		}
		if !slices.Equal(c.items, before) {
			t.Error("formatting changed the input")
		}
	}
}

func TestListInvalidOptions(t *testing.T) {
	for _, o := range []ListOptions{{Type: ListType(255)}, {Style: ListStyle(255)}} {
		for _, format := range []func(){
			func() { FormatList("en", nil, o) },
			func() { FormatListParts("en", nil, o) },
		} {
			func() {
				defer func() {
					if recover() == nil {
						t.Errorf("options %+v did not panic", o)
					}
				}()
				format()
			}()
		}
	}
}

func TestFormatListParts(t *testing.T) {
	for _, c := range []struct {
		locale string
		items  []string
		want   []ListPart
	}{
		{"en", nil, nil},
		{"en", []string{""}, []ListPart{{"", 0}}},
		{"en", []string{" and ", "", " and "}, []ListPart{{" and ", 0}, {", ", -1}, {"", 1}, {", and ", -1}, {" and ", 2}}},
		{"en-GB", []string{"A", "B", "C"}, []ListPart{{"A", 0}, {", ", -1}, {"B", 1}, {" and ", -1}, {"C", 2}}},
		{"es", []string{"padre", "hijo"}, []ListPart{{"padre", 0}, {" e ", -1}, {"hijo", 1}}},
		{"he", []string{"א", "ב", "Go"}, []ListPart{{"א", 0}, {", ", -1}, {"ב", 1}, {" ו-", -1}, {"Go", 2}}},
	} {
		if got := FormatListParts(c.locale, c.items, ListOptions{}); !slices.Equal(got, c.want) {
			t.Errorf("%s %q: got %#v, want %#v", c.locale, c.items, got, c.want)
		}
	}

	f := NewListFormatter("en", ListOptions{})
	items := []string{"A", "B"}
	parts := f.FormatParts(items)
	items[0] = "C"
	if parts[0].Text != "A" {
		t.Fatalf("changing the input also changed the parts: %#v", parts)
	}
	parts[2].Text = "D"
	if next := f.FormatParts(items); next[2].Text != "B" {
		t.Fatalf("changing the output also changed the input or a later call: %#v", next)
	}
}

func TestListDoesNotLoadNumberDates(t *testing.T) {
	index := keyOf("en").data
	previous := localeDatas[index].Swap(nil)
	t.Cleanup(func() { localeDatas[index].Store(previous) })
	if got := FormatList("en", []string{"A", "B"}, ListOptions{}); got != "A and B" {
		t.Fatalf("got %q", got)
	}
	if localeDatas[index].Load() != nil {
		t.Fatal("formatting a list retained the unrelated number/date locale record")
	}
}

func TestListConcurrent(t *testing.T) {
	items := []string{"A", "B", "C"}
	wantParts := []ListPart{{"A", 0}, {", ", -1}, {"B", 1}, {" et ", -1}, {"C", 2}}
	var wg sync.WaitGroup
	for range 16 {
		wg.Go(func() {
			f := NewListFormatter("fr-CA", ListOptions{})
			for range 100 {
				if got := f.Format(items); got != "A, B et C" {
					t.Errorf("got %q", got)
				}
				if got := f.FormatParts(items); !slices.Equal(got, wantParts) {
					t.Errorf("got %#v, want %#v", got, wantParts)
				}
			}
		})
	}
	wg.Wait()
}

func TestListLongInput(t *testing.T) {
	items := make([]string, 10000)
	for i := range items {
		items[i] = "a"
	}
	want := strings.Repeat("a, ", len(items)-1) + "and a"
	f := NewListFormatter("en", ListOptions{})
	if got := f.Format(items); got != want {
		t.Fatalf("long list: got length %d, want %d", len(got), len(want))
	}
	checkListParts(t, f.FormatParts(items), items, want)
}

func TestListPatternExpansion(t *testing.T) {
	f := &ListFormatter{patterns: [4]listPattern{
		{"(", "|", ")"}, {"<", "|", ">"}, {"[", "+", "]"}, {"{", "!", "}"},
	}}
	for _, c := range []struct {
		items []string
		want  string
	}{
		{[]string{"A", "B"}, "(A|B)"},
		{[]string{"A", "B", "C"}, "{<A|B>!C}"},
		{[]string{"A", "B", "C", "D"}, "{[<A|B>+C]!D}"},
		{[]string{"A", "B", "C", "D", "E"}, "{[[<A|B>+C]+D]!E}"},
		{[]string{"{0}", "{1}", "\xff"}, "{<{0}|{1}>!\xff}"},
	} {
		if got := f.Format(c.items); got != c.want {
			t.Errorf("%q: got %q, want %q", c.items, got, c.want)
		}
		checkListParts(t, f.FormatParts(c.items), c.items, c.want)
	}
	want := []ListPart{
		{"{[[<", -1}, {"A", 0}, {"|", -1}, {"B", 1}, {">+", -1}, {"C", 2},
		{"]+", -1}, {"D", 3}, {"]!", -1}, {"E", 4}, {"}", -1},
	}
	if got := f.FormatParts([]string{"A", "B", "C", "D", "E"}); !slices.Equal(got, want) {
		t.Errorf("wrapped parts: got %#v, want %#v", got, want)
	}
}

func checkListParts(t *testing.T, parts []ListPart, items []string, want string) {
	t.Helper()
	var b strings.Builder
	var next int
	for i, part := range parts {
		if part.ItemIndex == -1 {
			if part.Text == "" || i > 0 && parts[i-1].ItemIndex == -1 {
				t.Fatalf("invalid literal at part %d of %#v", i, parts)
			}
		} else {
			if next >= len(items) || part.ItemIndex != next || part.Text != items[next] {
				t.Fatalf("part %d of %#v does not match item %d of %q", i, parts, next, items)
			}
			next++
		}
		b.WriteString(part.Text)
	}
	if next != len(items) || b.String() != want {
		t.Fatalf("parts %#v for %q: joined %q, want %q", parts, items, b.String(), want)
	}
}

func TestListMatchesICU(t *testing.T) {
	file, err := os.Open("testdata/list_icu.json.gz")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	gz, err := gzip.NewReader(file)
	if err != nil {
		t.Fatal(err)
	}
	defer gz.Close()
	var golden struct {
		ICU, CLDR string
		Cases     []struct {
			Items []string
			Type  ListType
			Style ListStyle
		}
		Locales map[string][]string
	}
	if err := json.NewDecoder(gz).Decode(&golden); err != nil {
		t.Fatal(err)
	}
	t.Logf("ICU %s, CLDR %s: %d locales, %d cases", golden.ICU, golden.CLDR, len(golden.Locales), len(golden.Cases))
	for locale, row := range golden.Locales {
		t.Run(locale, func(t *testing.T) {
			if locale == "ht" {
				t.Skip("ICU 78 lacks Haitian Creole data; checked against CLDR in TestFormatList")
			}
			if len(row) != len(golden.Cases) {
				t.Fatal("incomplete golden row")
			}
			for i, c := range golden.Cases {
				f := NewListFormatter(locale, ListOptions{Type: c.Type, Style: c.Style})
				got := f.Format(c.Items)
				if got != row[i] {
					t.Fatalf("%+v: got %q, want %q", c, got, row[i])
				}
				checkListParts(t, f.FormatParts(c.Items), c.Items, row[i])
			}
		})
	}
}

func BenchmarkList(b *testing.B) {
	f := NewListFormatter("en", ListOptions{})
	for _, size := range []int{3, 100, 10000} {
		b.Run(fmt.Sprint(size), func(b *testing.B) {
			items := make([]string, size)
			for i := range items {
				items[i] = "item"
			}
			b.ReportAllocs()
			for b.Loop() {
				f.Format(items)
			}
		})
	}
}

func ExampleFormatList() {
	fmt.Println(FormatList("en", []string{"Go", "Swift", "Kotlin"}, ListOptions{}))
	fmt.Println(FormatList("zh", []string{"甲", "乙", "丙"}, ListOptions{Type: ListOr}))
	// Output:
	// Go, Swift, and Kotlin
	// 甲、乙或丙
}
