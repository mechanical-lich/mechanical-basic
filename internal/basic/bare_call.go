package basic

import (
	"errors"
	"fmt"
	"runtime"
	"strings"
)

// Calling a function without parentheses: "let n = rnd * 10".
//
// A bare name in an expression is a variable first. Only when no variable of
// that name is in scope, which used to be an "undefined variable" error, is it
// looked up among the functions and called with no arguments. Nothing but the
// evaluation of an Identifier expression comes here: assignment targets, loop
// variables, DIM, and the name in name[i] and name(i) never do.

// bareCallError is the failure of a host or built-in function that was called
// through its bare name. Such functions declare no parameter count, so
// whether the missing arguments are to blame is only known to the function.
type bareCallError struct {
	name  string
	cause error
}

func (e *bareCallError) Error() string {
	return fmt.Sprintf("%[1]s is a function, and calling it with no arguments failed: %[2]s. "+
		"If it needs arguments, call it as %[1]s(...)", e.name, e.cause)
}

func (e *bareCallError) Unwrap() error { return e.cause }

// RequireArguments marks built-ins that must not be called through their bare
// name, although calling them with empty parentheses succeeds. It does not
// affect host or script functions of the same name.
func (i *Interpreter) RequireArguments(names ...string) {
	if i.needsArgs == nil {
		i.needsArgs = make(map[string]bool)
	}
	for _, name := range names {
		i.needsArgs[toLowerASCII(name)] = true
	}
}

// callBareName evaluates an identifier that is not a variable, looking up
// functions in the same order as evaluateCallExpr.
func (i *Interpreter) callBareName(expr *Identifier) (interface{}, error) {
	name := expr.Name

	if fn, ok := i.externalFuncs[name]; ok {
		return i.callBareFunc(expr, fn)
	}

	if fn, ok := i.userFuncs[name]; ok {
		if n := len(fn.Params); n > 0 {
			noun := "arguments"
			if n == 1 {
				noun = "argument"
			}
			return nil, i.locate(expr, fmt.Errorf("%s is a function that needs %d %s: call it as %s(%s)",
				name, n, noun, name, strings.Join(fn.Params, ", ")))
		}
		return i.callUserFunction(fn, nil)
	}

	if fn, ok := i.builtinFuncs[name]; ok {
		if i.needsArgs[name] {
			return nil, i.locate(expr, fmt.Errorf("%s is a function that needs arguments: call it as %s(...)", name, name))
		}
		return i.callBareFunc(expr, fn)
	}

	return nil, undefinedVariable(name)
}

// callBareFunc calls a host or built-in function with no arguments and turns
// a failure into an error that says the name is a function.
func (i *Interpreter) callBareFunc(expr *Identifier, fn ExternalFunc) (interface{}, error) {
	val, err := callWithoutArgs(fn)
	if err == nil {
		return val, nil
	}
	// A limit, or a failure in a script the function ran itself, already says
	// what went wrong and is not about missing arguments.
	var located *RuntimeError
	var limit *LimitError
	if errors.As(err, &located) || errors.As(err, &limit) {
		return nil, err
	}
	return nil, i.locate(expr, &bareCallError{name: expr.Name, cause: err})
}

// callWithoutArgs calls fn with no arguments. A host function that reads
// args[0] without checking len(args) panics; a script that merely misspelt a
// variable must get an error for that, as it always has, rather than take the
// host down. Any other panic is the host's own and carries on.
func callWithoutArgs(fn ExternalFunc) (val interface{}, err error) {
	defer func() {
		r := recover()
		if r == nil {
			return
		}
		if rtErr, ok := r.(runtime.Error); ok && strings.Contains(rtErr.Error(), "out of range") {
			val, err = nil, rtErr
			return
		}
		panic(r)
	}()
	return fn([]interface{}{}...)
}
