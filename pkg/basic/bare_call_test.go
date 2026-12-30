package basic

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

// -----------------------------------------------------------------------------
// Calling a function without parentheses
// -----------------------------------------------------------------------------

// counting returns an interpreter with host functions that record each call:
// tick() returns 1, 2, 3..., and beep, level and list return a constant.
func counting() (mb *MechBasic, calls map[string]int) {
	mb = NewMechanicalBasic()
	calls = map[string]int{}
	mb.RegisterFunc("tick", func(args ...any) (any, error) {
		calls["tick"]++
		return calls["tick"], nil
	})
	for _, name := range []string{"beep", "level", "list"} {
		mb.RegisterFunc(name, func(args ...any) (any, error) {
			calls[name]++
			return 100 + len(args), nil
		})
	}
	return mb, calls
}

func TestBareRnd(t *testing.T) {
	// Each script prints true when every draw was in range.
	for _, code := range []string{
		"let n = rnd * 10\nprint n >= 0 and n < 10",
		"let n = 10 * rnd\nprint n >= 0 and n < 10",
		"let n = rnd + rnd\nprint n >= 0 and n < 2",
		"let n = RND\nprint n >= 0 and n < 1",
		"let n = -rnd\nprint n <= 0 and n > -1",
		"let n = int(rnd * 6) + 1\nprint n >= 1 and n <= 6",
		"let n = max(rnd, 2)\nprint n = 2",
		"let a = [rnd, rnd]\nprint a[0] < 1 and a[1] < 1",
		"let m = {\"r\": rnd}\nprint m[\"r\"] < 1",
		"print rnd < 1",
		"if rnd < 1 then print true",
		"let list = [5, 6, 7]\nlet x = list[int(rnd * len(list))]\nprint contains(list, x)",
		"let list = [5, 6, 7]\nlist[int(rnd * len(list))] = 9\nprint contains(list, 9)",
	} {
		expect(t, code, true)
	}

	// A new number every time, not one remembered value.
	expect(t, "let a = rnd\nlet b = rnd\nlet c = rnd\nprint a = b and b = c", false)
}

// The helper from the session that prompted this.
func TestBareRndPicksFromAList(t *testing.T) {
	mb := NewMechanicalBasic()
	if err := mb.Load("function pick(list)\n return list[int(rnd * len(list))]\nendfunction"); err != nil {
		t.Fatal(err)
	}
	seen := map[any]int{}
	for n := 0; n < 1000; n++ {
		got, err := mb.Call("pick", []any{"a", "b", "c"})
		if err != nil {
			t.Fatal(err)
		}
		seen[got]++
	}
	if len(seen) != 3 || seen["a"]+seen["b"]+seen["c"] != 1000 {
		t.Errorf("picked %v, want a mix of a, b and c only", seen)
	}

	// As the model wrote it, with no int(): an index is cut down to a whole number.
	expect(t, `
function pick(list)
    return list[rnd * len(list)]
endfunction
let words = ["a", "b", "c"]
let ok = 0
for i = 1 to 1000
    if contains(words, pick(words)) then ok++
next
print ok`, 1000)
}

func TestBareScriptFunction(t *testing.T) {
	expect(t, "function answer()\n return 42\nendfunction\nprint answer\nprint answer + 1\nprint answer() = answer", 42, 43, true)
	// Defined further down, and called from another function
	expect(t, "print twice\nfunction twice()\n return once * 2\nendfunction\nfunction once()\n return 4\nendfunction", 8)
	// Its own errors come back as they are
	expect(t, "function boom()\n error(\"mine\")\nendfunction\ntry\n print boom\ncatch e\n print e\nend try", "mine")

	mb := NewMechanicalBasic()
	mb.SetImportResolver(func(string) (string, error) { return "function dice()\n return 6\nendfunction", nil })
	if got := run(t, mb, "import \"lib\"\nprint dice"); !reflect.DeepEqual(got, []any{6}) {
		t.Errorf("imported function: got %#v", got)
	}
}

func TestBareCallLookupOrder(t *testing.T) {
	script := "function answer()\n return \"script\"\nendfunction\nprint answer"
	mb := NewMechanicalBasic()
	mb.interpreter.RegisterBuiltin("answer", func(...any) (any, error) { return "builtin", nil })
	if got := run(t, mb, "print answer"); !reflect.DeepEqual(got, []any{"builtin"}) {
		t.Errorf("got %#v, want the built-in", got)
	}
	if got := run(t, mb, script); !reflect.DeepEqual(got, []any{"script"}) {
		t.Errorf("got %#v, want the script function over the built-in", got)
	}
	mb.RegisterFunc("answer", func(...any) (any, error) { return "host", nil })
	if got := run(t, mb, script); !reflect.DeepEqual(got, []any{"host"}) {
		t.Errorf("got %#v, want the host function over the script function", got)
	}
}

