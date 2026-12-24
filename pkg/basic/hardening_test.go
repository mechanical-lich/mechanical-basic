package basic

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

// -----------------------------------------------------------------------------
// Single-line IF
// -----------------------------------------------------------------------------

func TestSingleLineIf(t *testing.T) {
	expect(t, "if 1 then print \"a\"", "a")
	expect(t, "if 0 then print \"a\"\nprint \"b\"", "b")
	expect(t, "if 1 then print \"a\"\nprint \"b\"", "a", "b")

	// ELSE and ELSEIF on the same line
	expect(t, "if 0 then print \"a\" else print \"b\"\nprint \"c\"", "b", "c")
	expect(t, "let x = 2\nif x = 1 then print \"a\" elseif x = 2 then print \"b\" else print \"c\"\nprint \"d\"", "b", "d")

	// Several statements on the line all belong to the IF
	expect(t, "if 0 then print 1 print 2\nprint 3", 3)

	// One after another, none of them closed
	expect(t, "let x = 5\nif x > 1 then print \"a\"\nif x > 9 then print \"b\"\nif x > 2 then print \"c\"", "a", "c")
}

func TestSingleLineIfInsideOtherBlocks(t *testing.T) {
	expect(t, "for i = 1 to 4\n if i = 2 then continue\n if i = 4 then break\n print i\nnext", 1, 3)
	expect(t, "let n = 0\nwhile true\n n++\n if n > 2 then exit while\nwend\nprint n", 3)
	expect(t, "function sign(x)\n if x < 0 then return -1\n if x > 0 then return 1\n return 0\nendfunction\nprint sign(-5)\nprint sign(5)\nprint sign(0)", -1, 1, 0)
	expect(t, "try\n if 1 then error(\"boom\")\n print \"no\"\ncatch e\n print e\nend try", "boom")
	expect(t, "let n = 0\ndo\n n++\n if n = 3 then exit do\nloop\nprint n", 3)
}

// A block IF needs its ENDIF, so a single-line IF inside it gives way.
func TestSingleLineIfInsideBlockIf(t *testing.T) {
	expect(t, "if 1 then\n if 0 then print \"a\"\n print \"b\"\nendif\nprint \"c\"", "b", "c")
	expect(t, "if 0 then\n if 1 then print \"a\"\n print \"b\"\nendif\nprint \"c\"", "c")

	// The ELSE goes with the block IF too
	expect(t, "if 0 then\n if 1 then print \"a\"\nelse\n print \"e\"\nendif", "e")
	expect(t, "if 1 then\n if 0 then print \"a\"\nelseif 1 then\n print \"no\"\nelse\n print \"no\"\nendif\nprint \"z\"", "z")

	// In an ELSE branch
	expect(t, "if 0 then\n print \"no\"\nelse\n if 0 then print \"a\"\n print \"b\"\nendif\nprint \"c\"", "b", "c")

	// What follows the block IF is not swallowed by it
	expect(t, "if 0 then\n if 1 then print \"a\"\nendif\nprint \"after\"\nif 1 then print \"x\"", "after", "x")

	// Two levels of block IF, each with a single-line IF inside
	expect(t, `if 1 then
    if 0 then print "a"
    if 1 then
        if 0 then print "b"
        print "c"
    endif
    print "d"
endif
print "e"`, "c", "d", "e")

	// Inside a loop, where the block IF runs into NEXT instead of the end of the script
	expect(t, "for i = 1 to 3\n if i > 1 then\n  if i = 2 then continue\n  print i\n endif\nnext\nprint \"done\"", 3, "done")
}

