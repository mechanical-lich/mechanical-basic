package basic

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

// Lint: sensitive values that become readable

const sensitiveAdvice = "; it should only be passed to http_request (body or headers)"

func nothing(args ...any) (any, error) { return nil, nil }

// sensitiveHost is set up the way a host with a secret() function would be.
func sensitiveHost(entries ...string) *MechBasic {
	mb := NewMechanicalBasic()
	for _, name := range []string{"secret", "http_request", "http_get", "file_write"} {
		mb.RegisterFunc(name, nothing)
	}
	mb.SetSensitiveValues(SensitiveValues{
		Sources: []string{"Secret"},
		Allowed: []AllowedArgument{
			{Func: "HTTP_Request", Arg: 3, Name: "body"},
			{Func: "http_request", Arg: 4, Name: "headers"},
		},
		EntryFunctions: entries,
	})
	return mb
}

func lintSensitive(t *testing.T, mb *MechBasic, code string) []string {
	t.Helper()
	warnings, err := mb.Lint(code)
	if err != nil {
		t.Fatalf("%v in\n%s", err, code)
	}
	lines := []string{}
	for _, w := range warnings {
		lines = append(lines, fmt.Sprintf("%d:%d %s", w.Line, w.Column, w.Message))
	}
	return lines
}

func expectSensitive(t *testing.T, mb *MechBasic, code string, want ...string) {
	t.Helper()
	if want == nil {
		want = []string{}
	}
	if got := lintSensitive(t, mb, code); !reflect.DeepEqual(got, want) {
		t.Errorf("got\n  %s\nwant\n  %s\nin\n%s", strings.Join(got, "\n  "), strings.Join(want, "\n  "), code)
	}
}

func TestLintSensitiveOffByDefault(t *testing.T) {
	code := "let t = secret(\"a\")\nprint t\nfile_write(\"f\", t)\nfunction run(args)\n return secret(\"a\")\nendfunction"
	mb := NewMechanicalBasic()
	mb.RegisterFunc("secret", nothing)
	mb.SetImportResolver(func(string) (string, error) {
		t.Error("Lint resolved an import although nothing is declared")
		return "", nil
	})
	expectSensitive(t, mb, code)
	expectSensitive(t, mb, "import \"lib\"\nprint secret(\"a\")")

	// Allowed places without a source, and an empty declaration, are off too.
	mb.SetSensitiveValues(SensitiveValues{Allowed: []AllowedArgument{{Func: "f", Arg: 1}}})
	expectSensitive(t, mb, code)
	mb.SetSensitiveValues(SensitiveValues{Sources: []string{"secret"}})
	if len(lintSensitive(t, mb, code)) != 3 {
		t.Error("declaring a source had no effect")
	}
	mb.SetSensitiveValues(SensitiveValues{})
	expectSensitive(t, mb, code)

	// A script's own function called secret is not the host's.
	own := NewMechanicalBasic()
	own.SetSensitiveValues(SensitiveValues{Sources: []string{"secret"}})
	expectSensitive(t, own, "function secret(n)\n return n\nendfunction\nprint secret(\"a\")")
}

// Every expression here gets t = secret("a") on line 1 and is printed.
func TestLintSensitiveSpread(t *testing.T) {
	spreads := []string{
		`t`, `"Bearer " & t`, `t & ""`, `"Bearer " + t`, `t + 1`, `-t`, `t * 2`,
		`mid(t, 2)`, `left(t, 3)`, `right(t, 3)`, `upper(t)`, `lcase(t)`, `trim(t)`, `left$(t, 1)`,
		`replace(t, "a", "b")`, `replace("x", "x", t)`, `str(t)`, `val(t)`, `asc(t)`, `split(t, "")`, `join([t], ",")`,
		`json_stringify({"k": t})`, `json_parse(t)`, `int(t)`, `reverse([t])`, `min(t, 1)`,
		`[1, t]`, `{"k": t}`, `{t: 1}`, `[t][0]`, `{"k": [t]}["k"]`, `push([], t)`, `push([t], 1)`,
		`get({"k": t}, "k")`, `get({}, "k", t)`, `values({"k": t})`, `secret("a")`,
	}
	for _, expr := range spreads {
		line := 1
		if expr == `secret("a")` {
			line = 2
		}
		got := lintSensitive(t, sensitiveHost(), "let t = secret(\"a\")\nprint "+expr)
		want := fmt.Sprintf(`the value from secret("a") on line %d is printed`, line) + sensitiveAdvice
		if len(got) != 1 || !strings.HasSuffix(got[0], want) || !strings.HasPrefix(got[0], "2:") {
			t.Errorf("print %s: got %q", expr, got)
		}
	}

	clean := []string{
		`len(t)`, `len(t) > 0`, `t = "x"`, `t <> ""`, `t < "m"`, `t and true`, `t or false`, `not t`,
		`typeof(t)`, `isnull(t)`, `contains(t, "x")`, `startswith(t, "x")`, `endswith(t, "x")`, `instr(t, "x")`,
		`has({"k": t}, "k")`, `{"k": 1}[t]`, `left("abc", len(t))`, `http_request("GET", "u", t)`, `"x"`,
	}
	for _, expr := range clean {
		expectSensitive(t, sensitiveHost(), "let t = secret(\"a\")\nprint "+expr)
	}
}

