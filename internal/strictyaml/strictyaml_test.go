package strictyaml

import (
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

type entry struct {
	Name string `yaml:"name"`
	Hp   int    `yaml:"hp"`
}

// keyedCatalog mirrors the NPC catalog: a custom unmarshaler decoding each
// entry from its own node.
type keyedCatalog struct{ Entries map[string]entry }

func (c *keyedCatalog) UnmarshalYAML(node *yaml.Node) error {
	var src struct {
		Entries map[string]yaml.Node `yaml:"entries"`
	}
	if err := DecodeNode(node, &src); err != nil {
		return err
	}
	c.Entries = map[string]entry{}
	for k, n := range src.Entries {
		var e entry
		if err := DecodeNode(&n, &e); err != nil {
			return err
		}
		c.Entries[k] = e
	}
	return nil
}

// mergeDoc holds float values an int map, a struct and a key alias can borrow.
type mergeDoc struct {
	Label     string             `yaml:"label,omitempty"`
	Floats    map[string]float64 `yaml:"floats,omitempty"`
	Ints      map[string]int     `yaml:"ints,omitempty"`
	FloatKeys map[int]float64    `yaml:"float_keys,omitempty"`
	IntKeys   map[int]int        `yaml:"int_keys,omitempty"`
	Mid       map[string]float64 `yaml:"mid,omitempty"`
	Entry     entry              `yaml:"entry,omitempty"`
}

func TestDecodeRules(t *testing.T) {
	cases := []struct {
		name, doc, wantErr string
		into               func() any
	}{
		{"known fields", "name: a\nhp: 3\n", "", func() any { return &entry{} }},
		{"empty document", "", "", func() any { return &entry{} }},
		{"unknown field", "name: a\nhpp: 3\n", "hpp", func() any { return &entry{} }},
		{"second document", "name: a\n---\nname: b\n", "one YAML document", func() any { return &entry{} }},
		{"custom unmarshaler stays strict", "entries:\n  a: {name: a, hpp: 1}\n", "hpp", func() any { return &keyedCatalog{} }},
		{"custom unmarshaler rejects unknown top-level key", "entries: {}\nextra: 1\n", "extra", func() any { return &keyedCatalog{} }},
		{"alias to another entry's anchor", "entries:\n  a: &base {name: a, hp: 2}\n  b: *base\n", "", func() any { return &keyedCatalog{} }},
		{"merge from another entry", "entries:\n  a: &base {name: a, hp: 2}\n  b:\n    <<: *base\n    name: b\n", "", func() any { return &keyedCatalog{} }},
		{"typo beside a merge", "entries:\n  a: &base {name: a, hp: 2}\n  b:\n    <<: *base\n    nmae: b\n", "nmae", func() any { return &keyedCatalog{} }},
		{"typo names its line in the file", "entries:\n  a: {name: a, hp: 1}\n  b:\n    name: b\n    hpp: 2\n", "line 5: field hpp", func() any { return &keyedCatalog{} }},
		{"anchor holding its own alias", "entries:\n  a: &x {name: a, hp: 1, more: *x}\n", "contains itself", func() any { return &keyedCatalog{} }},
		{"fraction into an int", "name: a\nhp: 2.5\n", "line 2: hp: 2.5 is not a whole number", func() any { return &entry{} }},
		{"whole float into an int", "name: a\nhp: 2.0\n", "", func() any { return &entry{} }},
		{"exponent fraction into an int", "hp: 25e-1\n", "hp: 25e-1 is not", func() any { return &entry{} }},
		{"fraction in a list of ints", "- 1\n- 1.5\n", "[1]: 1.5", func() any { return &[]int{} }},
		{"fraction in a map value", "a: {name: a, hp: 0.5}\n", "a.hp: 0.5", func() any { return &map[string]entry{} }},
		{"fraction as an int map key", "1.5: x\n", "1.5 is not a whole number", func() any { return &map[int]string{} }},
		{"fraction through a merge into a map", "floats: &f {a: 1.5}\nints: {<<: *f}\n", "ints.a: 1.5", func() any { return &mergeDoc{} }},
		{"merged fraction overridden in a map", "floats: &f {a: 1.5}\nints: {<<: *f, a: 2}\n", "", func() any { return &mergeDoc{} }},
		{"merged fraction overridden by an equal int key", "float_keys: &f {1: 1.5}\nint_keys: {<<: *f, 01: 2}\n", "", func() any { return &mergeDoc{} }},
		{"merged fraction beside another int key", "float_keys: &f {1: 1.5}\nint_keys: {<<: *f, 2: 2}\n", "int_keys.1: 1.5", func() any { return &mergeDoc{} }},
		{"merged fraction past a local float key", "float_keys: &f {1: 1.5}\nint_keys: {1.0: 2, <<: *f}\n", "int_keys.1: 1.5", func() any { return &mergeDoc{} }},
		{"fraction in a nested merge", "floats: &a {b: 1.5}\nmid: &m {<<: *a}\nints: {<<: *m}\n", "ints.b: 1.5", func() any { return &mergeDoc{} }},
		{"fraction through a merge into a struct", "floats: &f {hp: 1.5}\nentry: {<<: *f, name: a}\n", "entry.hp: 1.5", func() any { return &mergeDoc{} }},
		{"merged fraction overridden in a struct", "floats: &f {hp: 1.5}\nentry: {<<: *f, hp: 2}\n", "", func() any { return &mergeDoc{} }},
		{"fraction behind an aliased key", "label: &k hp\nentry: {*k : 1.5}\n", "entry.hp: 1.5", func() any { return &mergeDoc{} }},
		{"fraction below float precision", "hp: 2.0000000000000001\n", "is not a whole number", func() any { return &entry{} }},
		{"fraction past exponent overflow", "hp: 1.1e-9223372036854775808\n", "is not a whole number", func() any { return &entry{} }},
		{"fraction behind a binary field name", "!!binary aHA=: 2.5\n", "hp: 2.5", func() any { return &entry{} }},
		{"fraction behind a merge-tagged field name", "!!merge hp: 2.5\n", "hp: 2.5", func() any { return &entry{} }},
		{"whole decimal with an exponent", "hp: 1.5e1\n", "", func() any { return &entry{} }},
		{"fraction inside a custom unmarshaler names its file line", "entries:\n  a: {name: a, hp: 1}\n  b:\n    name: b\n    hp: 3.5\n", "line 5: hp: 3.5", func() any { return &keyedCatalog{} }},
		{"fraction into a float stays", "turn: 0.5\ntable: {}\n", "", func() any { return &completeView{} }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := Decode([]byte(tc.doc), tc.into())
			switch {
			case tc.wantErr == "" && err != nil:
				t.Fatalf("unexpected error: %v", err)
			case tc.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tc.wantErr)):
				t.Fatalf("error %v, want one naming %q", err, tc.wantErr)
			}
		})
	}
}

