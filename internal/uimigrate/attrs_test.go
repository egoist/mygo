package uimigrate

import (
	"reflect"
	"testing"

	"github.com/egoist/mygo/style"
)

// Every field whose reads the codemod rewrites has its method in what
// style.Resolve returns.
func TestReadableFields(t *testing.T) {
	r := reflect.TypeFor[*style.Resolved]()
	for f := range readable {
		name := f
		if n, ok := attrNames[f]; ok {
			name = n
		}
		if _, ok := r.MethodByName(name); !ok {
			t.Errorf("the field %s is read as s.Resolve(st).%s(), which style.Resolved has not", f, name)
		}
	}
}