// Every one of these is the original grammar, and must mean what it always did.
func TestIfWithStatementAfterThenIsStillABlockWhenItHasEndif(t *testing.T) {
	// The statement after THEN is the first of a block that runs to ENDIF.
	expect(t, "if 0 then print \"a\"\n print \"b\"\nendif\nprint \"c\"", "c")
	expect(t, "if 1 then print \"a\"\n print \"b\"\nendif\nprint \"c\"", "a", "b", "c")

	// The ENDIF belongs to the nearest IF, even one with a statement after THEN.
	expect(t, "if 1 then\n if 0 then print \"a\"\n print \"b\"\n endif\nendif\nprint \"c\"", "c")

	// ELSE and ELSEIF on later lines
	expect(t, "if 0 then print \"a\"\n print \"b\"\nelse\n print \"c\"\nendif", "c")
	expect(t, "if 0 then print \"a\"\nelseif 1 then print \"b\"\n print \"c\"\nelse print \"d\"\nendif", "b", "c")

	// All on one line, with its ENDIF
	expect(t, "let d = 0\nif 1 then d = 5 endif\nprint d", 5)
	expect(t, "if 0 then print 1 else print 2 endif\nprint 3", 2, 3)
	expect(t, "function f()\n if 1 then return 7 endif\n return 0\nendfunction\nprint f()", 7)

	// Nested on one line and closed on later ones
	expect(t, "if 1 then if 0 then print \"a\"\n print \"b\"\nendif\nprint \"c\"\nendif\nprint \"d\"", "c", "d")

	// A block of them closes innermost first
	expect(t, "if 1 then print \"a\"\nif 0 then print \"b\"\nprint \"c\"\nendif\nprint \"d\"\nendif\nprint \"e\"", "a", "d", "e")
}

func TestIfErrorsThatRemain(t *testing.T) {
	for _, code := range []string{
		"if 1 then\n print 1",                                   // block IF with no ENDIF
		"if 1 then\n if 1 then print 1 endif",                   // the inner ENDIF is on its own line: not spare
		"if 1 then\n print 1\nelse\n if 1 then print 2",         // nothing to take back
		"print 1\nendif",                                        // stray ENDIF
		"if 1 then print 1 else print 2\nelse\n print 3\nendif", // second ELSE
		"for i = 1 to 2\n if i = 1 then\n print i\nnext",        // block IF cut off by NEXT
	} {
		if err := NewMechanicalBasic().Validate(code); err == nil {
			t.Errorf("expected a syntax error for:\n%s", code)
		}
	}
	err := NewMechanicalBasic().Validate("if 1 then\n print 1")
	if err == nil || !strings.Contains(err.Error(), "expected ENDIF") {
		t.Errorf("got %v, want 'expected ENDIF'", err)
	}
}

func TestManySingleLineIfsDoNotNest(t *testing.T) {
	var code strings.Builder
	code.WriteString("let n = 0\n")
	for i := 0; i < 5000; i++ {
		code.WriteString("if 1 then n++\n")
	}
	code.WriteString("if 1 then\n n++\nendif\nprint n")
	expect(t, code.String(), 5001)

	// Closing thousands of them as nested blocks is still refused, not a crash.
	deep := strings.Repeat("if 1 then n = 1\n", 3000) + strings.Repeat("endif\n", 3000)
	if err := NewMechanicalBasic().Validate(deep); err == nil || !strings.Contains(err.Error(), "nested too deeply") {
		t.Errorf("got %v, want a nesting error", err)
	}
}

func TestImportStaysTopLevelOnly(t *testing.T) {
	mb := NewMechanicalBasic()
	mb.SetImportResolver(func(string) (string, error) { return "", nil })
	for _, code := range []string{
		"if 1 then import \"a\"",
		"if 1 then print 1\nimport \"a\"\nendif",
	} {
		if err := mb.Validate(code); err == nil || !strings.Contains(err.Error(), "top level") {
			t.Errorf("got %v, want a top-level error for:\n%s", err, code)
		}
	}
	if err := mb.Validate("if 1 then print 1\nimport \"a\""); err != nil {
		t.Errorf("import after a single-line IF should be fine: %v", err)
	}
}

// -----------------------------------------------------------------------------
// AND THEN / OR ELSE
// -----------------------------------------------------------------------------