func TestVariableWinsOverFunction(t *testing.T) {
	expect(t, "let rnd = 5\nprint rnd\nprint rnd * 2", 5, 10)                                                    // host
	expect(t, "function answer()\n return 42\nendfunction\nlet answer = 1\nprint answer\nprint answer()", 1, 42) // script
	expect(t, "let len = 3\nlet sum = 4\nprint len + sum", 7)                                                    // built-in
	expect(t, "let rnd = 5\nfunction f()\n return rnd\nendfunction\nprint f()", 5)                               // global, in a function
	expect(t, "function f(rnd)\n return rnd\nendfunction\nprint f(5)", 5)                                        // parameter
	expect(t, "for rnd = 1 to 2\n print rnd\nnext", 1, 2)
	expect(t, "for each rnd in [7]\n print rnd\nnext", 7)
	expect(t, "try\n error(\"x\")\ncatch rnd\n print rnd\nend try", "x")
	expect(t, "let rnd = isnull(5)\nprint rnd", false) // a false value is still a value

	mb, calls := counting()
	run(t, mb, "let level = 1\nlet n = level + level\nprint n")
	if len(calls) != 0 {
		t.Errorf("a variable's name called the function: %v", calls)
	}
}

// Only an expression that is a bare name calls. Everywhere else a name
// appears, the function must not run.
func TestOtherUsesOfANameDoNotCall(t *testing.T) {
	for _, code := range []string{
		"tick = 5",
		"let tick = 5",
		"let tick = 5\ntick += 1\ntick++\ntick--\ntick -= 1",
		"dim tick(3)\ntick[0] = 1\nprint tick[0]\ntick[0] += 1\ntick[0]++",
		"for tick = 1 to 3\nnext tick",
		"for each tick in [1, 2]\nnext tick",
		"for tick in [1, 2]\nnext",
		"function tick2(tick)\n return tick\nendfunction\nprint tick2(1)",
		"try\n error(\"x\")\ncatch tick\nend try",
		"let m = {\"tick\": 1}\nprint m[\"tick\"]",
	} {
		mb, calls := counting()
		run(t, mb, code)
		if calls["tick"] != 0 {
			t.Errorf("tick was called %d times by:\n%s", calls["tick"], code)
		}
	}

	// Without a variable these are still errors, not calls.
	for _, code := range []string{"tick++", "tick += 1", "tick -= 1", "print tick[0]", "tick[0] = 1", "tick[0] += 1", "tick(0) = 1"} {
		mb, calls := counting()
		mb.SetPrintFunc(func(any) {})
		if err := mb.Run(code); err == nil || !strings.Contains(err.Error(), "undefined variable: tick") {
			t.Errorf("%s: got %v, want undefined variable: tick", code, err)
		}
		if calls["tick"] != 0 {
			t.Errorf("tick was called by: %s", code)
		}
	}

	// name(i) passes its argument, once, exactly as before.
	mb, calls := counting()
	if got := run(t, mb, "print list(1)"); !reflect.DeepEqual(got, []any{101}) || calls["list"] != 1 {
		t.Errorf("list(1): got %#v after %d calls", got, calls["list"])
	}

	// Checking a script never runs anything.
	mb, calls = counting()
	if err := mb.Validate("print tick"); err != nil {
		t.Fatal(err)
	}
	if _, err := mb.Lint("print tick\nlet tick = tick\nprint tick"); err != nil {
		t.Fatal(err)
	}
	if len(calls) != 0 {
		t.Errorf("Validate or Lint called %v", calls)
	}
}

func TestBareCallHappensOncePerEvaluation(t *testing.T) {
	mb, calls := counting()
	got := run(t, mb, "let a = tick\nprint a\nprint a\nprint tick\nif false and tick then print 0\nif true or tick then print \"ok\"")
	if !reflect.DeepEqual(got, []any{1, 1, 2, "ok"}) || calls["tick"] != 2 {
		t.Errorf("got %#v after %d calls", got, calls["tick"])
	}
}

