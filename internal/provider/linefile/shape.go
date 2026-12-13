package linefile

import (
	"encoding"
	"encoding/json"
	"reflect"
	"strings"
	"sync"
)

var shapes sync.Map

func shape(v any) string {
	t := reflect.TypeOf(v)
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if s, ok := shapes.Load(t); ok {
		return s.(string)
	}
	var b strings.Builder
	writeShape(&b, t, map[reflect.Type]bool{})
	s := digest([]byte(b.String()))
	shapes.Store(t, s)
	return s
}

var (
	jsonMarshaler = reflect.TypeFor[json.Marshaler]()
	textMarshaler = reflect.TypeFor[encoding.TextMarshaler]()
)

func writeShape(b *strings.Builder, t reflect.Type, open map[reflect.Type]bool) {
	if t.Kind() != reflect.Pointer && (t.Implements(jsonMarshaler) || t.Implements(textMarshaler) || reflect.PointerTo(t).Implements(jsonMarshaler)) {
		b.WriteString(t.PkgPath() + "." + t.Name())
		return
	}
	switch t.Kind() {
	case reflect.Pointer:
		b.WriteString("*")
		writeShape(b, t.Elem(), open)
	case reflect.Slice, reflect.Array:
		b.WriteString("[]")
		writeShape(b, t.Elem(), open)
	case reflect.Map:
		b.WriteString("map[")
		writeShape(b, t.Key(), open)
		b.WriteString("]")
		writeShape(b, t.Elem(), open)
	case reflect.Struct:
		if open[t] {
			b.WriteString("@" + t.PkgPath() + "." + t.Name())
			return
		}
		open[t] = true
		b.WriteString("{")
		for i := range t.NumField() {
			f := t.Field(i)
			if !f.IsExported() || f.Tag.Get("json") == "-" {
				continue
			}
			b.WriteString(f.Name + " " + string(f.Tag) + ":")
			writeShape(b, f.Type, open)
			b.WriteString(";")
		}
		b.WriteString("}")
		delete(open, t)
	default:
		b.WriteString(t.Kind().String())
	}
}
