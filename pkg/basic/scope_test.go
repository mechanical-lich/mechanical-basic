package basic

import (
	"strings"
	"testing"
)

// -----------------------------------------------------------------------------
// What a function can see: its own variables and the globals, nothing else
// -----------------------------------------------------------------------------

func expectUndefined(t *testing.T, code, name string) {
	t.Helper()
	err := runErr(code)
	if err == nil || !strings.Contains(err.Error(), "undefined variable: "+name) {
		t.Errorf("got %v, want %s to be undefined\n--- code ---\n%s", err, name, code)
	}
}

func TestCalleeCannotSeeCallersVariables(t *testing.T) {
	peek := "function peek()\n return hidden\nendfunction\n"
	for _, caller := range []string{
		"function go()\n let hidden = 1\n return peek()\nendfunction\nprint go()",
		"function go(hidden)\n return peek()\nendfunction\nprint go(1)",
		"function go()\n for hidden = 1 to 2\n  print peek()\n next\nendfunction\ngo()",
		"function go()\n for each hidden in [1]\n  print peek()\n next\nendfunction\ngo()",
		"for hidden = 1 to 2\n print peek()\nnext",
		"for each hidden in [1]\n print peek()\nnext",
		"for k = 1 to 2\n let hidden = k\n print peek()\nnext",
	} {
		expectUndefined(t, peek+caller, "hidden")
	}

	// Indexing, updating and name(i) go through the same lookup.
	for _, use := range []string{"return a[0]", "a[0] = 9", "a += 1", "a++"} {
		expectUndefined(t, "function f()\n "+use+"\nendfunction\nfunction go()\n let a = [1]\n f()\nendfunction\ngo()", "a")
	}
	if err := runErr("function f()\n return a(0)\nendfunction\nfunction go()\n let a = [1]\n return f()\nendfunction\nprint go()"); err == nil {
		t.Error("a(0) read the caller's array")
	}
}

func TestCalleeCannotAssignCallersVariables(t *testing.T) {
	expect(t, `
function clobber()
    x = 99
    k = 99
    return x + k
endfunction
function go()
    let x = 1
    for k = 1 to 2
        print clobber()
        print x + k
    next
endfunction
go()`, 198, 2, 198, 3)

	// The same when the caller is a top-level loop.
	expect(t, "function f()\n k = 99\nendfunction\nfor k = 1 to 3\n f()\n print k\nnext", 1, 2, 3)
}

func TestFunctionsShareGlobals(t *testing.T) {
	expect(t, `
let total = 1
let list = [1, 2]
function inner()
    total = total + 10
    list[0] = 7
    for n = 1 to 2
        total += n
    next
    return total
endfunction
function outer()
    let total = 500
    print inner()
    return total
endfunction
for n = 1 to 1
    print outer()
next
print total
print list[0]`, 14, 500, 14, 7)

	// The caller's own loops stay visible to the caller after a call.
	expect(t, `
function id(x)
    return x
endfunction
function go(p)
    for a = 1 to 2
        for b = 1 to 1
            print id(0) + p + a + b
        next
    next
endfunction
go(10)`, 12, 13)
}

func TestGlobalsAfterLoadAndCall(t *testing.T) {
	mb := NewMechanicalBasic()
	err := mb.Load(`
let hits = 0
function hit()
    hits = hits + 1
    return hits
endfunction
function leak()
    return arg
endfunction
function twice(arg)
    hit()
    return hit() + arg
endfunction
function badly(arg)
    return leak()
endfunction
for arg = 1 to 2
    hit()
next`)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := mb.Call("twice", 100); err != nil || got != 104 {
		t.Errorf("got %v, %v, want 104", got, err)
	}
	if _, err := mb.Call("badly", 1); err == nil || !strings.Contains(err.Error(), "undefined variable: arg") {
		t.Errorf("got %v, want arg undefined", err)
	}
	if got, err := mb.Call("hit"); err != nil || got != 5 {
		t.Errorf("got %v, %v, want 5", got, err)
	}

	// Run after Load and Call still shares its variables with its functions.
	got := run(t, mb, "let g = 1\nfunction bump()\n g = g + 1\nendfunction\nbump()\nprint g")
	if len(got) != 1 || got[0] != 2 {
		t.Errorf("Run after Call: got %v, want [2]", got)
	}
}

func TestRecursionWithGlobals(t *testing.T) {
	expect(t, `
let visits = 0
function fact(n)
    visits = visits + 1
    if n <= 1 then
        return 1
    endif
    let rest = fact(n - 1)
    return n * rest
endfunction
print fact(10)
print visits
print fact(3)
print visits`, 3628800, 10, 6, 13)
}

func TestTryAcrossFailingCallRestoresFrame(t *testing.T) {
	expect(t, `
let g = 1
function fail(depth)
    let mine = depth
    for k = 1 to 3
        if depth = 0 then
            g = g + 1
            error("boom")
        endif
        fail(depth - 1)
    next
endfunction
function safe(p)
    let mine = 5
    for k = 7 to 7
        try
            fail(3)
        catch e
            print e
            print mine + k + p
            mine = 6
        end try
        print mine + k
    next
    return mine + g
endfunction
print safe(100)
for k = 40 to 40
    try
        fail(2)
    catch e
        print k + g
    end try
    print k
next
print g`, "boom", 112, 13, 8, 43, 40, 3)
}

func TestBareCallFromNestedCalls(t *testing.T) {
	// A caller's variable named like a function no longer hides it.
	expect(t, `
let g = 3
function lives()
    return g
endfunction
function inner()
    return lives + 1
endfunction
function outer(lives)
    for each inner in [1]
        print lives
    next
    return inner + lives
endfunction
print outer(50)`, 50, 54)

	// A global still does.
	expect(t, "let lives = 9\nfunction lives()\n return 1\nendfunction\nfunction f()\n return lives\nendfunction\nfunction g()\n return f\nendfunction\nprint g", 9)
}

// A host function may use the interpreter that is calling it.
func TestHostCallbackKeepsCallersFrame(t *testing.T) {
	mb := NewMechanicalBasic()
	mb.RegisterFunc("run", func(args ...any) (any, error) { return nil, mb.Run(args[0].(string)) })
	got := run(t, mb, "function go()\n let mine = 1\n run(\"for z = 1 to 2\\n next\")\n for k = 1 to 2\n  print mine + k\n next\nendfunction\ngo()")
	if len(got) != 2 || got[0] != 2 || got[1] != 3 {
		t.Errorf("Run inside a call: got %v, want [2 3]", got)
	}

	// Call replaces the scope stack, so callers lose their variables, but new
	// ones must still work at every level that is left to unwind.
	mb = NewMechanicalBasic()
	mb.RegisterFunc("callback", func(...any) (any, error) { return mb.Call("cb") })
	var out []any
	mb.SetPrintFunc(func(v any) { out = append(out, v) })
	use := " let v = 1\n for k = 1 to 1\n  print v + k\n next\n"
	if err := mb.Load("function cb()\n let q = 1\nendfunction\nfunction c()\n callback()\n" + use + "endfunction\nfunction b()\n c()\n" + use +
		"endfunction\nfunction a()\n b()\n" + use + "endfunction"); err != nil {
		t.Fatal(err)
	}
	if _, err := mb.Call("a"); err != nil || len(out) != 3 {
		t.Errorf("Call inside a call: got %v, %v, want three 2s", out, err)
	}
}