func TestLintSensitiveStatements(t *testing.T) {
	leaks := map[string]string{
		"assignment":            "a = t\nb = a\nprint b",
		"let":                   "let a = t\nprint a",
		"compound":              "a = \"x\"\na += t\nprint a",
		"kept by compound":      "a = t\na += 1\na++\nprint a",
		"map entry":             "h = {}\nh[\"A\"] = \"x\" & t\nprint h",
		"map key":               "h = {}\nh[t] = 1\nprint keys(h)",
		"compound entry":        "h = {\"A\": \"x\"}\nh[\"A\"] += t\nprint h[\"A\"]",
		"nested entry":          "h = {\"A\": {}}\nh[\"A\"][\"B\"] = t\nprint str(h)",
		"array slot":            "dim a(3)\na[1] = t\nprint a(1)",
		"push":                  "a = []\na = push(a, t)\nprint a[0]",
		"for each":              "for each x in [t]\nprint x\nnext",
		"for bounds":            "for i = 1 to val(t)\nprint i\nnext",
		"other name for a map":  "h = {}\ng = h\ng[\"A\"] = t\nprint h",
		"other name, reversed":  "h = {}\ng = h\nh[\"A\"] = t\nprint g",
		"map inside a map":      "h = {}\nr = {\"headers\": h}\nh[\"A\"] = t\nprint r",
		"map read from a map":   "r = {\"headers\": {}}\nh = r[\"headers\"]\nh[\"A\"] = t\nprint r",
		"stored through a path": "h = {}\nr = {\"headers\": h}\nr[\"headers\"][\"A\"] = t\nprint h",
	}
	for name, code := range leaks {
		got := lintSensitive(t, sensitiveHost(), "t = secret(\"a\")\n"+code)
		if len(got) != 1 || !strings.Contains(got[0], `the value from secret("a") on line 1 is printed`) {
			t.Errorf("%s: got %q in\n%s", name, got, code)
		}
	}

	quiet := map[string]string{
		"reassigned":               "t = \"\"\nprint t",
		"reassigned by let":        "let t = \"\"\nprint t",
		"reassigned map":           "h = {\"A\": t}\nh = {}\nprint h",
		"test and message":         "if len(t) > 0 then\nprint \"found\"\nendif",
		"text next to a map":       "r = {\"url\": \"u\"}\nu = r[\"url\"]\nr[\"token\"] = t\nprint u",
		"text in a map":            "a = {\"url\": \"u\"}\nu = a[\"url\"]\nr = {\"url\": u, \"h\": {}}\nr[\"h\"][\"A\"] = t\nprint u",
		"old map under a new name": "h = {}\ng = h\nh = {}\nh[\"A\"] = t\nprint g",
		"response":                 "r = http_request(\"POST\", \"u\", t, {\"A\": t})\nprint r[\"body\"]",
	}
	for name, code := range quiet {
		if got := lintSensitive(t, sensitiveHost(), "t = secret(\"a\")\n"+code); len(got) != 0 {
			t.Errorf("%s: got %q in\n%s", name, got, code)
		}
	}
}

