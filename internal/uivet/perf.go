package uivet

import (
	"fmt"
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"slices"
	"strings"
)

// Performance finding codes emitted when Options.Perf is enabled.
const (
	perfCodeForStoreOuterUpdate = "PERF01"
	perfCodeForItemOrKeyType    = "PERF02"
	perfCodeDynamicStaticStyle  = "PERF03"
	perfCodeTextSprintfClosure  = "PERF04"
	perfCodeDynamicLoop         = "PERF05"
)

// storeRefKey identifies a plain variable (base == nil, obj == v), an
// instance-qualified struct field (base == receiverVar, obj == fieldVar), or
// an unattributed struct field (base == nil, obj == fieldVar).
type storeRefKey struct {
	base types.Object
	obj  types.Object
}

type storeOriginMap struct {
	byKey map[storeRefKey][]ast.Expr
}

func (m *storeOriginMap) record(k storeRefKey, rhs ast.Expr) {
	if k.obj == nil || rhs == nil {
		return
	}
	m.byKey[k] = append(m.byKey[k], rhs)
}

func (m *storeOriginMap) lookup(k storeRefKey) []ast.Expr {
	if k.base != nil {
		if srcs := m.byKey[k]; len(srcs) > 0 {
			return srcs
		}
		// Only fall back to unattributed (base == nil) composite literals, never
		// to another receiver instance's field origins.
		return m.byKey[storeRefKey{obj: k.obj}]
	}
	return m.byKey[k]
}

type forStoreBinding struct {
	itemsArg  ast.Expr
	recvObj   types.Object
	ancestors map[storeRefKey]bool
}

// forStoreScope tracks a store-backed ui.ForStore row callback so PERF01 can
// distinguish updates to the row's own *ui.Store[T] from updates to the backed
// store or one of its ancestor stores.
type forStoreScope struct {
	rowNode   ast.Node
	rowParam  types.Object
	recvParam types.Object
	itemType  types.Type
	bindings  []forStoreBinding
}

// checkPerf runs the PERF01-PERF05 performance audit rules over files.
func (a *analysis) checkPerf(files []*ast.File) {
	a.collectPerfMutated(files)
	storeOrigins := a.collectStoreOrigins(files)
	forStoreLits, forStoreDecls := a.collectForStoreScopes(files, storeOrigins)

	for _, f := range files {
		ast.Inspect(f, func(n ast.Node) bool {
			if call, ok := n.(*ast.CallExpr); ok {
				a.checkPerfCall(call, forStoreLits, forStoreDecls, storeOrigins)
			}
			return true
		})
	}
}

// collectPerfMutated records variables and fields that may be mutated through
// address-taking (&v), := re-assignments, or indexed/sliced/selected base
// writes, keeping default a.assigned semantics for checkEarlyReturn unchanged.
func (a *analysis) collectPerfMutated(files []*ast.File) {
	a.perfMutated = map[types.Object]bool{}
	note := func(e ast.Expr) {
		for e != nil {
			switch x := ast.Unparen(e).(type) {
			case *ast.Ident:
				if obj := a.info.Uses[x]; obj != nil {
					a.perfMutated[obj] = true
				}
				return
			case *ast.SelectorExpr:
				if obj := a.info.Uses[x.Sel]; obj != nil {
					a.perfMutated[obj] = true
				}
				e = x.X
			case *ast.IndexExpr:
				e = x.X
			case *ast.SliceExpr:
				e = x.X
			default:
				return
			}
		}
	}
	for _, f := range files {
		ast.Inspect(f, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.IncDecStmt:
				note(n.X)
			case *ast.UnaryExpr:
				if n.Op == token.AND {
					note(n.X)
				}
			case *ast.AssignStmt:
				for _, lhs := range n.Lhs {
					note(lhs)
				}
			}
			return true
		})
	}
}

func (a *analysis) isPerfMutated(obj types.Object) bool {
	return a.assigned[obj] || a.perfMutated[obj]
}

// collectStoreOrigins maps variables and instance-qualified struct fields
// holding a *ui.Store or *ui.Picked to the RHS expressions assigned to them so
// PERF01 can follow Field/Pick/alias provenance chains without conflating
// distinct struct instances.
func (a *analysis) collectStoreOrigins(files []*ast.File) *storeOriginMap {
	origins := &storeOriginMap{byKey: map[storeRefKey][]ast.Expr{}}
	recordedLit := map[*ast.CompositeLit]bool{}

	recordExpr := func(k storeRefKey, rhs ast.Expr) {
		if k.obj == nil || rhs == nil || !isStoreOrPicked(a.info.TypeOf(rhs)) {
			return
		}
		origins.record(k, rhs)
	}
	recordComposite := func(base types.Object, cl *ast.CompositeLit) {
		t := a.info.TypeOf(cl)
		if t == nil {
			return
		}
		st, ok := types.Unalias(t).Underlying().(*types.Struct)
		if !ok {
			return
		}
		for i, elt := range cl.Elts {
			if kv, ok := elt.(*ast.KeyValueExpr); ok {
				if id, ok := kv.Key.(*ast.Ident); ok {
					recordExpr(storeRefKey{base: base, obj: a.info.Uses[id]}, kv.Value)
				}
			} else if i < st.NumFields() {
				recordExpr(storeRefKey{base: base, obj: st.Field(i)}, elt)
			}
		}
	}
	recordBinding := func(lhs ast.Expr, rhs ast.Expr) {
		lhs = ast.Unparen(lhs)
		switch x := lhs.(type) {
		case *ast.Ident:
			obj := a.info.Defs[x]
			if obj == nil {
				obj = a.info.Uses[x]
			}
			if obj == nil {
				return
			}
			if cl := unwrapCompositeLit(rhs); cl != nil {
				recordedLit[cl] = true
				recordComposite(obj, cl)
				return
			}
			recordExpr(storeRefKey{obj: obj}, rhs)
		case *ast.SelectorExpr:
			fObj := a.info.Uses[x.Sel]
			if fObj == nil {
				return
			}
			var base types.Object
			if id, ok := ast.Unparen(x.X).(*ast.Ident); ok {
				base = a.info.Uses[id]
			}
			recordExpr(storeRefKey{base: base, obj: fObj}, rhs)
		}
	}

	for _, f := range files {
		ast.Inspect(f, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.AssignStmt:
				if len(n.Lhs) == len(n.Rhs) {
					for i, lhs := range n.Lhs {
						recordBinding(lhs, n.Rhs[i])
					}
				}
			case *ast.ValueSpec:
				if len(n.Names) == len(n.Values) {
					for i, name := range n.Names {
						recordBinding(name, n.Values[i])
					}
				}
			case *ast.CompositeLit:
				if !recordedLit[n] {
					recordComposite(nil, n)
				}
			}
			return true
		})
	}
	return origins
}

func unwrapCompositeLit(e ast.Expr) *ast.CompositeLit {
	e = ast.Unparen(e)
	if u, ok := e.(*ast.UnaryExpr); ok && u.Op == token.AND {
		e = ast.Unparen(u.X)
	}
	cl, _ := e.(*ast.CompositeLit)
	return cl
}

func isStoreOrPicked(t types.Type) bool {
	if t == nil {
		return false
	}
	return isStoreBackedForStore(t) || storeElemType(t) != nil
}

func (a *analysis) storeKeyOf(e ast.Expr, recvParam, recvObj types.Object) (storeRefKey, bool) {
	e = ast.Unparen(e)
	switch x := e.(type) {
	case *ast.Ident:
		if obj := a.info.Uses[x]; obj != nil {
			return storeRefKey{obj: obj}, true
		}
	case *ast.SelectorExpr:
		fObj := a.info.Uses[x.Sel]
		if fObj == nil {
			return storeRefKey{}, false
		}
		var base types.Object
		if id, ok := ast.Unparen(x.X).(*ast.Ident); ok {
			base = a.info.Uses[id]
			if base != nil && recvParam != nil && base == recvParam && recvObj != nil {
				base = recvObj
			}
		}
		return storeRefKey{base: base, obj: fObj}, true
	}
	return storeRefKey{}, false
}

