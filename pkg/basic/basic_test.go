package basic

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"
)

// run executes code and returns everything it printed.
func run(t *testing.T, mb *MechBasic, code string) []any {
	t.Helper()
	var out []any
	mb.SetPrintFunc(func(v any) { out = append(out, v) })
	if err := mb.Run(code); err != nil {
		t.Fatalf("unexpected error: %v\n--- code ---\n%s", err, code)
	}
	return out
}

func expect(t *testing.T, code string, want ...any) {
	t.Helper()
	got := run(t, NewMechanicalBasic(), code)
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %#v, want %#v\n--- code ---\n%s", got, want, code)
	}
}

func runErr(code string) error {
	mb := NewMechanicalBasic()
	mb.SetPrintFunc(func(any) {})
	return mb.Run(code)
}

// -----------------------------------------------------------------------------
// Loops
// -----------------------------------------------------------------------------

func TestWhileLoop(t *testing.T) {
	expect(t, `
let n = 0
while n < 3
    n++
wend
print n`, 3)
}

func TestWhileEndSpellings(t *testing.T) {
	for _, end := range []string{"wend", "WEND", "end while", "endwhile"} {
		expect(t, "let n = 0\nwhile n < 2\n n++\n"+end+"\nprint n", 2)
	}
}

func TestWhileBreakAndContinue(t *testing.T) {
	expect(t, `
let n = 0
let total = 0
while true
    n++
    if n = 2 then
        continue
    endif
    if n > 4 then
        exit while
    endif
    total += n
wend
print total`, 8) // 1 + 3 + 4
}

func TestDoLoopForms(t *testing.T) {
	expect(t, "let n = 0\ndo while n < 3\n n++\nloop\nprint n", 3)
	expect(t, "let n = 0\ndo until n = 3\n n++\nloop\nprint n", 3)
	expect(t, "let n = 10\ndo\n n++\nloop while n < 3\nprint n", 11)
	expect(t, "let n = 0\ndo\n n++\nloop until n >= 3\nprint n", 3)
	expect(t, "let n = 0\ndo\n n++\n if n = 5 then\n exit do\n endif\nloop\nprint n", 5)
}

func TestForStep(t *testing.T) {
	expect(t, "for i = 0 to 6 step 2\n print i\nnext i", 0, 2, 4, 6)
	expect(t, "for i = 3 to 1 step -1\n print i\nnext", 3, 2, 1)
	if err := runErr("for i = 1 to 3 step 0\nnext"); err == nil {
		t.Error("expected an error for a zero step")
	}
}

func TestForContinue(t *testing.T) {
	expect(t, "for i = 1 to 4\n if i = 2 then\n continue\n endif\n print i\nnext", 1, 3, 4)
	expect(t, "for i = 1 to 4\n if i = 3 then\n exit for\n endif\n print i\nnext", 1, 2)
}

func TestForEach(t *testing.T) {
	expect(t, `for each x in ["a", "b"]`+"\n print x\nnext x", "a", "b")
	expect(t, `let m = {"b": 2, "a": 1}`+"\nfor each k in m\n print k + m[k]\nnext", "a1", "b2")
}

func TestWhileHitsIterationLimit(t *testing.T) {
	mb := NewMechanicalBasic()
	mb.SetMaxIterations(50)
	err := mb.Run("while true\nwend")
	var limit *LimitError
	if !errors.As(err, &limit) {
		t.Fatalf("expected a LimitError, got %v", err)
	}
}

// -----------------------------------------------------------------------------
// QBasic-flavoured spellings
// -----------------------------------------------------------------------------

func TestQBasicSpellings(t *testing.T) {
	expect(t, `
' a QBasic comment
FUNCTION Greet$(name$)
    IF name$ = "" THEN
        RETURN "nobody"
    END IF
    RETURN "hi " + name$
END FUNCTION
PRINT Greet$("igor")
PRINT 7 MOD 3
PRINT 2 ^ 10
PRINT -2 ^ 2
PRINT 2 ^ 3 ^ 2
PRINT 2 ^ -1`, "hi igor", 1, 1024, -4, 512, 0.5)
}

func TestPrintLists(t *testing.T) {
	expect(t, `print "a", 1; "b"`, "a 1b")
	expect(t, `print`, "")
	expect(t, `print 5`, 5) // a single item keeps its type
}

