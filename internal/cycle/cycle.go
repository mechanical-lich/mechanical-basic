// Package cycle makes arrays and maps that contain themselves safe to turn
// into text. A script can build one (a[0] = a), and fmt would follow it until
// the Go stack overflows, which ends the whole host process.
package cycle

import (
	"reflect"
	"sort"
)

// Placeholder stands for a collection that is already shown elsewhere.
const Placeholder = "..."

// trackAfter is how deep a value must nest before Cut starts to remember what
// it is inside of. Ordinary values never get there, so they cost no memory.
const trackAfter = 200

// id identifies a collection. Two arrays are the same if they share their
// slots. An empty one, which cannot contain anything, has no id.
type id struct {
	at  uintptr
	len int
}

func idOf(val interface{}) (id, bool) {
	switch c := val.(type) {
	case []interface{}:
		return id{reflect.ValueOf(c).Pointer(), len(c)}, len(c) > 0
	case map[string]interface{}:
		return id{reflect.ValueOf(c).Pointer(), -1}, len(c) > 0
	}
	return id{}, false
}

// Cut returns val itself unless it is an array or map with a cycle in it. Then
// it returns a copy that shows every collection once and has Placeholder where
// one comes up again. That keeps the copy no larger than the original, however
// tangled it is.
func Cut(val interface{}) interface{} {
	if !hasCycle(val, 0, nil) {
		return val
	}
	return cut(val, map[id]bool{})
}

// hasCycle walks val like fmt does, and stops at the first collection that is
// inside itself. inside holds the collections around val beyond trackAfter.
func hasCycle(val interface{}, depth int, inside map[id]bool) bool {
	if depth > trackAfter {
		key, ok := idOf(val)
		if !ok {
			return false
		}
		if inside == nil {
			inside = map[id]bool{}
		}
		if inside[key] {
			return true
		}
		inside[key] = true
		defer delete(inside, key)
	}
	switch c := val.(type) {
	case []interface{}:
		for _, item := range c {
			if isCollection(item) && hasCycle(item, depth+1, inside) {
				return true
			}
		}
	case map[string]interface{}:
		for _, item := range c {
			if isCollection(item) && hasCycle(item, depth+1, inside) {
				return true
			}
		}
	}
	return false
}

func isCollection(val interface{}) bool {
	switch val.(type) {
	case []interface{}, map[string]interface{}:
		return true
	}
	return false
}

func cut(val interface{}, seen map[id]bool) interface{} {
	key, ok := idOf(val)
	if !ok {
		return val
	}
	if seen[key] {
		return Placeholder
	}
	seen[key] = true
	switch c := val.(type) {
	case []interface{}:
		out := make([]interface{}, len(c))
		for idx, item := range c {
			out[idx] = cut(item, seen)
		}
		return out
	case map[string]interface{}:
		// In the order they are printed, so the first mention is the full one.
		keys := make([]string, 0, len(c))
		for k := range c {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		out := make(map[string]interface{}, len(c))
		for _, k := range keys {
			out[k] = cut(c[k], seen)
		}
		return out
	}
	return val
}