// storeAncestors returns the set of store/picked keys reachable backwards
// from expr through Field(...), ui.Pick(...), and recorded variable/field aliases.
func (a *analysis) storeAncestors(expr ast.Expr, origins *storeOriginMap) map[storeRefKey]bool {
	anc := map[storeRefKey]bool{}
	var walk func(e ast.Expr)
	walk = func(e ast.Expr) {
		e = ast.Unparen(e)
		switch x := e.(type) {
		case *ast.Ident, *ast.SelectorExpr:
			k, ok := a.storeKeyOf(x, nil, nil)
			if !ok || anc[k] {
				return
			}
			anc[k] = true
			for _, src := range origins.lookup(k) {
				walk(src)
			}
		case *ast.CallExpr:
			fn := a.callee(x)
			if fn == nil || fn.Pkg() == nil {
				return
			}
			if fn.Name() == "Field" && isStoreTypeName(recvNamed(fn)) {
				if sel, ok := ast.Unparen(x.Fun).(*ast.SelectorExpr); ok {
					walk(sel.X)
				}
			} else if isUIFunc(fn, "Pick") && len(x.Args) > 0 {
				walk(x.Args[0])
			}
		}
	}
	walk(expr)
	return anc
}

// matchesStoreAncestors reports whether recv resolves to any store key in
// anc directly, through chained Field/Pick calls, or through recorded aliases.
func (a *analysis) matchesStoreAncestors(recv ast.Expr, anc map[storeRefKey]bool, recvParam, recvObj types.Object, origins *storeOriginMap) bool {
	if len(anc) == 0 {
		return false
	}
	seen := map[storeRefKey]bool{}
	var check func(e ast.Expr) bool
	check = func(e ast.Expr) bool {
		e = ast.Unparen(e)
		switch x := e.(type) {
		case *ast.Ident, *ast.SelectorExpr:
			k, ok := a.storeKeyOf(x, recvParam, recvObj)
			if !ok || seen[k] {
				return false
			}
			seen[k] = true
			if anc[k] {
				return true
			}
			return slices.ContainsFunc(origins.lookup(k), check)
		case *ast.CallExpr:
			fn := a.callee(x)
			if fn == nil || fn.Pkg() == nil {
				return false
			}
			if fn.Name() == "Field" && isStoreTypeName(recvNamed(fn)) {
				if sel, ok := ast.Unparen(x.Fun).(*ast.SelectorExpr); ok {
					return check(sel.X)
				}
			} else if isUIFunc(fn, "Pick") && len(x.Args) > 0 {
				return check(x.Args[0])
			}
		}
		return false
	}
	return check(recv)
}

func firstFieldObj(fl *ast.FieldList, info *types.Info) types.Object {
	if fl == nil || len(fl.List) == 0 {
		return nil
	}
	for _, field := range fl.List {
		if len(field.Names) > 0 {
			name := field.Names[0]
			if name.Name == "_" {
				return nil
			}
			return info.Defs[name]
		}
		return nil
	}
	return nil
}

// collectForStoreScopes finds all store-backed ui.ForStore calls and indexes
// their row callbacks (both inline function literals and package functions).
func (a *analysis) collectForStoreScopes(files []*ast.File, origins *storeOriginMap) (map[*ast.FuncLit]*forStoreScope, map[*ast.FuncDecl]*forStoreScope) {
	lits := map[*ast.FuncLit]*forStoreScope{}
	decls := map[*ast.FuncDecl]*forStoreScope{}
	declConflict := map[*ast.FuncDecl]bool{}

	for _, f := range files {
		ast.Inspect(f, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok || len(call.Args) < 3 {
				return true
			}
			fn := a.callee(call)
			if !isUIFunc(fn, "ForStore") {
				return true
			}
			storeBacked := isStoreBackedForStore(a.info.TypeOf(call.Args[0]))
			itemType, _ := a.forTypeArgs(call)
			if itemType == nil {
				itemType = rowStoreElemType(a.info.TypeOf(call.Args[2]))
			}
			rowArg := ast.Unparen(call.Args[2])
			switch r := rowArg.(type) {
			case *ast.FuncLit:
				if storeBacked && itemType != nil {
					lits[r] = &forStoreScope{
						rowNode:  r,
						rowParam: firstParamObj(r.Type, a.info),
						itemType: itemType,
						bindings: []forStoreBinding{{
							itemsArg:  call.Args[0],
							ancestors: a.storeAncestors(call.Args[0], origins),
						}},
					}
				}
			default:
				if rowFn := a.exprFunc(rowArg); rowFn != nil {
					if d := a.decls[rowFn]; d != nil {
						if !storeBacked || itemType == nil {
							declConflict[d] = true
							delete(decls, d)
						} else if !declConflict[d] {
							var recvObj types.Object
							if sel, ok := rowArg.(*ast.SelectorExpr); ok {
								if id, ok := ast.Unparen(sel.X).(*ast.Ident); ok {
									recvObj = a.info.Uses[id]
								}
							}
							binding := forStoreBinding{
								itemsArg:  call.Args[0],
								recvObj:   recvObj,
								ancestors: a.storeAncestors(call.Args[0], origins),
							}
							if prev, exists := decls[d]; exists {
								if !types.Identical(prev.itemType, itemType) {
									declConflict[d] = true
									delete(decls, d)
								} else {
									prev.bindings = append(prev.bindings, binding)
								}
							} else {
								decls[d] = &forStoreScope{
									rowNode:   d,
									rowParam:  firstParamObj(d.Type, a.info),
									recvParam: firstFieldObj(d.Recv, a.info),
									itemType:  itemType,
									bindings:  []forStoreBinding{binding},
								}
							}
						}
					}
				}
			}
			return true
		})
	}
	return lits, decls
}

func (a *analysis) checkPerfCall(call *ast.CallExpr, forStoreLits map[*ast.FuncLit]*forStoreScope, forStoreDecls map[*ast.FuncDecl]*forStoreScope, origins *storeOriginMap) {
	fn := a.callee(call)
	if fn == nil || fn.Pkg() == nil {
		return
	}
	// PERF01: outer/root *ui.Store.Update or Set inside a ForStore row's event handler.
	if (fn.Name() == "Update" || fn.Name() == "Set") && isStoreTypeName(recvNamed(fn)) {
		a.checkPerf01(call, fn.Name(), forStoreLits, forStoreDecls, origins)
		return
	}
	switch fn.Pkg().Path() {
	case uiPath:
		if recvName(fn) != "" {
			return
		}
		switch fn.Name() {
		case "For", "ForStore", "List", "Table", "Tree", "TreeBase", "GridView", "OutlineTable":
			a.checkPerf02(call, fn.Name())
		case "Text":
			a.checkPerf04(call)
		case "Dynamic":
			a.checkPerf05(call)
		}
	case stylePath:
		if recvName(fn) == "" && fn.Name() == "Dynamic" {
			a.checkPerf03(call)
		}
	}
}