func TestParenIndexing(t *testing.T) {
	expect(t, "dim a(3)\na(1) = 7\na(1) += 1\nprint a(1)\nprint a[1]", 8, 8)
}

func TestExitFunction(t *testing.T) {
	expect(t, "function f()\n exit function\n print 1\nend function\nf()\nprint 2", 2)
}

// -----------------------------------------------------------------------------
// Backwards compatibility: the new keywords are still ordinary names
// -----------------------------------------------------------------------------

func TestNewKeywordsRemainUsableAsVariables(t *testing.T) {
	words := []string{"while", "wend", "do", "loop", "until", "try", "catch", "end",
		"endtry", "endwhile", "import", "continue", "exit", "step", "each", "in", "mod"}
	for _, w := range words {
		code := fmt.Sprintf("let %[1]s = 1\n%[1]s = %[1]s + 1\n%[1]s += 1\n%[1]s++\nprint %[1]s", w)
		expect(t, code, 4)
		expect(t, fmt.Sprintf("dim %[1]s(2)\n%[1]s[1] = 9\nprint %[1]s[1]", w), 9)
	}
}

func TestNewKeywordsRemainUsableAsLoopVariables(t *testing.T) {
	expect(t, "for each = 1 to 2\n print each\nnext each", 1, 2)
	expect(t, "for step = 1 to 2\n print step\nnext step", 1, 2)
}

func TestNewKeywordsRemainUsableAsFunctions(t *testing.T) {
	// Script-defined
	expect(t, "function while(x)\n return x + 1\nendfunction\nwhile(1)\nprint while(1)", 2)
	expect(t, "function mod(x)\n return x\nendfunction\nlet a = 5\nprint mod(3)", 3)

	// Host-registered
	mb := NewMechanicalBasic()
	calls := 0
	mb.RegisterFunc("while", func(args ...any) (any, error) { calls++; return nil, nil })
	run(t, mb, "while(1)\nwhile(2)")
	if calls != 2 {
		t.Errorf("host function 'while' called %d times, want 2", calls)
	}
}

func TestBuiltinsNeverShadowExistingFunctions(t *testing.T) {
	// A script that already defined its own len() keeps it.
	expect(t, "function len(s)\n return 99\nendfunction\nprint len(\"abc\")", 99)

	// So does a host that registered one.
	mb := NewMechanicalBasic()
	mb.RegisterFunc("split", func(args ...any) (any, error) { return "host", nil })
	got := run(t, mb, `print split("a,b", ",")`)
	if !reflect.DeepEqual(got, []any{"host"}) {
		t.Errorf("got %#v, want host function result", got)
	}
}

// -----------------------------------------------------------------------------
// Maps, arrays and JSON
// -----------------------------------------------------------------------------

func TestMapsAndArrays(t *testing.T) {
	expect(t, `
let m = {
    "name": "igor",
    "tags": [1, 2, 3],
    "nested": {"deep": {"x": 5}}
}
print m["name"]
print m["tags"][2]
print m["nested"]["deep"]["x"]
m["nested"]["deep"]["x"] += 1
m["tags"][0] = 10
m["new"] = true
print m["nested"]["deep"]["x"]
print m["tags"][0]
print len(m)
print has(m, "new")
print has(m, "nope")
print get(m, "nope", "fallback")
print join(keys(m), ",")`,
		"igor", 3, 5, 6, 10, 4, true, false, "fallback", "name,nested,new,tags")
}

func TestMissingKeyIsAnError(t *testing.T) {
	err := runErr(`let m = {}` + "\nprint m[\"x\"]")
	if err == nil || !strings.Contains(err.Error(), "not found") {
		t.Errorf("expected a key-not-found error, got %v", err)
	}
}

func TestPushLeavesOriginalAlone(t *testing.T) {
	expect(t, "let a = [1]\nlet b = push(a, 2)\nlet c = push(a, 3)\nprint len(a)\nprint b[1]\nprint c[1]", 1, 2, 3)
}

func TestJSON(t *testing.T) {
	expect(t, `
let data = json_parse("{\"count\": 2, \"ratio\": 0.5, \"items\": [{\"id\": 7}], \"none\": null}")
print data["count"] + 1
print data["ratio"]
print data["items"][0]["id"]
print isnull(data["none"])
print json_stringify({"b": [1, "x"], "a": true})`,
		3, 0.5, 7, true, `{"a":true,"b":[1,"x"]}`)

	if err := runErr(`json_parse("{nope")`); err == nil {
		t.Error("expected json_parse to fail on bad JSON")
	}
}

