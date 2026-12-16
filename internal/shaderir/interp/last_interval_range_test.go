package interp

import (
	"go/constant"
	"math"
	"testing"

	"github.com/egoist/mygo/internal/shaderir"
)

func TestLastIntervalRange(t *testing.T) {
	for _, tc := range []struct {
		start, end, step int64
		ok               bool
	}{
		{0, 0, 1, false}, {0, 1, 1, true}, {1, 65, 1, true},
		{1, 66, 1, false}, {0, maxIterations + 2, 1, false},
		{0, 8, 2, false}, {-1, 7, 1, false},
		{math.MaxInt32 - 1, math.MaxInt32, 1, true},
		{math.MaxInt32, math.MaxInt32 + 1, 1, false},
	} {
		st := &shaderir.Stmt{
			ForVarType: shaderir.Type{Main: shaderir.Int},
			ForOp:      shaderir.LessThanOp,
			Exprs: []shaderir.Expr{
				{Type: shaderir.NumberExpr, Const: constant.MakeInt64(tc.start)},
				{Type: shaderir.NumberExpr, Const: constant.MakeInt64(tc.end)},
			},
			ForDelta: constant.MakeInt64(tc.step),
			Blocks:   []*shaderir.Block{{}},
		}
		lo, hi, ok := lastIntervalRange(st)
		if ok != tc.ok || ok && (lo != tc.start || hi != tc.end) {
			t.Fatalf("start=%d end=%d step=%d: got (%d,%d,%t), want ok=%t", tc.start, tc.end, tc.step, lo, hi, ok, tc.ok)
		}
	}
}
