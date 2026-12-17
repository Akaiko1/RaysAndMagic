// Package strictyaml is the one decoder for authored YAML: a field the target
// does not declare, or a second document, fails the load. A typo in content
// must stop the boot, never switch a mechanic off silently.
package strictyaml

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"maps"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// Decode reads one YAML document into out. An empty input decodes to the zero
// value. A fractional number written for an integer field fails the load:
// yaml.v3 alone would truncate 2.5 to 2.
func Decode(data []byte, out any) error {
	return decode(data, out, false)
}

// CacheKey names a checked document: target type, check set and content.
type CacheKey struct {
	Type     reflect.Type
	Complete bool
	Sum      [sha256.Size]byte
}

// Test-only: DecodeCache lets a test binary decode a catalog it reloads per
// test once. Production leaves it nil; a test package installs it before any
// decode runs and never swaps it.
var DecodeCache interface {
	// Get fills out with an independent copy of a remembered document.
	Get(key CacheKey, out any) bool
	// Put remembers out after every check passed.
	Put(key CacheKey, out any)
}

// decode is the typed strict decode, then the node checks: whole numbers, and
// with complete every required key.
func decode(data []byte, out any, complete bool) error {
	cache, key := DecodeCache, CacheKey{}
	if cache != nil && freshTarget(out) {
		key = CacheKey{reflect.TypeOf(out), complete, sha256.Sum256(data)}
		if cache.Get(key, out) {
			return nil
		}
	} else {
		cache = nil
	}
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	empty := false
	if err := dec.Decode(out); err != nil {
		if !errors.Is(err, io.EOF) {
			return err
		}
		empty = true
	} else {
		var extra yaml.Node
		if err := dec.Decode(&extra); !errors.Is(err, io.EOF) {
			return fmt.Errorf("expected one YAML document")
		}
	}
	var root *yaml.Node
	if !empty {
		var doc yaml.Node
		if err := yaml.Unmarshal(data, &doc); err != nil {
			return err
		}
		if len(doc.Content) > 0 {
			root = doc.Content[0]
		}
	}
	t := reflect.TypeOf(out)
	if err := wholeNumbers("", t, root); err != nil {
		return err
	}
	if complete {
		if err := requireKeys("", t, root); err != nil {
			return err
		}
	}
	if cache != nil {
		cache.Put(key, out)
	}
	return nil
}

// freshTarget reports a non-nil pointer to a zero value: what decodes into it
// depends on the bytes alone.
func freshTarget(out any) bool {
	v := reflect.ValueOf(out)
	return v.Kind() == reflect.Pointer && !v.IsNil() && v.Elem().IsZero()
}

// DecodeComplete is Decode for a settings file that sets every key its struct
// declares: a missing key, or one left without a value ("key:" or "~"), fails
// the load by its dotted path, so no zero value can stand in for it. Keys
// tagged omitempty are optional. Nested structs and the structs a map holds
// are walked; list entries are data with their own checks, and a type with its
// own UnmarshalYAML owns its shape.
func DecodeComplete(data []byte, out any) error {
	return decode(data, out, true)
}

var (
	unmarshalerType = reflect.TypeFor[yaml.Unmarshaler]()
	nodeType        = reflect.TypeFor[yaml.Node]()
	anyType         = reflect.TypeFor[any]()
	stringType      = reflect.TypeFor[string]()
)

func requireKeys(path string, t reflect.Type, node *yaml.Node) error {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if reflect.PointerTo(t).Implements(unmarshalerType) {
		return nil
	}
	keys := mappingKeys(node)
	if t.Kind() == reflect.Map {
		for _, name := range slices.Sorted(maps.Keys(keys)) {
			if err := requireKeys(joinPath(path, name), t.Elem(), keys[name]); err != nil {
				return err
			}
		}
		return nil
	}
	if t.Kind() != reflect.Struct {
		return nil
	}
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		name, opts, read := fieldKey(f)
		if !read {
			continue
		}
		if slices.Contains(opts, "inline") {
			if !slices.Contains(opts, "omitempty") {
				if err := requireKeys(path, f.Type, node); err != nil {
					return err
				}
			}
			continue
		}
		key := joinPath(path, name)
		value, ok := keys[name]
		if !ok || isNull(value) {
			if slices.Contains(opts, "omitempty") {
				continue
			}
			if ok {
				return fmt.Errorf("%s has no value", key)
			}
			return fmt.Errorf("%s is missing", key)
		}
		if err := requireKeys(key, f.Type, value); err != nil {
			return err
		}
	}
	return nil
}