// checkPerf01 flags calling .Update(...) or .Set(...) on the backed store or
// an ancestor *ui.Store inside a store-backed ui.ForStore row callback's event
// handler, which triggers an O(N) full-table diff instead of an O(1) update.
func (a *analysis) checkPerf01(call *ast.CallExpr, method string, forStoreLits map[*ast.FuncLit]*forStoreScope, forStoreDecls map[*ast.FuncDecl]*forStoreScope, origins *storeOriginMap) {
	if a.context(call, false) != roleHandler {
		return
	}
	scope := a.enclosingForStore(call, forStoreLits, forStoreDecls)
	if scope == nil {
		return
	}
	sel, ok := ast.Unparen(call.Fun).(*ast.SelectorExpr)
	if !ok {
		return
	}
	recv := ast.Unparen(sel.X)
	if tv, ok := a.info.Types[recv]; !ok || !tv.IsValue() {
		return
	}
	if a.isRowScopedStore(recv, scope, origins) {
		return
	}
	recvElem := storeElemType(a.info.TypeOf(recv))
	if recvElem == nil {
		return
	}
	matched := false
	for _, b := range scope.bindings {
		if a.sameStoreRef(recv, b.itemsArg, scope.recvParam, b.recvObj) ||
			a.matchesStoreAncestors(recv, b.ancestors, scope.recvParam, b.recvObj, origins) {
			matched = true
			break
		}
	}
	if !matched {
		return
	}
	if method == "Update" && a.isStructuralSliceMutation(call, scope.itemType) {
		return
	}
	var hint string
	if method == "Update" && !isSliceOf(recvElem, scope.itemType) && !a.touchesSliceOf(call, scope.itemType) {
		hint = fmt.Sprintf("move unrelated sibling state out of %s into a separate *ui.Store or *ui.Signal instead of calling %s.Update(...), which diffs all rows", a.src(recv), a.src(recv))
	} else if scope.rowParam != nil {
		hint = fmt.Sprintf("call %s.Update(...) on the row's *ui.Store directly instead of calling %s.%s(...)", scope.rowParam.Name(), a.src(recv), method)
	} else {
		hint = fmt.Sprintf("update the row's *ui.Store directly instead of calling %s.%s(...)", a.src(recv), method)
	}
	a.reportFinding(
		call.Pos(),
		perfCodeForStoreOuterUpdate,
		hint,
		"%s.%s(...) inside a ui.ForStore row handler diffs the outer store across all rows (O(N)) instead of updating the row's store directly",
		a.src(recv), method,
	)
}

func (a *analysis) enclosingForStore(n ast.Node, lits map[*ast.FuncLit]*forStoreScope, decls map[*ast.FuncDecl]*forStoreScope) *forStoreScope {
	for p := a.parents[n]; p != nil; p = a.parents[p] {
		switch p := p.(type) {
		case *ast.FuncLit:
			if sc, ok := lits[p]; ok {
				return sc
			}
		case *ast.FuncDecl:
			if sc, ok := decls[p]; ok {
				return sc
			}
		}
	}
	return nil
}

// isRowScopedStore reports whether recv resolves solely to the row callback's
// *ui.Store[T] parameter or Field(...) derivations of it (never an alias of an
// outer store declared inside the row callback).
func (a *analysis) isRowScopedStore(recv ast.Expr, scope *forStoreScope, origins *storeOriginMap) bool {
	if scope.rowParam == nil {
		return false
	}
	seen := map[storeRefKey]bool{}
	var check func(e ast.Expr) bool
	check = func(e ast.Expr) bool {
		e = ast.Unparen(e)
		switch x := e.(type) {
		case *ast.Ident, *ast.SelectorExpr:
			k, ok := a.storeKeyOf(x, nil, nil)
			if !ok {
				return false
			}
			if k.base == nil && k.obj == scope.rowParam {
				return true
			}
			if seen[k] {
				return false
			}
			seen[k] = true
			srcs := origins.lookup(k)
			if len(srcs) == 0 {
				return false
			}
			for _, src := range srcs {
				if !check(src) {
					return false
				}
			}
			return true
		case *ast.CallExpr:
			fn := a.callee(x)
			if fn != nil && fn.Name() == "Field" && isStoreTypeName(recvNamed(fn)) {
				if sel, ok := ast.Unparen(x.Fun).(*ast.SelectorExpr); ok {
					return check(sel.X)
				}
			}
		}
		return false
	}
	return check(recv)
}

func (a *analysis) sameStoreRef(x, y ast.Expr, recvParam, recvObj types.Object) bool {
	kx, okX := a.storeKeyOf(x, recvParam, recvObj)
	ky, okY := a.storeKeyOf(y, nil, nil)
	return okX && okY && kx == ky
}

// touchesSliceOf reports whether a Store.Update callback references a []itemType
// slice (distinguishing row edits from sibling-field edits on a root model).
func (a *analysis) touchesSliceOf(call *ast.CallExpr, itemType types.Type) bool {
	body := a.updateCallbackBody(call)
	if body == nil {
		return true
	}
	touched := false
	ast.Inspect(body, func(n ast.Node) bool {
		if touched || n == nil {
			return false
		}
		if e, ok := n.(ast.Expr); ok {
			if isSliceOf(a.info.TypeOf(e), itemType) {
				touched = true
				return false
			}
		}
		return true
	})
	return touched
}

func (a *analysis) updateCallbackBody(call *ast.CallExpr) *ast.BlockStmt {
	if len(call.Args) != 1 {
		return nil
	}
	arg := ast.Unparen(call.Args[0])
	switch x := arg.(type) {
	case *ast.FuncLit:
		return x.Body
	default:
		if fn := a.exprFunc(arg); fn != nil {
			if d := a.decls[fn]; d != nil {
				return d.Body
			}
		}
	}
	return nil
}

// isStructuralSliceMutation reports whether a Store.Update callback adds,
// removes, clears, or reorders elements of a []itemType slice (operations that
// cannot be performed via a single row's *ui.Store[T].Update).
func (a *analysis) isStructuralSliceMutation(call *ast.CallExpr, itemType types.Type) bool {
	body := a.updateCallbackBody(call)
	if body == nil {
		return false
	}
	structural := false
	ast.Inspect(body, func(n ast.Node) bool {
		if structural || n == nil {
			return false
		}
		switch n := n.(type) {
		case *ast.SliceExpr:
			if isSliceOf(a.info.TypeOf(n.X), itemType) {
				structural = true
				return false
			}
		case *ast.AssignStmt:
			if len(n.Lhs) == len(n.Rhs) {
				// Slice element swap/rotation on the same slice: (*ts)[i], (*ts)[j] = (*ts)[j], (*ts)[i]
				if len(n.Lhs) >= 2 {
					swapped := 0
					var baseSlice string
					for i, lhs := range n.Lhs {
						ixL, okL := ast.Unparen(lhs).(*ast.IndexExpr)
						ixR, okR := ast.Unparen(n.Rhs[i]).(*ast.IndexExpr)
						if !okL || !okR || !isSliceOf(a.info.TypeOf(ixL.X), itemType) || !isSliceOf(a.info.TypeOf(ixR.X), itemType) {
							continue
						}
						lx := types.ExprString(ast.Unparen(ixL.X))
						rx := types.ExprString(ast.Unparen(ixR.X))
						if lx != rx {
							continue
						}
						if types.ExprString(ast.Unparen(ixL.Index)) == types.ExprString(ast.Unparen(ixR.Index)) {
							continue
						}
						if baseSlice == "" {
							baseSlice = lx
						}
						if lx == baseSlice {
							swapped++
						}
					}
					if swapped >= 2 {
						structural = true
						return false
					}
				}
				for i, lhs := range n.Lhs {
					if !isSliceOf(a.info.TypeOf(lhs), itemType) {
						continue
					}
					rhs := ast.Unparen(n.Rhs[i])
					if id, ok := rhs.(*ast.Ident); ok {
						if _, isNil := a.info.Uses[id].(*types.Nil); isNil {
							structural = true
							return false
						}
					}
					if lit, ok := rhs.(*ast.CompositeLit); ok && len(lit.Elts) == 0 {
						structural = true
						return false
					}
				}
			}
		case *ast.CallExpr:
			if id, ok := ast.Unparen(n.Fun).(*ast.Ident); ok {
				if b, ok := a.info.Uses[id].(*types.Builtin); ok {
					switch b.Name() {
					case "append", "make":
						if isSliceOf(a.info.TypeOf(n), itemType) {
							structural = true
							return false
						}
					case "copy", "clear":
						if len(n.Args) > 0 && isSliceOf(a.info.TypeOf(n.Args[0]), itemType) {
							structural = true
							return false
						}
					}
				}
			}
			if fn := a.callee(n); fn != nil && fn.Pkg() != nil {
				switch fn.Pkg().Path() {
				case "slices":
					switch fn.Name() {
					case "Delete", "DeleteFunc", "Insert", "Replace", "Compact", "CompactFunc",
						"Sort", "SortFunc", "SortStableFunc", "Reverse", "Clip", "Concat":
						if len(n.Args) > 0 && isSliceOf(a.info.TypeOf(n.Args[0]), itemType) {
							structural = true
							return false
						}
					}
				case uiPath, reactivePath:
					if (fn.Name() == "Reconcile" || fn.Name() == "ReconcileByIndex") && len(n.Args) > 0 {
						arg0 := a.info.TypeOf(n.Args[0])
						if p, ok := types.Unalias(arg0).Underlying().(*types.Pointer); ok && isSliceOf(p.Elem(), itemType) {
							structural = true
							return false
						}
					}
				}
			}
		}
		return true
	})
	return structural
}

