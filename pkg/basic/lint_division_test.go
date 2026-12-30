package basic

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
)

// Lint: a / that may drop its fraction

func TestLintDivisionFlagged(t *testing.T) {
	cases := []struct {
		name, code   string
		line, column int
		expr         string // the division as named in the message
		fixed        string // the spelling the message suggests
	}{
		{"variables", "print total / count", 1, 7, "total / count", "float(total) / count"},
		{"elements, inside round", "let a = round(sums[k] / counts[k], 2)", 1, 15, "sums[k] / counts[k]", "float(sums[k]) / counts[k]"},
		{"round to a whole number", "print round(a / b)", 1, 13, "a / b", "float(a) / b"},
		{"ceil", "print ceil(rows / size)", 1, 12, "rows / size", "float(rows) / size"},
		{"val and a literal", `print gross * (1 - val(order["discount_percent"]) / 100)`, 1, 20,
			`val(order["discount_percent"]) / 100`, `val(order["discount_percent"]) / 100.0`},
		{"literals", "print 7 / 2", 1, 7, "7 / 2", "7 / 2.0"},
		{"negative literal divisor", "print x / -2", 1, 7, "x / -2", "x / -2.0"},
		{"literal on the left", "print 100 / n", 1, 7, "100 / n", "100.0 / n"},
		{"parameter", "function half(w)\n return w / 2\nendfunction", 2, 9, "w / 2", "w / 2.0"},
		{"sum and len", "print sum(xs) / len(xs)", 1, 7, "sum(xs) / len(xs)", "float(sum(xs)) / len(xs)"},
		{"round with one argument", "print round(1.5) / 2", 1, 7, "round(1.5) / 2", "round(1.5) / 2.0"},
		{"min and max", "print min(a, 1.5) / max(b, 2.5)", 1, 7, "min(a, 1.5) / max(b, 2.5)", "float(min(a, 1.5)) / max(b, 2.5)"},
		{"int on one side only", "print int(a) / b", 1, 7, "int(a) / b", "float(int(a)) / b"},
		{"brackets on the left", "print (a - b) / c", 1, 8, "(a - b) / c", "float(a - b) / c"},
		{"brackets on the right", "print a / (b + 1)", 1, 7, "a / (b + 1)", "float(a) / (b + 1)"},
		{"percentage", "print done * 100 / total", 1, 7, "done * 100 / total", "float(done * 100) / total"},
		{"decimal applied too late", "print a / b * 100.0", 1, 7, "a / b", "float(a) / b"},
		{"int too far out", "print int(a / b * 100)", 1, 11, "a / b", "float(a) / b"},
		{"rounding by adding a half", "print int(a / b + 0.5)", 1, 11, "a / b", "float(a) / b"},
		{"subtracted inside int", "print int(9 - a / b)", 1, 15, "a / b", "float(a) / b"},
		{"fraction by mod 1", "print a / b mod 1", 1, 7, "a / b", "float(a) / b"},
		{"scaled index", "print list[a / b * 10]", 1, 12, "a / b", "float(a) / b"},
		{"chain, reported once", "print a / b / c", 1, 7, "a / b / c", "float(a) / b / c"},
		{"chain with a late decimal", "print a / b / 100.0", 1, 7, "a / b", "float(a) / b"},
		{"chain after an exact step", "print 6 / 2 / 4", 1, 7, "6 / 2 / 4", "6 / 2.0 / 4"},
		{"nested on the left, reported once", "print (a / b + 1) / c", 1, 8, "a / b", "float(a) / b"},
		{"nested on the right, reported once", "print a / (b / c)", 1, 12, "b / c", "float(b) / c"},
		{"condition", "let a = 1\nif a / n > 1 then\n print a\nendif", 2, 4, "a / n", "float(a) / n"},
		{"compound assignment", "let t = 0\nt += a / b", 2, 6, "a / b", "float(a) / b"},
		{"joined to text", `print "rate: " & a / b`, 1, 18, "a / b", "float(a) / b"},
		{"map value", `let m = {"rate": a / b}`, 1, 18, "a / b", "float(a) / b"},
		{"counter starting at 0", "let n = 0\nn = n + 1\nn += 0.5\nprint n / 4", 4, 7, "n / 4", "n / 4.0"},
		{"one whole assignment", "let r = 0.5\nr = val(s)\nprint r / 3", 3, 7, "r / 3", "r / 3.0"},
		{"a function assigns the global", "let r = 0.5\nfunction f()\n r = 2\nendfunction\nprint r / 3", 5, 7, "r / 3", "r / 3.0"},
		{"accumulated from data", "let t = 0\nfor each x in xs\n t += x\nnext\nprint t / n", 5, 7, "t / n", "float(t) / n"},
		{"elements with one whole value", `let m = {"a": 1.5, "b": 2}` + "\nprint m[k] / 3", 2, 7, "m[k] / 3", "m[k] / 3.0"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			warnings, err := NewMechanicalBasic().Lint(c.code)
			if err != nil {
				t.Fatal(err)
			}
			if len(warnings) != 1 {
				t.Fatalf("got %d warnings %v, want 1", len(warnings), warnings)
			}
			w := warnings[0]
			if w.Line != c.line || w.Column != c.column {
				t.Errorf("reported at %d:%d, want %d:%d", w.Line, w.Column, c.line, c.column)
			}
			when := "when"
			if c.name == "literals" {
				when = "because"
			}
			want := fmt.Sprintf("%s drops the fraction %s both are whole numbers. Write %s to keep it, or int(%s) if you want a whole number",
				c.expr, when, c.fixed, c.expr)
			if w.Message != want {
				t.Errorf("message\n  %s\nwant\n  %s", w.Message, want)
			}

			// Following the advice must settle the matter in one go. Where the
			// division is part of a larger one, its int() form leaves that
			// larger division still to decide.
			spellings := []string{c.fixed, "int(" + c.expr + ")"}
			if strings.HasPrefix(c.name, "nested") {
				spellings = spellings[:1]
			}
			for _, spelling := range spellings {
				code := strings.Replace(c.code, c.expr, spelling, 1)
				if code == c.code {
					t.Fatalf("%q is not in the source", c.expr)
				}
				if got := lintMessages(t, NewMechanicalBasic(), code); len(got) != 0 {
					t.Errorf("still warns after writing %s: %q", spelling, got)
				}
			}
		})
	}
}

