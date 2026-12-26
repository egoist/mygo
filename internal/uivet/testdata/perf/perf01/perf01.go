package perf01

import (
	"slices"

	"github.com/egoist/mygo/ui"
)

type Todo struct {
	ID    int
	Title string
	Done  bool
}

type Model struct {
	Title string
	Todos []Todo
}

type Sidebar struct {
	Open bool
}

type app struct {
	st *ui.Store[Model]
}

func (a *app) namedRow(item *ui.Store[Todo]) {
	id := item.Peek().ID
	ui.Button("Named").OnClick(func() {
		a.st.Update(func(m *Model) { // want[PERF01] 'a.st.Update.*item.Update'
			for i := range m.Todos {
				if m.Todos[i].ID == id {
					m.Todos[i].Done = !m.Todos[i].Done
				}
			}
		})
	})
}

func (a *app) otherInstanceRow(item *ui.Store[Todo]) {
	id := item.Peek().ID
	ui.Button("OtherInst").OnClick(func() {
		a.st.Update(func(m *Model) {
			for i := range m.Todos {
				if m.Todos[i].ID == id {
					m.Todos[i].Done = !m.Todos[i].Done
				}
			}
		})
	})
}

func view() {
	root := ui.NewStore(Model{})
	todos := root.Field(func(m *Model) *[]Todo { return &m.Todos })
	other := ui.NewStore(Model{})
	sidebar := ui.NewStore(Sidebar{})
	sigTodos := ui.NewSignalFunc([]Todo(nil), nil)
	a := &app{st: root}
	a2 := &app{st: other}
	aTodos := a.st.Field(func(m *Model) *[]Todo { return &m.Todos })

	// Positive 1: updating root *ui.Store[Model] inside ForStore row handler.
	ui.ForStore(todos, func(t Todo) int { return t.ID }, func(row *ui.Store[Todo]) {
		id := row.Peek().ID
		ui.Button("Toggle root").OnClick(func() {
			root.Update(func(m *Model) { // want[PERF01] 'root.Update.*row.Update'
				for i := range m.Todos {
					if m.Todos[i].ID == id {
						m.Todos[i].Done = !m.Todos[i].Done
					}
				}
			})
		})
		// Positive 2: updating slice *ui.Store[[]Todo] directly for an item edit.
		ui.Button("Toggle slice").OnClick(func() {
			todos.Update(func(ts *[]Todo) { // want[PERF01] 'todos.Update.*row.Update'
				(*ts)[0].Title = "edited"
			})
		})
		// Positive 2b: Store.Set on backed/ancestor store.
		ui.Button("Set root").OnClick(func() {
			root.Set(Model{Title: "reset"}) // want[PERF01] 'root.Set.*row.Update'
		})
		// Positive 2c: updating a sibling field on root recommends a separate store/signal.
		ui.Button("Sibling field").OnClick(func() {
			root.Update(func(m *Model) { // want[PERF01] 'separate \*ui\.Store or \*ui\.Signal'
				m.Title = "changed"
			})
		})
		// Positive 2d: local alias to root inside row body must still trigger PERF01.
		alias := root
		ui.Button("Alias root").OnClick(func() {
			alias.Update(func(m *Model) { // want[PERF01] 'alias.Update.*row.Update'
				m.Todos[0].Done = true
			})
		})
		// Positive 2e: chained Field(...) on root still diffs all sibling rows via Store.touched.
		ui.Button("Chained field").OnClick(func() {
			root.Field(func(m *Model) *string { return &m.Title }).Update(func(s *string) { // want[PERF01] 'separate \*ui\.Store or \*ui\.Signal'
				*s = "changed"
			})
		})
		// Positive 2f: self-assignment (*ts)[0], (*ts)[1] = (*ts)[0], (*ts)[1] is not a swap.
		ui.Button("Noop assign").OnClick(func() {
			todos.Update(func(ts *[]Todo) { // want[PERF01] 'todos.Update.*row.Update'
				(*ts)[0], (*ts)[1] = (*ts)[0], (*ts)[1]
			})
		})
		// Negative 1: updating row's own *ui.Store[Todo] (fast path).
		ui.Button("Fast toggle").OnClick(func() {
			row.Update(func(t *Todo) { t.Done = !t.Done })
		})
		// Negative 2: updating a child field store of the row.
		doneField := row.Field(func(t *Todo) *bool { return &t.Done })
		ui.Button("Fast field").OnClick(func() {
			doneField.Update(func(b *bool) { *b = !*b })
		})
		// Negative 3: structural deletion, swap, clear, make, slices.Concat.
		ui.Button("Delete").OnClick(func() {
			todos.Update(func(ts *[]Todo) {
				*ts = slices.DeleteFunc(*ts, func(t Todo) bool { return t.ID == id })
			})
		})
		ui.Button("Swap").OnClick(func() {
			todos.Update(func(ts *[]Todo) {
				(*ts)[0], (*ts)[1] = (*ts)[1], (*ts)[0]
			})
		})
		ui.Button("Clear").OnClick(func() {
			todos.Update(func(ts *[]Todo) {
				clear(*ts)
			})
		})
		ui.Button("Make").OnClick(func() {
			todos.Update(func(ts *[]Todo) {
				*ts = make([]Todo, 0)
			})
		})
		ui.Button("Concat").OnClick(func() {
			todos.Update(func(ts *[]Todo) {
				*ts = slices.Concat(*ts)
			})
		})
		ui.Button("Reconcile").OnClick(func() {
			todos.Update(func(ts *[]Todo) {
				ui.Reconcile(ts, []Todo{{ID: 1}}, func(t Todo) int { return t.ID })
			})
		})
		ui.Button("ReconcileByIndex").OnClick(func() {
			todos.Update(func(ts *[]Todo) {
				ui.ReconcileByIndex(ts, []Todo{{ID: 1}})
			})
		})
		// Negative 4: unrelated outer stores (even with the same Model type or struct field!) do not diff this ForStore.
		ui.Button("Sidebar").OnClick(func() {
			sidebar.Update(func(s *Sidebar) { s.Open = !s.Open })
		})
		ui.Button("OtherModel").OnClick(func() {
			other.Update(func(m *Model) { m.Todos[0].Done = true })
		})
		ui.Button("OtherAppInstance").OnClick(func() {
			a2.st.Update(func(m *Model) { m.Todos[0].Done = true })
		})
	})

	// Distinct app instances: a.st triggers PERF01 on aTodos, a2.st does not.
	ui.ForStore(aTodos, func(t Todo) int { return t.ID }, func(row *ui.Store[Todo]) {
		ui.Button("SameApp").OnClick(func() {
			a.st.Update(func(m *Model) { // want[PERF01] 'a.st.Update.*row.Update'
				m.Todos[0].Done = true
			})
		})
		ui.Button("DiffApp").OnClick(func() {
			a2.st.Update(func(m *Model) { m.Todos[0].Done = true })
		})
	})
	ui.ForStore(aTodos, func(t Todo) int { return t.ID }, a2.otherInstanceRow)

	// Positive 3: Pick-backed ForStore updating root store.
	open := ui.Pick(todos, func(list []Todo) []int {
		var ix []int
		for i, t := range list {
			if !t.Done {
				ix = append(ix, i)
			}
		}
		return ix
	})
	ui.ForStore(open, func(t Todo) int { return t.ID }, func(row *ui.Store[Todo]) {
		ui.Button("Pick root").OnClick(func() {
			root.Update(func(m *Model) { // want[PERF01] 'root.Update.*row.Update'
				m.Todos[0].Done = true
			})
		})
	})

	// Positive 4: named row callback method.
	ui.ForStore(todos, func(t Todo) int { return t.ID }, a.namedRow)

	// Negative 5: ForStore over non-store signal (row.Update would panic).
	ui.ForStore(sigTodos, func(t Todo) int { return t.ID }, func(row *ui.Store[Todo]) {
		ui.Button("NonStore").OnClick(func() {
			root.Update(func(m *Model) { m.Todos[0].Done = true })
		})
	})

	// Negative 6: outside ForStore.
	ui.Button("Outside").OnClick(func() {
		root.Update(func(m *Model) { m.Todos = append(m.Todos, Todo{ID: 1}) })
	})
}

func main() { ui.View(view) }