func TestHostValuesAreIndexable(t *testing.T) {
	mb := NewMechanicalBasic()
	mb.RegisterFunc("fetch", func(args ...any) (any, error) {
		return map[string]any{"status": 200, "rows": []any{"a", "b"}}, nil
	})
	got := run(t, mb, "let r = fetch()\nprint r[\"status\"]\nprint r[\"rows\"][1]")
	if !reflect.DeepEqual(got, []any{200, "b"}) {
		t.Errorf("got %#v", got)
	}
}

// -----------------------------------------------------------------------------
// Strings
// -----------------------------------------------------------------------------

func TestStringFunctions(t *testing.T) {
	expect(t, `
print len("héllo")
print mid("abcdef", 2, 3)
print mid$("abcdef", 4)
print left("abcdef", 2)
print right$("abcdef", 2)
print upper("abc")
print lcase$("ABC")
print trim("  x  ")
print instr("hello", "l")
print instr(4, "hello", "l")
print instr("hello", "z")
print replace("a-b-c", "-", "+")
print join(split("a,b,c", ","), "|")
print startswith("hello", "he")
print endswith("hello", "he")
print contains("hello", "ell")
print contains([1, 2], 2)
print str(42) + "!"
print val("42") + 1
print val("1.5")
print val("nope")
print chr(65)
print asc("A")
print typeof({})`,
		5, "bcd", "def", "ab", "ef", "ABC", "abc", "x", 3, 4, 0, "a+b+c", "a|b|c",
		true, false, true, true, "42!", 43, 1.5, 0, "A", 65, "map")
}

// -----------------------------------------------------------------------------
// Errors
// -----------------------------------------------------------------------------

func TestTryCatch(t *testing.T) {
	expect(t, `
try
    print 1 / 0
catch e
    print "caught: " + e
end try
print "after"`, "caught: division by zero", "after")
}

func TestTryCatchScriptAndHostErrors(t *testing.T) {
	mb := NewMechanicalBasic()
	mb.RegisterFunc("fail", func(args ...any) (any, error) { return nil, errors.New("host said no") })
	got := run(t, mb, `
try
    error("custom")
catch e
    print e
endtry
try
    fail()
catch e
    print e
endtry
try
    print "fine"
catch
    print "never"
endtry`)
	if !reflect.DeepEqual(got, []any{"custom", "host said no", "fine"}) {
		t.Errorf("got %#v", got)
	}
}

func TestTryCatchUnwindsFunctionsAndLoops(t *testing.T) {
	expect(t, `
function boom(n)
    for i = 1 to 3
        if i = n then
            error("at " + i)
        endif
    next
    return "ok"
endfunction

function safe(n)
    try
        return boom(n)
    catch e
        return "recovered " + e
    end try
endfunction

print safe(2)
print safe(9)
let x = 1
print x`, "recovered at 2", "ok", 1)
}

func TestUncaughtScriptError(t *testing.T) {
	err := runErr(`error("boom")`)
	var scriptErr *ScriptError
	if !errors.As(err, &scriptErr) || scriptErr.Message != "boom" {
		t.Errorf("expected ScriptError boom, got %v", err)
	}
}

func TestLimitsCannotBeCaught(t *testing.T) {
	mb := NewMechanicalBasic()
	mb.SetMaxIterations(20)
	mb.SetPrintFunc(func(any) {})
	err := mb.Run("try\n while true\n wend\ncatch e\n print e\nend try")
	var limit *LimitError
	if !errors.As(err, &limit) {
		t.Errorf("expected the iteration limit to escape TRY, got %v", err)
	}
}

// -----------------------------------------------------------------------------
// Limits and cancellation
// -----------------------------------------------------------------------------

func TestRunawayRecursionIsStopped(t *testing.T) {
	err := runErr("function f(n)\n return f(n + 1)\nendfunction\nf(1)")
	var limit *LimitError
	if !errors.As(err, &limit) {
		t.Fatalf("expected a LimitError, got %v", err)
	}
}

func TestDeepButFiniteRecursionStillWorks(t *testing.T) {
	expect(t, "function f(n)\n if n = 0 then\n return 0\n endif\n return 1 + f(n - 1)\nendfunction\nprint f(5000)", 5000)
}