// Contextual keywords read as they did, with a host function of that name or not.
func TestBareCallsLeaveContextualKeywordsAlone(t *testing.T) {
	mb := NewMechanicalBasic()
	for _, name := range []string{"continue", "wend", "loop", "step", "mod", "end"} {
		mb.RegisterFunc(name, func(args ...any) (any, error) {
			t.Errorf("%s was called", name)
			return 1, nil
		})
	}
	got := run(t, mb, `
for i = 1 to 5 step 2
    if i = 3 then continue
    print i mod 3
next
let n = 0
while n < 2
    n++
wend
do
    n++
loop until n > 3
if n then
    print n
end if`)
	if !reflect.DeepEqual(got, []any{1, 2, 4}) {
		t.Errorf("got %#v", got)
	}
}

// A bare name as a whole statement is still not accepted.
func TestBareStatementIsStillASyntaxError(t *testing.T) {
	for _, code := range []string{"beep", "if 1 then beep", "let a = 1 beep"} {
		mb, _ := counting()
		if err := mb.Validate(code); err == nil || !strings.Contains(err.Error(), "expected assignment operator or function call after identifier") {
			t.Errorf("%s: got %v", code, err)
		}
	}
}

func TestBareCallErrors(t *testing.T) {
	hostErr := errors.New("greet needs a name")
	cases := []struct {
		code         string
		line, column int
		text         string
	}{
		{"function area(w, h)\n return w * h\nendfunction\nlet a = 1 + area", 4, 13, "area is a function that needs 2 arguments: call it as area(w, h)"},
		{"function half(n)\n return n / 2\nendfunction\nprint half", 4, 7, "half is a function that needs 1 argument: call it as half(n)"},
		{"let a = 1\nlet b = a + greet", 2, 13, "greet is a function, and calling it with no arguments failed: greet needs a name. If it needs arguments, call it as greet(...)"},
		{"print sqr", 1, 7, "sqr is a function, and calling it with no arguments failed: sqr requires 1 argument"},
		{"print len", 1, 7, "len is a function, and calling it with no arguments failed: len expects 1 argument(s), got 0"},
		{"print careless", 1, 7, "careless is a function, and calling it with no arguments failed: runtime error: index out of range"},
		{"print error", 1, 7, "error is a function that needs arguments: call it as error(...)"},
		{"for each x in [1, 2]\n sum = sum + x\nnext", 2, 8, "sum is a function that needs arguments: call it as sum(...)"},
	}
	for _, c := range cases {
		mb := NewMechanicalBasic()
		mb.SetPrintFunc(func(any) {})
		mb.RegisterFunc("greet", func(args ...any) (any, error) { return nil, hostErr })
		mb.RegisterFunc("careless", func(args ...any) (any, error) { return args[0], nil })

		err := mb.Run(c.code)
		var rt *RuntimeError
		if !errors.As(err, &rt) {
			t.Errorf("got %v, want a RuntimeError for:\n%s", err, c.code)
			continue
		}
		if rt.Line != c.line || rt.Column != c.column {
			t.Errorf("error is at %d:%d, want %d:%d: %v", rt.Line, rt.Column, c.line, c.column, err)
		}
		if !strings.HasPrefix(rt.Message(), c.text) {
			t.Errorf("Message() = %q, want %q", rt.Message(), c.text)
		}
		if want := fmt.Sprintf("runtime error at line %d, column %d: ", c.line, c.column); strings.Count(err.Error(), "runtime error at line") != 1 || !strings.HasPrefix(err.Error(), want) {
			t.Errorf("error %q should start with %q, once", err, want)
		}
		if strings.Contains(c.code, "greet") && !errors.Is(err, hostErr) {
			t.Errorf("errors.Is lost the host error: %v", err)
		}

		// CATCH receives the same text, without the position.
		var got []any
		mb.SetPrintFunc(func(v any) { got = append(got, v) })
		if strings.HasPrefix(c.code, "print ") {
			if err := mb.Run("try\n " + c.code + "\ncatch e\n print e\nend try"); err != nil || len(got) != 1 || got[0] != rt.Message() {
				t.Errorf("catch received %#v (%v), want %q", got, err, rt.Message())
			}
		}
	}

	// sum() and error() themselves are as they were.
	expect(t, "print sum()", 0)
	expect(t, "try\n error()\ncatch e\n print e\nend try", "error")
	mb := NewMechanicalBasic()
	mb.RegisterFunc("sum", func(...any) (any, error) { return 9, nil })
	if got := run(t, mb, "print sum"); !reflect.DeepEqual(got, []any{9}) {
		t.Errorf("a host function called sum: got %#v", got)
	}
}

