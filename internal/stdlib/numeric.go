package stdlib

import (
	"fmt"
	"math"
	"sort"
)

// Numeric and ordering helpers. Whole-number results are returned as int so
// they keep working as array indices and FOR bounds; anything that can have a
// fraction is a float64.

func numericFunctions() map[string]Func {
	return map[string]Func{
		"min":     Min,
		"max":     Max,
		"sum":     Sum,
		"avg":     Avg,
		"round":   Round,
		"floor":   Floor,
		"ceil":    Ceil,
		"float":   Float,
		"sort":    Sort,
		"sort_by": SortBy,
		"reverse": Reverse,
		"slice":   Slice,
	}
}

func asFloat(arg interface{}) (float64, bool) {
	switch v := arg.(type) {
	case int:
		return float64(v), true
	case float64:
		return v, true
	}
	return 0, false
}

// numbers returns the values a function such as min works on: the elements of
// a single array argument, or the arguments themselves.
func numbers(name string, args []interface{}) ([]interface{}, error) {
	items := args
	if len(args) == 1 {
		if arr, ok := args[0].([]interface{}); ok {
			items = arr
		}
	}
	for _, item := range items {
		if _, ok := asFloat(item); !ok {
			return nil, fmt.Errorf("%s expects numbers, got %s", name, typeName(item))
		}
	}
	return items, nil
}

func extreme(name string, args []interface{}, better func(a, b float64) bool) (interface{}, error) {
	items, err := numbers(name, args)
	if err != nil {
		return nil, err
	}
	if len(items) == 0 {
		return nil, fmt.Errorf("%s needs at least one number", name)
	}
	best := items[0]
	bestF, _ := asFloat(best)
	for _, item := range items[1:] {
		if f, _ := asFloat(item); better(f, bestF) {
			best, bestF = item, f
		}
	}
	return best, nil
}

// Min returns the smallest of its arguments, or of the numbers in an array:
// min(a, b, ...) or min(array).
func Min(args ...interface{}) (interface{}, error) {
	return extreme("min", args, func(a, b float64) bool { return a < b })
}

// Max returns the largest of its arguments, or of the numbers in an array.
func Max(args ...interface{}) (interface{}, error) {
	return extreme("max", args, func(a, b float64) bool { return a > b })
}

// Sum adds its arguments, or the numbers in an array. Whole numbers give a
// whole number; an empty array gives 0.
func Sum(args ...interface{}) (interface{}, error) {
	items, err := numbers("sum", args)
	if err != nil {
		return nil, err
	}
	whole := true
	intTotal := 0
	floatTotal := 0.0
	for _, item := range items {
		if n, ok := item.(int); ok {
			intTotal += n
		} else {
			whole = false
		}
		f, _ := asFloat(item)
		floatTotal += f
	}
	if whole {
		return intTotal, nil
	}
	return floatTotal, nil
}

// Avg returns the mean of its arguments, or of the numbers in an array. The
// result always keeps its fraction: avg(1, 2) is 1.5.
func Avg(args ...interface{}) (interface{}, error) {
	items, err := numbers("avg", args)
	if err != nil {
		return nil, err
	}
	if len(items) == 0 {
		return nil, fmt.Errorf("avg needs at least one number")
	}
	total := 0.0
	for _, item := range items {
		f, _ := asFloat(item)
		total += f
	}
	return total / float64(len(items)), nil
}

// wholeNumber returns f as an int when it fits, so the result can be used as
// an index or a loop bound.
func wholeNumber(f float64) interface{} {
	if math.IsNaN(f) || math.IsInf(f, 0) || math.Abs(f) >= 1<<62 {
		return f
	}
	return int(f)
}

func oneNumber(name string, args []interface{}) (float64, error) {
	if err := argCount(name, args, 1, 1); err != nil {
		return 0, err
	}
	f, ok := asFloat(args[0])
	if !ok {
		return 0, fmt.Errorf("%s expects a number, got %s", name, typeName(args[0]))
	}
	return f, nil
}