func TestContextCancellation(t *testing.T) {
	mb := NewMechanicalBasic()
	mb.SetMaxIterations(1 << 60)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()

	done := make(chan error, 1)
	go func() { done <- mb.RunContext(ctx, "while true\nwend") }()

	select {
	case err := <-done:
		var limit *LimitError
		if !errors.As(err, &limit) || !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("expected a LimitError wrapping DeadlineExceeded, got %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("script was not stopped by its context")
	}
}

func TestDeepNestingIsRejectedNotCrashed(t *testing.T) {
	code := "let x = " + strings.Repeat("(", 5000) + "1" + strings.Repeat(")", 5000)
	if err := NewMechanicalBasic().Validate(code); err == nil {
		t.Error("expected deeply nested parentheses to be rejected")
	}
}

// -----------------------------------------------------------------------------
// Import
// -----------------------------------------------------------------------------

func TestImport(t *testing.T) {
	sources := map[string]string{
		"util":  "import \"other\"\nlet loaded = \"yes\"\nfunction double(x)\n return x * 2\nendfunction\nfunction shadowed()\n return \"from util\"\nendfunction",
		"other": "import \"util\"\nfunction triple(x)\n return x * 3\nendfunction",
	}
	mb := NewMechanicalBasic()
	mb.SetImportResolver(func(name string) (string, error) {
		src, ok := sources[name]
		if !ok {
			return "", errors.New("no such module")
		}
		return src, nil
	})

	got := run(t, mb, `
import "util"
import "util"
function shadowed()
    return "from main"
endfunction
print double(4)
print triple(2)
print loaded
print shadowed()`)
	if !reflect.DeepEqual(got, []any{8, 6, "yes", "from main"}) {
		t.Errorf("got %#v", got)
	}

	if err := mb.Run(`import "missing"`); err == nil || !strings.Contains(err.Error(), "no such module") {
		t.Errorf("expected the resolver's error, got %v", err)
	}
}

func TestImportWithLoadAndCall(t *testing.T) {
	mb := NewMechanicalBasic()
	mb.SetImportResolver(func(name string) (string, error) {
		return "function helper()\n return 42\nendfunction", nil
	})
	if err := mb.Load("import \"lib\"\nfunction main()\n return helper() + 1\nendfunction"); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		got, err := mb.Call("main")
		if err != nil || got != 43 {
			t.Errorf("got %v, %v; want 43", got, err)
		}
	}
}

func TestImportNeedsResolverAndTopLevel(t *testing.T) {
	if err := runErr(`import "x"`); err == nil {
		t.Error("expected IMPORT to fail without a resolver")
	}
	if err := NewMechanicalBasic().Validate("if true then\n import \"x\"\nendif"); err == nil {
		t.Error("expected IMPORT inside a block to be rejected")
	}
}

func TestNonASCIIStringLiteralsSurvive(t *testing.T) {
	expect(t, `print "héllo → 世界"`, "héllo → 世界")
}

func TestDoubleEqualsAndOptionalThen(t *testing.T) {
	expect(t, `
let a = "x"
if a == "x"
    print "eq"
end if
if a == "y"
    print "no"
elseif a == "x" and 1 == 1
    print "elseif"
else
    print "no"
endif
print 2 == 2
print a == "z"`, "eq", "elseif", true, false)

	// == is a comparison only; it must not become an assignment.
	if err := NewMechanicalBasic().Validate("let x = 1\nx == 5"); err == nil {
		t.Error("x == 5 as a statement should still be a syntax error")
	}
	// A condition followed by something other than THEN or a line break is still an error.
	if err := NewMechanicalBasic().Validate("if 1 = 1 print 2\nendif"); err == nil {
		t.Error("IF without THEN on the same line as a statement should be an error")
	}
}

func lintLines(t *testing.T, code string) []int {
	t.Helper()
	warnings, err := NewMechanicalBasic().Lint(code)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	lines := []int{}
	for _, w := range warnings {
		lines = append(lines, w.Line)
	}
	return lines
}

