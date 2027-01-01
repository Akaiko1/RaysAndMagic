package config

import (
	"fmt"
	"math"
	"os"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"

	"ugataima/internal/strictyaml"
)

// ruleFile is a file of required rule numbers (balance.yaml, skills.yaml):
// built into the binary so tests and tools run without the asset directory,
// and replaced at boot by the asset directory's copy. Every number is
// required and positive (requirePositive); check adds the file's own limits.
type ruleFile[T any] struct {
	check func(*T) error
	value atomic.Pointer[T]
}

// newRuleFile parses the built-in copy; a broken one is a build bug.
func newRuleFile[T any](path string, builtIn []byte, check func(*T) error) *ruleFile[T] {
	f := &ruleFile[T]{check: check}
	v, err := f.parse(builtIn)
	if err != nil {
		panic(fmt.Sprintf("built-in %s: %v", path, err))
	}
	f.value.Store(v)
	return f
}

// load replaces the loaded copy with the file at path; a bad file fails with
// the path and the key and leaves the loaded copy in place.
func (f *ruleFile[T]) load(path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	v, err := f.parse(data)
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	f.value.Store(v)
	return nil
}

func (f *ruleFile[T]) parse(data []byte) (*T, error) {
	var v T
	if err := strictyaml.Decode(data, &v); err != nil {
		return nil, err
	}
	if err := requirePositive("", reflect.ValueOf(v)); err != nil {
		return nil, err
	}
	if err := f.check(&v); err != nil {
		return nil, err
	}
	return &v, nil
}

// IsProbability reports whether an authored chance lies in [0,1]; NaN and
// infinities fail.
func IsProbability(p float64) bool { return p >= 0 && p <= 1 }

// requirePositive fails on the first key that is missing, zero, negative or
// not finite: every rule number is required and positive, every list and map
// non-empty. A mastery ladder (Tiers) has four values that never fall, start
// at zero or more and end above zero. A switch is a *bool: false is a value, a
// missing key is not.
func requirePositive(path string, v reflect.Value) error {
	bad := func() error { return fmt.Errorf("%s must be set and positive", path) }
	if t, ok := v.Interface().(Tiers); ok {
		if len(t) != 4 || t[0] < 0 || !slices.IsSorted(t) || t[3] <= 0 {
			return fmt.Errorf("%s needs four rising values (Novice, Expert, Master, Grandmaster), at least 0, the last above 0", path)
		}
		return nil
	}
	switch v.Kind() {
	case reflect.Bool:
		return fmt.Errorf("%s must be a *bool, or a missing key reads as false", path)
	case reflect.Pointer:
		if v.IsNil() {
			return fmt.Errorf("%s must be set", path)
		}
		if v.Elem().Kind() != reflect.Bool {
			return requirePositive(path, v.Elem())
		}
	case reflect.Map:
		if v.Len() == 0 {
			return bad()
		}
		for _, k := range v.MapKeys() {
			if err := requirePositive(fmt.Sprintf("%s.%v", path, k), v.MapIndex(k)); err != nil {
				return err
			}
		}
	case reflect.Struct:
		for i := range v.NumField() {
			key, _, _ := strings.Cut(v.Type().Field(i).Tag.Get("yaml"), ",")
			if path != "" {
				key = path + "." + key
			}
			if err := requirePositive(key, v.Field(i)); err != nil {
				return err
			}
		}
	case reflect.Slice:
		if v.Len() == 0 {
			return bad()
		}
		for i := range v.Len() {
			if err := requirePositive(fmt.Sprintf("%s[%d]", path, i), v.Index(i)); err != nil {
				return err
			}
		}
	case reflect.Int:
		if v.Int() <= 0 {
			return bad()
		}
	case reflect.Float64:
		if f := v.Float(); !(f > 0) || math.IsInf(f, 0) {
			return bad()
		}
	case reflect.String:
		if strings.TrimSpace(v.String()) == "" {
			return bad()
		}
	}
	return nil
}
