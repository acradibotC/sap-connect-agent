package hub

import (
	"encoding"
	"encoding/json"
	"reflect"
)

// The page reads every list and map it is sent as one, and Go encodes a nil
// slice or map as null: a new machine (no connection, no project, no vsp
// server in ~/.claude.json) then breaks the page on its first .map or .sort.
// noNulls answers a copy of v in which every nil slice and map is empty, so
// the page always gets [] and {}. The value given is not changed.

var (
	jsonMarshaler = reflect.TypeFor[json.Marshaler]()
	textMarshaler = reflect.TypeFor[encoding.TextMarshaler]()
)

const noNullsDepth = 32

func noNulls(v any) any {
	rv := reflect.ValueOf(v)
	if !rv.IsValid() {
		return v
	}
	cp := reflect.New(rv.Type()).Elem()
	cp.Set(rv)
	fillEmpty(cp, 0)
	return cp.Interface()
}

// marshalsItself is true for a type that writes its own JSON (time.Time,
// json.RawMessage): its fields and bytes are left as they are.
func marshalsItself(t reflect.Type) bool {
	return t.Implements(jsonMarshaler) || t.Implements(textMarshaler) ||
		reflect.PointerTo(t).Implements(jsonMarshaler) || reflect.PointerTo(t).Implements(textMarshaler)
}

// fillEmpty replaces nil slices and maps in v, which must be settable, with
// empty ones. What v points to or shares is copied first, never changed.
func fillEmpty(v reflect.Value, depth int) {
	if depth > noNullsDepth || !v.CanSet() || marshalsItself(v.Type()) {
		return
	}
	switch v.Kind() {
	case reflect.Pointer:
		if v.IsNil() {
			return
		}
		n := reflect.New(v.Type().Elem())
		n.Elem().Set(v.Elem())
		fillEmpty(n.Elem(), depth+1)
		v.Set(n)
	case reflect.Interface:
		if v.IsNil() {
			return
		}
		inner := v.Elem()
		cp := reflect.New(inner.Type()).Elem()
		cp.Set(inner)
		fillEmpty(cp, depth+1)
		v.Set(cp)
	case reflect.Struct:
		t := v.Type()
		for i := range v.NumField() {
			if t.Field(i).IsExported() {
				fillEmpty(v.Field(i), depth+1)
			}
		}
	case reflect.Slice:
		if v.IsNil() {
			v.Set(reflect.MakeSlice(v.Type(), 0, 0))
			return
		}
		if v.Type().Elem().Kind() == reflect.Uint8 {
			return // bytes: encoded as base64, never a list
		}
		n := reflect.MakeSlice(v.Type(), v.Len(), v.Len())
		reflect.Copy(n, v)
		for i := range n.Len() {
			fillEmpty(n.Index(i), depth+1)
		}
		v.Set(n)
	case reflect.Array:
		for i := range v.Len() {
			fillEmpty(v.Index(i), depth+1)
		}
	case reflect.Map:
		if v.IsNil() {
			v.Set(reflect.MakeMap(v.Type()))
			return
		}
		n := reflect.MakeMapWithSize(v.Type(), v.Len())
		it := v.MapRange()
		for it.Next() {
			val := reflect.New(v.Type().Elem()).Elem()
			val.Set(it.Value())
			fillEmpty(val, depth+1)
			n.SetMapIndex(it.Key(), val)
		}
		v.Set(n)
	}
}
