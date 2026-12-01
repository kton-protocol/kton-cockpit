package config

// edit.go changes named values in cockpit.config.json and leaves everything else as the operator
// wrote it: other keys, their order, and keys this build does not know. Every command that writes
// configuration (keygen binding an identity, pin, trust, federation, config set) goes through it,
// so a command that sets one value cannot quietly drop another.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
)

// Edit is one change to a configuration document: bytes in, bytes out.
type Edit func([]byte) ([]byte, error)

type member struct {
	key string
	val json.RawMessage
}

// jsonObject is a JSON object that keeps its members in order.
type jsonObject []member

func parseObject(b []byte) (jsonObject, error) {
	dec := json.NewDecoder(bytes.NewReader(b))
	if t, err := dec.Token(); err != nil || t != json.Delim('{') {
		return nil, fmt.Errorf("not a JSON jsonObject")
	}
	var o jsonObject
	for dec.More() {
		t, err := dec.Token()
		if err != nil {
			return nil, err
		}
		var v json.RawMessage
		if err := dec.Decode(&v); err != nil {
			return nil, err
		}
		o = append(o, member{t.(string), v})
	}
	return o, nil
}

func (o jsonObject) marshal() ([]byte, error) {
	var buf bytes.Buffer
	buf.WriteString("{")
	for i, m := range o {
		if i > 0 {
			buf.WriteString(",")
		}
		k, _ := json.Marshal(m.key)
		buf.WriteString(string(k) + ":")
		buf.Write(m.val)
	}
	buf.WriteString("}")
	return buf.Bytes(), nil
}

// SetPath puts value at path, creating jsonObjects on the way; an existing member keeps its place.
func SetPath(doc []byte, path []string, value any) ([]byte, error) {
	o, err := parseObject(doc)
	if err != nil {
		return nil, err
	}
	var v json.RawMessage
	if len(path) == 1 {
		if v, err = json.Marshal(value); err != nil {
			return nil, err
		}
	} else {
		inner := []byte("{}")
		for _, m := range o {
			if m.key == path[0] && bytes.HasPrefix(bytes.TrimSpace(m.val), []byte("{")) {
				inner = m.val
			}
		}
		if v, err = SetPath(inner, path[1:], value); err != nil {
			return nil, err
		}
	}
	for i := range o {
		if o[i].key == path[0] {
			o[i].val = v
			return o.marshal()
		}
	}
	return append(o, member{path[0], v}).marshal()
}

// EditFile applies the edits to the file in order and writes it back indented as init writes it.
func EditFile(cfgPath string, edits ...Edit) error {
	b, err := os.ReadFile(cfgPath)
	if err != nil {
		return err
	}
	for _, e := range edits {
		if b, err = e(b); err != nil {
			return fmt.Errorf("%s: %w", cfgPath, err)
		}
	}
	var out bytes.Buffer
	if err := json.Indent(&out, b, "", "  "); err != nil {
		return err
	}
	out.WriteString("\n")
	return os.WriteFile(cfgPath, out.Bytes(), 0o644)
}

// Set is the Edit that puts value at path.
func Set(path []string, value any) Edit {
	return func(b []byte) ([]byte, error) { return SetPath(b, path, value) }
}

// Unset is the Edit that removes the member at path.
func Unset(path []string) Edit {
	return func(b []byte) ([]byte, error) { return UnsetPath(b, path) }
}

// GetPath returns the value at path, and whether there is one.
func GetPath(doc []byte, path []string) (json.RawMessage, bool) {
	cur := json.RawMessage(doc)
	for _, k := range path {
		o, err := parseObject(cur)
		if err != nil {
			return nil, false
		}
		found := false
		for _, m := range o {
			if m.key == k {
				cur, found = m.val, true
			}
		}
		if !found {
			return nil, false
		}
	}
	return cur, true
}

// UnsetPath removes the member at path; a path that is not there leaves the document as it was.
func UnsetPath(doc []byte, path []string) ([]byte, error) {
	o, err := parseObject(doc)
	if err != nil {
		return nil, err
	}
	for i := range o {
		if o[i].key != path[0] {
			continue
		}
		if len(path) == 1 {
			return append(o[:i:i], o[i+1:]...).marshal()
		}
		v, err := UnsetPath(o[i].val, path[1:])
		if err != nil {
			return nil, err
		}
		o[i].val = v
		return o.marshal()
	}
	return doc, nil
}
