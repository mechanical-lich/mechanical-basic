// Package stdlib holds the built-in string, collection and JSON functions.
//
// Values follow the interpreter's conventions: numbers are int or float64,
// arrays are []interface{} and maps are map[string]interface{}. String
// positions are 1-based, as in classic BASIC, and count characters rather
// than bytes.
package stdlib

import (
	"bytes"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/mechanical-lich/mechanical-basic/internal/cycle"
)

// Func is the signature shared with host-registered functions.
type Func = func(args ...interface{}) (interface{}, error)

// Functions returns every built-in by its lower-case name, including the
// QBasic-style aliases that end in "$".
func Functions() map[string]Func {
	fns := map[string]Func{
		// Strings
		"len":        Len,
		"mid":        Mid,
		"left":       Left,
		"right":      Right,
		"upper":      Upper,
		"lower":      Lower,
		"trim":       Trim,
		"ltrim":      LTrim,
		"rtrim":      RTrim,
		"instr":      Instr,
		"replace":    Replace,
		"split":      Split,
		"join":       Join,
		"startswith": StartsWith,
		"endswith":   EndsWith,
		"contains":   Contains,
		"str":        Str,
		"val":        Val,
		"chr":        Chr,
		"asc":        Asc,

		// Collections
		"push":   Push,
		"keys":   Keys,
		"values": Values,
		"has":    Has,
		"get":    Get,
		"remove": Remove,
		"isnull": IsNull,
		"typeof": TypeOf,

		// JSON
		"json_parse":     JSONParse,
		"json_stringify": JSONStringify,
	}

	aliases := map[string]string{
		"ucase": "upper", "lcase": "lower",
		"mid$": "mid", "left$": "left", "right$": "right",
		"ucase$": "upper", "lcase$": "lower",
		"trim$": "trim", "ltrim$": "ltrim", "rtrim$": "rtrim",
		"str$": "str", "chr$": "chr",
	}
	for alias, target := range aliases {
		fns[alias] = fns[target]
	}
	for name, fn := range numericFunctions() {
		fns[name] = fn
	}
	return fns
}

// -----------------------------------------------------------------------------
// Argument helpers
// -----------------------------------------------------------------------------

func argCount(name string, args []interface{}, min, max int) error {
	if len(args) < min || len(args) > max {
		if min == max {
			return fmt.Errorf("%s expects %d argument(s), got %d", name, min, len(args))
		}
		return fmt.Errorf("%s expects %d to %d arguments, got %d", name, min, max, len(args))
	}
	return nil
}

func argString(name string, arg interface{}) (string, error) {
	s, ok := arg.(string)
	if !ok {
		return "", fmt.Errorf("%s expects a string, got %s", name, typeName(arg))
	}
	return s, nil
}

func argInt(name string, arg interface{}) (int, error) {
	switch v := arg.(type) {
	case int:
		return v, nil
	case float64:
		return int(v), nil
	}
	return 0, fmt.Errorf("%s expects a number, got %s", name, typeName(arg))
}

func typeName(val interface{}) string {
	switch val.(type) {
	case nil:
		return "null"
	case int, float64:
		return "number"
	case string:
		return "string"
	case bool:
		return "boolean"
	case []interface{}:
		return "array"
	case map[string]interface{}:
		return "map"
	default:
		return fmt.Sprintf("%T", val)
	}
}

// toText renders any value the way string concatenation would, except that
// arrays and maps become JSON.
func toText(val interface{}) string {
	switch v := val.(type) {
	case string:
		return v
	case int:
		return strconv.Itoa(v)
	case float64:
		return strconv.FormatFloat(v, 'g', -1, 64)
	case bool:
		if v {
			return "true"
		}
		return "false"
	case nil:
		return ""
	case []interface{}, map[string]interface{}:
		out, err := json.Marshal(v)
		if err == nil {
			return string(out)
		}
		// Either it contains itself, which Cut mends, or it holds something
		// JSON has no form for.
		val = cycle.Cut(val)
		if out, err = json.Marshal(val); err == nil {
			return string(out)
		}
	}
	return fmt.Sprintf("%v", val)
}

