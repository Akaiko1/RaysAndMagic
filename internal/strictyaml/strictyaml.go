// Package strictyaml is the one decoder for authored YAML: a field the target
// does not declare, or a second document, fails the load. A typo in content
// must stop the boot, never switch a mechanic off silently.
package strictyaml

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// Decode reads one YAML document into out. An empty input decodes to the zero
// value.
func Decode(data []byte, out any) error {
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(out); err != nil {
		if errors.Is(err, io.EOF) {
			return nil
		}
		return err
	}
	var extra yaml.Node
	if err := dec.Decode(&extra); !errors.Is(err, io.EOF) {
		return fmt.Errorf("expected one YAML document")
	}
	return nil
}

// DecodeComplete is Decode for a settings file that sets every key its struct
// declares: a missing key, or one left without a value ("key:" or "~"), fails
// the load by its dotted path, so no zero value can stand in for it. Keys
// tagged omitempty are optional. Only nested structs
// are walked; map and list entries are data with their own checks, and a type
// with its own UnmarshalYAML owns its shape.
func DecodeComplete(data []byte, out any) error {
	if err := Decode(data, out); err != nil {
		return err
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return err
	}
	var root *yaml.Node
	if len(doc.Content) > 0 {
		root = doc.Content[0]
	}
	return requireKeys("", reflect.TypeOf(out), root)
}

var unmarshalerType = reflect.TypeFor[yaml.Unmarshaler]()

func requireKeys(path string, t reflect.Type, node *yaml.Node) error {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t.Kind() != reflect.Struct || reflect.PointerTo(t).Implements(unmarshalerType) {
		return nil
	}
	keys := map[string]*yaml.Node{}
	mappingKeys(node, keys)
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		name, rest, _ := strings.Cut(f.Tag.Get("yaml"), ",")
		if !f.IsExported() || name == "-" {
			continue
		}
		opts := strings.Split(rest, ",")
		if slices.Contains(opts, "inline") {
			if err := requireKeys(path, f.Type, node); err != nil {
				return err
			}
			continue
		}
		if name == "" {
			name = strings.ToLower(f.Name)
		}
		key := name
		if path != "" {
			key = path + "." + name
		}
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

func isNull(n *yaml.Node) bool {
	for n != nil && n.Kind == yaml.AliasNode {
		n = n.Alias
	}
	return n == nil || n.Kind == yaml.ScalarNode && n.Tag == "!!null"
}

// mappingKeys adds the keys a mapping sets, merged ones ("<<") included: a
// key written in the mapping wins over a merged one, an earlier merge source
// over a later one.
func mappingKeys(node *yaml.Node, keys map[string]*yaml.Node) {
	for node != nil && node.Kind == yaml.AliasNode {
		node = node.Alias
	}
	if node == nil || node.Kind != yaml.MappingNode {
		return
	}
	for i := 0; i+1 < len(node.Content); i += 2 {
		key, value := node.Content[i].Value, node.Content[i+1]
		if key != "<<" {
			keys[key] = value
			continue
		}
		sources := []*yaml.Node{value}
		if value.Kind == yaml.SequenceNode {
			sources = value.Content
		}
		for _, source := range sources {
			merged := map[string]*yaml.Node{}
			mappingKeys(source, merged)
			for k, v := range merged {
				if _, set := keys[k]; !set {
					keys[k] = v
				}
			}
		}
	}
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
