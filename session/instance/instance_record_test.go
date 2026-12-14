package instance

import (
	"reflect"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/session/instance/fields"
)

// fillNonZero sets every settable part of v to a non-zero value.
func fillNonZero(v reflect.Value) {
	switch v.Kind() {
	case reflect.String:
		v.SetString("x")
	case reflect.Bool:
		v.SetBool(true)
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		v.SetInt(7)
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		v.SetUint(7)
	case reflect.Float32, reflect.Float64:
		v.SetFloat(1.5)
	case reflect.Slice:
		s := reflect.MakeSlice(v.Type(), 1, 1)
		fillNonZero(s.Index(0))
		v.Set(s)
	case reflect.Map:
		m := reflect.MakeMap(v.Type())
		k, e := reflect.New(v.Type().Key()).Elem(), reflect.New(v.Type().Elem()).Elem()
		fillNonZero(k)
		fillNonZero(e)
		m.SetMapIndex(k, e)
		v.Set(m)
	case reflect.Pointer:
		p := reflect.New(v.Type().Elem())
		fillNonZero(p.Elem())
		v.Set(p)
	case reflect.Struct:
		if v.Type() == reflect.TypeOf(time.Time{}) {
			v.Set(reflect.ValueOf(time.Unix(1700000000, 0)))
			return
		}
		for i := 0; i < v.NumField(); i++ {
			if v.Field(i).CanSet() {
				fillNonZero(v.Field(i))
			}
		}
	}
}

// Every exported field of fields.Data must come back through the promoted field of the same name
// on the Instance NewWithData returns, so a dropped copy fails here.
func TestNewWithData_should_RoundTripEveryDataField(t *testing.T) {
	t.Parallel()
	var d fields.Data
	dv := reflect.ValueOf(&d).Elem()
	fillNonZero(dv)

	inst := NewWithData(d)

	iv := reflect.ValueOf(inst).Elem()
	for i := 0; i < dv.NumField(); i++ {
		f := dv.Type().Field(i)
		require.False(t, dv.Field(i).IsZero(), "the fixture left %s zero", f.Name)
		got := iv.FieldByName(f.Name)
		require.True(t, got.IsValid(), "Instance does not promote %s", f.Name)
		require.Equal(t, dv.Field(i).Interface(), got.Interface(), "field %s did not round-trip", f.Name)
	}
}