// fieldKey is the mapping key yaml.v3 reads a struct field from, with its
// tag options; read is false for a field yaml never fills.
func fieldKey(f reflect.StructField) (name string, opts []string, read bool) {
	name, rest, _ := strings.Cut(f.Tag.Get("yaml"), ",")
	if !f.IsExported() || name == "-" {
		return "", nil, false
	}
	if name == "" {
		name = strings.ToLower(f.Name)
	}
	return name, strings.Split(rest, ","), true
}

func joinPath(path, key string) string {
	if path == "" {
		return key
	}
	return path + "." + key
}

// wholeNumbers fails a fractional number written for an integer field, by
// line and path. A type with its own UnmarshalYAML, or a raw yaml.Node, is
// checked when it is decoded through DecodeNode.
func wholeNumbers(path string, t reflect.Type, node *yaml.Node) error {
	node = resolveAlias(node)
	for t != nil && t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if node == nil || t == nil || t == nodeType || reflect.PointerTo(t).Implements(unmarshalerType) {
		return nil
	}
	switch t.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		if node.Kind == yaml.ScalarNode && node.ShortTag() == "!!float" && !isWhole(node.Value) {
			if path == "" {
				path = "document"
			}
			return &yaml.TypeError{Errors: []string{
				fmt.Sprintf("line %d: %s: %s is not a whole number", node.Line, path, node.Value)}}
		}
	case reflect.Struct:
		keys := mappingKeys(node)
		for i := 0; i < t.NumField(); i++ {
			f := t.Field(i)
			name, opts, read := fieldKey(f)
			if !read {
				continue
			}
			var err error
			if slices.Contains(opts, "inline") {
				err = wholeNumbers(path, f.Type, node)
			} else if value, ok := keys[name]; ok {
				err = wholeNumbers(joinPath(path, name), f.Type, value)
			}
			if err != nil {
				return err
			}
		}
	case reflect.Map:
		for _, pair := range mappingPairs(node, t.Key()) {
			key, value := pair[0], pair[1]
			if err := wholeNumbers(path, t.Key(), key); err != nil {
				return err
			}
			if err := wholeNumbers(joinPath(path, key.Value), t.Elem(), value); err != nil {
				return err
			}
		}
	case reflect.Slice, reflect.Array:
		if node.Kind != yaml.SequenceNode {
			return nil
		}
		for i, item := range node.Content {
			if err := wholeNumbers(fmt.Sprintf("%s[%d]", path, i), t.Elem(), item); err != nil {
				return err
			}
		}
	}
	return nil
}

// isWhole reports whether a YAML decimal names an integer exactly, read from
// its digits: 2.0 and 1.5e1 are whole; 2.5, 15e-1 and 2.0000000000000001 are
// not (a float64 would round the last one to 2). .inf and .nan are not.
func isWhole(value string) bool {
	mantissa, exp := strings.TrimLeft(strings.ReplaceAll(value, "_", ""), "+-"), 0
	if i := strings.IndexAny(mantissa, "eE"); i >= 0 {
		e, err := strconv.Atoi(mantissa[i+1:])
		if err != nil {
			return false
		}
		mantissa, exp = mantissa[:i], e
	}
	whole, frac, _ := strings.Cut(mantissa, ".")
	all := whole + frac
	if all == "" || strings.Trim(all, "0123456789") != "" {
		return false
	}
	digits := strings.TrimRight(all, "0")
	return digits == "" || exp >= len(digits)-len(whole)
}

func isNull(n *yaml.Node) bool {
	n = resolveAlias(n)
	return n == nil || n.Kind == yaml.ScalarNode && n.Tag == "!!null"
}

// mappingPairs is the key and value nodes a mapping sets as yaml.v3 decodes
// it into a map with key type kt (string for a struct), aliases resolved: the
// mapping's own keys, then each merge ("<<") source's keys no earlier key
// set, a source's nested merges after its own keys. Like yaml.v3, it tells an
// own key by its inferred value and a merged key by its value as kt, so a
// local 1.0 does not hide a merged 1 in a map[int].
func mappingPairs(node *yaml.Node, kt reflect.Type) [][2]*yaml.Node {
	pairs, merges := splitMapping(node)
	if len(merges) == 0 {
		return pairs
	}
	seen := map[string]bool{}
	for _, p := range pairs {
		seen[keyID(p[0], anyType)] = true
	}
	var add func(source *yaml.Node)
	add = func(source *yaml.Node) {
		own, nested := splitMapping(source)
		for _, p := range own {
			if id := keyID(p[0], kt); !seen[id] {
				seen[id] = true
				pairs = append(pairs, p)
			}
		}
		for _, m := range nested {
			mergeSources(m, add)
		}
	}
	for _, m := range merges {
		mergeSources(m, add)
	}
	return pairs
}

