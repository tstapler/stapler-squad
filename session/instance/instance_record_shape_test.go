package instance

import (
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"
)

// lockShaped reports whether t is, or carries by pointer, slice, array, map, channel or function
// result, a type that would hand out the instance lock, a snapshot or atomic cell, or the record.
func lockShaped(t reflect.Type, seen map[reflect.Type]bool) (string, bool) {
	if seen[t] {
		return "", false
	}
	seen[t] = true
	switch t.Kind() {
	case reflect.Pointer, reflect.Slice, reflect.Array, reflect.Chan:
		return lockShaped(t.Elem(), seen)
	case reflect.Map:
		if why, ok := lockShaped(t.Key(), seen); ok {
			return why, true
		}
		return lockShaped(t.Elem(), seen)
	case reflect.Func:
		for i := 0; i < t.NumOut(); i++ {
			if why, ok := lockShaped(t.Out(i), seen); ok {
				return why, true
			}
		}
		return "", false
	}
	path, name := t.PkgPath(), t.Name()
	switch {
	case path == "sync" && (name == "Mutex" || name == "RWMutex" || name == "Locker"):
		return "sync." + name, true
	case path == "sync/atomic":
		return "atomic." + name, true
	case strings.HasSuffix(path, "/session/instance/internal/record"):
		return "record." + name, true
	}
	return "", false
}

// exportedMembers returns every exported method result and exported (or promoted) field type of
// *T, walking through embedded fields whether or not their own name is exported.
func exportedMembers(t reflect.Type) map[string]reflect.Type {
	members := map[string]reflect.Type{}
	ptr := reflect.PointerTo(t)
	for i := 0; i < ptr.NumMethod(); i++ {
		m := ptr.Method(i)
		for j := 0; j < m.Type.NumOut(); j++ {
			members["method "+m.Name+" result"] = m.Type.Out(j)
		}
	}
	var walk func(reflect.Type, string)
	walk = func(st reflect.Type, prefix string) {
		for st.Kind() == reflect.Pointer {
			st = st.Elem()
		}
		if st.Kind() != reflect.Struct {
			return
		}
		for i := 0; i < st.NumField(); i++ {
			f := st.Field(i)
			if f.Anonymous {
				walk(f.Type, prefix+f.Name+".")
			}
			if f.IsExported() {
				members["field "+prefix+f.Name] = f.Type
			}
		}
	}
	walk(t, "")
	return members
}

// No exported method result or exported field of Instance or LiveInstance may be the lock, an atomic
// cell, a sync.Locker or the record. The name-based probes in instance_record_private_test.go only
// catch the names they know; this catches a new accessor under any name.
func TestInstanceRecord_should_ExposeNoLockShapedMember(t *testing.T) {
	t.Parallel()
	for _, typ := range []reflect.Type{reflect.TypeOf((*Instance)(nil)).Elem(), reflect.TypeOf((*LiveInstance)(nil)).Elem()} {
		for what, mt := range exportedMembers(typ) {
			if why, bad := lockShaped(mt, map[reflect.Type]bool{}); bad {
				require.Failf(t, "lock-shaped export", "%s %s exposes %s (%s)", typ.Name(), what, why, mt)
			}
		}
	}
}

// The shape check must see the violations it exists for; this pins its own inputs.
func TestLockShaped_should_RecognizeEveryForbiddenShape(t *testing.T) {
	t.Parallel()
	inst := &Instance{}
	for name, tp := range map[string]reflect.Type{
		"rwmutex ptr":    reflect.TypeOf(inst.mu()),
		"atomic pointer": reflect.TypeOf(inst.snapshot()),
		"atomic int32":   reflect.TypeOf(inst.statusMirror()),
		"atomic bool":    reflect.TypeOf(inst.started()),
		"mutex value":    reflect.TypeOf(sync.Mutex{}),
		"locker":         reflect.TypeOf((*sync.Locker)(nil)).Elem(),
		"func returning": reflect.TypeOf(func() *sync.RWMutex { return nil }),
		"slice of locks": reflect.TypeOf([]*sync.RWMutex{}),
		"map of atomics": reflect.TypeOf(map[string]*atomic.Int64{}),
		"record":         reflect.TypeOf((*rec)(nil)).Elem(),
	} {
		_, bad := lockShaped(tp, map[reflect.Type]bool{})
		require.True(t, bad, "%s must be recognized", name)
	}
	_, bad := lockShaped(reflect.TypeOf(""), map[reflect.Type]bool{})
	require.False(t, bad, "a plain string is not lock-shaped")
}