func mapKey(name string, arg interface{}) (string, error) {
	switch arg.(type) {
	case string, int, float64:
		return toText(arg), nil
	}
	return "", fmt.Errorf("%s expects a string or number key, got %s", name, typeName(arg))
}

func looseEqual(a, b interface{}) bool {
	switch av := a.(type) {
	case int:
		switch bv := b.(type) {
		case int:
			return av == bv
		case float64:
			return float64(av) == bv
		}
	case float64:
		switch bv := b.(type) {
		case int:
			return av == float64(bv)
		case float64:
			return av == bv
		}
	case string:
		bv, ok := b.(string)
		return ok && av == bv
	case bool:
		bv, ok := b.(bool)
		return ok && av == bv
	case nil:
		return b == nil
	}
	return false
}

// -----------------------------------------------------------------------------
// Strings
// -----------------------------------------------------------------------------

// Len returns the number of characters in a string, slots in an array, or
// keys in a map.
func Len(args ...interface{}) (interface{}, error) {
	if err := argCount("len", args, 1, 1); err != nil {
		return nil, err
	}
	switch v := args[0].(type) {
	case string:
		return len([]rune(v)), nil
	case []interface{}:
		return len(v), nil
	case map[string]interface{}:
		return len(v), nil
	}
	return nil, fmt.Errorf("len expects a string, array or map, got %s", typeName(args[0]))
}

// Mid returns part of a string: mid(s, start) or mid(s, start, count), with
// start counted from 1.
func Mid(args ...interface{}) (interface{}, error) {
	if err := argCount("mid", args, 2, 3); err != nil {
		return nil, err
	}
	s, err := argString("mid", args[0])
	if err != nil {
		return nil, err
	}
	start, err := argInt("mid", args[1])
	if err != nil {
		return nil, err
	}
	runes := []rune(s)
	if start < 1 {
		start = 1
	}
	if start > len(runes) {
		return "", nil
	}
	end := len(runes)
	if len(args) == 3 {
		count, err := argInt("mid", args[2])
		if err != nil {
			return nil, err
		}
		if count < 0 {
			count = 0
		}
		if start-1+count < end {
			end = start - 1 + count
		}
	}
	return string(runes[start-1 : end]), nil
}

// Left returns the first n characters of a string.
func Left(args ...interface{}) (interface{}, error) {
	s, n, err := stringAndCount("left", args)
	if err != nil {
		return nil, err
	}
	runes := []rune(s)
	return string(runes[:clamp(n, len(runes))]), nil
}

// Right returns the last n characters of a string.
func Right(args ...interface{}) (interface{}, error) {
	s, n, err := stringAndCount("right", args)
	if err != nil {
		return nil, err
	}
	runes := []rune(s)
	return string(runes[len(runes)-clamp(n, len(runes)):]), nil
}

func stringAndCount(name string, args []interface{}) (string, int, error) {
	if err := argCount(name, args, 2, 2); err != nil {
		return "", 0, err
	}
	s, err := argString(name, args[0])
	if err != nil {
		return "", 0, err
	}
	n, err := argInt(name, args[1])
	return s, n, err
}

func clamp(n, max int) int {
	if n < 0 {
		return 0
	}
	if n > max {
		return max
	}
	return n
}

func mapString(name string, fn func(string) string) Func {
	return func(args ...interface{}) (interface{}, error) {
		if err := argCount(name, args, 1, 1); err != nil {
			return nil, err
		}
		s, err := argString(name, args[0])
		if err != nil {
			return nil, err
		}
		return fn(s), nil
	}
}