func TestLintDivisionNotFlagged(t *testing.T) {
	quiet := map[string]string{
		"decimal literal":             "print percent / 100.0\nprint 7 / 2.0\nprint 7.0 / 2",
		"float":                       "print float(total) / count\nprint total / float(count)",
		"avg":                         "print avg(list)\nprint avg(list) / 2",
		"decimal in the arithmetic":   "print total * 1.0 / count\nprint (a - b) * 100.0 / b\nprint a / (b + 0.5)\nprint -(a * 1.5) / b",
		"math library":                "print sqr(a) / b\nprint abs(a) / b\nprint pow(a, 2) / b\nprint sin(a) / b\nprint rnd(6) / 2\nprint rnd / 2",
		"round to decimals":           "print round(a, 2) / b",
		"exact literals":              "print 6 / 2\nprint x * 10 / 5\nprint x / 1",
		"int and floor":               "print int(7 / 2)\nprint floor(a / b)\nprint int(a / b / c)",
		"int around a sum":            "print int(w / 2 + 1)\nprint int(x + w / 2)\nprint int(w / 2 - 1)",
		"array index":                 "print a[n / 2]\nprint a[n / 2 + 1]\nprint f()[n / 2]\na[n / 2] = 1\na[0][n / 2] = 1",
		"QBasic-style index":          "dim a(9)\nprint a(n / 2)",
		"positions in text and lists": "print mid(s, len(s) / 2, 1)\nprint left(s, n / 2)\nprint right$(s, n / 2)\nprint slice(a, 0, n / 2)\nprint get(a, n / 2)",
		"loop bounds and sizes":       "for i = n / 4 to n / 2 step n / 8\nnext\ndim a(n / 2)",
		"round down to a multiple":    "print n / 10 * 10\nprint 2 * (n / 2)\nif n / 2 * 2 = n then\n print n\nendif",
		"digits":                      "print n / 10 mod 10",
		"never a number":              "try\n print \"7\" / 2\ncatch\nend try",
		"always an error":             "print x / 0",
		"decimal variable":            "let rate = 0.25\nlet r = rate * n\nprint r / 3\nprint n / rate",
		"decimal accumulator":         "let t = 0\nfor each x in xs\n t += float(x)\nnext\nprint t / n\nlet u = 0.0\nfor each x in xs\n u = u + x\nnext\nprint u / n",
		"decimal global":              "let RATE = 2.5\nfunction f(n)\n return n / rate\nendfunction",
		"a function's own local":      "let r = 2.5\nfunction f()\n let r = 2\n r = 3\n return r\nendfunction\nprint 9 / r",
		"decimal elements":            "let sums = {}\nfor each k in ks\n sums[k] = get(sums, k, 0) + float(k)\nnext\nprint sums[k] / n",
		"decimal list":                "let xs = [1.5, 2.5]\nxs = push(xs, 3.5)\nprint xs[0] / n",
	}
	for name, code := range quiet {
		if got := lintMessages(t, NewMechanicalBasic(), code); len(got) != 0 {
			t.Errorf("%s: unexpected warnings %q for:\n%s", name, got, code)
		}
	}
}