func TestAndOrShortCircuit(t *testing.T) {
	mb := NewMechanicalBasic()
	calls := 0
	mb.RegisterFunc("touch", func(args ...any) (any, error) { calls++; return args[0], nil })

	// The right side is skipped once the left side has settled the answer.
	run(t, mb, "let a = false and touch(true)\nlet b = true or touch(true)\nif 0 and touch(1) = 1 then\nendif")
	if calls != 0 {
		t.Errorf("right side ran %d times, want 0", calls)
	}
	run(t, mb, "let a = true and touch(true)\nlet b = false or touch(false)")
	if calls != 2 {
		t.Errorf("right side ran %d times, want 2", calls)
	}

	// The result is still true or false, never one of the operands.
	expect(t, "print 1 and 2\nprint 0 and 2\nprint 0 or 0\nprint 0 or 3\nprint \"a\" and \"\"", true, false, false, true, false)

	// Guards work
	expect(t, `let row = ["a"]
let col = 3
if len(row) > col and row[col] = "x" then
    print "hit"
else
    print "miss"
endif`, "miss")
	expect(t, "let m = {}\nif not has(m, \"k\") or m[\"k\"] = 0 then print \"empty\"", "empty")
	expect(t, "let d = 0\nif d <> 0 and 10 / d > 1 then print \"big\" else print \"safe\"", "safe")
	expect(t, "let n = 0\nlet a = [5]\nwhile n < len(a) and a[n] > 0\n n++\nwend\nprint n", 1)

	// A right side that is reached can still fail.
	if err := runErr("let a = [1]\nif len(a) > 0 and a[5] = 1 then\nendif"); err == nil {
		t.Error("expected an out-of-bounds error")
	}

	// Precedence is unchanged: AND binds tighter than OR.
	expect(t, "print true or false and false\nprint false and true or true", true, true)
}

// AND THEN and OR ELSE are longer spellings of the same two operators.
func TestAndThenOrElseSpellings(t *testing.T) {
	mb := NewMechanicalBasic()
	calls := 0
	mb.RegisterFunc("touch", func(args ...any) (any, error) { calls++; return args[0], nil })
	run(t, mb, "let a = false and then touch(true)\nlet b = true or else touch(true)")
	if calls != 0 {
		t.Errorf("right side ran %d times, want 0", calls)
	}
	expect(t, "print 1 and then 2\nprint 0 or else 0\nprint true or else false and then false", true, false, true)

	// With the single-line IF's own ELSE on the line
	expect(t, "if 0 or else 0 then print \"a\" else print \"b\"", "b")
}

// -----------------------------------------------------------------------------
// LET with an update operator
// -----------------------------------------------------------------------------

func TestLetWithUpdateOperators(t *testing.T) {
	expect(t, "let x = 1\nlet x += 4\nlet x -= 2\nlet x++\nlet x++\nlet x--\nprint x", 4)
	expect(t, "let a = [1, 2]\nlet a[1] = 9\nlet a[0] += 1\nprint a[0]\nprint a[1]", 2, 9)
	expect(t, "let m = {\"n\": {\"k\": 1}}\nlet m[\"n\"][\"k\"] = 5\nprint m[\"n\"][\"k\"]", 5)

	// It updates the existing variable rather than declaring a new one in the loop.
	expect(t, "let total = 0\nfor i = 1 to 3\n let total += i\nnext\nprint total", 6)

	if err := runErr("let y += 1"); err == nil || !strings.Contains(err.Error(), "undefined variable") {
		t.Errorf("got %v, want undefined variable", err)
	}
	if err := NewMechanicalBasic().Validate("let x"); err == nil {
		t.Error("LET without an assignment should still be a syntax error")
	}
}

// -----------------------------------------------------------------------------
// Numeric, sorting and slicing built-ins
// -----------------------------------------------------------------------------

func TestNumericBuiltins(t *testing.T) {
	expect(t, "print min(3, 1, 2)\nprint max(3, 1, 2)\nprint min([4, 2.5, 9])\nprint max([4, 2.5, 9])", 1, 3, 2.5, 9)
	expect(t, "print sum([1, 2, 3])\nprint sum(1, 2.5)\nprint sum([])", 6, 3.5, 0)
	expect(t, "print avg([1, 2])\nprint avg(2, 4)", 1.5, 3.0)
	expect(t, "print round(2.5)\nprint round(-2.5)\nprint round(2.4)\nprint round(3.14159, 2)\nprint round(7)", 3, -3, 2, 3.14, 7)
	expect(t, "print floor(1.9)\nprint floor(-1.1)\nprint ceil(1.1)\nprint ceil(-1.9)\nprint floor(4)", 1, -2, 2, -1, 4)
	expect(t, "print float(7) / 2\nprint float(\"2.5\")\nprint 7 / 2", 3.5, 2.5, 3)

	// Whole results are whole numbers, so they work as indices and loop bounds.
	expect(t, "let a = [10, 20, 30]\nprint a[floor(1.5)]\nfor i = 1 to round(1.6)\n print i\nnext", 20, 1, 2)

	for _, code := range []string{"print min()", "print min([])", "print max(\"a\")", "print avg([])", "print round(\"x\")", "print floor()", "print sum([1, \"a\"])"} {
		if runErr(code) == nil {
			t.Errorf("expected an error for: %s", code)
		}
	}
}

