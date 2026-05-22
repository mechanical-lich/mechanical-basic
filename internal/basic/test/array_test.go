package basic

import (
	"strings"
	"testing"
)

func TestArrayDimDefaultsToZero(t *testing.T) {
	interp, output := newTestInterpreter()
	err := interp.Interpret(`
DIM A(5)
PRINT A[0]
PRINT A[5]
`)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(*output) != 2 || (*output)[0] != 0 || (*output)[1] != 0 {
		t.Errorf("expected [0 0], got %v", *output)
	}
}

func TestArrayAssignAndRead(t *testing.T) {
	interp, output := newTestInterpreter()
	err := interp.Interpret(`
DIM A(3)
A[2] = 42
PRINT A[2]
`)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(*output) != 1 || (*output)[0] != 42 {
		t.Errorf("expected [42], got %v", *output)
	}
}

func TestArrayClassicBasicSize(t *testing.T) {
	// DIM A(10) → 11 slots, indices 0..10
	interp, output := newTestInterpreter()
	err := interp.Interpret(`
DIM A(10)
A[10] = 99
PRINT A[10]
`)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(*output) != 1 || (*output)[0] != 99 {
		t.Errorf("expected [99], got %v", *output)
	}
}

func TestArrayOutOfBoundsRead(t *testing.T) {
	interp, _ := newTestInterpreter()
	err := interp.Interpret(`
DIM A(3)
PRINT A[10]
`)
	if err == nil {
		t.Fatal("expected out-of-bounds error, got nil")
	}
	if !strings.Contains(err.Error(), "out of bounds") {
		t.Errorf("expected 'out of bounds' in error, got: %v", err)
	}
}

func TestArrayOutOfBoundsWrite(t *testing.T) {
	interp, _ := newTestInterpreter()
	err := interp.Interpret(`
DIM A(3)
A[10] = 1
`)
	if err == nil {
		t.Fatal("expected out-of-bounds error, got nil")
	}
}

func TestArrayCompoundAssign(t *testing.T) {
	interp, output := newTestInterpreter()
	err := interp.Interpret(`
DIM A(3)
A[1] = 10
A[1] += 5
A[1] -= 2
PRINT A[1]
`)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(*output) != 1 || (*output)[0] != 13 {
		t.Errorf("expected [13], got %v", *output)
	}
}

func TestArrayIncrement(t *testing.T) {
	interp, output := newTestInterpreter()
	err := interp.Interpret(`
DIM A(2)
A[0] = 5
A[0]++
A[1]--
PRINT A[0]
PRINT A[1]
`)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(*output) != 2 || (*output)[0] != 6 || (*output)[1] != -1 {
		t.Errorf("expected [6 -1], got %v", *output)
	}
}

func TestArrayLoopFill(t *testing.T) {
	interp, output := newTestInterpreter()
	err := interp.Interpret(`
DIM A(5)
FOR I = 0 TO 5
    A[I] = I * I
NEXT I
PRINT A[0]
PRINT A[3]
PRINT A[5]
`)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	want := []interface{}{0, 9, 25}
	if len(*output) != len(want) {
		t.Fatalf("expected %v, got %v", want, *output)
	}
	for k, v := range want {
		if (*output)[k] != v {
			t.Errorf("slot %d: expected %v, got %v", k, v, (*output)[k])
		}
	}
}

func TestArrayMixedTypes(t *testing.T) {
	interp, output := newTestInterpreter()
	err := interp.Interpret(`
DIM A(3)
A[0] = 1
A[1] = "hello"
A[2] = true
A[3] = 3.14
PRINT A[0]
PRINT A[1]
PRINT A[2]
PRINT A[3]
`)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(*output) != 4 {
		t.Fatalf("expected 4 outputs, got %v", *output)
	}
	if (*output)[0] != 1 || (*output)[1] != "hello" || (*output)[2] != true || (*output)[3] != 3.14 {
		t.Errorf("unexpected outputs: %v", *output)
	}
}

func TestArrayScopeInFunction(t *testing.T) {
	// DIM inside a function does not leak to globals
	interp, output := newTestInterpreter()
	err := interp.Interpret(`
FUNCTION makeLocal():
    DIM B(2)
    B[0] = 7
    RETURN B[0]
ENDFUNCTION

DIM A(2)
A[0] = makeLocal()
PRINT A[0]
`)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(*output) != 1 || (*output)[0] != 7 {
		t.Errorf("expected [7], got %v", *output)
	}

	// Verify B is not accessible at top level
	err2 := interp.Interpret(`PRINT B[0]`)
	if err2 == nil {
		t.Error("expected error accessing local array B from top level, got nil")
	}
}

func TestArrayIndexExpression(t *testing.T) {
	// Index can be an expression, not just a literal
	interp, output := newTestInterpreter()
	err := interp.Interpret(`
DIM A(5)
A[1+1] = 100
LET i = 2
PRINT A[i]
`)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(*output) != 1 || (*output)[0] != 100 {
		t.Errorf("expected [100], got %v", *output)
	}
}

func TestArrayNotAnArrayError(t *testing.T) {
	interp, _ := newTestInterpreter()
	err := interp.Interpret(`
LET x = 5
PRINT x[0]
`)
	if err == nil {
		t.Fatal("expected 'not an array' error, got nil")
	}
	if !strings.Contains(err.Error(), "not an array") {
		t.Errorf("expected 'not an array' in error, got: %v", err)
	}
}
