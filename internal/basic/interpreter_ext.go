package basic

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"

	"github.com/mechanical-lich/mechanical-basic/internal/cycle"
)

// MaxCallDepth is the default limit on nested script function calls. Without
// it, runaway recursion would overflow the Go stack and crash the host.
const MaxCallDepth = 10000

// ImportResolver returns the source code for an IMPORT "name" statement.
type ImportResolver func(name string) (string, error)

// -----------------------------------------------------------------------------
// Error types
// -----------------------------------------------------------------------------

// LimitError is returned when a script is stopped by the host's safety limits:
// too many loop iterations, calls nested too deeply, or a cancelled context.
// TRY/CATCH never catches it, so a script cannot swallow its own shutdown.
type LimitError struct {
	msg   string
	cause error
}

func (e *LimitError) Error() string { return e.msg }
func (e *LimitError) Unwrap() error { return e.cause }

// RuntimeError is a failure while a script runs, with the position of the
// statement or expression that failed. Use errors.As to read the position.
type RuntimeError struct {
	Line   int
	Column int

	msg   string // the failure, when the interpreter raised it itself
	cause error  // the failure, when it came from a function or an operator
}

func (e *RuntimeError) Error() string {
	return fmt.Sprintf("runtime error at line %d, column %d: %s", e.Line, e.Column, e.Message())
}

// Message is the failure without its position.
func (e *RuntimeError) Message() string {
	if e.cause != nil {
		return e.cause.Error()
	}
	return e.msg
}

func (e *RuntimeError) Unwrap() error { return e.cause }

// locate gives err the position of node, unless it already carries one. It is
// only reached once something has failed, so it costs nothing on the normal
// path. Limit errors are left alone: they are the host's own, not the script's.
func (i *Interpreter) locate(node Node, err error) error {
	var located *RuntimeError
	var limit *LimitError
	if errors.As(err, &located) || errors.As(err, &limit) {
		return err
	}
	line, col := node.Position()
	return &RuntimeError{Line: line, Column: col, cause: err}
}

// ScriptError is an error raised deliberately by a script through error("...").
type ScriptError struct {
	Message string
}

func (e *ScriptError) Error() string { return e.Message }

// RaiseError is the built-in error(message) function. It always fails, with
// the message as the error a surrounding TRY/CATCH receives.
func RaiseError(args ...interface{}) (interface{}, error) {
	msg := "error"
	if len(args) > 0 {
		if s, ok := args[0].(string); ok {
			msg = s
		} else {
			msg = fmt.Sprintf("%v", cycle.Cut(args[0]))
		}
	}
	return nil, &ScriptError{Message: msg}
}

// -----------------------------------------------------------------------------
// Configuration
// -----------------------------------------------------------------------------

// RegisterBuiltin registers a library function. Unlike RegisterFunction, a
// built-in yields to any host-registered or script-defined function of the
// same name.
func (i *Interpreter) RegisterBuiltin(name string, function ExternalFunc) {
	i.builtinFuncs[toLowerASCII(name)] = function
}

// SetMaxCallDepth sets how deeply script function calls may nest.
func (i *Interpreter) SetMaxCallDepth(max int) {
	i.maxCallDepth = max
}

// SetContext sets a context that is checked while a script runs. When it is
// cancelled or its deadline passes, the running script stops with a LimitError.
// Pass nil to remove it.
func (i *Interpreter) SetContext(ctx context.Context) {
	i.ctx = ctx
}

// SetImportResolver sets the function that supplies source for IMPORT.
// Without one, IMPORT fails at runtime.
func (i *Interpreter) SetImportResolver(resolver ImportResolver) {
	i.importResolver = resolver
}

func toLowerASCII(s string) string {
	b := []byte(s)
	for k, c := range b {
		if c >= 'A' && c <= 'Z' {
			b[k] = c + ('a' - 'A')
		}
	}
	return string(b)
}

// -----------------------------------------------------------------------------
// Run state, limits and cancellation
// -----------------------------------------------------------------------------