func TestLintFlagsShadowingLetInForLoops(t *testing.T) {
	code := `function run(args)
    let col = -1
    let total = 0
    for i = 0 to 3
        if i = 2 then
            let col = i
        endif
        let tmp = i
        let tmp = tmp + 1
        total += tmp
    next
    for each x in [1, 2]
        dim total(3)
        for j = 0 to 1
            let x = j
        next
    next
    return col
endfunction`
	if got := lintLines(t, code); !reflect.DeepEqual(got, []int{6, 13, 15}) {
		t.Errorf("warnings on lines %v, want [6 13 15]", got)
	}

	warnings, _ := NewMechanicalBasic().Lint(code)
	msg := warnings[0].String()
	for _, want := range []string{"line 6, column 13", "LET col", "declared on line 2", "assign without LET"} {
		if !strings.Contains(msg, want) {
			t.Errorf("warning %q does not mention %q", msg, want)
		}
	}
}

func TestLintTopLevelAndImplicitDeclarations(t *testing.T) {
	// Top-level code is checked too, and a plain assignment declares a name.
	if got := lintLines(t, "found = 0\nfor i = 1 to 2\n let found = i\nnext"); !reflect.DeepEqual(got, []int{3}) {
		t.Errorf("warnings on lines %v, want [3]", got)
	}
}

func TestLintStaysQuietOnCorrectCode(t *testing.T) {
	quiet := []string{
		// Plain assignment in the loop is the right way.
		"let col = -1\nfor i = 0 to 3\n col = i\nnext",
		// A loop-local variable with no outer namesake.
		"for i = 0 to 3\n let tmp = i\nnext\nfor i = 0 to 3\n let tmp = i\nnext",
		// Declared after the loop, so nothing was shadowed.
		"for i = 0 to 3\n let later = i\nnext\nlet later = 5",
		// WHILE, DO and IF share the surrounding scope: LET there really does reassign.
		"let n = 0\nwhile n < 3\n let n = n + 1\nwend\nif n = 3 then\n let n = 0\nendif",
		// Shadowing a global from inside a function is deliberate and documented.
		"let score = 1\nfunction f()\n let score = 2\n for i = 1 to 2\n score = i\n next\nendfunction",
		// Another function's locals are unrelated.
		"function a()\n let v = 1\nendfunction\nfunction b()\n for i = 1 to 2\n let v = i\n next\nendfunction",
	}
	for _, code := range quiet {
		if got := lintLines(t, code); len(got) != 0 {
			t.Errorf("unexpected warnings on lines %v for:\n%s", got, code)
		}
	}

	if _, err := NewMechanicalBasic().Lint("if 1 andalso 2 then\nendif"); err == nil {
		t.Error("Lint should return syntax errors")
	}
}

func TestForInWithoutEach(t *testing.T) {
	expect(t, `for x in ["a", "b"]`+"\n print x\nnext x", "a", "b")
	expect(t, `let m = {"k": 1}`+"\nfor key in keys(m)\n print key\nnext", "k")
	// "in" is still a legal counting-loop variable.
	expect(t, "for in = 1 to 2\n print in\nnext in", 1, 2)
}

func TestContinueBeforeBlockEndOnSameLine(t *testing.T) {
	expect(t, "for i = 1 to 3\n if i = 2 then continue endif\n print i\nnext", 1, 3)
	expect(t, "for i = 1 to 3\n if i = 2 then continue end if\n print i\nnext", 1, 3)
	expect(t, "let i = 0\nwhile i < 3\n i++\n if i = 2 then continue else print i endif\nwend", 1, 3)
	// continue is still usable as a name.
	expect(t, "let continue = 5\nprint continue", 5)
}

func TestAmpersandJoinsText(t *testing.T) {
	expect(t, `
let name = "igor"
let n = 3
print "hi " & name
print name & " (" & n & ")"
print 1 & 2
print "total: " & n + 4
print "a" & 1.5 & true
let s = "x"
s = s & "y" & "z"
print s
print len("ab" & "cd")
print "a" & "b" = "ab"
if "a" & "b" = "ab" and 2 > 1 then print "yes"`,
		"hi igor", "igor (3)", "12", "total: 7", "a1.5true", "xyz", 4, true, "yes")

	// The older + spelling is unchanged, including number addition.
	expect(t, `print "a" + 1`+"\nprint 1 + 2", "a1", 3)
}

func TestDoubleSlashComments(t *testing.T) {
	expect(t, `
// a comment on its own line
let x = 10 // a comment after code. With a full stop? And a question mark.
    // indented, with "quotes" and 'apostrophes'
let y = x / 2 // division still works
print y
print "http://example.org//path" // slashes inside a string are text
print 9 / 3 / 1`, 5, "http://example.org//path", 3)
}
