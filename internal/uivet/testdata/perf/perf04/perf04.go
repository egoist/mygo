package perf04

import (
	"fmt"

	"github.com/egoist/mygo/ui"
)

type myInt int

type IntSigPtr = *ui.Signal[int]

type valHolder struct {
	count ui.Signal[int]
}

func view() {
	count := ui.NewSignal(0)
	var aliasCount IntSigPtr = count
	anim := ui.NewAnimated(1, ui.Snappy)
	asyncVal, _ := ui.NewAsyncSource[int]()
	doubled := ui.NewMemo(func() int { return count.Get() * 2 })
	strSig := ui.NewSignal("hi")
	fltSig := ui.NewSignal(1.5)
	namedIntSig := ui.NewSignal(myInt(3))
	items := ui.NewSignalFunc([]string{"a"}, nil)
	st := ui.NewStore(42)
	var reader ui.Reader[int] = count
	var vh valHolder
	on := ui.NewSignal(false)
	label := "Total"
	dynFmt := "%d"
	mutable := "v1"
	var pval int = 1
	ptr := &pval
	nums := []int{1, 2}
	ui.Button("Mutate").OnClick(func() { mutable = "v2"; nums[0] = 9 })

	// Positives: exact zero-fmt / strconv fast-path forms (string -> ui.Text, int -> ui.Textf("%d", ...), float64 "%.2f" -> ui.Textf("%.2f", ...)).
	ui.Text(func() string { return fmt.Sprintf("%d", count.Get()) })      // want[PERF04] 'ui.Textf\("%d", count\)'
	ui.Text(func() string { return fmt.Sprintf("%v", count.Get()) })      // want[PERF04] 'ui.Textf\("%d", count\)'
	ui.Text(func() string { return fmt.Sprintf("%d", aliasCount.Get()) }) // want[PERF04] 'ui.Textf\("%d", aliasCount\)'
	ui.Text(func() string { return fmt.Sprintf("%d", asyncVal.Get()) })   // want[PERF04] 'ui.Textf\("%d", asyncVal\)'
	ui.Text(func() string { return fmt.Sprintf("%d", doubled.Get()) })    // want[PERF04] 'ui.Textf\("%d", doubled\)'
	ui.Text(func() string { return fmt.Sprint(count.Get()) })             // want[PERF04] 'ui.Textf\("%d", count\)'
	ui.Text(func() string { return fmt.Sprintf("%.2f", fltSig.Get()) })   // want[PERF04] 'ui.Textf\("%.2f", fltSig\)'
	ui.Text(func() string { return fmt.Sprint(strSig.Get()) })            // want[PERF04] 'ui.Text\(strSig\)'
	ui.Text(func() string { return fmt.Sprintf("%s", strSig.Get()) })     // want[PERF04] 'ui.Text\(strSig\)'
	ui.Text(func() string { return fmt.Sprintf("%v", strSig.Get()) })     // want[PERF04] 'ui.Text\(strSig\)'

	// Negatives: already Textf, formats/types without a ui.Textf fast path (multi-arg, Animated float32, named int, int64, other verbs),
	// computed args, value-field Signal, non-const format, mutable/pointer/indexed receivers.
	ui.Textf("%d", count)
	ui.Text(func() string { return fmt.Sprintf("%.2f", anim.Get()) })
	ui.Text(func() string { return fmt.Sprintf("%s: %d", label, doubled.Get()) })
	ui.Text(func() string { return fmt.Sprintf("100%% %d", count.Get()) })
	ui.Text(func() string { return fmt.Sprint(namedIntSig.Get()) })
	ui.Text(func() string { return fmt.Sprint("count=", count.Get()) })
	ui.Text(func() string { return fmt.Sprintf("%d", vh.count.Get()) })
	ui.Text(func() string { return fmt.Sprintf(dynFmt, count.Get()) })
	ui.Text(func() string { return fmt.Sprintf("%*d", 4, count.Get()) })
	ui.Text(func() string { return fmt.Sprintf("%[1]*d", 4, count.Get()) })
	ui.Text(func() string { return fmt.Sprintf("%.*f", 2, fltSig.Get()) })
	ui.Text(func() string { return fmt.Sprintf("%.[1]*f", 2, fltSig.Get()) })
	ui.Text(func() string { return fmt.Sprintf("%[1]T", count.Get()) })
	ui.Text(func() string { return fmt.Sprintf("%%%T", count.Get()) })
	ui.Text(func() string { return fmt.Sprintf("%p", count.Get()) })
	ui.Text(func() string { return fmt.Sprintf("%d %d", *ptr, count.Get()) })
	ui.Text(func() string { return fmt.Sprintf("%d %d", pval, count.Get()) })
	ui.Text(func() string { return fmt.Sprintf("%d %d", nums[0], count.Get()) })
	ui.Text(func() string { return fmt.Sprintf("%v %d", nums[:1], count.Get()) })
	ui.Text(func() string { return fmt.Sprintf("%v %d", nums, count.Get()) })
	ui.Text(func() string { return fmt.Sprintf("%d items", len(items.Get())) })
	ui.Text(func() string { return fmt.Sprintf("%d", count.Get()+1) })
	ui.Text(func() string { return fmt.Sprintf("%d", st.Get()) })
	ui.Text(func() string { return fmt.Sprintf("%d", reader.Get()) })
	ui.Text(func() string { return fmt.Sprintf("%T", count.Get()) })
	ui.Text(func() string { return fmt.Sprintf("%s: %d", mutable, count.Get()) })
	ui.Text(func() string {
		if on.Get() {
			return "on"
		}
		return "off"
	})
}

func main() { ui.View(view) }