func TestSortSliceReverse(t *testing.T) {
	expect(t, "print join(sort([3, 1, 2]), \",\")\nprint join(sort([3, 1, 2], true), \",\")", "1,2,3", "3,2,1")
	expect(t, "print join(sort([\"pear\", \"apple\", 10, 2.5]), \",\")", "2.5,10,apple,pear")
	expect(t, "let a = [3, 1, 2]\nlet b = sort(a)\nprint a[0]\nprint b[0]", 3, 1)

	expect(t, `let rows = [{"n": "b", "age": 30}, {"n": "a", "age": 25}, {"n": "c", "age": 30}]
let by_age = sort_by(rows, "age")
print by_age[0]["n"] + by_age[1]["n"] + by_age[2]["n"]
let oldest = sort_by(rows, "age", true)
print oldest[0]["n"] + oldest[1]["n"] + oldest[2]["n"]
let pairs = sort_by([[2, "x"], [1, "y"]], 0)
print pairs[0][1]`, "abc", "bca", "y")

	expect(t, "print join(reverse([1, 2, 3]), \",\")\nprint reverse(\"abc\")", "3,2,1", "cba")

	expect(t, `let a = [0, 1, 2, 3, 4]
print join(slice(a, 1, 3), ",")
print join(slice(a, 3), ",")
print join(slice(a, -2), ",")
print join(slice(a, 0, -1), ",")
print len(slice(a, 9))
print len(slice(a, 3, 1))
print len(a)`, "1,2", "3,4", "3,4", "0,1,2,3", 0, 0, 5)

	for _, code := range []string{"print sort(1)", "print sort([1, true])", "print sort_by([{\"a\": 1}], \"b\")", "print slice(\"abc\", 1)", "print reverse(1)"} {
		if runErr(code) == nil {
			t.Errorf("expected an error for: %s", code)
		}
	}
}

func TestNewBuiltinNamesRemainUsableAsNames(t *testing.T) {
	names := []string{"min", "max", "sum", "avg", "round", "floor", "ceil", "float", "sort", "sort_by", "reverse", "slice"}
	for _, name := range names {
		// As a variable, including an array
		expect(t, fmt.Sprintf("let %[1]s = 1\n%[1]s = %[1]s + 1\n%[1]s += 1\n%[1]s++\nprint %[1]s", name), 4)
		expect(t, fmt.Sprintf("dim %[1]s(2)\n%[1]s[1] = 9\nprint %[1]s[1]", name), 9)
		expect(t, fmt.Sprintf("for %[1]s = 1 to 2\n print %[1]s\nnext %[1]s", name), 1, 2)

		// As a script function
		expect(t, fmt.Sprintf("function %[1]s(x)\n return \"mine\"\nendfunction\nprint %[1]s(1)", name), "mine")

		// As a host function
		mb := NewMechanicalBasic()
		mb.RegisterFunc(name, func(args ...any) (any, error) { return "host", nil })
		if got := run(t, mb, fmt.Sprintf("print %s(1)", name)); !reflect.DeepEqual(got, []any{"host"}) {
			t.Errorf("host function %q was shadowed: got %#v", name, got)
		}
	}

	// THEN and ELSE keep their old meaning directly after a condition that ends in AND / OR's operand.
	expect(t, "let then_ = 1\nif then_ = 1 and 1 then\n print \"ok\"\nendif", "ok")
}

// -----------------------------------------------------------------------------
// Runtime error positions
// -----------------------------------------------------------------------------