// checkPerf02 flags non-flat/non-comparable/interface-containing item types
// without Equal(T) bool (forcing cmpDeep row wakeups in store-backed ForStore,
// or reflect.DeepEqual fallback in For/List/signal-backed ForStore), and
// interface key types (dynamic hashability checks / fmt.Sprintf).
func (a *analysis) checkPerf02(call *ast.CallExpr, fnName string) {
	itemType, keyType := a.forTypeArgs(call)
	storeBacked := fnName == "ForStore" && len(call.Args) > 0 && isStoreBackedForStore(a.info.TypeOf(call.Args[0]))
	if itemType != nil && !containsTypeParam(itemType, nil) && !hasEqualMethod(itemType) {
		ts := types.TypeString(itemType, types.RelativeTo(a.pkg))
		if storeBacked {
			if !isStoreFastCmp(itemType) {
				var reason, hint string
				if _, isPtr := types.Unalias(itemType).Underlying().(*types.Pointer); isPtr {
					reason = "points to a non-flat type"
					hint = fmt.Sprintf("use a value type implementing Equal(T) bool or replace non-flat fields in %s with flat comparable fields", ts)
				} else if !types.Comparable(itemType) {
					reason = "is not comparable"
					hint = fmt.Sprintf("implement func (%s) Equal(%s) bool or use flat comparable fields", ts, ts)
				} else if containsInterface(itemType, nil) {
					reason = "contains an interface"
					hint = fmt.Sprintf("implement func (%s) Equal(%s) bool or replace interface fields with flat comparable types", ts, ts)
				} else {
					reason = "is not flat (contains pointer or channel fields)"
					hint = fmt.Sprintf("implement func (%s) Equal(%s) bool or replace pointer/channel fields with flat comparable values", ts, ts)
				}
				a.reportFinding(
					call.Pos(),
					perfCodeForItemOrKeyType,
					hint,
					"store-backed ui.ForStore item type %s %s and has no Equal(%s) bool method, forcing Store cmpDeep mode that wakes all rows on outer updates",
					ts, reason, ts,
				)
			}
		} else {
			nonComp := !types.Comparable(itemType)
			hasIface := containsInterface(itemType, nil)
			if nonComp {
				a.reportFinding(
					call.Pos(),
					perfCodeForItemOrKeyType,
					fmt.Sprintf("implement func (%s) Equal(%s) bool, use comparable fields, or pass pointer items", ts, ts),
					"ui.%s item type %s is not comparable and has no Equal(%s) bool method, falling back to reflect.DeepEqual on every update",
					fnName, ts, ts,
				)
			} else if hasIface {
				a.reportFinding(
					call.Pos(),
					perfCodeForItemOrKeyType,
					fmt.Sprintf("implement func (%s) Equal(%s) bool or replace interface fields with concrete comparable types", ts, ts),
					"ui.%s item type %s contains an interface and has no Equal(%s) bool method, forcing guarded equality and reflect.DeepEqual fallback",
					fnName, ts, ts,
				)
			}
		}
	}
	if keyType != nil && !containsTypeParam(keyType, nil) {
		if _, isIface := types.Unalias(keyType).Underlying().(*types.Interface); isIface {
			keyPos := call.Pos()
			if len(call.Args) > 1 {
				keyPos = call.Args[1].Pos()
			}
			ks := types.TypeString(keyType, types.RelativeTo(a.pkg))
			a.reportFinding(
				keyPos,
				perfCodeForItemOrKeyType,
				"return a concrete comparable key type (such as int, int64, or string) from the key function",
				"ui.%s key type %s is an interface, triggering per-key reflection hashability checks and potential fmt.Sprintf fallback",
				fnName, ks,
			)
		}
	}
}

// checkPerf03 flags style.Dynamic closures that build style.Of(...) with
// constant/invariant attributes on every update, or return a purely static
// attribute without any reactive reads.
func (a *analysis) checkPerf03(call *ast.CallExpr) {
	if len(call.Args) != 1 {
		return
	}
	lit, ok := ast.Unparen(call.Args[0]).(*ast.FuncLit)
	if !ok || lit.Body == nil {
		return
	}
	reportedOf := false
	ast.Inspect(lit.Body, func(n ast.Node) bool {
		if n == nil {
			return false
		}
		if _, isLit := n.(*ast.FuncLit); isLit {
			return false
		}
		ofCall, ok := n.(*ast.CallExpr)
		if !ok || ofCall.Ellipsis.IsValid() {
			return true
		}
		fn := a.callee(ofCall)
		if fn == nil || fn.Pkg() == nil || fn.Pkg().Path() != stylePath || recvName(fn) != "" || fn.Name() != "Of" {
			return true
		}
		if len(ofCall.Args) == 0 {
			return false
		}
		isStatic := make([]bool, len(ofCall.Args))
		staticCount := 0
		allPkgConst := true
		for i, arg := range ofCall.Args {
			st, pkgConst := a.classifyStaticStyleExpr(arg, lit)
			isStatic[i] = st
			if st {
				staticCount++
				if !pkgConst {
					allPkgConst = false
				}
			}
		}
		if staticCount == len(ofCall.Args) {
			reportedOf = true
			hoistOnly := a.inBranchWithin(ofCall, lit) || a.enclosedInStyleOf(ofCall, lit)
			var hint string
			switch {
			case hoistOnly && allPkgConst:
				hint = "hoist this style.Of(...) bundle to a package var"
			case hoistOnly:
				hint = "hoist this style.Of(...) bundle outside style.Dynamic"
			case allPkgConst:
				hint = "hoist this style.Of(...) bundle to a package var or apply static attributes directly in .Style(...)"
			default:
				hint = "hoist this style.Of(...) bundle outside style.Dynamic or pass its attributes statically to .Style(...)"
			}
			a.reportFinding(
				ofCall.Pos(),
				perfCodeDynamicStaticStyle,
				hint,
				"style.Of(...) inside style.Dynamic has only constant attributes and allocates a new bundle on every update",
			)
			return false
		}
		if staticCount > 0 && !a.inBranchWithin(ofCall, lit) && !a.enclosedInStyleOf(ofCall, lit) {
			var hoistable []string
			for i, arg := range ofCall.Args {
				if !isStatic[i] {
					continue
				}
				if a.canHoistStaticStyleArg(ofCall.Args[:i], isStatic[:i], arg) {
					hoistable = append(hoistable, a.src(arg))
				}
			}
			if len(hoistable) > 0 {
				reportedOf = true
				listed := truncateRunes(strings.Join(hoistable, ", "), 80)
				a.reportFinding(
					ofCall.Pos(),
					perfCodeDynamicStaticStyle,
					fmt.Sprintf("move static attribute(s) (%s) out of style.Dynamic into static .Style(...) or a package var", listed),
					"style.Of(...) inside style.Dynamic rebuilds constant style attribute(s) (%s) on every update",
					listed,
				)
				return false
			}
		}
		return true
	})

	if !reportedOf && len(lit.Body.List) == 1 {
		if ret, ok := lit.Body.List[0].(*ast.ReturnStmt); ok && len(ret.Results) == 1 {
			if st, _ := a.classifyStaticStyleExpr(ret.Results[0], lit); st {
				a.reportFinding(
					call.Pos(),
					perfCodeDynamicStaticStyle,
					"pass the static attribute directly to .Style(...) instead of wrapping it in style.Dynamic",
					"style.Dynamic returns a constant style attribute with no reactive reads",
				)
			}
		}
	}
}