var (
	// Upper converts a string to upper case.
	Upper = mapString("upper", strings.ToUpper)
	// Lower converts a string to lower case.
	Lower = mapString("lower", strings.ToLower)
	// Trim removes whitespace from both ends of a string.
	Trim = mapString("trim", strings.TrimSpace)
	// LTrim removes whitespace from the start of a string.
	LTrim = mapString("ltrim", func(s string) string { return strings.TrimLeft(s, " \t\r\n") })
	// RTrim removes whitespace from the end of a string.
	RTrim = mapString("rtrim", func(s string) string { return strings.TrimRight(s, " \t\r\n") })
)

// Instr returns the 1-based position of a substring, or 0 if it is absent:
// instr(s, sub), or instr(start, s, sub) to begin searching at start.
func Instr(args ...interface{}) (interface{}, error) {
	if err := argCount("instr", args, 2, 3); err != nil {
		return nil, err
	}
	start := 1
	if len(args) == 3 {
		n, err := argInt("instr", args[0])
		if err != nil {
			return nil, err
		}
		start = n
		args = args[1:]
	}
	s, err := argString("instr", args[0])
	if err != nil {
		return nil, err
	}
	sub, err := argString("instr", args[1])
	if err != nil {
		return nil, err
	}
	runes := []rune(s)
	if start < 1 {
		start = 1
	}
	if start > len(runes)+1 {
		return 0, nil
	}
	pos := strings.Index(string(runes[start-1:]), sub)
	if pos < 0 {
		return 0, nil
	}
	// Convert the byte offset back to a character position.
	return start + len([]rune(string(runes[start-1:])[:pos])), nil
}

func threeStrings(name string, args []interface{}, n int) ([]string, error) {
	if err := argCount(name, args, n, n); err != nil {
		return nil, err
	}
	out := make([]string, n)
	for idx, arg := range args {
		s, err := argString(name, arg)
		if err != nil {
			return nil, err
		}
		out[idx] = s
	}
	return out, nil
}

// Replace replaces every occurrence: replace(s, old, new).
func Replace(args ...interface{}) (interface{}, error) {
	s, err := threeStrings("replace", args, 3)
	if err != nil {
		return nil, err
	}
	return strings.ReplaceAll(s[0], s[1], s[2]), nil
}

// Split breaks a string into an array of strings: split(s, separator).
// An empty separator splits into single characters.
func Split(args ...interface{}) (interface{}, error) {
	s, err := threeStrings("split", args, 2)
	if err != nil {
		return nil, err
	}
	parts := strings.Split(s[0], s[1])
	out := make([]interface{}, len(parts))
	for idx, part := range parts {
		out[idx] = part
	}
	return out, nil
}

// Join concatenates an array into one string: join(array, separator).
func Join(args ...interface{}) (interface{}, error) {
	if err := argCount("join", args, 2, 2); err != nil {
		return nil, err
	}
	arr, ok := args[0].([]interface{})
	if !ok {
		return nil, fmt.Errorf("join expects an array, got %s", typeName(args[0]))
	}
	sep, err := argString("join", args[1])
	if err != nil {
		return nil, err
	}
	parts := make([]string, len(arr))
	for idx, item := range arr {
		parts[idx] = toText(item)
	}
	return strings.Join(parts, sep), nil
}

// StartsWith reports whether a string begins with a prefix.
func StartsWith(args ...interface{}) (interface{}, error) {
	s, err := threeStrings("startswith", args, 2)
	if err != nil {
		return nil, err
	}
	return strings.HasPrefix(s[0], s[1]), nil
}

// EndsWith reports whether a string ends with a suffix.
func EndsWith(args ...interface{}) (interface{}, error) {
	s, err := threeStrings("endswith", args, 2)
	if err != nil {
		return nil, err
	}
	return strings.HasSuffix(s[0], s[1]), nil
}

// Contains reports whether a string contains a substring, or an array
// contains a value.
func Contains(args ...interface{}) (interface{}, error) {
	if err := argCount("contains", args, 2, 2); err != nil {
		return nil, err
	}
	switch v := args[0].(type) {
	case string:
		sub, err := argString("contains", args[1])
		if err != nil {
			return nil, err
		}
		return strings.Contains(v, sub), nil
	case []interface{}:
		for _, item := range v {
			if looseEqual(item, args[1]) {
				return true, nil
			}
		}
		return false, nil
	}
	return nil, fmt.Errorf("contains expects a string or array, got %s", typeName(args[0]))
}

