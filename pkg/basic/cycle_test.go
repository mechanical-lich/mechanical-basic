package basic

import (
	"fmt"
	"math"
	"strings"
	"testing"
)

// Collections that contain themselves. Following one forever overflows the Go
// stack, which no host can recover from, so a failure here ends the test run.

func printed(t *testing.T, code string) string {
	t.Helper()
	mb := NewMechanicalBasic()
	var lines []string
	mb.SetPrintFunc(func(v any) { lines = append(lines, fmt.Sprint(v)) })
	if err := mb.Run(code); err != nil {
		t.Fatalf("%v in\n%s", err, code)
	}
	return strings.Join(lines, "\n")
}

func TestSelfContainingCollectionsAsText(t *testing.T) {
	const (
		array = "a = [1]\na[0] = a\n"
		dict  = "a = {\"n\": 1}\na[\"me\"] = a\n"
		mixed = "m = {}\na = [m, 2]\nm[\"list\"] = a\n"
		// A tree whose children know their parent.
		tree = "a = {\"name\": \"root\"}\nk = {\"name\": \"kid\", \"parent\": a}\na[\"kids\"] = [k]\n"
	)
	cases := []struct{ code, want string }{
		{array + `print a`, `[...]`},
		{array + `print "" & a`, `[...]`},
		{array + `print "" + a`, `[...]`},
		{array + `print a, "x"`, `[...] x`},
		{array + `print str(a)`, `["..."]`},
		{array + `print join([a, 1], ",")`, `["..."],1`},
		{array + `print a < "x"`, `true`},
		{array + `print len(a) & typeof(a[0][0][0])`, `1array`},
		{array + `print a = a`, `false`},
		{dict + `print a`, `map[me:... n:1]`},
		{dict + `print "" & a`, `{"me":"...","n":1}`},
		{dict + `print str(a)`, `{"me":"...","n":1}`},
		{mixed + `print "" & a`, `[map[list:...] 2]`},
		{mixed + `print "" & m`, `{"list":["...",2]}`},
		{tree + `print str(a)`, `{"kids":[{"name":"kid","parent":"..."}],"name":"root"}`},
		// The value itself is not changed by showing it.
		{array + "print a\na[0] = 5\nprint a", "[...]\n[5]"},
	}
	for _, c := range cases {
		if got := printed(t, c.code); got != c.want {
			t.Errorf("got %s, want %s in\n%s", got, c.want, c.code)
		}
	}
}

func TestSelfContainingCollectionsInErrors(t *testing.T) {
	if got := printed(t, "a = [1]\na[0] = a\ntry\n error(a)\ncatch e\n print e\nend try"); got != "[...]" {
		t.Errorf("error(a) gave %s", got)
	}
	// JSON has no form for a cycle, so asking for JSON fails like before.
	err := NewMechanicalBasic().Run("a = [1]\na[0] = a\nx = json_stringify(a)")
	if err == nil || !strings.Contains(err.Error(), "json_stringify") {
		t.Errorf("json_stringify gave %v", err)
	}
}

// Many collections that all contain each other must not multiply either.
func TestTangledCollections(t *testing.T) {
	code := `all = []
for i = 1 to 40
 all = push(all, {})
next
for i = 0 to 39
 for j = 0 to 39
  m = all[i]
  m["k" & j] = all[j]
 next
next
print len(str(all)) < 100000
print len("" & all) < 100000`
	if got := printed(t, code); got != "true\ntrue" {
		t.Errorf("got %s", got)
	}
}

// Everything without a cycle is shown as it always was, even if it is deep, if
// a collection appears twice, or if JSON cannot express it.
func TestCollectionsWithoutCycleUnchanged(t *testing.T) {
	shared := []any{1, "two"}
	deep := any("x")
	for n := 0; n < 1500; n++ {
		deep = []any{deep}
	}
	values := []any{
		[]any{}, map[string]any{}, []any{nil, 1.5, true, []any{}, map[string]any{}},
		[]any{shared, shared, map[string]any{"a": shared, "b": shared}},
		map[string]any{"nan": math.NaN(), "list": shared},
		[]any{math.Inf(1), map[string]any{"s": "<&>"}}, []string{"host"}, deep,
	}
	for _, val := range values {
		var got any
		mb := NewMechanicalBasic()
		mb.RegisterFunc("value", func(...any) (any, error) { return val, nil })
		mb.SetPrintFunc(func(v any) { got = v })
		if err := mb.Run("print value()"); err != nil || fmt.Sprint(got) != fmt.Sprint(val) {
			t.Errorf("print gave %v (%v), want %v", got, err, val)
		}
		if _, isMap := val.(map[string]any); !isMap {
			if err := mb.Run(`print "" & value()`); err != nil || got != fmt.Sprint(val) {
				t.Errorf("joining gave %v (%v), want %v", got, err, val)
			}
		}
	}
	mb := NewMechanicalBasic()
	var got any
	mb.RegisterFunc("value", func(...any) (any, error) { return map[string]any{"n": math.NaN()}, nil })
	mb.SetPrintFunc(func(v any) { got = v })
	for _, code := range []string{`print "" & value()`, `print str(value())`} {
		if err := mb.Run(code); err != nil || got != "map[n:NaN]" {
			t.Errorf("%s gave %v (%v)", code, got, err)
		}
	}
}