func TestDecodeNodeResolvesAliasValues(t *testing.T) {
	var c keyedCatalog
	doc := "entries:\n  a: &base {name: a, hp: 2}\n  b:\n    <<: *base\n    name: b\n"
	if err := Decode([]byte(doc), &c); err != nil {
		t.Fatal(err)
	}
	if got := c.Entries["b"]; got != (entry{Name: "b", Hp: 2}) {
		t.Fatalf("merged entry = %+v, want name b with the anchor's hp 2", got)
	}
	if got := c.Entries["a"]; got != (entry{Name: "a", Hp: 2}) {
		t.Fatalf("anchor entry = %+v", got)
	}
}

type completeView struct {
	Turn  float64          `yaml:"turn"`
	Tint  float64          `yaml:"tint,omitempty"`
	Table map[string]entry `yaml:"table"`
}

type completeSettings struct {
	On      bool         `yaml:"on"`
	View    completeView `yaml:"view"`
	Copy    completeView `yaml:"copy,omitempty"`
	Catalog keyedCatalog `yaml:"catalog"`
	Hidden  int          `yaml:"-"`
}

// A settings file sets every declared key; zero and false are values, an
// absent key is an error naming its path.
func TestDecodeCompleteRules(t *testing.T) {
	for _, tc := range []struct{ name, doc, wantErr string }{
		{"every key, zero values", "on: false\nview: {turn: 0, table: {}}\ncatalog: {entries: {}}\n", ""},
		{"omitempty key may be absent", "on: true\nview: {turn: 1, table: {a: {name: a}}}\ncatalog: {entries: {}}\n", ""},
		{"missing top-level bool", "view: {turn: 0, table: {}}\ncatalog: {entries: {}}\n", "on is missing"},
		{"key without a value", "on:\nview: {turn: 0, table: {}}\ncatalog: {entries: {}}\n", "on has no value"},
		{"tilde is no value", "on: true\nview: {turn: ~, table: {}}\ncatalog: {entries: {}}\n", "view.turn has no value"},
		{"omitempty key may be null", "on: true\nview: {turn: 1, tint: ~, table: {}}\ncatalog: {entries: {}}\n", ""},
		{"missing nested key", "on: true\nview: {table: {}}\ncatalog: {entries: {}}\n", "view.turn is missing"},
		{"missing block", "on: true\ncatalog: {entries: {}}\n", "view is missing"},
		{"merged keys count", "on: true\nview: &v {turn: 1, table: {}}\ncopy: {<<: *v}\ncatalog: {entries: {}}\n", ""},
		{"present optional block is complete", "on: true\nview: {turn: 1, table: {}}\ncopy: {table: {}}\ncatalog: {entries: {}}\n", "copy.turn is missing"},
		{"unknown key still fails", "on: true\nview: {turn: 0, table: {}, tunr: 1}\ncatalog: {entries: {}}\n", "tunr"},
		{"empty document", "", "on is missing"},
		{"aliased key counts", "on: true\nview: {table: {}, &t turn: 1}\ncatalog: {entries: {}}\ncopy: {table: {}, *t : 2}\n", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := DecodeComplete([]byte(tc.doc), &completeSettings{})
			switch {
			case tc.wantErr == "" && err != nil:
				t.Fatalf("unexpected error: %v", err)
			case tc.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tc.wantErr)):
				t.Fatalf("error %v, want one naming %q", err, tc.wantErr)
			}
		})
	}
}
