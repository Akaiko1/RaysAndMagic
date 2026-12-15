package testutil

import (
	"fmt"
	"maps"
	"reflect"
	"sync"

	"ugataima/internal/strictyaml"
)

// DecodeCache reuses checked strict YAML decodes into fresh targets across
// a test binary; install it as strictyaml.DecodeCache before any decode runs.
// Loaders still validate, index and publish what they get; only the parse is
// skipped. A value with private state or unsupported kinds is decoded every
// time and listed by Skipped.
type DecodeCache struct {
	mu      sync.Mutex
	docs    map[strictyaml.CacheKey]reflect.Value // private prototypes, never handed out
	skipped map[reflect.Type]string
}

// NewDecodeCache returns an empty cache.
func NewDecodeCache() *DecodeCache {
	return &DecodeCache{docs: map[strictyaml.CacheKey]reflect.Value{}, skipped: map[reflect.Type]string{}}
}

// Get fills out with an independent copy of a remembered document.
func (c *DecodeCache) Get(key strictyaml.CacheKey, out any) bool {
	c.mu.Lock()
	prototype, ok := c.docs[key]
	c.mu.Unlock()
	if ok {
		// Prototypes are never mutated, so clone outside the lock: a custom
		// unmarshaler decodes its own sub-documents through this cache.
		CopyCatalog(reflect.ValueOf(out).Elem(), prototype.Elem())
	}
	return ok
}

// Put remembers a copy of out; a value a copy cannot reproduce is listed by
// Skipped instead.
func (c *DecodeCache) Put(key strictyaml.CacheKey, out any) {
	err := CheckCatalog(reflect.ValueOf(out))
	var prototype reflect.Value
	if err == nil {
		prototype = CloneCatalog(reflect.ValueOf(out))
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if err != nil {
		c.skipped[key.Type] = err.Error()
		return
	}
	c.docs[key] = prototype
}

// Skipped lists the decoded types that could not be cached, with the reason.
func (c *DecodeCache) Skipped() map[reflect.Type]string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return maps.Clone(c.skipped)
}

// CheckCatalog reports state a catalog copy would share or drop: a non-zero
// private field, a func, a channel. Check a prototype once, when it is
// stored; every copy taken from it afterwards skips the walk.
func CheckCatalog(v reflect.Value) error {
	switch v.Kind() {
	case reflect.Pointer, reflect.Interface:
		if v.IsNil() {
			return nil
		}
		return CheckCatalog(v.Elem())
	case reflect.Map:
		iter := v.MapRange()
		for iter.Next() {
			if err := CheckCatalog(iter.Key()); err != nil {
				return err
			}
			if err := CheckCatalog(iter.Value()); err != nil {
				return err
			}
		}
		return nil
	case reflect.Slice, reflect.Array:
		for i := 0; i < v.Len(); i++ {
			if err := CheckCatalog(v.Index(i)); err != nil {
				return err
			}
		}
		return nil
	case reflect.Struct:
		for i := 0; i < v.NumField(); i++ {
			if !v.Type().Field(i).IsExported() {
				if !v.Field(i).IsZero() {
					return fmt.Errorf("test catalog %s has private state in %s", v.Type(), v.Type().Field(i).Name)
				}
				continue
			}
			if err := CheckCatalog(v.Field(i)); err != nil {
				return err
			}
		}
		return nil
	case reflect.Bool, reflect.String, reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Float32, reflect.Float64:
		return nil
	default:
		return fmt.Errorf("unsupported test catalog field %s", v.Type())
	}
}

// CloneCatalog deep-copies checked catalog data.
func CloneCatalog(v reflect.Value) reflect.Value {
	out := reflect.New(v.Type()).Elem()
	CopyCatalog(out, v)
	return out
}

// CopyCatalog sets the addressable dst to a deep copy of checked src. A
// struct is copied whole, then only its reference-holding fields get their own
// copies; data without references is assigned as is.
func CopyCatalog(dst, src reflect.Value) {
	t := src.Type()
	if !holdsReferences(t) {
		dst.Set(src)
		return
	}
	switch src.Kind() {
	case reflect.Pointer:
		if src.IsNil() {
			dst.SetZero()
			return
		}
		p := reflect.New(t.Elem())
		CopyCatalog(p.Elem(), src.Elem())
		dst.Set(p)
	case reflect.Interface:
		if src.IsNil() {
			dst.SetZero()
			return
		}
		e := reflect.New(src.Elem().Type()).Elem()
		CopyCatalog(e, src.Elem())
		dst.Set(e)
	case reflect.Map:
		if src.IsNil() {
			dst.SetZero()
			return
		}
		m := reflect.MakeMapWithSize(t, src.Len())
		deepKey, deepElem := holdsReferences(t.Key()), holdsReferences(t.Elem())
		key, elem := reflect.New(t.Key()).Elem(), reflect.New(t.Elem()).Elem()
		iter := src.MapRange()
		for iter.Next() {
			k, e := iter.Key(), iter.Value()
			if deepKey {
				CopyCatalog(key, k)
				k = key
			}
			if deepElem {
				CopyCatalog(elem, e)
				e = elem
			}
			m.SetMapIndex(k, e) // stores a copy: key and elem are reused
		}
		dst.Set(m)
	case reflect.Slice:
		if src.IsNil() {
			dst.SetZero()
			return
		}
		s := reflect.MakeSlice(t, src.Len(), src.Len())
		for i := 0; i < src.Len(); i++ {
			CopyCatalog(s.Index(i), src.Index(i))
		}
		dst.Set(s)
	case reflect.Array:
		dst.Set(src)
		for i := 0; i < src.Len(); i++ {
			CopyCatalog(dst.Index(i), src.Index(i))
		}
	case reflect.Struct:
		dst.Set(src)
		for _, i := range referenceFields(t) {
			CopyCatalog(dst.Field(i), src.Field(i))
		}
	}
}

var (
	typeHoldsReferences sync.Map // reflect.Type -> bool
	typeReferenceFields sync.Map // reflect.Type -> []int
)

// holdsReferences reports whether a value of t can share memory with its copy
// through an exported path. Private fields are zero in checked data.
func holdsReferences(t reflect.Type) bool {
	if known, ok := typeHoldsReferences.Load(t); ok {
		return known.(bool)
	}
	// Only arrays and structs recurse here, and a Go type cannot contain
	// itself by value, so the walk ends without a provisional entry.
	holds := false
	switch t.Kind() {
	case reflect.Pointer, reflect.Map, reflect.Slice, reflect.Interface:
		holds = true
	case reflect.Array:
		holds = holdsReferences(t.Elem())
	case reflect.Struct:
		holds = len(referenceFields(t)) > 0
	}
	typeHoldsReferences.Store(t, holds)
	return holds
}

// referenceFields lists the exported fields of struct t that hold references.
func referenceFields(t reflect.Type) []int {
	if known, ok := typeReferenceFields.Load(t); ok {
		return known.([]int)
	}
	var fields []int
	for i := 0; i < t.NumField(); i++ {
		if f := t.Field(i); f.IsExported() && holdsReferences(f.Type) {
			fields = append(fields, i)
		}
	}
	typeReferenceFields.Store(t, fields)
	return fields
}
