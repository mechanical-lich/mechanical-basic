package basic

import (
	"context"

	"github.com/mechanical-lich/mechanical-basic/internal/basic"
	mathlib "github.com/mechanical-lich/mechanical-basic/internal/math_lib"
	"github.com/mechanical-lich/mechanical-basic/internal/stdlib"
)

// LimitError is the error a script stops with when it exceeds the iteration
// or call-depth limit, or when its context is cancelled. Use errors.As to
// tell it apart from an ordinary script failure.
type LimitError = basic.LimitError

// Warning is a likely mistake found by Lint, with its position in the source.
type Warning = basic.Warning

// RuntimeError is a failure while a script runs. Its Line and Column say
// where; errors.As finds it, and errors.Is / errors.As still reach an error a
// host function returned underneath it.
type RuntimeError = basic.RuntimeError

// ScriptError is an error a script raised itself with error("...").
type ScriptError = basic.ScriptError

// SensitiveValues declares, for SetSensitiveValues, which host functions
// return a sensitive value and where such a value may go.
type SensitiveValues = basic.SensitiveValues

// AllowedArgument is a host function argument that may receive a sensitive
// value.
type AllowedArgument = basic.AllowedArgument

type MechBasic struct {
	interpreter *basic.Interpreter
}

func NewMechanicalBasic() *MechBasic {
	mb := &MechBasic{
		interpreter: basic.NewInterpreter(),
	}

	// Register built-in math functions
	mb.RegisterMathLibrary()

	// Register the string, collection and JSON library
	mb.RegisterStdLib()

	return mb
}

func (mb *MechBasic) RegisterFunc(name string, function func(args ...any) (any, error)) {
	mb.interpreter.RegisterFunction(name, function)
}

func (mb *MechBasic) Run(code string) error {
	return mb.interpreter.Interpret(code)
}

// Load parses the script and registers function definitions without executing top-level code
func (mb *MechBasic) Load(code string) error {
	return mb.interpreter.Load(code)
}

// Call invokes a script-defined function by name with the provided arguments
// Each call starts with a fresh scope - variables do not persist between calls
func (mb *MechBasic) Call(funcName string, args ...any) (any, error) {
	return mb.interpreter.Call(funcName, args...)
}

// HasFunction checks if a function with the given name exists in the loaded script
func (mb *MechBasic) HasFunction(funcName string) bool {
	return mb.interpreter.HasFunction(funcName)
}

func (mb *MechBasic) RegisterMathLibrary() {
	mb.interpreter.RegisterFunction("pow", mathlib.Pow)
	mb.interpreter.RegisterFunction("abs", mathlib.Abs)
	mb.interpreter.RegisterFunction("atn", mathlib.Atn)
	mb.interpreter.RegisterFunction("cos", mathlib.Cos)
	mb.interpreter.RegisterFunction("exp", mathlib.Exp)
	mb.interpreter.RegisterFunction("int", mathlib.Int)
	mb.interpreter.RegisterFunction("log", mathlib.Log)
	mb.interpreter.RegisterFunction("rnd", mathlib.Rnd)
	mb.interpreter.RegisterFunction("sin", mathlib.Sin)
	mb.interpreter.RegisterFunction("tan", mathlib.Tan)
	mb.interpreter.RegisterFunction("sqr", mathlib.Sqr)
	mb.interpreter.MarkLibraryFunctions("pow", "abs", "atn", "cos", "exp", "int", "log", "rnd", "sin", "tan", "sqr")
}

func (mb *MechBasic) SetPrintFunc(fn func(value any)) {
	mb.interpreter.SetPrintFunc(fn)
}

// RegisterStdLib registers the string, collection and JSON functions, plus
// error(). They are built-ins: a host function registered with RegisterFunc,
// or a function the script defines, takes priority over a built-in of the
// same name.
func (mb *MechBasic) RegisterStdLib() {
	for name, fn := range stdlib.Functions() {
		mb.interpreter.RegisterBuiltin(name, fn)
	}
	mb.interpreter.RegisterBuiltin("error", basic.RaiseError)

	// These two accept empty parentheses, but as bare names they are far more
	// likely a variable that was never set ("sum = sum + x", "print error").
	mb.interpreter.RequireArguments("sum", "error")
}

// Validate checks code for syntax errors without running it.
func (mb *MechBasic) Validate(code string) error {
	return mb.interpreter.Validate(code)
}

// SetMaxIterations sets how many loop iterations one Run, Load or Call may
// perform in total before it is stopped (default 100000).
func (mb *MechBasic) SetMaxIterations(max int) {
	mb.interpreter.SetMaxIterations(max)
}

// SetMaxCallDepth sets how deeply script function calls may nest (default 10000).
func (mb *MechBasic) SetMaxCallDepth(max int) {
	mb.interpreter.SetMaxCallDepth(max)
}

// SetImportResolver sets the function that returns the source for an
// IMPORT "name" statement. Without one, IMPORT fails.
func (mb *MechBasic) SetImportResolver(resolver func(name string) (string, error)) {
	mb.interpreter.SetImportResolver(resolver)
}

// RunContext is Run with a context: the script is stopped with a LimitError
// soon after ctx is cancelled or its deadline passes.
func (mb *MechBasic) RunContext(ctx context.Context, code string) error {
	mb.interpreter.SetContext(ctx)
	defer mb.interpreter.SetContext(nil)
	return mb.interpreter.Interpret(code)
}

// LoadContext is Load with a context. See RunContext.
func (mb *MechBasic) LoadContext(ctx context.Context, code string) error {
	mb.interpreter.SetContext(ctx)
	defer mb.interpreter.SetContext(nil)
	return mb.interpreter.Load(code)
}

// CallContext is Call with a context. See RunContext.
func (mb *MechBasic) CallContext(ctx context.Context, funcName string, args ...any) (any, error) {
	mb.interpreter.SetContext(ctx)
	defer mb.interpreter.SetContext(nil)
	return mb.interpreter.Call(funcName, args...)
}

// Lint checks code for likely mistakes without running it. A syntax error is
// returned as the error. Every warning is about code that runs without an
// error and may quietly do the wrong thing:
//
//   - a LET or DIM inside a FOR loop that re-declares a variable from the
//     surrounding code (the loop gets its own copy);
//   - a built-in such as push or sort called as a statement, which throws
//     its result away;
//   - a / with no visibly decimal side, which drops the fraction when both
//     sides turn out to be whole numbers;
//   - an IF with a statement after THEN that also runs on to a later ENDIF;
//   - a variable that hides a function the script calls without parentheses.
//
// After SetSensitiveValues it also reports sensitive values that could be read.
func (mb *MechBasic) Lint(code string) ([]Warning, error) {
	return mb.interpreter.Lint(code)
}

// SetSensitiveValues makes Lint follow the values that some host functions
// return, such as API keys, and warn where one could be read: printed, returned
// to the host, used as an error message, or passed to a host function argument
// that is not in decl.Allowed. It only affects Lint, never how a script runs.
// Lint then also reads the scripts that code imports, through the import
// resolver. Calling it again replaces the declaration; an empty one turns the
// check off, which is the default.
//
//	mb.SetSensitiveValues(basic.SensitiveValues{
//		Sources: []string{"secret"},
//		Allowed: []basic.AllowedArgument{
//			{Func: "http_request", Arg: 3, Name: "body"},
//			{Func: "http_request", Arg: 4, Name: "headers"},
//		},
//		EntryFunctions: []string{"run"},
//	})
func (mb *MechBasic) SetSensitiveValues(decl SensitiveValues) {
	mb.interpreter.SetSensitiveValues(decl)
}