func TestLintSensitiveSinks(t *testing.T) {
	from := `the value from secret("github") on line 2 `
	run := func(line string) string {
		return "function run(args)\n t = secret(\"github\")\n " + line + "\nendfunction"
	}
	cases := []struct {
		line string
		want []string
	}{
		{`print t`, []string{"3:8 " + from + "is printed" + sensitiveAdvice}},
		{`print("t: " & t)`, []string{"3:8 " + from + "is printed" + sensitiveAdvice}},
		{`print "x", t; len(t); t`, []string{
			"3:13 " + from + "is printed" + sensitiveAdvice,
			"3:24 " + from + "is printed" + sensitiveAdvice,
		}},
		{`print t & upper(t) & t`, []string{"3:8 " + from + "is printed" + sensitiveAdvice}},
		{`return {"token": t}`, []string{"3:9 " + from + "is returned by run" + sensitiveAdvice}},
		{`return len(t)`, nil},
		{`file_write("f.txt", t)`, []string{"3:22 " + from + "is passed to file_write as argument 2" + sensitiveAdvice}},
		{`return http_get("https://x/?k=" & t)`, []string{"3:18 " + from + "is passed to http_get as argument 1" + sensitiveAdvice}},
		{`error("bad token " & t)`, []string{"3:8 " + from + "is used as an error message" + sensitiveAdvice}},
		{`mystery(1, t)`, []string{"3:13 " + from + "is passed to mystery, a function this check cannot find and look into" + sensitiveAdvice}},

		// The allowed arguments are told apart by position.
		{`http_request("POST", "https://x", t, {"Authorization": "Bearer " & t})`, nil},
		{`http_request("GET", "https://x/?k=" & t, "", {"A": t})`, []string{
			"3:22 " + from + "is passed to http_request as argument 2" + sensitiveAdvice}},
		{`http_request(t, "https://x")`, []string{"3:15 " + from + "is passed to http_request as argument 1" + sensitiveAdvice}},
	}
	for _, c := range cases {
		expectSensitive(t, sensitiveHost("run"), run(c.line), c.want...)
	}
}

func TestLintSensitiveAdvice(t *testing.T) {
	mb := NewMechanicalBasic()
	declare := func(allowed ...AllowedArgument) {
		mb.SetSensitiveValues(SensitiveValues{Sources: []string{"api_key"}, Allowed: allowed})
	}
	// Host functions need not be registered yet, and a source without
	// arguments can be called by its bare name.
	declare()
	expectSensitive(t, mb, "print api_key", "1:7 the value from api_key() on line 1 is printed; it should not leave the script")
	declare(AllowedArgument{Func: "sign", Arg: 1}, AllowedArgument{Func: "send", Arg: 2, Name: "auth"}, AllowedArgument{Func: "sign", Arg: 3})
	expectSensitive(t, mb, "sign(api_key, 1, api_key())\nprint api_key",
		"2:7 the value from api_key() on line 2 is printed; it should only be passed to sign (argument 1 or argument 3) or send (auth)")
	// A variable of that name is not the function.
	expectSensitive(t, mb, "api_key = 5\nprint api_key")
}

func TestLintSensitiveNamesTheRightSource(t *testing.T) {
	code := `a = secret("one")
b = secret("two")
c = secret("three")
name = "x"
print secret(name)
print b
print c & a`
	expectSensitive(t, sensitiveHost(), code,
		`5:7 the value from secret(name) on line 5 is printed`+sensitiveAdvice,
		`6:7 the value from secret("two") on line 2 is printed`+sensitiveAdvice,
		`7:7 the values from secret("one") on line 1 and secret("three") on line 3 are printed; they should only be passed to http_request (body or headers)`)
}