// Overlapping style constructor unit groups so PERF03 never suggests hoisting
// a static shorthand/sub-property past an earlier dynamic call that writes the
// same underlying style unit(s).
const (
	sgPadT uint64 = 1 << iota
	sgPadR
	sgPadB
	sgPadL
	sgMarT
	sgMarR
	sgMarB
	sgMarL
	sgSlopT
	sgSlopR
	sgSlopB
	sgSlopL
	sgWidth
	sgHeight
	sgTop
	sgRight
	sgBottom
	sgLeft
	sgStart
	sgEnd
	sgPoseX
	sgPoseY
	sgPoseScale
	sgPoseRotate
	sgPoseSkew
	sgPoseOrigin
	sgPose3D
	sgGapX
	sgGapY
	sgUnderline
	sgBorderW
	sgBorderC
	sgBorderS
	sgRadius
	sgShrink
	sgWrap
	sgLineHeight
	sgSnapX
	sgSnapY
	sgBg
)

const (
	sgPadAll    = sgPadT | sgPadR | sgPadB | sgPadL
	sgMarAll    = sgMarT | sgMarR | sgMarB | sgMarL
	sgSlopAll   = sgSlopT | sgSlopR | sgSlopB | sgSlopL
	sgInsetsAll = sgTop | sgRight | sgBottom | sgLeft | sgStart | sgEnd
	sgPoseAll   = sgPoseX | sgPoseY | sgPoseScale | sgPoseRotate | sgPoseSkew | sgPoseOrigin | sgPose3D
)

func stylePropConflictMask(name string) uint64 {
	switch name {
	case "Padding":
		return sgPadAll
	case "PaddingX", "PaddingStart", "PaddingEnd":
		return sgPadL | sgPadR
	case "PaddingY":
		return sgPadT | sgPadB
	case "PaddingTop":
		return sgPadT
	case "PaddingRight":
		return sgPadR
	case "PaddingBottom":
		return sgPadB
	case "PaddingLeft":
		return sgPadL
	case "Margin":
		return sgMarAll
	case "MarginX", "MarginStart", "MarginEnd":
		return sgMarL | sgMarR
	case "MarginY":
		return sgMarT | sgMarB
	case "MarginTop":
		return sgMarT
	case "MarginRight":
		return sgMarR
	case "MarginBottom":
		return sgMarB
	case "MarginLeft":
		return sgMarL
	case "HitSlop":
		return sgSlopAll
	case "HitSlopX", "HitSlopStart", "HitSlopEnd":
		return sgSlopL | sgSlopR
	case "HitSlopY":
		return sgSlopT | sgSlopB
	case "HitSlopTop":
		return sgSlopT
	case "HitSlopRight":
		return sgSlopR
	case "HitSlopBottom":
		return sgSlopB
	case "HitSlopLeft":
		return sgSlopL
	case "Size":
		return sgWidth | sgHeight
	case "Width":
		return sgWidth
	case "Height":
		return sgHeight
	case "Insets":
		return sgInsetsAll
	case "Top":
		return sgTop
	case "Bottom":
		return sgBottom
	case "Left":
		return sgLeft | sgStart | sgEnd
	case "Right":
		return sgRight | sgStart | sgEnd
	case "InsetStart":
		return sgStart | sgLeft | sgRight
	case "InsetEnd":
		return sgEnd | sgLeft | sgRight
	case "Pose", "Transform", "Transforms":
		return sgPoseAll
	case "Translate", "TranslatePercent":
		return sgPoseX | sgPoseY
	case "X", "XPercent":
		return sgPoseX
	case "Y", "YPercent":
		return sgPoseY
	case "Scale", "ScaleX", "ScaleY":
		return sgPoseScale
	case "Rotate", "RotateX", "RotateY":
		return sgPoseRotate
	case "Skew", "SkewX", "SkewY":
		return sgPoseSkew
	case "Origin", "OriginX", "OriginY":
		return sgPoseOrigin
	case "TranslateZ", "Perspective":
		return sgPose3D
	case "Gap":
		return sgGapX | sgGapY
	case "GapX":
		return sgGapX
	case "GapY":
		return sgGapY
	case "Underline", "WavyUnderline", "DottedUnderline":
		return sgUnderline
	case "Border":
		return sgBorderW | sgBorderC | sgBorderS
	case "BorderWidth", "Borders", "BorderTop", "BorderRight", "BorderBottom", "BorderLeft", "BorderStart", "BorderEnd":
		return sgBorderW
	case "BorderColor", "BorderGradient":
		return sgBorderC
	case "BorderStyle":
		return sgBorderS
	case "Radius", "Corners":
		return sgRadius
	case "Shrink", "NoShrink":
		return sgShrink
	case "Wrap", "WrapReverse":
		return sgWrap
	case "LineHeight", "FixedLineHeight":
		return sgLineHeight
	case "SnapAlign":
		return sgSnapX | sgSnapY
	case "SnapAlignX":
		return sgSnapX
	case "SnapAlignY":
		return sgSnapY
	case "Background", "Gradient":
		return sgBg
	}
	return 0
}

// canHoistStaticStyleArg reports whether a static arg at index i in style.Of(...)
// can be hoisted before style.Dynamic without changing style override order.
func (a *analysis) canHoistStaticStyleArg(prevArgs []ast.Expr, prevStatic []bool, arg ast.Expr) bool {
	hasPrevDyn := false
	for j := range prevArgs {
		if !prevStatic[j] {
			hasPrevDyn = true
			break
		}
	}
	if !hasPrevDyn {
		return true
	}
	prop, mask, ok := a.singlePropStyleCall(arg)
	if !ok {
		return false
	}
	for j, prev := range prevArgs {
		if prevStatic[j] {
			continue
		}
		prevProp, prevMask, ok := a.singlePropStyleCall(prev)
		if !ok || prevProp == prop || (mask&prevMask) != 0 {
			return false
		}
	}
	return true
}

// singlePropStyleCall returns a unique property identifier and overlapping
// unit-group conflict mask if e is a direct style.<Prop>(...) or ui.Animate(...)
// call (not a bundle/var/Dynamic/When).
func (a *analysis) singlePropStyleCall(e ast.Expr) (string, uint64, bool) {
	call, ok := ast.Unparen(e).(*ast.CallExpr)
	if !ok {
		return "", 0, false
	}
	fn := a.callee(call)
	if fn == nil || fn.Pkg() == nil || recvName(fn) != "" {
		return "", 0, false
	}
	switch fn.Pkg().Path() {
	case stylePath:
		switch fn.Name() {
		case "Of", "Dynamic", "When":
			return "", 0, false
		}
		return "style." + fn.Name(), stylePropConflictMask(fn.Name()), true
	case uiPath:
		if fn.Name() == "Animate" {
			return "ui.Animate", 0, true
		}
	}
	return "", 0, false
}

// classifyStaticStyleExpr reports whether e is a static/invariant style
// expression inside dynLit, and whether it depends only on package-level
// constants/vars (no local variables captured from outside dynLit).
func (a *analysis) classifyStaticStyleExpr(e ast.Expr, dynLit *ast.FuncLit) (static bool, pkgConst bool) {
	static = true
	pkgConst = true
	ast.Inspect(e, func(n ast.Node) bool {
		if !static || n == nil {
			return false
		}
		switch n := n.(type) {
		case *ast.FuncLit, *ast.IndexExpr, *ast.SliceExpr, *ast.StarExpr:
			static = false
			return false
		case *ast.UnaryExpr:
			if n.Op == token.ARROW {
				static = false
				return false
			}
		case *ast.CallExpr:
			fn := a.callee(n)
			if fn == nil {
				static = false
				return false
			}
			if read, write := reactiveMethod(fn); read || write {
				static = false
				return false
			}
			if windowValue(fn) {
				static = false
				return false
			}
			if !a.isPureStyleHelper(n, fn) {
				static = false
				return false
			}
		case *ast.SelectorExpr:
			if reactiveValue(a.info.TypeOf(n)) {
				static = false
				return false
			}
			if v, ok := a.info.Uses[n.Sel].(*types.Var); ok && a.isPerfMutated(v) {
				static = false
				return false
			}
		case *ast.Ident:
			if sel, ok := a.parents[n].(*ast.SelectorExpr); ok && sel.Sel == n {
				return true
			}
			obj := a.info.Uses[n]
			if obj == nil {
				return true
			}
			switch obj := obj.(type) {
			case *types.Var:
				if obj.Pos() >= dynLit.Pos() && obj.Pos() < dynLit.End() {
					static = false
					return false
				}
				if a.isPerfMutated(obj) || reactiveValue(obj.Type()) {
					static = false
					return false
				}
				if obj.Pkg() == a.pkg && obj.Parent() != a.pkg.Scope() {
					pkgConst = false
				}
			}
		}
		return true
	})
	return static, pkgConst
}