// Two divisions in one expression are two mistakes, each at its own place.
func TestLintDivisionSeparateDivisions(t *testing.T) {
	warnings, err := NewMechanicalBasic().Lint("print a / b + c / d\nprint (a / b + c / d) / 2")
	if err != nil {
		t.Fatal(err)
	}
	var got [][2]int
	for _, w := range warnings {
		got = append(got, [2]int{w.Line, w.Column})
	}
	if want := [][2]int{{1, 7}, {1, 15}, {2, 8}, {2, 16}}; !reflect.DeepEqual(got, want) {
		t.Errorf("warnings at %v, want %v", got, want)
	}
}

func TestLintDivisionLongExpression(t *testing.T) {
	long := `lookup_account(accounts, "a rather long account name", "balance_in_cents")`
	expectLint(t, "print "+long+" / count", 1, "this division drops the fraction", "Put float(...) around the left side", "put int(...) around the whole division")
	expectLint(t, "print "+long+" / 100", 1, "Write the 100 as 100.0")
}

// Functions that replace a built-in are not assumed to behave like it.
func TestLintDivisionReplacedFunctions(t *testing.T) {
	expectLint(t, "function avg(x)\n return 1\nendfunction\nprint avg(a) / b", 4, "avg(a) / b")
	expectLint(t, "function floor(x)\n return x\nendfunction\nprint floor(a / b)", 4, "a / b")

	mb := NewMechanicalBasic()
	mb.RegisterFunc("float", func(args ...any) (any, error) { return 1, nil })
	got := lintMessages(t, mb, "print a / b")
	if len(got) != 1 || !strings.Contains(got[0], "Write a * 1.0 / b") {
		t.Errorf("got %q, want advice that avoids the host's float", got)
	}
}

// The library functions Lint treats as decimal really are, for whole arguments.
func TestLintDivisionDecimalFunctions(t *testing.T) {
	for _, call := range []string{"abs(4)", "atn(0)", "cos(0)", "exp(0)", "log(1)", "pow(3, 1)", "rnd(0)",
		"sin(0)", "sqr(9)", "tan(0)", "avg(3)", "float(3)", "round(3, 2)", "round(3, 0)"} {
		// Times 0 plus 7 keeps the type, and dividing by 2 shows it.
		code := "let x = (" + call + " * 0 + 7) / 2\nprint x"
		expect(t, code, 3.5)
		if got := lintMessages(t, NewMechanicalBasic(), code); len(got) != 0 {
			t.Errorf("unexpected warnings %q for %s", got, code)
		}
	}
	for _, call := range []string{"int(4)", "floor(4)", "ceil(4)", "round(4)", "sum(4)", "min(4)", "max(4)", "len([1])", `val("4")`} {
		code := "print (" + call + " * 0 + 7) / 2"
		expect(t, code, 3)
		if got := lintMessages(t, NewMechanicalBasic(), code); len(got) != 1 {
			t.Errorf("got warnings %q for %s, want 1", got, code)
		}
	}
}

// Lint only gives advice: a script loads, runs and prints the same with it.
func TestLintDivisionDoesNotChangeTheScript(t *testing.T) {
	code := "function half(n)\n return n / 2\nendfunction\nprint half(7)\nprint 7 / 2.0\nprint val(\"7\") / 2\nprint val(\"7.5\") / 2"
	run := func(lint bool) (out []any) {
		mb := NewMechanicalBasic()
		mb.SetPrintFunc(func(v any) { out = append(out, v) })
		if lint {
			if got := lintMessages(t, mb, code); len(got) != 3 {
				t.Errorf("got warnings %q, want 3", got)
			}
			if len(out) != 0 {
				t.Errorf("Lint ran the script: %v", out)
			}
		}
		if err := mb.Run(code); err != nil {
			t.Fatal(err)
		}
		if v, err := mb.Call("half", 9); err != nil || v != 4 {
			t.Errorf("half(9) = %v, %v, want 4", v, err)
		}
		return out
	}
	plain, linted := run(false), run(true)
	if want := []any{3, 3.5, 3, 3.75}; !reflect.DeepEqual(plain, want) || !reflect.DeepEqual(linted, want) {
		t.Errorf("printed %v without Lint and %v with it, want %v", plain, linted, want)
	}
}