func (i *Interpreter) resetRunState() {
	i.iterationCount = 0
	i.breakFlag = false
	i.continueFlag = false
	i.returnFlag = false
	i.returnValue = nil
	i.callDepth = 0
	i.imported = nil
}

// countIteration records one loop iteration and enforces the iteration limit.
func (i *Interpreter) countIteration(node Node) error {
	i.iterationCount++
	if i.iterationCount > i.maxIterations {
		return &LimitError{msg: i.runtimeError(node, "maximum iterations exceeded (%d)", i.maxIterations).Error()}
	}
	return i.checkCancel()
}

// checkCancel stops the script if the host's context has ended. It runs once
// per loop iteration and function call, and costs nothing when no context is set.
func (i *Interpreter) checkCancel() error {
	if i.ctx == nil {
		return nil
	}
	if err := i.ctx.Err(); err != nil {
		return &LimitError{msg: "script stopped: " + err.Error(), cause: err}
	}
	return nil
}

// isFatal reports whether err must pass straight through TRY/CATCH.
func (i *Interpreter) isFatal(err error) bool {
	var limit *LimitError
	if errors.As(err, &limit) {
		return true
	}
	// A host function may surface cancellation as its own error.
	return i.ctx != nil && i.ctx.Err() != nil
}

// -----------------------------------------------------------------------------
// Loops
// -----------------------------------------------------------------------------

// afterLoopBody clears CONTINUE and reports whether the loop should stop.
func (i *Interpreter) afterLoopBody() (stop bool) {
	i.continueFlag = false
	if i.breakFlag {
		i.breakFlag = false
		return true
	}
	return i.returnFlag
}

func (i *Interpreter) executeWhileStatement(stmt *WhileStatement) error {
	for {
		cond, err := i.evaluateExpression(stmt.Condition)
		if err != nil {
			return err
		}
		if !i.isTruthy(cond) {
			return nil
		}
		if err := i.countIteration(stmt); err != nil {
			return err
		}
		if err := i.executeBlock(stmt.Body); err != nil {
			return err
		}
		if i.afterLoopBody() {
			return nil
		}
	}
}

func (i *Interpreter) executeDoLoopStatement(stmt *DoLoopStatement) error {
	for {
		if stmt.PreCondition != nil {
			cond, err := i.evaluateExpression(stmt.PreCondition)
			if err != nil {
				return err
			}
			if i.isTruthy(cond) == stmt.PreUntil {
				return nil
			}
		}
		if err := i.countIteration(stmt); err != nil {
			return err
		}
		if err := i.executeBlock(stmt.Body); err != nil {
			return err
		}
		if i.afterLoopBody() {
			return nil
		}
		if stmt.PostCondition != nil {
			cond, err := i.evaluateExpression(stmt.PostCondition)
			if err != nil {
				return err
			}
			if i.isTruthy(cond) == stmt.PostUntil {
				return nil
			}
		}
	}
}

func (i *Interpreter) executeForEachStatement(stmt *ForEachStatement) error {
	coll, err := i.evaluateExpression(stmt.Collection)
	if err != nil {
		return err
	}

	var items []interface{}
	switch c := coll.(type) {
	case []interface{}:
		items = c
	case map[string]interface{}:
		for _, k := range sortedKeys(c) {
			items = append(items, k)
		}
	default:
		return i.runtimeError(stmt, "FOR EACH needs an array or map, got %s", typeName(coll))
	}

	i.pushScope()
	defer i.popScope()

	for _, item := range items {
		if err := i.countIteration(stmt); err != nil {
			return err
		}
		i.currentScope()[stmt.Variable] = item
		if err := i.executeBlock(stmt.Body); err != nil {
			return err
		}
		if i.afterLoopBody() {
			return nil
		}
	}
	return nil
}

// -----------------------------------------------------------------------------
// TRY / CATCH
// -----------------------------------------------------------------------------