// isPureStyleHelper reports whether call to fn is a pure static style/value
// constructor allowed inside a constant style expression.
func (a *analysis) isPureStyleHelper(call *ast.CallExpr, fn *types.Func) bool {
	if fn.Pkg() == nil {
		return false
	}
	switch fn.Pkg().Path() {
	case stylePath:
		name := fn.Name()
		if recvName(fn) == "" {
			if name == "Dynamic" || name == "When" {
				return false
			}
			if len(call.Args) > 0 && a.changes(call.Args[0]) {
				return false
			}
		}
		return true
	case uiPath:
		return recvName(fn) == "" && fn.Name() == "Animate"
	}
	return false
}

func (a *analysis) enclosedInStyleOf(n ast.Node, outer ast.Node) bool {
	for p := a.parents[n]; p != nil && p != outer; p = a.parents[p] {
		if call, ok := p.(*ast.CallExpr); ok {
			if fn := a.callee(call); fn != nil && fn.Pkg() != nil && fn.Pkg().Path() == stylePath && recvName(fn) == "" && fn.Name() == "Of" {
				return true
			}
		}
	}
	return false
}

// inBranchWithin reports whether n is conditionally reached inside outer:
// either lexically nested in a control-flow statement, or preceded in an
// enclosing block by a statement that can exit early (return, goto, or panic).
func (a *analysis) inBranchWithin(n ast.Node, outer ast.Node) bool {
	for cur, p := n, a.parents[n]; p != nil && p != outer; cur, p = p, a.parents[p] {
		switch p := p.(type) {
		case *ast.IfStmt, *ast.SwitchStmt, *ast.TypeSwitchStmt, *ast.SelectStmt, *ast.ForStmt, *ast.RangeStmt:
			return true
		case *ast.BlockStmt:
			if stmt, ok := cur.(ast.Stmt); ok {
				for _, prev := range p.List {
					if prev == stmt {
						break
					}
					if a.stmtMayExitEarly(prev) {
						return true
					}
				}
			}
		}
	}
	return false
}

func (a *analysis) stmtMayExitEarly(s ast.Stmt) bool {
	exits := false
	ast.Inspect(s, func(n ast.Node) bool {
		if exits || n == nil {
			return false
		}
		switch n := n.(type) {
		case *ast.FuncLit:
			return false
		case *ast.ReturnStmt:
			exits = true
			return false
		case *ast.BranchStmt:
			if n.Tok == token.GOTO {
				exits = true
				return false
			}
		case *ast.CallExpr:
			if id, ok := ast.Unparen(n.Fun).(*ast.Ident); ok {
				if b, ok := a.info.Uses[id].(*types.Builtin); ok && b.Name() == "panic" {
					exits = true
					return false
				}
			}
		}
		return true
	})
	return exits
}

// checkPerf04 flags ui.Text(func() string { return fmt.Sprintf(...) }) and
// fmt.Sprint(...) when the call matches a zero-fmt path in ui.Text or a
// strconv fast path in ui.Textf:
//   - string reactive value with fmt.Sprint / "%s" / "%v" -> ui.Text(sig)
//   - int reactive value with fmt.Sprint / "%d" / "%v" -> ui.Textf("%d", sig)
//   - float64 reactive value with "%.2f" -> ui.Textf("%.2f", sig)
func (a *analysis) checkPerf04(call *ast.CallExpr) {
	if len(call.Args) != 1 {
		return
	}
	lit, ok := ast.Unparen(call.Args[0]).(*ast.FuncLit)
	if !ok || lit.Body == nil || len(lit.Body.List) != 1 {
		return
	}
	ret, ok := lit.Body.List[0].(*ast.ReturnStmt)
	if !ok || len(ret.Results) != 1 {
		return
	}
	fmtCall, ok := ast.Unparen(ret.Results[0]).(*ast.CallExpr)
	if !ok || fmtCall.Ellipsis.IsValid() {
		return
	}
	fmtFn := a.callee(fmtCall)
	if fmtFn == nil || fmtFn.Pkg() == nil || fmtFn.Pkg().Path() != "fmt" {
		return
	}
	var fmtStr string
	var valArg ast.Expr
	switch fmtFn.Name() {
	case "Sprintf":
		if len(fmtCall.Args) != 2 {
			return
		}
		tv, ok := a.info.Types[fmtCall.Args[0]]
		if !ok || tv.Value == nil || tv.Value.Kind() != constant.String {
			return
		}
		fmtStr = constant.StringVal(tv.Value)
		valArg = fmtCall.Args[1]
	case "Sprint":
		if len(fmtCall.Args) != 1 {
			return
		}
		valArg = fmtCall.Args[0]
	default:
		return
	}

	recv, elemType, ok := a.directReactiveArg(valArg, lit)
	if !ok {
		return
	}
	recvSrc := a.src(recv)
	switch {
	case isExactBasicType(elemType, types.String) && (fmtFn.Name() == "Sprint" || fmtStr == "%s" || fmtStr == "%v"):
		a.reportFinding(
			call.Pos(),
			perfCodeTextSprintfClosure,
			fmt.Sprintf("use ui.Text(%s) directly instead of wrapping fmt.%s in a closure", recvSrc, fmtFn.Name()),
			"ui.Text wraps fmt.%s over a string reactive value in a closure instead of passing it directly to ui.Text",
			fmtFn.Name(),
		)
	case isExactBasicType(elemType, types.Int) && (fmtFn.Name() == "Sprint" || fmtStr == "%d" || fmtStr == "%v"):
		a.reportFinding(
			call.Pos(),
			perfCodeTextSprintfClosure,
			fmt.Sprintf(`use ui.Textf("%%d", %s) to hit the strconv.Itoa fast path without fmt.%s`, recvSrc, fmtFn.Name()),
			`ui.Text wraps fmt.%s over an int reactive value in a closure instead of using ui.Textf("%%d", ...)`,
			fmtFn.Name(),
		)
	case isExactBasicType(elemType, types.Float64) && fmtFn.Name() == "Sprintf" && fmtStr == "%.2f":
		a.reportFinding(
			call.Pos(),
			perfCodeTextSprintfClosure,
			fmt.Sprintf(`use ui.Textf("%%.2f", %s) to hit the strconv.FormatFloat fast path without fmt.Sprintf`, recvSrc),
			`ui.Text wraps fmt.Sprintf("%%.2f", ...) over a float64 reactive value in a closure instead of using ui.Textf("%%.2f", ...)`,
		)
	}
}

// directReactiveArg matches sig.Get() or sig where sig is a pointer signal,
// memo, animated, or async value whose receiver expression is static inside lit.
// Non-pointer value fields (e.g. s.count of type ui.Signal[int]) are skipped
// because ui.Textf requires a pointer implementing anyReader / fmt.Formatter.
func (a *analysis) directReactiveArg(arg ast.Expr, lit *ast.FuncLit) (ast.Expr, types.Type, bool) {
	arg = ast.Unparen(arg)
	if call, ok := arg.(*ast.CallExpr); ok && len(call.Args) == 0 {
		fn := a.callee(call)
		if fn != nil && fn.Name() == "Get" {
			if sel, ok := ast.Unparen(call.Fun).(*ast.SelectorExpr); ok {
				recv := ast.Unparen(sel.X)
				rt := a.info.TypeOf(recv)
				if _, isPtr := types.Unalias(rt).(*types.Pointer); isPtr && reactiveValue(rt) && a.isStaticValueExpr(recv, lit) {
					return recv, a.info.TypeOf(call), true
				}
			}
		}
		return nil, nil, false
	}
	at := a.info.TypeOf(arg)
	if _, isPtr := types.Unalias(at).(*types.Pointer); isPtr && reactiveValue(at) && a.isStaticValueExpr(arg, lit) {
		return arg, reactiveValueElemType(at), true
	}
	return nil, nil, false
}