// Str converts any value to a string. Arrays and maps become JSON.
func Str(args ...interface{}) (interface{}, error) {
	if err := argCount("str", args, 1, 1); err != nil {
		return nil, err
	}
	return toText(args[0]), nil
}

// Val converts a string to a number. As in classic BASIC, text that is not a
// number gives 0.
func Val(args ...interface{}) (interface{}, error) {
	if err := argCount("val", args, 1, 1); err != nil {
		return nil, err
	}
	switch v := args[0].(type) {
	case int, float64:
		return v, nil
	case string:
		text := strings.TrimSpace(v)
		if n, err := strconv.Atoi(text); err == nil {
			return n, nil
		}
		if f, err := strconv.ParseFloat(text, 64); err == nil {
			return f, nil
		}
		return 0, nil
	}
	return nil, fmt.Errorf("val expects a string, got %s", typeName(args[0]))
}

// Chr returns the character with the given code point.
func Chr(args ...interface{}) (interface{}, error) {
	if err := argCount("chr", args, 1, 1); err != nil {
		return nil, err
	}
	n, err := argInt("chr", args[0])
	if err != nil {
		return nil, err
	}
	if n < 0 || n > 0x10FFFF {
		return nil, fmt.Errorf("chr: %d is not a valid character code", n)
	}
	return string(rune(n)), nil
}

// Asc returns the code point of the first character of a string.
func Asc(args ...interface{}) (interface{}, error) {
	if err := argCount("asc", args, 1, 1); err != nil {
		return nil, err
	}
	s, err := argString("asc", args[0])
	if err != nil {
		return nil, err
	}
	for _, r := range s {
		return int(r), nil
	}
	return nil, fmt.Errorf("asc: string is empty")
}

// -----------------------------------------------------------------------------
// Collections
// -----------------------------------------------------------------------------

// Push returns a new array with the extra values added at the end:
// arr = push(arr, value). The original array is left untouched.
func Push(args ...interface{}) (interface{}, error) {
	if len(args) < 2 {
		return nil, fmt.Errorf("push expects an array and at least one value")
	}
	arr, ok := args[0].([]interface{})
	if !ok {
		return nil, fmt.Errorf("push expects an array, got %s", typeName(args[0]))
	}
	out := make([]interface{}, 0, len(arr)+len(args)-1)
	out = append(out, arr...)
	return append(out, args[1:]...), nil
}

func argMap(name string, arg interface{}) (map[string]interface{}, error) {
	m, ok := arg.(map[string]interface{})
	if !ok {
		return nil, fmt.Errorf("%s expects a map, got %s", name, typeName(arg))
	}
	return m, nil
}

func sortedKeys(m map[string]interface{}) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// Keys returns a map's keys as an array, in sorted order.
func Keys(args ...interface{}) (interface{}, error) {
	if err := argCount("keys", args, 1, 1); err != nil {
		return nil, err
	}
	m, err := argMap("keys", args[0])
	if err != nil {
		return nil, err
	}
	out := make([]interface{}, 0, len(m))
	for _, k := range sortedKeys(m) {
		out = append(out, k)
	}
	return out, nil
}

// Values returns a map's values as an array, ordered by sorted key.
func Values(args ...interface{}) (interface{}, error) {
	if err := argCount("values", args, 1, 1); err != nil {
		return nil, err
	}
	m, err := argMap("values", args[0])
	if err != nil {
		return nil, err
	}
	out := make([]interface{}, 0, len(m))
	for _, k := range sortedKeys(m) {
		out = append(out, m[k])
	}
	return out, nil
}

// Has reports whether a map has a key, or an array has an index.
func Has(args ...interface{}) (interface{}, error) {
	if err := argCount("has", args, 2, 2); err != nil {
		return nil, err
	}
	_, found, err := lookup("has", args[0], args[1])
	return found, err
}