func (i *Interpreter) executeTryStatement(stmt *TryStatement) error {
	depth := len(i.scopes)

	err := i.executeBlock(stmt.Body)
	if err == nil {
		return nil
	}
	if i.isFatal(err) {
		return err
	}

	// Scopes opened inside the TRY body unwind as the error propagates; this
	// is a guard so the CATCH body always runs in the scope the TRY started in.
	for len(i.scopes) > depth {
		i.popScope()
	}
	i.breakFlag = false
	i.continueFlag = false

	if stmt.ErrVar != "" {
		i.currentScope()[stmt.ErrVar] = errorMessage(err)
	}
	return i.executeBlock(stmt.CatchBody)
}

func errorMessage(err error) string {
	var bareCall *bareCallError
	var scriptErr *ScriptError
	if !errors.As(err, &bareCall) && errors.As(err, &scriptErr) {
		return scriptErr.Message
	}
	return plainMessage(err)
}

// plainMessage renders err without any position that locate added around it,
// which is the text a CATCH variable has always received.
func plainMessage(err error) string {
	var located *RuntimeError
	if !errors.As(err, &located) || located.cause == nil {
		return err.Error()
	}
	return strings.Replace(err.Error(), located.Error(), plainMessage(located.cause), 1)
}

// -----------------------------------------------------------------------------
// IMPORT
// -----------------------------------------------------------------------------

// executeImportStatement loads another script: its functions become callable
// and its top-level code runs once. Functions the importing script already
// has keep priority. Importing the same name twice in one run is a no-op,
// which also makes circular imports harmless.
func (i *Interpreter) executeImportStatement(stmt *ImportStatement) error {
	if i.importResolver == nil {
		return i.runtimeError(stmt, "IMPORT is not available: the host has not set an import resolver")
	}
	if i.imported[stmt.Name] {
		return nil
	}
	if i.imported == nil {
		i.imported = make(map[string]bool)
	}
	i.imported[stmt.Name] = true

	code, err := i.importResolver(stmt.Name)
	if err != nil {
		return i.runtimeError(stmt, "cannot import %q: %v", stmt.Name, err)
	}
	cp, err := i.getOrParseProgram(code)
	if err != nil {
		return i.runtimeError(stmt, "cannot import %q: %v", stmt.Name, err)
	}

	if i.funcsShared {
		own := make(map[string]*FunctionStatement, len(i.userFuncs)+len(cp.userFuncs))
		for k, v := range i.userFuncs {
			own[k] = v
		}
		i.userFuncs = own
		i.funcsShared = false
	}
	for name, fn := range cp.userFuncs {
		if _, exists := i.userFuncs[name]; !exists {
			i.userFuncs[name] = fn
		}
	}

	for _, s := range cp.topLevel {
		if err := i.executeStatement(s); err != nil {
			return fmt.Errorf("in import %q: %w", stmt.Name, i.locate(s, err))
		}
	}
	return nil
}

// -----------------------------------------------------------------------------
// Arithmetic added with MOD and ^
// -----------------------------------------------------------------------------

func (i *Interpreter) modValues(left, right interface{}) (interface{}, error) {
	if li, ok := left.(int); ok {
		if ri, ok := right.(int); ok {
			if ri == 0 {
				return nil, fmt.Errorf("division by zero")
			}
			return li % ri, nil
		}
	}

	lf, lok := i.toFloat64(left)
	rf, rok := i.toFloat64(right)
	if !lok || !rok {
		return nil, fmt.Errorf("cannot take %T MOD %T", left, right)
	}
	if rf == 0 {
		return nil, fmt.Errorf("division by zero")
	}
	return math.Mod(lf, rf), nil
}

func (i *Interpreter) powValues(left, right interface{}) (interface{}, error) {
	lf, lok := i.toFloat64(left)
	rf, rok := i.toFloat64(right)
	if !lok || !rok {
		return nil, fmt.Errorf("cannot raise %T to the power of %T", left, right)
	}
	result := math.Pow(lf, rf)
	// Whole-number powers of whole numbers stay whole, like the other operators.
	if _, ok := left.(int); ok {
		if ri, ok := right.(int); ok && ri >= 0 && math.Abs(result) < 1<<53 {
			return int(result), nil
		}
	}
	return result, nil
}

