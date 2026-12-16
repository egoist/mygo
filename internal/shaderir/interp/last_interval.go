package interp

import (
	"go/constant"
	"math"

	"github.com/egoist/mygo/internal/shaderir"
)

// lastInterval recognizes a bounded loop whose only observable write is
// an independent replacement under a range test. The last matching
// iteration wins even when intervals overlap or are out of order.
func (c *compiler) lastInterval(fn *function, st *shaderir.Stmt) stmt {
	lo, hi, ok := lastIntervalRange(st)
	if !ok {
		return nil
	}
	body := st.Blocks[0]
	if len(body.Stmts) != 3 || len(body.LocalVars) != 2 {
		return nil
	}
	branch := body.Stmts[2]
	if branch.Type != shaderir.If || len(branch.Blocks) != 1 || len(branch.Exprs) != 1 {
		return nil
	}
	then := branch.Blocks[0]
	if len(then.LocalVars) != 0 || len(then.Stmts) != 1 {
		return nil
	}
	result, value := intervalAssignment(then.Stmts[0])
	if value == nil || result >= body.LocalVarIndexOffset || result == st.ForVarIndex {
		return nil
	}
	test := &branch.Exprs[0]
	if test.Type != shaderir.Binary || test.Op != shaderir.AndAnd ||
		test.Exprs[0].Type != shaderir.Binary || test.Exprs[0].Op != shaderir.GreaterThanEqualOp ||
		test.Exprs[1].Type != shaderir.Binary || test.Exprs[1].Op != shaderir.LessThanEqualOp ||
		!c.intervalReadOnly(test, result) || !c.intervalReadOnly(value, result) {
		return nil
	}
	for i := range 2 {
		index, e := intervalAssignment(body.Stmts[i])
		if index != body.LocalVarIndexOffset+i || e == nil || e.Type != shaderir.Index || !c.intervalReadOnly(e, result) {
			return nil
		}
	}
	// Never mutate shared IR. Only the successful, side-effect-free arm
	// gets a break in this private copy of the loop's body.
	stop := *then
	stop.Stmts = []shaderir.Stmt{then.Stmts[0], {Type: shaderir.Break}}
	branch.Blocks = []*shaderir.Block{&stop}
	reverse := *body
	reverse.Stmts = []shaderir.Stmt{body.Stmts[0], body.Stmts[1], branch}
	b := c.block(fn, &reverse)
	counter := c.local(fn, st.ForVarIndex).off
	return func(s *state) control {
		for i := hi - 1; i >= lo; i-- {
			s.r[counter] = uint32(i)
			switch runBlock(s, b) {
			case breakLoop:
				s.r[counter] = uint32(hi)
				return next
			case returned:
				return returned
			}
		}
		// Leave the same counter value as a normal forward traversal.
		s.r[counter] = uint32(hi)
		return next
	}
}

// A deliberately small, nonwrapping range keeps the forward watchdog
// irrelevant and prevents specialization of loosely bounded loops.
const maxLastIntervalTrips = 64

func lastIntervalRange(st *shaderir.Stmt) (int64, int64, bool) {
	if st.ForVarType.Main != shaderir.Int || st.ForOp != shaderir.LessThanOp || len(st.Blocks) != 1 ||
		st.ForDelta == nil || st.ForDelta.Kind() != constant.Int {
		return 0, 0, false
	}
	step, ok := constant.Int64Val(st.ForDelta)
	if !ok || step != 1 {
		return 0, 0, false
	}
	if len(st.Exprs) != 2 ||
		st.Exprs[0].Type != shaderir.NumberExpr || st.Exprs[1].Type != shaderir.NumberExpr {
		return 0, 0, false
	}
	start, end := st.Exprs[0].Const, st.Exprs[1].Const
	if start == nil || end == nil || start.Kind() != constant.Int || end.Kind() != constant.Int {
		return 0, 0, false
	}
	lo, okLo := constant.Int64Val(start)
	hi, okHi := constant.Int64Val(end)
	if !okLo || !okHi || lo < 0 || hi <= lo || hi > math.MaxInt32 || hi-lo > maxLastIntervalTrips {
		return 0, 0, false
	}
	return lo, hi, true
}

func intervalAssignment(s shaderir.Stmt) (int, *shaderir.Expr) {
	if s.Type != shaderir.Assign || len(s.Exprs) != 2 || s.Exprs[0].Type != shaderir.LocalVariable {
		return -1, nil
	}
	return s.Exprs[0].Index, &s.Exprs[1]
}

// Only operations without external calls, reads from the output, or
// observable side effects may be skipped. Unknown expressions fall back.
func (c *compiler) intervalReadOnly(e *shaderir.Expr, output int) bool {
	switch e.Type {
	case shaderir.LocalVariable:
		return e.Index != output
	case shaderir.UniformVariable, shaderir.NumberExpr, shaderir.SwizzlingExpr:
		return true
	case shaderir.Index:
		base := &e.Exprs[0]
		if base.Type != shaderir.UniformVariable ||
			c.p.Uniforms[base.Index].Main != shaderir.Array || c.p.Uniforms[base.Index].Length <= 0 {
			return false
		}
	case shaderir.Call:
		f := &e.Exprs[0]
		if f.Type != shaderir.BuiltinFuncExpr || (f.BuiltinFunc != shaderir.Mix && f.BuiltinFunc != shaderir.Max) {
			return false
		}
		for i := 1; i < len(e.Exprs); i++ {
			if !c.intervalReadOnly(&e.Exprs[i], output) {
				return false
			}
		}
		return true
	case shaderir.Unary, shaderir.Binary, shaderir.FieldSelector:
	default:
		return false
	}
	for i := range e.Exprs {
		if !c.intervalReadOnly(&e.Exprs[i], output) {
			return false
		}
	}
	return true
}