type codeError struct{ code int }

func (e *codeError) Error() string { return fmt.Sprintf("code %d", e.code) }

func TestBareCallKeepsHostErrorsAndPanics(t *testing.T) {
	mb := NewMechanicalBasic()
	mb.RegisterFunc("fail", func(...any) (any, error) { return nil, &codeError{7} })
	mb.RegisterFunc("stop", func(...any) (any, error) { return nil, &LimitError{} })
	mb.RegisterFunc("bug", func(...any) (any, error) { panic("host bug") })

	var coded *codeError
	if err := mb.Run("print fail"); !errors.As(err, &coded) || coded.code != 7 {
		t.Errorf("errors.As lost the host error: %v", err)
	}
	// A limit still gets past TRY, and is not dressed up as a missing argument.
	var limit *LimitError
	var rt *RuntimeError
	if err := mb.Run("try\n print stop\ncatch\nend try"); !errors.As(err, &limit) || errors.As(err, &rt) {
		t.Errorf("limit: got %v", err)
	}
	if err := runErr("function loop()\n return loop\nendfunction\nprint loop"); !errors.As(err, &limit) {
		t.Errorf("endless bare recursion: got %v", err)
	}

	// Only the panic that reading a missing argument causes becomes an error.
	defer func() {
		if r := recover(); r != "host bug" {
			t.Errorf("recovered %v, want the host's own panic", r)
		}
	}()
	_ = mb.Run("print bug")
}

func TestUndefinedVariableIsUnchanged(t *testing.T) {
	err := runErr("let a = 1\nlet b = a + nothing")
	if err == nil || err.Error() != "runtime error at line 2, column 1: undefined variable: nothing" {
		t.Errorf("got %v", err)
	}
}

// -----------------------------------------------------------------------------
// Lint: a variable that hides a function called without parentheses
// -----------------------------------------------------------------------------

func TestLintVariableHidesBareFunction(t *testing.T) {
	expectLint(t, "print rnd\nlet rnd = 5\nprint rnd", 2, "rnd is also a function", "above", "rnd()")
	expectLint(t, "let rnd = rnd * 10\nprint rnd", 1, "rnd is also a function")
	expectLint(t, "function f()\n let a = rnd\n rnd = a\n return rnd\nendfunction", 3, "rnd is also a function")
	expectLint(t, "function die()\n return 6\nendfunction\nlet a = die\nlet die = a\nprint die", 5, "die is also a function")
	expectLint(t, "print rnd\nlet rnd = 5\nfunction f()\n return rnd\nendfunction", 2, "rnd is also a function")

	// A callee does not see its caller's variables, so rnd in pick stays a
	// function and there is nothing to warn about.
	pick := "function pick(list)\n return list[int(rnd * len(list))]\nendfunction\n"
	expect(t, pick+"function go()\n let rnd = 3\n return pick([5, 6, 7])\nendfunction\nprint go() >= 5", true)
	for _, code := range []string{
		"function go()\n let rnd = 1\n return pick([5, 6, 7])\nendfunction\nprint go()",
		"function via(l)\n return pick(l)\nendfunction\nfunction go(rnd)\n return via([rnd])\nendfunction",
		"for rnd = 1 to 3\n print pick([1])\nnext",
	} {
		if got := lintLines(t, pick+code); len(got) != 0 {
			t.Errorf("unexpected warnings on lines %v for:\n%s", got, pick+code)
		}
	}
}

func TestLintQuietAboutHarmlessSharedNames(t *testing.T) {
	quiet := []string{
		"print rnd * rnd",
		"let rnd = 5\nprint rnd",
		"let rnd = rnd()\nprint rnd",
		"print rnd\nlet rnd = 5\nprint rnd()",
		"let floor = floor(2.5)\nlet left = 1\nprint floor + left",
		"let rnd = 5\nfunction f()\n return rnd\nendfunction\nprint f()",
		"let rnd = 5\nfunction f()\n let rnd = rnd * 2\n return rnd\nendfunction\nprint f()",
		"function f(rnd)\n return rnd\nendfunction\nfunction g()\n return rnd\nendfunction\nprint f(1) + g()",
		"do\n let rnd = 0.5\nloop until rnd > 0.1",
	}
	for _, code := range quiet {
		if got := lintLines(t, code); len(got) != 0 {
			t.Errorf("unexpected warnings on lines %v for:\n%s", got, code)
		}
	}
}