func TestLintSensitiveFlow(t *testing.T) {
	cases := []struct {
		name, code string
		leaks      []int // lines
	}{
		{"one branch", "t = \"\"\nif x() then\n t = secret(\"a\")\nendif\nprint t", []int{5}},
		{"variable from one branch only", "if x() then\n t = secret(\"a\")\nendif\nprint t", []int{4}},
		{"else branch", "if x() then\n t = \"\"\nelse\n t = secret(\"a\")\nendif\nprint t", []int{6}},
		{"elseif branch", "t = 1\nif x() then\n t = 2\nelseif x() then\n t = secret(\"a\")\nendif\nprint t", []int{7}},
		{"inside the clean branch", "if x() then\n t = secret(\"a\")\nelse\n t = \"\"\n print t\nendif", nil},
		{"cleaned in one branch", "t = secret(\"a\")\nif x() then\n t = \"\"\nendif\nprint t", []int{5}},
		{"cleaned in every branch", "t = secret(\"a\")\nif x() then\n t = \"\"\nelse\n t = 1\nendif\nprint t", nil},
		{"branch that returns", "function run()\n t = secret(\"a\")\n if t = \"\" then\n  t = \"none\"\n  return t\n endif\nendfunction", nil},
		{"leak after an early return", "function run()\n t = \"\"\n if x() then\n  return 1\n else\n  t = secret(\"a\")\n endif\n return t\nendfunction", []int{8}},

		{"while", "t = \"\"\nwhile x()\n print t\n t = secret(\"a\")\nwend", []int{3}},
		{"while, two rounds", "a = \"\"\nb = \"\"\nwhile x()\n print b\n b = a\n a = secret(\"a\")\nwend", []int{4}},
		{"for", "t = \"\"\nfor i = 1 to 2\n print t\n t = secret(\"a\")\nnext", []int{3}},
		{"for each", "t = \"\"\nfor each i in [1, 2]\n print t\n t = secret(\"a\")\nnext", []int{3}},
		{"do", "t = \"\"\ndo\n print t\n t = secret(\"a\")\nloop while x()", []int{3}},
		{"after a loop", "t = \"\"\nfor i = 1 to 2\n t = secret(\"a\")\nnext\nprint t", []int{5}},
		{"loop that may not run", "t = secret(\"a\")\nwhile x()\n t = \"\"\nwend\nprint t", []int{5}},
		{"loop that runs at least once", "t = secret(\"a\")\ndo\n t = \"\"\nloop while x()\nprint t", nil},
		{"cleaned before use each round", "for i = 1 to 2\n t = \"\"\n print t\n t = secret(\"a\")\nnext", nil},
		{"break", "t = \"\"\ndo\n t = secret(\"a\")\n if x() then break\n t = \"\"\nloop while x()\nprint t", []int{7}},
		{"continue", "t = \"\"\ndo\n print t\n t = secret(\"a\")\n if x() then continue\n t = \"\"\nloop while x()", []int{3}},
		{"loop variable of its own", "t = \"\"\nfor i = 1 to 2\n let t = secret(\"a\")\nnext\nprint t", nil},

		{"catch", "t = \"\"\ntry\n t = secret(\"a\")\n x()\n t = \"\"\ncatch e\n print t\n print e\nend try", []int{7}},
		{"after a catch", "t = \"\"\ntry\n x()\ncatch\n t = secret(\"a\")\nend try\nprint t", []int{7}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			mb := sensitiveHost()
			mb.RegisterFunc("x", nothing)
			warnings, err := mb.Lint(c.code)
			if err != nil {
				t.Fatal(err)
			}
			var lines []int
			for _, w := range warnings {
				if strings.Contains(w.Message, "secret(") {
					lines = append(lines, w.Line)
				}
			}
			if !reflect.DeepEqual(lines, c.leaks) {
				t.Errorf("leaks on lines %v, want %v: %v", lines, c.leaks, warnings)
			}
		})
	}
}