func TestRuntimeErrorsCarryALine(t *testing.T) {
	hostErr := errors.New("disk on fire")
	cases := []struct {
		code string
		line int
		text string
	}{
		{"let a = 1\nlet b = 2\nprint missing", 3, "undefined variable: missing"},
		{"let a = 1\n\nlet b = a / 0", 3, "division by zero"},
		{"let a = 1\nlet b = {} - 1", 2, "cannot subtract"},
		{"let a = 1\nburn()", 2, "disk on fire"},
		{"let s = 1\ns = len(5)", 2, "len expects a string, array or map"},
		{"function f(x)\n return x\nendfunction\n\nprint f()", 5, "function f expects 1 arguments, got 0"},
		{"function f()\n let a = 1\n return a + nope\nendfunction\nprint 1\nprint f()", 3, "undefined variable: nope"},
		{"for i = 1 to 3\n if i = 2 then\n  x = i / 0\n endif\nnext", 3, "division by zero"},
		{"if 1 = 2 then\n print 1\nelseif 1 / 0 then\n print 2\nendif", 3, "division by zero"},
		{"let a = [1]\nprint a[4]", 2, "out of bounds"},
		{"missing++", 1, "undefined variable: missing"},
	}
	for _, c := range cases {
		mb := NewMechanicalBasic()
		mb.SetPrintFunc(func(any) {})
		mb.RegisterFunc("burn", func(args ...any) (any, error) { return nil, hostErr })
		err := mb.Run(c.code)
		if err == nil {
			t.Errorf("expected an error for:\n%s", c.code)
			continue
		}
		var rt *RuntimeError
		if !errors.As(err, &rt) {
			t.Errorf("error %q is not a RuntimeError", err)
			continue
		}
		if rt.Line != c.line {
			t.Errorf("error %q is on line %d, want %d", err, rt.Line, c.line)
		}
		if !strings.Contains(err.Error(), c.text) || !strings.Contains(err.Error(), fmt.Sprintf("line %d,", c.line)) {
			t.Errorf("error %q should contain %q and its line", err, c.text)
		}
		if !strings.Contains(rt.Message(), c.text) || strings.Contains(rt.Message(), "line ") {
			t.Errorf("Message() = %q, want the text without a position", rt.Message())
		}
	}

	// The host's own error is still reachable underneath.
	mb := NewMechanicalBasic()
	mb.RegisterFunc("burn", func(args ...any) (any, error) { return nil, hostErr })
	if err := mb.Run("burn()"); !errors.Is(err, hostErr) {
		t.Errorf("errors.Is lost the host error: %v", err)
	}
	if err := mb.Load("function f()\n return burn()\nendfunction"); err != nil {
		t.Fatal(err)
	}
	if _, err := mb.Call("f"); !errors.Is(err, hostErr) || !strings.Contains(err.Error(), "line 2") {
		t.Errorf("Call: got %v", err)
	}

	// So are script errors and limits.
	var scriptErr *ScriptError
	if err := runErr("print 1\nerror(\"boom\")"); !errors.As(err, &scriptErr) || scriptErr.Message != "boom" || !strings.Contains(err.Error(), "line 2") {
		t.Errorf("script error: got %v", err)
	}
	var limit *LimitError
	if err := runErr("while true\nwend"); !errors.As(err, &limit) {
		t.Errorf("limit error: got %v", err)
	}
}

// What a CATCH variable receives has not changed: no position is added to it.
func TestCatchMessagesAreUnchanged(t *testing.T) {
	expect(t, "try\n let a = 1 / 0\ncatch e\n print e\nend try", "division by zero")
	expect(t, "try\n print nope\ncatch e\n print e\nend try", "undefined variable: nope")
	expect(t, "try\n error(\"mine\")\ncatch e\n print e\nend try", "mine")
	expect(t, "function f()\n return len(1)\nendfunction\ntry\n f()\ncatch e\n print e\nend try", "len expects a string, array or map, got number")

	mb := NewMechanicalBasic()
	mb.RegisterFunc("burn", func(args ...any) (any, error) { return nil, errors.New("disk on fire") })
	if got := run(t, mb, "try\n burn()\ncatch e\n print e\nend try"); !reflect.DeepEqual(got, []any{"disk on fire"}) {
		t.Errorf("got %#v", got)
	}
}

// -----------------------------------------------------------------------------
// Lint
// -----------------------------------------------------------------------------