// -----------------------------------------------------------------------------
// Arrays and maps
// -----------------------------------------------------------------------------

func isCollection(val interface{}) bool {
	switch val.(type) {
	case []interface{}, map[string]interface{}:
		return true
	}
	return false
}

func typeName(val interface{}) string {
	switch val.(type) {
	case nil:
		return "null"
	case int, float64:
		return "number"
	case string:
		return "string"
	case bool:
		return "boolean"
	case []interface{}:
		return "array"
	case map[string]interface{}:
		return "map"
	default:
		return fmt.Sprintf("%T", val)
	}
}

func sortedKeys(m map[string]interface{}) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func stringifyMap(m map[string]interface{}) string {
	out, err := json.Marshal(m)
	if err != nil {
		// Either m contains itself, which Cut mends, or it holds something
		// JSON has no form for.
		safe := cycle.Cut(m)
		if out, err = json.Marshal(safe); err != nil {
			return fmt.Sprintf("%v", safe)
		}
	}
	return string(out)
}

func (i *Interpreter) evaluateArrayLiteral(expr *ArrayLiteral) (interface{}, error) {
	arr := make([]interface{}, len(expr.Elements))
	for idx, elem := range expr.Elements {
		val, err := i.evaluateExpression(elem)
		if err != nil {
			return nil, err
		}
		arr[idx] = val
	}
	return arr, nil
}

func (i *Interpreter) evaluateMapLiteral(expr *MapLiteral) (interface{}, error) {
	m := make(map[string]interface{}, len(expr.Keys))
	for idx, keyExpr := range expr.Keys {
		keyVal, err := i.evaluateExpression(keyExpr)
		if err != nil {
			return nil, err
		}
		key, ok := i.mapKey(keyVal)
		if !ok {
			return nil, i.runtimeError(keyExpr, "map key must be a string or number, got %s", typeName(keyVal))
		}
		val, err := i.evaluateExpression(expr.Values[idx])
		if err != nil {
			return nil, err
		}
		m[key] = val
	}
	return m, nil
}

func (i *Interpreter) mapKey(val interface{}) (string, bool) {
	switch val.(type) {
	case string, int, float64:
		return i.toString(val), true
	}
	return "", false
}

// arrayIndex converts and bounds-checks an index into arr.
func (i *Interpreter) arrayIndex(node Node, arr []interface{}, idxVal interface{}) (int, error) {
	idx, ok := i.toInt(idxVal)
	if !ok {
		return 0, i.runtimeError(node, "array index must be numeric")
	}
	if idx < 0 || idx >= len(arr) {
		return 0, i.runtimeError(node, "array index %d out of bounds (0..%d)", idx, len(arr)-1)
	}
	return idx, nil
}

// indexInto reads container[idxVal] for an array or a map. label names the
// container in error messages.
func (i *Interpreter) indexInto(node Node, container, idxVal interface{}, label string) (interface{}, error) {
	switch c := container.(type) {
	case []interface{}:
		idx, err := i.arrayIndex(node, c, idxVal)
		if err != nil {
			return nil, err
		}
		return c[idx], nil
	case map[string]interface{}:
		key, ok := i.mapKey(idxVal)
		if !ok {
			return nil, i.runtimeError(node, "map key must be a string or number, got %s", typeName(idxVal))
		}
		val, exists := c[key]
		if !exists {
			return nil, i.runtimeError(node, "key %q not found in map", key)
		}
		return val, nil
	default:
		return nil, i.runtimeError(node, "%s is not an array", label)
	}
}

// evaluateIndexExpr reads A[i] where A is a named array or map.
func (i *Interpreter) evaluateIndexExpr(expr *IndexExpr) (interface{}, error) {
	val, err := i.getVariable(expr.Name)
	if err != nil {
		return nil, err
	}
	if !isCollection(val) {
		return nil, i.runtimeError(expr, "%s is not an array", expr.Name)
	}

	idxVal, err := i.evaluateExpression(expr.Index)
	if err != nil {
		return nil, err
	}
	return i.indexInto(expr, val, idxVal, expr.Name)
}