func TestLintSensitiveFunctions(t *testing.T) {
	// A sensitive return in a helper taints the call, and is no leak itself.
	helpers := `function token()
 return secret("a")
endfunction
function bearer(t)
 return "Bearer " & t
endfunction
function run(args)
 http_request("GET", bearer("x"), "", {"A": bearer(token())})
 name = bearer("nobody")
 print name
 `
	expectSensitive(t, sensitiveHost("run"), helpers+"return 1\nendfunction")
	expectSensitive(t, sensitiveHost("run"), helpers+"return bearer(token)\nendfunction",
		`11:9 the value from secret("a") on line 2 is returned by run`+sensitiveAdvice)

	// Into a parameter, through two functions, reported where it is printed.
	expectSensitive(t, sensitiveHost("run"), `function show(x)
 print x
endfunction
function log_it(x, y)
 show(y)
 print x
endfunction
function run(args)
 log_it("a", "b")
 log_it("a", secret("a"))
endfunction`, `2:8 the value from secret("a") on line 10 is printed`+sensitiveAdvice)

	// A helper that fills in a map it is given.
	expectSensitive(t, sensitiveHost("run"), `function sign(h, t)
 h["A"] = t
endfunction
function run(args)
 h = {}
 other = {}
 sign(h, secret("a"))
 sign(other, "x")
 print other
 http_request("GET", "u", "", h)
 return h
endfunction`, `11:9 the value from secret("a") on line 7 is returned by run`+sensitiveAdvice)

	// Through a global, set at the top level or by another function.
	expectSensitive(t, sensitiveHost("run"), `key = secret("a")
other = ""
function fill()
 other = key
endfunction
function run(args)
 print key
 fill()
 print other
 key = ""
 print key
endfunction`,
		`7:8 the value from secret("a") on line 1 is printed`+sensitiveAdvice,
		`9:8 the value from secret("a") on line 1 is printed`+sensitiveAdvice)

	// A function does not see its caller's variables, and recursion ends.
	expectSensitive(t, sensitiveHost("run"), `function f(n, t)
 if n = 0 then return t
 return f(n - 1, t & "x")
endfunction
function run(args)
 t = secret("a")
 print f(3, "x")
 print f(3, t)
endfunction`, `8:8 the value from secret("a") on line 6 is printed`+sensitiveAdvice)
}

func TestLintSensitiveEntryFunctions(t *testing.T) {
	code := `function token()
 return secret("a")
endfunction
function run(args)
 if args = 1 then print run(0)
 return token()
endfunction
function spare()
 return secret("b")
endfunction`
	printWarning := `5:25 the value from secret("a") on line 2 is printed` + sensitiveAdvice
	runWarning := `6:9 the value from secret("a") on line 2 is returned by run` + sensitiveAdvice
	expectSensitive(t, sensitiveHost("RUN"), code, printWarning, runWarning)
	// Without names: whatever the rest of the script does not call.
	expectSensitive(t, sensitiveHost(), code, printWarning, runWarning, `9:9 the value from secret("b") on line 9 is returned by spare`+sensitiveAdvice)
}

func TestLintSensitiveImports(t *testing.T) {
	libs := map[string]string{
		"util": `import "inner"
lib_key = secret("lib")
function show(x)
 print x
endfunction
function bearer(x)
 return "Bearer " & x
endfunction
function unused()
 return secret("c")
endfunction`,
		"inner":  "import \"util\"\nfunction inner_key()\n return secret(\"i\")\nendfunction",
		"broken": "function (",
	}
	mb := sensitiveHost()
	mb.SetImportResolver(func(name string) (string, error) {
		if src, ok := libs[name]; ok {
			return src, nil
		}
		return "", errors.New("no such library")
	})
	expectSensitive(t, mb, `let t = secret("a")
import "util"
show("x")
show(t)
print bearer("x")
http_request("GET", "u", bearer(t))
print bearer(t)
print lib_key
print inner_key()`,
		`2:1 the value from secret("a") on line 1 is printed on line 4 of the imported "util"`+sensitiveAdvice,
		`7:7 the value from secret("a") on line 1 is printed`+sensitiveAdvice,
		`8:7 the value from secret("lib") on line 2 of the imported "util" is printed`+sensitiveAdvice,
		`9:7 the value from secret("i") on line 3 of the imported "inner" is printed`+sensitiveAdvice)

	unknown := `3:6 the value from secret("a") on line 1 is passed to show, a function this check cannot find and look into` + sensitiveAdvice
	for _, name := range []string{"missing", "broken"} {
		expectSensitive(t, mb, "let t = secret(\"a\")\nimport \""+name+"\"\nshow(t)\nshow(1)", unknown)
	}
	expectSensitive(t, sensitiveHost(), "let t = secret(\"a\")\nimport \"util\"\nshow(t)", unknown)
}

// The declaration must not change what a script does.
func TestSensitiveValuesDoNotAffectRunning(t *testing.T) {
	mb := NewMechanicalBasic()
	mb.RegisterFunc("secret", func(...any) (any, error) { return "s3", nil })
	mb.SetSensitiveValues(SensitiveValues{Sources: []string{"secret"}})
	var got any
	mb.SetPrintFunc(func(v any) { got = v })
	if err := mb.Run(`print "x" & secret("a")`); err != nil || got != "xs3" {
		t.Errorf("got %v, %v", got, err)
	}
}