// isStaticValueExpr reports whether e evaluates to a loop/closure-invariant
// value inside lit with no calls, channel ops, derefs, indexing, or mutable/local variables.
func (a *analysis) isStaticValueExpr(e ast.Expr, lit *ast.FuncLit) bool {
	static := true
	ast.Inspect(e, func(n ast.Node) bool {
		if !static || n == nil {
			return false
		}
		switch n := n.(type) {
		case *ast.CallExpr, *ast.FuncLit, *ast.IndexExpr, *ast.SliceExpr, *ast.StarExpr:
			static = false
			return false
		case *ast.UnaryExpr:
			if n.Op == token.ARROW {
				static = false
				return false
			}
		case *ast.SelectorExpr:
			if v, ok := a.info.Uses[n.Sel].(*types.Var); ok && a.isPerfMutated(v) {
				static = false
				return false
			}
		case *ast.Ident:
			if sel, ok := a.parents[n].(*ast.SelectorExpr); ok && sel.Sel == n {
				return true
			}
			if v, ok := a.info.Uses[n].(*types.Var); ok {
				if v.Pos() >= lit.Pos() && v.Pos() < lit.End() {
					static = false
					return false
				}
				if a.isPerfMutated(v) {
					static = false
					return false
				}
			}
		}
		return true
	})
	return static
}

// checkPerf05 flags ui.Dynamic(func() { ... }) containing a for/range loop
// that creates UI elements, recommending ui.For, ui.ForStore, ui.List, or
// ui.DynamicOn to avoid tearing down and rebuilding the entire subtree.
func (a *analysis) checkPerf05(call *ast.CallExpr) {
	if len(call.Args) != 1 {
		return
	}
	var body *ast.BlockStmt
	arg := ast.Unparen(call.Args[0])
	switch x := arg.(type) {
	case *ast.FuncLit:
		body = x.Body
	default:
		if fn := a.exprFunc(arg); fn != nil {
			if d := a.decls[fn]; d != nil {
				body = d.Body
			}
		}
	}
	if body == nil {
		return
	}
	ast.Inspect(body, func(n ast.Node) bool {
		if n == nil {
			return false
		}
		switch n := n.(type) {
		case *ast.FuncLit:
			if a.ownView(n) || a.isKeyedListRowLit(n) {
				return false
			}
			r := a.roleOf(n).role
			return r == roleBuild || r == roleInline || r == roleUntracked
		case *ast.ForStmt:
			if a.createsElements(n.Body, nil) {
				a.reportFinding(
					n.Pos(),
					perfCodeDynamicLoop,
					"use ui.For, ui.ForStore, or ui.List for keyed row updates, or ui.DynamicOn to key full rebuilds explicitly",
					"loop creating UI elements inside ui.Dynamic tears down and rebuilds the entire subtree on every change",
				)
				return false
			}
		case *ast.RangeStmt:
			if a.createsElements(n.Body, nil) {
				a.reportFinding(
					n.Pos(),
					perfCodeDynamicLoop,
					"use ui.For, ui.ForStore, or ui.List for keyed row updates, or ui.DynamicOn to key full rebuilds explicitly",
					"range loop creating UI elements inside ui.Dynamic tears down and rebuilds the entire subtree on every change",
				)
				return false
			}
		}
		return true
	})
}

func (a *analysis) isKeyedListRowLit(lit *ast.FuncLit) bool {
	p := a.parents[lit]
	for {
		paren, ok := p.(*ast.ParenExpr)
		if !ok {
			break
		}
		p = a.parents[paren]
	}
	call, ok := p.(*ast.CallExpr)
	if !ok {
		return false
	}
	fn := a.callee(call)
	if fn == nil || fn.Pkg() == nil || fn.Pkg().Path() != uiPath || recvName(fn) != "" {
		return false
	}
	switch fn.Name() {
	case "For", "ForStore", "List", "GridView":
		return len(call.Args) >= 3 && ast.Unparen(call.Args[2]) == lit
	case "Table", "Tree", "TreeBase":
		return len(call.Args) >= 4 && ast.Unparen(call.Args[3]) == lit
	case "OutlineTable":
		return len(call.Args) >= 5 && ast.Unparen(call.Args[4]) == lit
	case "DynamicOn", "DynamicOnFunc":
		return len(call.Args) >= 2 && ast.Unparen(call.Args[1]) == lit
	}
	return false
}

func (a *analysis) createsElements(root ast.Node, seen map[*ast.FuncDecl]bool) bool {
	if root == nil {
		return false
	}
	found := false
	ast.Inspect(root, func(n ast.Node) bool {
		if found || n == nil {
			return false
		}
		if lit, ok := n.(*ast.FuncLit); ok {
			if a.ownView(lit) {
				return false
			}
			r := a.roleOf(lit).role
			return r == roleBuild || r == roleInline || r == roleUntracked
		}
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		fn := a.callee(call)
		if fn == nil {
			return true
		}
		if a.isConstructor(fn) {
			found = true
			return false
		}
		if other := a.decls[fn]; other != nil {
			if seen == nil {
				seen = map[*ast.FuncDecl]bool{}
			}
			if !seen[other] {
				seen[other] = true
				if a.makesElements(other) || a.createsElements(other.Body, seen) {
					found = true
					return false
				}
			}
		}
		return true
	})
	return found
}

// Type and AST helpers for performance rules.

func isUIFunc(fn *types.Func, name string) bool {
	return fn != nil && fn.Pkg() != nil && fn.Pkg().Path() == uiPath && recvName(fn) == "" && fn.Name() == name
}

func isStoreTypeName(tn *types.TypeName) bool {
	return tn != nil && tn.Pkg() != nil && tn.Pkg().Path() == reactivePath && tn.Name() == "Store"
}

func unwrapNamed(t types.Type) (*types.Named, bool) {
	if t == nil {
		return nil, false
	}
	t = types.Unalias(t)
	if p, ok := t.(*types.Pointer); ok {
		t = types.Unalias(p.Elem())
	}
	n, ok := t.(*types.Named)
	return n, ok
}

func isStoreBackedForStore(t types.Type) bool {
	if t == nil {
		return false
	}
	p, ok := types.Unalias(t).(*types.Pointer)
	if !ok {
		return false
	}
	n, ok := types.Unalias(p.Elem()).(*types.Named)
	if !ok || n.Obj().Pkg() == nil {
		return false
	}
	switch n.Obj().Pkg().Path() {
	case reactivePath:
		return n.Obj().Name() == "Store"
	case uiPath:
		return n.Obj().Name() == "Picked"
	}
	return false
}

func storeElemType(t types.Type) types.Type {
	n, ok := unwrapNamed(t)
	if !ok || !isStoreTypeName(n.Obj()) || n.TypeArgs().Len() < 1 {
		return nil
	}
	return n.TypeArgs().At(0)
}

func rowStoreElemType(t types.Type) types.Type {
	if t == nil {
		return nil
	}
	sig, ok := types.Unalias(t).Underlying().(*types.Signature)
	if !ok || sig.Params().Len() < 1 {
		return nil
	}
	return storeElemType(sig.Params().At(0).Type())
}

func firstParamObj(ft *ast.FuncType, info *types.Info) types.Object {
	if ft == nil || ft.Params == nil || len(ft.Params.List) == 0 {
		return nil
	}
	for _, field := range ft.Params.List {
		if len(field.Names) > 0 {
			name := field.Names[0]
			if name.Name == "_" {
				return nil
			}
			return info.Defs[name]
		}
		return nil
	}
	return nil
}