func lintMessages(t *testing.T, mb *MechBasic, code string) []string {
	t.Helper()
	warnings, err := mb.Lint(code)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	var out []string
	for _, w := range warnings {
		out = append(out, w.String())
	}
	return out
}

func expectLint(t *testing.T, code string, line int, mentions ...string) {
	t.Helper()
	got := lintMessages(t, NewMechanicalBasic(), code)
	if len(got) != 1 {
		t.Errorf("got %d warnings %q, want 1 for:\n%s", len(got), got, code)
		return
	}
	for _, want := range append(mentions, fmt.Sprintf("line %d,", line)) {
		if !strings.Contains(got[0], want) {
			t.Errorf("warning %q does not mention %q", got[0], want)
		}
	}
}

func TestLintDiscardedResult(t *testing.T) {
	expectLint(t, "let arr = []\npush(arr, 1)", 2, "push(...)", "arr = push(arr, ...)")
	expectLint(t, "let arr = [2, 1]\nfor i = 0 to 1\n sort(arr)\nnext", 3, "arr = sort(arr, ...)")
	expectLint(t, "let s = \" a \"\ntrim(s)", 2, "trim(...)", "not used")

	// A host or script function of the same name is not ours to judge.
	mb := NewMechanicalBasic()
	mb.RegisterFunc("push", func(args ...any) (any, error) { return nil, nil })
	if got := lintMessages(t, mb, "let arr = []\npush(arr, 1)"); len(got) != 0 {
		t.Errorf("unexpected warnings: %q", got)
	}
	if got := lintLines(t, "function push(a, b)\nendfunction\nlet arr = []\npush(arr, 1)"); len(got) != 0 {
		t.Errorf("unexpected warnings on lines %v", got)
	}
	// remove() changes the map in place, so discarding its result is fine.
	if got := lintLines(t, "let m = {\"a\": 1}\nremove(m, \"a\")\nlet arr = push([], 1)\nprint len(arr)"); len(got) != 0 {
		t.Errorf("unexpected warnings on lines %v", got)
	}
}

func TestLintWholeNumberDivision(t *testing.T) {
	expectLint(t, "print 7 / 2", 1, "whole number", "float(a) / b", "int(a / b)")
	expectLint(t, "let done = 0\nlet total = 0\nfor i = 1 to 9\n total++\n done += 1\nnext\nlet pct = done * 100 / total", 7, "whole number")
	expectLint(t, "function f(items)\n let n = len(items)\n let half = n / 2\n return half\nendfunction", 3, "whole number")

	quiet := []string{
		"print 6 / 2",                               // exact
		"print 7 / 2.0",                             // a decimal operand
		"print float(7) / 2",                        // converted
		"print int(7 / 2)\nprint floor(7 / 2)",      // truncation stated
		"function f(w)\n return w / 2\nendfunction", // a parameter could be anything
		"let t = 0\nfor each x in [1.5, 2]\n t += x\nnext\nprint t / 2", // not known to be whole
		"let t = 0\nt = t + 0.5\nprint t / 2",
		"let n = val(\"3\")\nprint n / 2",
		"let g = 1\nfunction f()\n g = 2.5\nendfunction\nf()\nprint g / 2", // a function assigns the global
	}
	for _, code := range quiet {
		if got := lintLines(t, code); len(got) != 0 {
			t.Errorf("unexpected warnings on lines %v for:\n%s", got, code)
		}
	}
}

func TestLintIfWithStatementAndLaterEndif(t *testing.T) {
	expectLint(t, "let x = 1\nif x > 0 then x = 2\nprint x\nendif", 2, "ENDIF on line 4", "single-line IF")

	quiet := []string{
		"let x = 1\nif x > 0 then x = 2\nprint x",
		"let x = 1\nif x > 0 then x = 2 endif\nprint x",
		"let x = 1\nif x > 0 then\n x = 2\nendif",
		"let x = 1\nif x > 0 then\n if x > 1 then x = 2\n print x\nendif",
	}
	for _, code := range quiet {
		if got := lintLines(t, code); len(got) != 0 {
			t.Errorf("unexpected warnings on lines %v for:\n%s", got, code)
		}
	}
}