// splitMapping is a mapping's own key and value nodes and its merge values.
func splitMapping(node *yaml.Node) (own [][2]*yaml.Node, merges []*yaml.Node) {
	node = resolveAlias(node)
	if node == nil || node.Kind != yaml.MappingNode {
		return nil, nil
	}
	for i := 0; i+1 < len(node.Content); i += 2 {
		key, value := node.Content[i], node.Content[i+1]
		if isMergeKey(key) {
			merges = append(merges, value)
		} else if key = resolveAlias(key); key != nil {
			own = append(own, [2]*yaml.Node{key, value})
		}
	}
	return own, merges
}

// isMergeKey is yaml.v3's merge-key test (decode.go isMerge): a "<<" scalar,
// untagged or tagged !!merge. An alias, a quoted "<<" (tagged !!str) or
// "!!merge hp" is an ordinary key.
func isMergeKey(n *yaml.Node) bool {
	return n.Kind == yaml.ScalarNode && n.Value == "<<" && (n.Tag == "" || n.Tag == "!" || n.ShortTag() == "!!merge")
}

// mergeSources calls add for each mapping a merge value names, in order.
func mergeSources(value *yaml.Node, add func(*yaml.Node)) {
	value = resolveAlias(value)
	if value != nil && value.Kind == yaml.SequenceNode {
		for _, source := range value.Content {
			add(resolveAlias(source))
		}
		return
	}
	add(value)
}

// keyID is a key node decoded as t, told apart by type and value.
func keyID(n *yaml.Node, t reflect.Type) string {
	v := reflect.New(t)
	if n.Decode(v.Interface()) != nil {
		return "\x00" + n.Value
	}
	return fmt.Sprintf("%T %#v", v.Elem().Interface(), v.Elem().Interface())
}

// mappingKeys is mappingPairs by field name, the key decoded as a string as
// yaml.v3 reads struct fields (a tagged key such as !!binary included).
func mappingKeys(node *yaml.Node) map[string]*yaml.Node {
	keys := map[string]*yaml.Node{}
	for _, pair := range mappingPairs(node, stringType) {
		name := pair[0].Value
		if pair[0].ShortTag() != "!!str" && pair[0].Decode(&name) != nil {
			name = pair[0].Value
		}
		keys[name] = pair[1]
	}
	return keys
}

func resolveAlias(n *yaml.Node) *yaml.Node {
	for n != nil && n.Kind == yaml.AliasNode {
		n = n.Alias
	}
	return n
}

// DecodeNode is Decode for a node a custom UnmarshalYAML holds: yaml.v3 drops
// KnownFields inside node.Decode, so the node is re-read strictly. Aliases are
// expanded first, as their anchors may sit outside the node; error lines are
// moved back from the re-read text to the node's own document.
func DecodeNode(node *yaml.Node, out any) error {
	expanded, err := expandAliases(node, map[*yaml.Node]bool{})
	if err != nil {
		return err
	}
	data, err := yaml.Marshal(expanded)
	if err != nil {
		return err
	}
	return documentLines(Decode(data, out), node.Line)
}

// expandAliases copies n with every alias replaced by its anchored value; an
// anchor holding its own alias is an error, not endless recursion. open is
// the set of anchors being expanded on the current path.
func expandAliases(n *yaml.Node, open map[*yaml.Node]bool) (*yaml.Node, error) {
	if n == nil {
		return nil, nil
	}
	if n.Kind == yaml.AliasNode && n.Alias != nil {
		if open[n.Alias] {
			return nil, fmt.Errorf("line %d: anchor %q contains itself", n.Line, n.Value)
		}
		open[n.Alias] = true
		defer delete(open, n.Alias)
		return expandAliases(n.Alias, open)
	}
	c := *n
	c.Anchor = ""
	c.Content = make([]*yaml.Node, len(n.Content))
	for i, child := range n.Content {
		expanded, err := expandAliases(child, open)
		if err != nil {
			return nil, err
		}
		c.Content[i] = expanded
	}
	return &c, nil
}

var lineRef = regexp.MustCompile(`^line (\d+):`)

// documentLines moves the "line N:" of a re-read node's type errors by the
// node's first line, so they point into the authored file.
func documentLines(err error, first int) error {
	var te *yaml.TypeError
	if first < 1 || !errors.As(err, &te) {
		return err
	}
	moved := &yaml.TypeError{Errors: make([]string, len(te.Errors))}
	for i, msg := range te.Errors {
		moved.Errors[i] = lineRef.ReplaceAllStringFunc(msg, func(ref string) string {
			n, _ := strconv.Atoi(ref[len("line ") : len(ref)-1])
			return fmt.Sprintf("line %d:", n+first-1)
		})
	}
	return moved
}
