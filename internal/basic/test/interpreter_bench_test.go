package basic

import (
	"testing"

	"github.com/mechanical-lich/mechanical-basic/internal/basic"
)

var benchSmallProgram = `
LET x = 1
LET y = 2
LET z = x + y
`

var benchLoopProgram = `
LET sum = 0
FOR i = 1 TO 100
    sum = sum + i
NEXT
`

var benchFuncProgram = `
FUNCTION add(a, b)
    RETURN a + b
ENDFUNCTION

LET s = 0
FOR i = 1 TO 100
    s = s + add(i, i)
NEXT
`

var benchExternalProgram = `
FOR i = 1 TO 100
    noop(i)
NEXT
`

var benchNestedLoopProgram = `
LET sum = 0
FOR i = 1 TO 20
    FOR j = 1 TO 20
        sum = sum + 1
    NEXT
NEXT
`

var benchCallProgram = `
FUNCTION update(x, y):
    LET result = x * y + x - y
    RETURN result
ENDFUNCTION
`

func BenchmarkInterpret_ParseAndExec(b *testing.B) {
	b.ReportAllocs()
	for n := 0; n < b.N; n++ {
		interp := basic.NewInterpreter()
		if err := interp.Interpret(benchSmallProgram); err != nil {
			b.Fatalf("interpret error: %v", err)
		}
	}
}

func BenchmarkInterpret_Cached(b *testing.B) {
	b.ReportAllocs()
	interp := basic.NewInterpreter()
	// warm cache
	if err := interp.Interpret(benchSmallProgram); err != nil {
		b.Fatalf("warm cache error: %v", err)
	}
	b.ResetTimer()
	for n := 0; n < b.N; n++ {
		if err := interp.Interpret(benchSmallProgram); err != nil {
			b.Fatalf("interpret error: %v", err)
		}
	}
}

func BenchmarkInterpret_Loop(b *testing.B) {
	b.ReportAllocs()
	interp := basic.NewInterpreter()
	for n := 0; n < b.N; n++ {
		if err := interp.Interpret(benchLoopProgram); err != nil {
			b.Fatalf("interpret error: %v", err)
		}
	}
}

func BenchmarkFunctionCalls(b *testing.B) {
	b.ReportAllocs()
	interp := basic.NewInterpreter()
	for n := 0; n < b.N; n++ {
		if err := interp.Interpret(benchFuncProgram); err != nil {
			b.Fatalf("interpret error: %v", err)
		}
	}
}

func BenchmarkExternalCalls(b *testing.B) {
	b.ReportAllocs()
	interp := basic.NewInterpreter()
	interp.RegisterFunction("noop", func(args ...interface{}) (interface{}, error) {
		return nil, nil
	})
	for n := 0; n < b.N; n++ {
		if err := interp.Interpret(benchExternalProgram); err != nil {
			b.Fatalf("interpret error: %v", err)
		}
	}
}

func BenchmarkNestedLoops(b *testing.B) {
	b.ReportAllocs()
	interp := basic.NewInterpreter()
	for n := 0; n < b.N; n++ {
		if err := interp.Interpret(benchNestedLoopProgram); err != nil {
			b.Fatalf("interpret error: %v", err)
		}
	}
}

// BenchmarkCall measures the hot path for game-loop style usage: Load once,
// then Call a function repeatedly with arguments.
func BenchmarkCall(b *testing.B) {
	b.ReportAllocs()
	interp := basic.NewInterpreter()
	if err := interp.Load(benchCallProgram); err != nil {
		b.Fatalf("load error: %v", err)
	}
	b.ResetTimer()
	for n := 0; n < b.N; n++ {
		if _, err := interp.Call("update", 3, 7); err != nil {
			b.Fatalf("call error: %v", err)
		}
	}
}

var benchDeepRecursionProgram = `
LET counter = 0
FUNCTION countdown(n)
    counter = counter + 1
    IF n <= 0 THEN
        RETURN counter
    ENDIF
    RETURN countdown(n - 1)
ENDFUNCTION
`

// BenchmarkDeepRecursionGlobal reads and writes a global from every level of a
// 500-deep recursion. The cost of each access must not grow with call depth.
func BenchmarkDeepRecursionGlobal(b *testing.B) {
	b.ReportAllocs()
	interp := basic.NewInterpreter()
	if err := interp.Load(benchDeepRecursionProgram); err != nil {
		b.Fatalf("load error: %v", err)
	}
	b.ResetTimer()
	for n := 0; n < b.N; n++ {
		if _, err := interp.Call("countdown", 500); err != nil {
			b.Fatalf("call error: %v", err)
		}
	}
}
