package schedule

import (
	"github.com/ezenki-hq/ezenki-lattice/core"
	"reflect"
)

func isNilAction(action Action) bool {
	if action == nil {
		return true
	}
	value := reflect.ValueOf(action)
	switch value.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return value.IsNil()
	default:
		return false
	}
}

var _ core.Module = nil