// Get reads a map key or array index, returning the default when it is
// missing: get(collection, key, default).
func Get(args ...interface{}) (interface{}, error) {
	if err := argCount("get", args, 2, 3); err != nil {
		return nil, err
	}
	val, found, err := lookup("get", args[0], args[1])
	if err != nil {
		return nil, err
	}
	if !found {
		if len(args) == 3 {
			return args[2], nil
		}
		return nil, nil
	}
	return val, nil
}

func lookup(name string, container, key interface{}) (interface{}, bool, error) {
	switch c := container.(type) {
	case map[string]interface{}:
		k, err := mapKey(name, key)
		if err != nil {
			return nil, false, err
		}
		val, ok := c[k]
		return val, ok, nil
	case []interface{}:
		idx, err := argInt(name, key)
		if err != nil {
			return nil, false, err
		}
		if idx < 0 || idx >= len(c) {
			return nil, false, nil
		}
		return c[idx], true, nil
	}
	return nil, false, fmt.Errorf("%s expects a map or array, got %s", name, typeName(container))
}

// Remove deletes a key from a map in place and reports whether it was there.
func Remove(args ...interface{}) (interface{}, error) {
	if err := argCount("remove", args, 2, 2); err != nil {
		return nil, err
	}
	m, err := argMap("remove", args[0])
	if err != nil {
		return nil, err
	}
	k, err := mapKey("remove", args[1])
	if err != nil {
		return nil, err
	}
	_, existed := m[k]
	delete(m, k)
	return existed, nil
}

// IsNull reports whether a value is null, such as a JSON null.
func IsNull(args ...interface{}) (interface{}, error) {
	if err := argCount("isnull", args, 1, 1); err != nil {
		return nil, err
	}
	return args[0] == nil, nil
}

// TypeOf names a value's type: "number", "string", "boolean", "array", "map"
// or "null".
func TypeOf(args ...interface{}) (interface{}, error) {
	if err := argCount("typeof", args, 1, 1); err != nil {
		return nil, err
	}
	return typeName(args[0]), nil
}

// -----------------------------------------------------------------------------
// JSON
// -----------------------------------------------------------------------------

// JSONParse converts JSON text into script values: objects become maps,
// arrays become arrays, and whole numbers become ints.
func JSONParse(args ...interface{}) (interface{}, error) {
	if err := argCount("json_parse", args, 1, 1); err != nil {
		return nil, err
	}
	text, err := argString("json_parse", args[0])
	if err != nil {
		return nil, err
	}

	dec := json.NewDecoder(strings.NewReader(text))
	dec.UseNumber()
	var raw interface{}
	if err := dec.Decode(&raw); err != nil {
		return nil, fmt.Errorf("json_parse: %v", err)
	}
	if dec.More() {
		return nil, fmt.Errorf("json_parse: unexpected text after the JSON value")
	}
	return fromJSON(raw), nil
}

func fromJSON(raw interface{}) interface{} {
	switch v := raw.(type) {
	case json.Number:
		if n, err := strconv.Atoi(v.String()); err == nil {
			return n
		}
		f, _ := v.Float64()
		return f
	case []interface{}:
		for idx, item := range v {
			v[idx] = fromJSON(item)
		}
		return v
	case map[string]interface{}:
		for k, item := range v {
			v[k] = fromJSON(item)
		}
		return v
	}
	return raw
}

// JSONStringify converts a value to JSON text. Pass true as a second argument
// for indented output.
func JSONStringify(args ...interface{}) (interface{}, error) {
	if err := argCount("json_stringify", args, 1, 2); err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if len(args) == 2 {
		if pretty, _ := args[1].(bool); pretty {
			enc.SetIndent("", "  ")
		}
	}
	if err := enc.Encode(args[0]); err != nil {
		return nil, fmt.Errorf("json_stringify: %v", err)
	}
	return strings.TrimRight(buf.String(), "\n"), nil
}