// Round rounds to the nearest whole number, halves away from zero. With a
// second argument it rounds to that many decimal places instead:
// round(2.5) is 3, round(3.14159, 2) is 3.14.
func Round(args ...interface{}) (interface{}, error) {
	if err := argCount("round", args, 1, 2); err != nil {
		return nil, err
	}
	f, ok := asFloat(args[0])
	if !ok {
		return nil, fmt.Errorf("round expects a number, got %s", typeName(args[0]))
	}
	if len(args) == 1 {
		return wholeNumber(math.Round(f)), nil
	}
	digits, err := argInt("round", args[1])
	if err != nil {
		return nil, err
	}
	scale := math.Pow(10, float64(digits))
	rounded := math.Round(f*scale) / scale
	if math.IsNaN(rounded) || math.IsInf(rounded, 0) {
		return f, nil
	}
	return rounded, nil
}

// Floor rounds down to a whole number: floor(-1.5) is -2.
func Floor(args ...interface{}) (interface{}, error) {
	f, err := oneNumber("floor", args)
	if err != nil {
		return nil, err
	}
	return wholeNumber(math.Floor(f)), nil
}

// Ceil rounds up to a whole number: ceil(1.2) is 2.
func Ceil(args ...interface{}) (interface{}, error) {
	f, err := oneNumber("ceil", args)
	if err != nil {
		return nil, err
	}
	return wholeNumber(math.Ceil(f)), nil
}

// Float converts a number, or a string holding one, to a number with a
// fraction, so that dividing it keeps the remainder: float(7) / 2 is 3.5.
func Float(args ...interface{}) (interface{}, error) {
	if err := argCount("float", args, 1, 1); err != nil {
		return nil, err
	}
	if s, ok := args[0].(string); ok {
		n, err := Val(s)
		if err != nil {
			return nil, err
		}
		f, _ := asFloat(n)
		return f, nil
	}
	f, ok := asFloat(args[0])
	if !ok {
		return nil, fmt.Errorf("float expects a number or string, got %s", typeName(args[0]))
	}
	return f, nil
}

// -----------------------------------------------------------------------------
// Ordering and slicing
// -----------------------------------------------------------------------------

// orderRank groups values for sorting: numbers come before strings.
func orderRank(name string, val interface{}) (int, error) {
	switch val.(type) {
	case int, float64:
		return 0, nil
	case string:
		return 1, nil
	}
	return 0, fmt.Errorf("%s can only order numbers and strings, got %s", name, typeName(val))
}

func orderLess(a, b interface{}) bool {
	af, aNum := asFloat(a)
	bf, bNum := asFloat(b)
	switch {
	case aNum && bNum:
		return af < bf
	case aNum != bNum:
		return aNum
	}
	return a.(string) < b.(string)
}

func descending(name string, args []interface{}, at int) (bool, error) {
	if len(args) <= at {
		return false, nil
	}
	switch v := args[at].(type) {
	case bool:
		return v, nil
	case int:
		return v != 0, nil
	case float64:
		return v != 0, nil
	case string:
		switch lowerASCII(v) {
		case "desc", "descending":
			return true, nil
		case "asc", "ascending", "":
			return false, nil
		}
	}
	return false, fmt.Errorf("%s: the descending flag must be true or false", name)
}

func lowerASCII(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			b[i] = c + ('a' - 'A')
		}
	}
	return string(b)
}