// evaluateSubscriptExpr reads target[i] where target is any expression.
func (i *Interpreter) evaluateSubscriptExpr(expr *SubscriptExpr) (interface{}, error) {
	target, err := i.evaluateExpression(expr.Target)
	if err != nil {
		return nil, err
	}
	if !isCollection(target) {
		return nil, i.runtimeError(expr, "cannot index a %s", typeName(target))
	}

	idxVal, err := i.evaluateExpression(expr.Index)
	if err != nil {
		return nil, err
	}
	return i.indexInto(expr, target, idxVal, "value")
}

// executeIndexedAssign handles A[i] = expr, A[i] += expr, A[i]++ and the same
// on map keys and nested targets such as A[i]["k"].
func (i *Interpreter) executeIndexedAssign(stmt *AssignStatement, name string) error {
	container, err := i.getVariable(name)
	if err != nil {
		return err
	}
	if !isCollection(container) {
		return i.runtimeError(stmt, "%s is not an array", stmt.Name)
	}

	// Walk down to the container that holds the slot being assigned.
	lastIndex := stmt.Index
	for _, next := range stmt.Path {
		idxVal, err := i.evaluateExpression(lastIndex)
		if err != nil {
			return err
		}
		container, err = i.indexInto(stmt, container, idxVal, stmt.Name)
		if err != nil {
			return err
		}
		if !isCollection(container) {
			return i.runtimeError(stmt, "cannot index a %s", typeName(container))
		}
		lastIndex = next
	}

	idxVal, err := i.evaluateExpression(lastIndex)
	if err != nil {
		return err
	}

	// Resolve the slot: its current value (if any) and how to store into it.
	var current interface{}
	var exists bool
	var store func(interface{})
	var key string

	switch c := container.(type) {
	case []interface{}:
		idx, err := i.arrayIndex(stmt, c, idxVal)
		if err != nil {
			return err
		}
		current, exists = c[idx], true
		store = func(v interface{}) { c[idx] = v }
	case map[string]interface{}:
		k, ok := i.mapKey(idxVal)
		if !ok {
			return i.runtimeError(stmt, "map key must be a string or number, got %s", typeName(idxVal))
		}
		key = k
		current, exists = c[k]
		store = func(v interface{}) { c[k] = v }
	}

	if stmt.Operator == TOKEN_EQ {
		newVal, err := i.evaluateExpression(stmt.Value)
		if err != nil {
			return err
		}
		store(newVal)
		return nil
	}

	if !exists {
		return i.runtimeError(stmt, "key %q not found in map", key)
	}

	var newVal interface{}
	switch stmt.Operator {
	case TOKEN_PLUS_EQ:
		addend, err := i.evaluateExpression(stmt.Value)
		if err != nil {
			return err
		}
		newVal, err = i.addValues(current, addend)
		if err != nil {
			return i.runtimeError(stmt, "cannot add %T to %T", addend, current)
		}
	case TOKEN_MINUS_EQ:
		subtrahend, err := i.evaluateExpression(stmt.Value)
		if err != nil {
			return err
		}
		newVal, err = i.subtractValues(current, subtrahend)
		if err != nil {
			return i.runtimeError(stmt, "cannot subtract %T from %T", subtrahend, current)
		}
	case TOKEN_PLUS_PLUS:
		newVal, err = i.addValues(current, 1)
		if err != nil {
			return i.runtimeError(stmt, "cannot increment %T", current)
		}
	case TOKEN_MINUS_MINUS:
		newVal, err = i.subtractValues(current, 1)
		if err != nil {
			return i.runtimeError(stmt, "cannot decrement %T", current)
		}
	default:
		return i.runtimeError(stmt, "unknown assignment operator: %s", stmt.Operator)
	}

	store(newVal)
	return nil
}