func (a *analysis) exprFunc(e ast.Expr) *types.Func {
	e = ast.Unparen(e)
	switch x := e.(type) {
	case *ast.IndexExpr:
		e = x.X
	case *ast.IndexListExpr:
		e = x.X
	}
	var id *ast.Ident
	switch x := e.(type) {
	case *ast.Ident:
		id = x
	case *ast.SelectorExpr:
		id = x.Sel
	default:
		return nil
	}
	fn, _ := a.info.Uses[id].(*types.Func)
	if fn != nil {
		fn = fn.Origin()
	}
	return fn
}

func calleeIdent(fun ast.Expr) *ast.Ident {
	fun = ast.Unparen(fun)
	switch f := fun.(type) {
	case *ast.IndexExpr:
		fun = f.X
	case *ast.IndexListExpr:
		fun = f.X
	}
	switch f := fun.(type) {
	case *ast.Ident:
		return f
	case *ast.SelectorExpr:
		return f.Sel
	}
	return nil
}

// forTypeArgs extracts the item type T and key type K from a call to ui.For,
// ui.ForStore, or ui.List.
func (a *analysis) forTypeArgs(call *ast.CallExpr) (itemType, keyType types.Type) {
	if id := calleeIdent(call.Fun); id != nil {
		if inst, ok := a.info.Instances[id]; ok && inst.TypeArgs != nil && inst.TypeArgs.Len() >= 2 {
			return inst.TypeArgs.At(0), inst.TypeArgs.At(1)
		}
	}
	if len(call.Args) >= 2 {
		if t := a.info.TypeOf(call.Args[1]); t != nil {
			if sig, ok := types.Unalias(t).Underlying().(*types.Signature); ok && sig.Params().Len() == 1 && sig.Results().Len() == 1 {
				return sig.Params().At(0).Type(), sig.Results().At(0).Type()
			}
		}
	}
	return nil, nil
}

func isSliceOf(t, elem types.Type) bool {
	if t == nil || elem == nil {
		return false
	}
	s, ok := types.Unalias(t).Underlying().(*types.Slice)
	return ok && types.Identical(s.Elem(), elem)
}

// hasEqualMethod reports whether non-pointer, non-interface type t (or *t)
// implements Equal(t) bool, matching ui.sameItem and reactive.equalMethod.
func hasEqualMethod(t types.Type) bool {
	if t == nil {
		return false
	}
	u := types.Unalias(t).Underlying()
	if _, isPtr := u.(*types.Pointer); isPtr {
		return false
	}
	if _, isIface := u.(*types.Interface); isIface {
		return false
	}
	obj, _, _ := types.LookupFieldOrMethod(t, true, nil, "Equal")
	fn, ok := obj.(*types.Func)
	if !ok {
		return false
	}
	sig, ok := fn.Type().(*types.Signature)
	if !ok || sig.Recv() == nil || sig.Variadic() || sig.Params().Len() != 1 || sig.Results().Len() != 1 {
		return false
	}
	return types.Identical(sig.Params().At(0).Type(), t) && isBoolType(sig.Results().At(0).Type())
}

// isStoreFastCmp reports whether reactive.KindOf[t]() uses cmpFlat or cmpElem
// rather than falling back to cmpDeep (callers check hasEqualMethod first).
func isStoreFastCmp(t types.Type) bool {
	if isFlatType(t, nil) {
		return true
	}
	if p, ok := types.Unalias(t).Underlying().(*types.Pointer); ok {
		return isFlatType(p.Elem(), nil)
	}
	return false
}

// isFlatType mirrors internal/reactive.flatType: reports whether == compares
// values of t whole (no pointer, slice, map, interface, channel, or func).
func isFlatType(t types.Type, seen map[types.Type]bool) bool {
	if t == nil {
		return false
	}
	t = types.Unalias(t)
	if _, isTP := t.(*types.TypeParam); isTP {
		return false
	}
	if seen == nil {
		seen = map[types.Type]bool{}
	}
	if seen[t] {
		return false
	}
	seen[t] = true
	switch u := t.Underlying().(type) {
	case *types.Basic:
		switch u.Kind() {
		case types.Bool, types.Int, types.Int8, types.Int16, types.Int32, types.Int64,
			types.Uint, types.Uint8, types.Uint16, types.Uint32, types.Uint64, types.Uintptr,
			types.Float32, types.Float64, types.Complex64, types.Complex128, types.String:
			return true
		}
		return false
	case *types.Array:
		return u.Len() == 0 || isFlatType(u.Elem(), seen)
	case *types.Struct:
		for i := range u.NumFields() {
			if !isFlatType(u.Field(i).Type(), seen) {
				return false
			}
		}
		return true
	}
	return false
}

func isBoolType(t types.Type) bool {
	b, ok := types.Unalias(t).Underlying().(*types.Basic)
	return ok && b.Kind() == types.Bool
}

func isExactBasicType(t types.Type, kind types.BasicKind) bool {
	if t == nil {
		return false
	}
	b, ok := types.Unalias(t).(*types.Basic)
	return ok && b.Kind() == kind
}

func reactiveValueElemType(t types.Type) types.Type {
	n, ok := unwrapNamed(t)
	if !ok || n.Obj().Pkg() == nil {
		return nil
	}
	if n.Obj().Pkg().Path() == uiPath && n.Obj().Name() == "Animated" {
		return types.Typ[types.Float32]
	}
	if n.TypeArgs().Len() >= 1 {
		return n.TypeArgs().At(0)
	}
	return nil
}

// containsTypeParam reports whether t is or contains an uninstantiated type
// parameter, so generic helper functions do not trigger false positives.
func containsTypeParam(t types.Type, seen map[types.Type]bool) bool {
	if t == nil {
		return false
	}
	t = types.Unalias(t)
	if _, ok := t.(*types.TypeParam); ok {
		return true
	}
	if seen == nil {
		seen = map[types.Type]bool{}
	}
	if seen[t] {
		return false
	}
	seen[t] = true
	switch u := t.Underlying().(type) {
	case *types.Pointer:
		return containsTypeParam(u.Elem(), seen)
	case *types.Slice:
		return containsTypeParam(u.Elem(), seen)
	case *types.Array:
		return containsTypeParam(u.Elem(), seen)
	case *types.Map:
		return containsTypeParam(u.Key(), seen) || containsTypeParam(u.Elem(), seen)
	case *types.Chan:
		return containsTypeParam(u.Elem(), seen)
	case *types.Struct:
		for i := range u.NumFields() {
			if containsTypeParam(u.Field(i).Type(), seen) {
				return true
			}
		}
	case *types.Signature:
		for i := range u.Params().Len() {
			if containsTypeParam(u.Params().At(i).Type(), seen) {
				return true
			}
		}
		for i := range u.Results().Len() {
			if containsTypeParam(u.Results().At(i).Type(), seen) {
				return true
			}
		}
	case *types.Interface:
		for i := range u.NumMethods() {
			if containsTypeParam(u.Method(i).Type(), seen) {
				return true
			}
		}
		for i := range u.NumEmbeddeds() {
			if containsTypeParam(u.EmbeddedType(i), seen) {
				return true
			}
		}
	case *types.Union:
		for i := range u.Len() {
			if containsTypeParam(u.Term(i).Type(), seen) {
				return true
			}
		}
	}
	return false
}

// containsInterface mirrors ui.hasInterfaceType: reports whether t is an
// interface or a struct/array holding an interface value directly.
func containsInterface(t types.Type, seen map[types.Type]bool) bool {
	if t == nil {
		return false
	}
	t = types.Unalias(t)
	if _, isTP := t.(*types.TypeParam); isTP {
		return false
	}
	if seen == nil {
		seen = map[types.Type]bool{}
	}
	if seen[t] {
		return false
	}
	seen[t] = true
	switch u := t.Underlying().(type) {
	case *types.Interface:
		return true
	case *types.Struct:
		for i := range u.NumFields() {
			if containsInterface(u.Field(i).Type(), seen) {
				return true
			}
		}
	case *types.Array:
		return containsInterface(u.Elem(), seen)
	}
	return false
}