// Sort returns a sorted copy of an array of numbers and strings:
// sort(array) ascending, sort(array, true) descending. Numbers sort before
// strings. The original array is left untouched.
func Sort(args ...interface{}) (interface{}, error) {
	if err := argCount("sort", args, 1, 2); err != nil {
		return nil, err
	}
	arr, ok := args[0].([]interface{})
	if !ok {
		return nil, fmt.Errorf("sort expects an array, got %s", typeName(args[0]))
	}
	desc, err := descending("sort", args, 1)
	if err != nil {
		return nil, err
	}
	for _, item := range arr {
		if _, err := orderRank("sort", item); err != nil {
			return nil, err
		}
	}
	out := append(make([]interface{}, 0, len(arr)), arr...)
	sort.SliceStable(out, func(x, y int) bool {
		if desc {
			return orderLess(out[y], out[x])
		}
		return orderLess(out[x], out[y])
	})
	return out, nil
}

// SortBy returns a copy of an array of maps (or of arrays) ordered by one
// key (or index): sort_by(rows, "age") or sort_by(rows, "age", true) for
// descending. Rows with equal keys keep their order.
func SortBy(args ...interface{}) (interface{}, error) {
	if err := argCount("sort_by", args, 2, 3); err != nil {
		return nil, err
	}
	arr, ok := args[0].([]interface{})
	if !ok {
		return nil, fmt.Errorf("sort_by expects an array, got %s", typeName(args[0]))
	}
	desc, err := descending("sort_by", args, 2)
	if err != nil {
		return nil, err
	}
	sortKeys := make([]interface{}, len(arr))
	for idx, item := range arr {
		val, found, err := lookup("sort_by", item, args[1])
		if err != nil {
			return nil, err
		}
		if !found {
			return nil, fmt.Errorf("sort_by: element %d has no key %s", idx, toText(args[1]))
		}
		if _, err := orderRank("sort_by", val); err != nil {
			return nil, err
		}
		sortKeys[idx] = val
	}
	order := make([]int, len(arr))
	for idx := range order {
		order[idx] = idx
	}
	sort.SliceStable(order, func(x, y int) bool {
		if desc {
			return orderLess(sortKeys[order[y]], sortKeys[order[x]])
		}
		return orderLess(sortKeys[order[x]], sortKeys[order[y]])
	})
	out := make([]interface{}, len(arr))
	for idx, from := range order {
		out[idx] = arr[from]
	}
	return out, nil
}

// Reverse returns a reversed copy of an array, or a reversed string.
func Reverse(args ...interface{}) (interface{}, error) {
	if err := argCount("reverse", args, 1, 1); err != nil {
		return nil, err
	}
	switch v := args[0].(type) {
	case []interface{}:
		out := make([]interface{}, len(v))
		for idx, item := range v {
			out[len(v)-1-idx] = item
		}
		return out, nil
	case string:
		runes := []rune(v)
		for a, b := 0, len(runes)-1; a < b; a, b = a+1, b-1 {
			runes[a], runes[b] = runes[b], runes[a]
		}
		return string(runes), nil
	}
	return nil, fmt.Errorf("reverse expects an array or string, got %s", typeName(args[0]))
}

// Slice returns part of an array as a new array: slice(array, start) or
// slice(array, start, end). Positions count from 0 like array indices, end is
// not included, and a negative position counts back from the end, so
// slice(a, 1, 3) holds a[1] and a[2] and slice(a, -2) holds the last two.
// Positions outside the array are clamped rather than being an error.
func Slice(args ...interface{}) (interface{}, error) {
	if err := argCount("slice", args, 2, 3); err != nil {
		return nil, err
	}
	arr, ok := args[0].([]interface{})
	if !ok {
		return nil, fmt.Errorf("slice expects an array, got %s", typeName(args[0]))
	}
	position := func(arg interface{}) (int, error) {
		n, err := argInt("slice", arg)
		if err != nil {
			return 0, err
		}
		if n < 0 {
			n += len(arr)
		}
		return clamp(n, len(arr)), nil
	}
	start, err := position(args[1])
	if err != nil {
		return nil, err
	}
	end := len(arr)
	if len(args) == 3 {
		if end, err = position(args[2]); err != nil {
			return nil, err
		}
	}
	if end < start {
		end = start
	}
	return append(make([]interface{}, 0, end-start), arr[start:end]...), nil
}
