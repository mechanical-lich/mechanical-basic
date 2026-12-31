package basic

import (
	"cmp"
	"context"
	"fmt"
	"strconv"
	"strings"
	"sync"

	"github.com/mechanical-lich/mechanical-basic/internal/cycle"
)

// MaxIterations is the default limit for loop iterations to prevent infinite loops
const MaxIterations = 100000

// cachedProgram holds a parsed AST alongside the precomputed function/statement split,
// so executeProgram never has to re-scan statements or re-allocate the function map.
type cachedProgram struct {
	program   *Program
	userFuncs map[string]*FunctionStatement
	topLevel  []Statement
}

// scopePool recycles scope maps to avoid a heap allocation on every function call and loop.
var scopePool = sync.Pool{
	New: func() interface{} {
		return make(map[string]interface{}, 8)
	},
}

// ExternalFunc is the signature for registered external functions
type ExternalFunc func(args ...interface{}) (interface{}, error)

// PrintFunc is the signature for custom print handlers
type PrintFunc func(value interface{})

// Interpreter executes MechanicalBasic programs
type Interpreter struct {
	// External functions registered by the host application
	externalFuncs map[string]ExternalFunc

	// User-defined functions from the script
	userFuncs map[string]*FunctionStatement

	// Global scope for top-level variables (persists between calls)
	globalScope map[string]interface{}

	// Variable scopes (stack for function calls)
	scopes []map[string]interface{}

	// Which parts of scopes the running code can see: its own frame,
	// scopes[frameBase:], and the globals, scopes[:globalDepth]. Anything in
	// between belongs to functions further up the call chain, or to loops
	// that top-level code has open. In top-level code frameBase is 0.
	frameBase   int
	globalDepth int

	// Preallocated local scope and scope stack — reused on every Call() to avoid
	// allocating a new map and slice each invocation.
	localScope map[string]interface{}
	scopeStack []map[string]interface{}

	// AST cache keyed by source code (stores precomputed split alongside the AST)
	astCache map[string]*cachedProgram

	// Configuration
	maxIterations int       // Max loop iterations (infinite loop protection)
	printFunc     PrintFunc // Custom print handler (defaults to fmt.Println)

	// Execution state
	iterationCount int  // Current iteration count for loop protection
	breakFlag      bool // Set when BREAK is encountered
	returnFlag     bool // Set when RETURN is encountered
	returnValue    interface{}

	// Built-in library functions. These are looked up after host-registered
	// and script-defined functions, so adding a built-in can never shadow a
	// name an existing host or script already uses.
	builtinFuncs map[string]ExternalFunc

	// Built-ins that a bare name must not call; see RequireArguments.
	needsArgs map[string]bool

	// Registered functions that are part of the language; see MarkLibraryFunctions.
	libraryFuncs map[string]bool

	// What the host declared for the check in lint_sensitive.go; nil turns it off.
	sensitive *sensConfig

	// Limits and cancellation
	maxCallDepth int             // Max nesting of script function calls
	callDepth    int             // Current nesting of script function calls
	ctx          context.Context // Optional; checked on every loop iteration and call
	continueFlag bool            // Set when CONTINUE is encountered

	// Imports
	importResolver ImportResolver  // Supplies source for IMPORT; nil disables it
	imported       map[string]bool // Names imported during the current run
	funcsShared    bool            // userFuncs aliases a cached map; copy before writing
}

// NewInterpreter creates a new interpreter instance
func NewInterpreter() *Interpreter {
	globalScope := make(map[string]interface{})
	localScope := make(map[string]interface{})
	scopeStack := []map[string]interface{}{globalScope, localScope}
	return &Interpreter{
		externalFuncs: make(map[string]ExternalFunc),
		userFuncs:     make(map[string]*FunctionStatement),
		globalScope:   globalScope,
		localScope:    localScope,
		scopeStack:    scopeStack,
		scopes:        scopeStack,
		globalDepth:   len(scopeStack),
		astCache:      make(map[string]*cachedProgram),
		builtinFuncs:  make(map[string]ExternalFunc),
		maxCallDepth:  MaxCallDepth,
		maxIterations: MaxIterations,
		printFunc:     func(v interface{}) { fmt.Println(v) },
	}
}

// RegisterFunction registers an external function that can be called from scripts
func (i *Interpreter) RegisterFunction(name string, function ExternalFunc) {
	i.externalFuncs[strings.ToLower(name)] = function
	delete(i.libraryFuncs, strings.ToLower(name))
}

// SetMaxIterations sets the maximum loop iterations allowed
func (i *Interpreter) SetMaxIterations(max int) {
	i.maxIterations = max
}

// SetPrintFunc sets a custom handler for PRINT statements
func (i *Interpreter) SetPrintFunc(fn PrintFunc) {
	i.printFunc = fn
}

// Interpret executes the given code string
func (i *Interpreter) Interpret(code string) error {
	cp, err := i.getOrParseProgram(code)
	if err != nil {
		return err
	}

	return i.executeProgram(cp)
}

// Load parses the code, registers function definitions, and executes top-level code.
// Top-level variables are stored in global scope and persist between function calls.
func (i *Interpreter) Load(code string) error {
	cp, err := i.getOrParseProgram(code)
	if err != nil {
		return err
	}

	// Reset state for new script. Build a fresh userFuncs map from the cached one
	// so Load always starts clean without mutating the shared cached map.
	i.userFuncs = make(map[string]*FunctionStatement, len(cp.userFuncs))
	for k, v := range cp.userFuncs {
		i.userFuncs[k] = v
	}
	i.funcsShared = false
	clear(i.globalScope)

	if len(cp.topLevel) > 0 {
		i.resetRunState()
		i.scopes = []map[string]interface{}{i.globalScope}
		i.frameBase, i.globalDepth = 0, 1

		for _, stmt := range cp.topLevel {
			if err := i.executeStatement(stmt); err != nil {
				return fmt.Errorf("error in top-level code: %w", i.locate(stmt, err))
			}
		}
	}

	return nil
}

// Call invokes a script-defined function by name with the provided arguments.
// Global variables from top-level code persist between calls.
// Function-local variables do not persist between calls.
func (i *Interpreter) Call(funcName string, args ...interface{}) (interface{}, error) {
	name := strings.ToLower(funcName)

	fn, ok := i.userFuncs[name]
	if !ok {
		return nil, fmt.Errorf("undefined function: %s", funcName)
	}

	if len(args) != len(fn.Params) {
		return nil, fmt.Errorf("function %s expects %d arguments, got %d", funcName, len(fn.Params), len(args))
	}

	// Reset execution state for this call
	i.resetRunState()

	// Reuse the preallocated local scope — clear it then wire into scope stack.
	clear(i.localScope)
	i.scopes = i.scopeStack
	i.frameBase, i.globalDepth = 1, 1

	// Bind parameters to the local scope (top of stack)
	for idx, param := range fn.Params {
		i.currentScope()[param] = args[idx]
	}

	// Execute function body
	if err := i.executeBlock(fn.Body); err != nil {
		return nil, err
	}

	return i.returnValue, nil
}

// HasFunction checks if a function with the given name exists
func (i *Interpreter) HasFunction(funcName string) bool {
	_, ok := i.userFuncs[strings.ToLower(funcName)]
	return ok
}

// Validate checks the given code for syntax errors without executing it.
func (i *Interpreter) Validate(code string) error {
	_, err := i.getOrParseProgram(code)
	return err
}

// getOrParseProgram returns a cached program or parses, splits, and caches the code.
func (i *Interpreter) getOrParseProgram(code string) (*cachedProgram, error) {
	if cp, ok := i.astCache[code]; ok {
		return cp, nil
	}

	tokens, err := Tokenize(code)
	if err != nil {
		return nil, err
	}

	prog, err := ParseWithFuncs(tokens, func(name string) bool {
		_, ok := i.externalFuncs[name]
		return ok
	})
	if err != nil {
		return nil, err
	}

	// Precompute the function/top-level split once so executeProgram never has to.
	userFuncs := make(map[string]*FunctionStatement)
	var topLevel []Statement
	for _, stmt := range prog.Statements {
		if fn, ok := stmt.(*FunctionStatement); ok {
			userFuncs[fn.Name] = fn
		} else {
			topLevel = append(topLevel, stmt)
		}
	}

	cp := &cachedProgram{program: prog, userFuncs: userFuncs, topLevel: topLevel}
	i.astCache[code] = cp
	return cp, nil
}

// executeProgram runs the program using the precomputed cached split.
func (i *Interpreter) executeProgram(cp *cachedProgram) error {
	i.resetRunState()
	i.userFuncs = cp.userFuncs
	i.funcsShared = true

	// Top-level code runs on whatever scopes are open now, so those are its
	// globals. Restore the previous view afterwards: a host function may run a
	// script on the interpreter that is calling it.
	oldBase, oldGlobals := i.frameBase, i.globalDepth
	i.frameBase, i.globalDepth = 0, len(i.scopes)
	defer func() {
		i.restoreFrame(oldBase)
		i.globalDepth = oldGlobals
	}()

	for _, stmt := range cp.topLevel {
		if err := i.executeStatement(stmt); err != nil {
			return i.locate(stmt, err)
		}
		if i.returnFlag {
			break
		}
	}

	return nil
}

// -----------------------------------------------------------------------------
// Statement Execution
// -----------------------------------------------------------------------------

func (i *Interpreter) executeStatement(stmt Statement) error {
	switch s := stmt.(type) {
	case *LetStatement:
		return i.executeLetStatement(s)
	case *AssignStatement:
		return i.executeAssignStatement(s)
	case *DimStatement:
		return i.executeDimStatement(s)
	case *IfStatement:
		return i.executeIfStatement(s)
	case *ForStatement:
		return i.executeForStatement(s)
	case *BreakStatement:
		i.breakFlag = true
		return nil
	case *ReturnStatement:
		return i.executeReturnStatement(s)
	case *PrintStatement:
		return i.executePrintStatement(s)
	case *ExpressionStatement:
		_, err := i.evaluateExpression(s.Expr)
		return err
	case *FunctionStatement:
		// Already collected in first pass
		return nil
	case *WhileStatement:
		return i.executeWhileStatement(s)
	case *DoLoopStatement:
		return i.executeDoLoopStatement(s)
	case *ForEachStatement:
		return i.executeForEachStatement(s)
	case *ContinueStatement:
		i.continueFlag = true
		return nil
	case *TryStatement:
		return i.executeTryStatement(s)
	case *ImportStatement:
		return i.executeImportStatement(s)
	default:
		return fmt.Errorf("unknown statement type: %T", stmt)
	}
}

func (i *Interpreter) executeLetStatement(stmt *LetStatement) error {
	value, err := i.evaluateExpression(stmt.Value)
	if err != nil {
		return err
	}

	// LET always creates/overwrites in current scope
	i.currentScope()[stmt.Name] = value
	return nil
}

func (i *Interpreter) executeAssignStatement(stmt *AssignStatement) error {
	name := stmt.Name

	if stmt.Index != nil {
		return i.executeIndexedAssign(stmt, name)
	}

	switch stmt.Operator {
	case TOKEN_PLUS_PLUS:
		val, err := i.getVariable(name)
		if err != nil {
			return err
		}
		newVal, err := i.addValues(val, 1)
		if err != nil {
			return i.runtimeError(stmt, "cannot increment %T", val)
		}
		i.setVariable(name, newVal)

	case TOKEN_MINUS_MINUS:
		val, err := i.getVariable(name)
		if err != nil {
			return err
		}
		newVal, err := i.subtractValues(val, 1)
		if err != nil {
			return i.runtimeError(stmt, "cannot decrement %T", val)
		}
		i.setVariable(name, newVal)

	case TOKEN_PLUS_EQ:
		val, err := i.getVariable(name)
		if err != nil {
			return err
		}
		addend, err := i.evaluateExpression(stmt.Value)
		if err != nil {
			return err
		}
		newVal, err := i.addValues(val, addend)
		if err != nil {
			return i.runtimeError(stmt, "cannot add %T to %T", addend, val)
		}
		i.setVariable(name, newVal)

	case TOKEN_MINUS_EQ:
		val, err := i.getVariable(name)
		if err != nil {
			return err
		}
		subtrahend, err := i.evaluateExpression(stmt.Value)
		if err != nil {
			return err
		}
		newVal, err := i.subtractValues(val, subtrahend)
		if err != nil {
			return i.runtimeError(stmt, "cannot subtract %T from %T", subtrahend, val)
		}
		i.setVariable(name, newVal)

	case TOKEN_EQ:
		value, err := i.evaluateExpression(stmt.Value)
		if err != nil {
			return err
		}
		i.setVariable(name, value)

	default:
		return i.runtimeError(stmt, "unknown assignment operator: %s", stmt.Operator)
	}

	return nil
}

func (i *Interpreter) executeIfStatement(stmt *IfStatement) error {
	cond, err := i.evaluateExpression(stmt.Condition)
	if err != nil {
		return err
	}

	if i.isTruthy(cond) {
		return i.executeBlock(stmt.ThenBlock)
	}

	// Check elseif clauses
	for _, elseIf := range stmt.ElseIfClauses {
		cond, err := i.evaluateExpression(elseIf.Condition)
		if err != nil {
			return i.locate(elseIf.Condition, err)
		}
		if i.isTruthy(cond) {
			return i.executeBlock(elseIf.Block)
		}
	}

	// Execute else block if present
	if len(stmt.ElseBlock) > 0 {
		return i.executeBlock(stmt.ElseBlock)
	}

	return nil
}

func (i *Interpreter) executeForStatement(stmt *ForStatement) error {
	start, err := i.evaluateExpression(stmt.Start)
	if err != nil {
		return err
	}

	end, err := i.evaluateExpression(stmt.End)
	if err != nil {
		return err
	}

	startInt, ok := i.toInt(start)
	if !ok {
		return i.runtimeError(stmt, "FOR start value must be numeric")
	}

	endInt, ok := i.toInt(end)
	if !ok {
		return i.runtimeError(stmt, "FOR end value must be numeric")
	}

	step := 1
	if stmt.Step != nil {
		stepVal, err := i.evaluateExpression(stmt.Step)
		if err != nil {
			return err
		}
		step, ok = i.toInt(stepVal)
		if !ok || step == 0 {
			return i.runtimeError(stmt, "FOR step must be a non-zero whole number")
		}
	}

	// Create a new scope for the loop variable (doesn't leak)
	i.pushScope()
	defer i.popScope()

	varName := stmt.Variable

	for j := startInt; (step > 0 && j <= endInt) || (step < 0 && j >= endInt); j += step {
		// Check infinite loop protection
		if err := i.countIteration(stmt); err != nil {
			return err
		}

		i.currentScope()[varName] = j

		if err := i.executeBlock(stmt.Body); err != nil {
			return err
		}
		i.continueFlag = false

		if i.breakFlag {
			i.breakFlag = false
			break
		}

		if i.returnFlag {
			break
		}
	}

	return nil
}

func (i *Interpreter) executeReturnStatement(stmt *ReturnStatement) error {
	if stmt.Value != nil {
		val, err := i.evaluateExpression(stmt.Value)
		if err != nil {
			return err
		}
		i.returnValue = val
	}
	i.returnFlag = true
	return nil
}

func (i *Interpreter) executePrintStatement(stmt *PrintStatement) error {
	if stmt.Value == nil {
		i.printFunc("")
		return nil
	}

	val, err := i.evaluateExpression(stmt.Value)
	if err != nil {
		return err
	}

	// A single item is passed through untouched so hosts still see its real
	// type. Only a collection that contains itself is replaced by a copy that
	// the host can safely turn into text.
	if len(stmt.Rest) == 0 {
		i.printFunc(cycle.Cut(val))
		return nil
	}

	var line strings.Builder
	line.WriteString(i.toString(val))
	for idx, item := range stmt.Rest {
		itemVal, err := i.evaluateExpression(item)
		if err != nil {
			return err
		}
		if stmt.Seps[idx] == TOKEN_COMMA {
			line.WriteByte(' ')
		}
		line.WriteString(i.toString(itemVal))
	}
	i.printFunc(line.String())
	return nil
}

func (i *Interpreter) executeBlock(statements []Statement) error {
	for _, stmt := range statements {
		if err := i.executeStatement(stmt); err != nil {
			return i.locate(stmt, err)
		}
		if i.breakFlag || i.returnFlag || i.continueFlag {
			break
		}
	}
	return nil
}

// -----------------------------------------------------------------------------
// Expression Evaluation
// -----------------------------------------------------------------------------

func (i *Interpreter) evaluateExpression(expr Expression) (interface{}, error) {
	switch e := expr.(type) {
	case *IntLiteral:
		return e.Value, nil
	case *FloatLiteral:
		return e.Value, nil
	case *StringLiteral:
		return e.Value, nil
	case *BoolLiteral:
		return e.Value, nil
	case *Identifier:
		if val, ok := i.lookupVariable(e.Name); ok {
			return val, nil
		}
		return i.callBareName(e)
	case *IndexExpr:
		return i.evaluateIndexExpr(e)
	case *BinaryExpr:
		return i.evaluateBinaryExpr(e)
	case *UnaryExpr:
		return i.evaluateUnaryExpr(e)
	case *CallExpr:
		return i.evaluateCallExpr(e)
	case *SubscriptExpr:
		return i.evaluateSubscriptExpr(e)
	case *ArrayLiteral:
		return i.evaluateArrayLiteral(e)
	case *MapLiteral:
		return i.evaluateMapLiteral(e)
	default:
		return nil, fmt.Errorf("unknown expression type: %T", expr)
	}
}

func (i *Interpreter) evaluateBinaryExpr(expr *BinaryExpr) (interface{}, error) {
	left, err := i.evaluateExpression(expr.Left)
	if err != nil {
		return nil, err
	}

	// AND and OR short-circuit: the right side is only evaluated when the
	// left side has not already settled the answer.
	if expr.Operator == TOKEN_AND || expr.Operator == TOKEN_OR {
		if i.isTruthy(left) == (expr.Operator == TOKEN_OR) {
			return expr.Operator == TOKEN_OR, nil
		}
		right, err := i.evaluateExpression(expr.Right)
		if err != nil {
			return nil, err
		}
		return i.isTruthy(right), nil
	}

	right, err := i.evaluateExpression(expr.Right)
	if err != nil {
		return nil, err
	}

	switch expr.Operator {
	// Arithmetic
	case TOKEN_PLUS:
		return i.addValues(left, right)
	case TOKEN_AMP:
		// & always joins as text, whatever the operand types, so "n = " & 5
		// and 1 & 2 both give strings. It binds more loosely than + and -,
		// as in other BASICs: "total: " & a + b adds first.
		return i.toString(left) + i.toString(right), nil
	case TOKEN_MINUS:
		return i.subtractValues(left, right)
	case TOKEN_STAR:
		return i.multiplyValues(left, right)
	case TOKEN_SLASH:
		return i.divideValues(left, right)
	case TOKEN_MOD:
		return i.modValues(left, right)
	case TOKEN_CARET:
		return i.powValues(left, right)

	// Comparison
	case TOKEN_EQ:
		return i.equalValues(left, right), nil
	case TOKEN_NEQ:
		return !i.equalValues(left, right), nil
	case TOKEN_LT:
		return i.compareValues(left, right) < 0, nil
	case TOKEN_GT:
		return i.compareValues(left, right) > 0, nil
	case TOKEN_LTE:
		return i.compareValues(left, right) <= 0, nil
	case TOKEN_GTE:
		return i.compareValues(left, right) >= 0, nil

	default:
		return nil, i.runtimeError(expr, "unknown binary operator: %s", expr.Operator)
	}
}

func (i *Interpreter) evaluateUnaryExpr(expr *UnaryExpr) (interface{}, error) {
	operand, err := i.evaluateExpression(expr.Operand)
	if err != nil {
		return nil, err
	}

	switch expr.Operator {
	case TOKEN_MINUS:
		switch v := operand.(type) {
		case int:
			return -v, nil
		case float64:
			return -v, nil
		default:
			return nil, i.runtimeError(expr, "cannot negate %T", operand)
		}

	case TOKEN_NOT:
		return !i.isTruthy(operand), nil

	default:
		return nil, i.runtimeError(expr, "unknown unary operator: %s", expr.Operator)
	}
}

func (i *Interpreter) evaluateCallExpr(expr *CallExpr) (interface{}, error) {
	name := expr.Name

	// Evaluate arguments
	args := make([]interface{}, len(expr.Args))
	for idx, argExpr := range expr.Args {
		val, err := i.evaluateExpression(argExpr)
		if err != nil {
			return nil, err
		}
		args[idx] = val
	}

	// Check external functions first
	if fn, ok := i.externalFuncs[name]; ok {
		return fn(args...)
	}

	// Check user-defined functions
	if fn, ok := i.userFuncs[name]; ok {
		return i.callUserFunction(fn, args)
	}

	// Built-in library functions come last so they never shadow the above.
	if fn, ok := i.builtinFuncs[name]; ok {
		return fn(args...)
	}

	// QBasic-style element read: A(i) where A is an array or map variable.
	if len(args) == 1 {
		if val, err := i.getVariable(name); err == nil && isCollection(val) {
			return i.indexInto(expr, val, args[0], name)
		}
	}

	return nil, i.runtimeError(expr, "undefined function: %s", expr.Name)
}

func (i *Interpreter) callUserFunction(fn *FunctionStatement, args []interface{}) (interface{}, error) {
	if len(args) != len(fn.Params) {
		return nil, fmt.Errorf("function %s expects %d arguments, got %d", fn.Name, len(fn.Params), len(args))
	}

	i.callDepth++
	defer func() { i.callDepth-- }()
	if i.callDepth > i.maxCallDepth {
		return nil, &LimitError{msg: fmt.Sprintf("maximum call depth exceeded (%d) in function %s", i.maxCallDepth, fn.Name)}
	}
	if err := i.checkCancel(); err != nil {
		return nil, err
	}

	// Push new scope for function, as the base of a new frame. The defer also
	// runs when the body fails, so a CATCH further up sees its own frame.
	oldBase := i.frameBase
	i.frameBase = len(i.scopes)
	i.pushScope()
	defer func() {
		i.popScope()
		i.restoreFrame(oldBase)
	}()

	// Bind parameters
	for idx, param := range fn.Params {
		i.currentScope()[param] = args[idx]
	}

	// Save and restore return state
	oldReturnFlag := i.returnFlag
	oldReturnValue := i.returnValue
	i.returnFlag = false
	i.returnValue = nil

	// Execute function body
	if err := i.executeBlock(fn.Body); err != nil {
		// Restore the caller's return state so a TRY/CATCH further up
		// resumes with the state it had before this call.
		i.returnFlag = oldReturnFlag
		i.returnValue = oldReturnValue
		return nil, err
	}

	result := i.returnValue

	// Restore return state
	i.returnFlag = oldReturnFlag
	i.returnValue = oldReturnValue

	return result, nil
}

// -----------------------------------------------------------------------------
// Value Operations
// -----------------------------------------------------------------------------

func (i *Interpreter) addValues(left, right interface{}) (interface{}, error) {
	if li, ok := left.(int); ok {
		if ri, ok := right.(int); ok {
			return li + ri, nil
		}
	}

	// String concatenation
	if ls, ok := left.(string); ok {
		return ls + i.toString(right), nil
	}
	if _, ok := right.(string); ok {
		return i.toString(left) + i.toString(right), nil
	}

	// Numeric addition
	lf, lok := i.toFloat64(left)
	rf, rok := i.toFloat64(right)
	if !lok || !rok {
		return nil, fmt.Errorf("cannot add %T and %T", left, right)
	}

	return lf + rf, nil
}

func (i *Interpreter) subtractValues(left, right interface{}) (interface{}, error) {
	if li, ok := left.(int); ok {
		if ri, ok := right.(int); ok {
			return li - ri, nil
		}
	}

	lf, lok := i.toFloat64(left)
	rf, rok := i.toFloat64(right)
	if !lok || !rok {
		return nil, fmt.Errorf("cannot subtract %T from %T", right, left)
	}

	return lf - rf, nil
}

func (i *Interpreter) multiplyValues(left, right interface{}) (interface{}, error) {
	if li, ok := left.(int); ok {
		if ri, ok := right.(int); ok {
			return li * ri, nil
		}
	}

	lf, lok := i.toFloat64(left)
	rf, rok := i.toFloat64(right)
	if !lok || !rok {
		return nil, fmt.Errorf("cannot multiply %T and %T", left, right)
	}

	return lf * rf, nil
}

func (i *Interpreter) divideValues(left, right interface{}) (interface{}, error) {
	if li, ok := left.(int); ok {
		if ri, ok := right.(int); ok {
			if ri == 0 {
				return nil, fmt.Errorf("division by zero")
			}
			return li / ri, nil
		}
	}

	lf, lok := i.toFloat64(left)
	rf, rok := i.toFloat64(right)
	if !lok || !rok {
		return nil, fmt.Errorf("cannot divide %T by %T", left, right)
	}

	if rf == 0 {
		return nil, fmt.Errorf("division by zero")
	}

	return lf / rf, nil
}

func (i *Interpreter) equalValues(left, right interface{}) bool {
	// Type-aware comparison
	switch lv := left.(type) {
	case int:
		if rv, ok := right.(int); ok {
			return lv == rv
		}
		if rv, ok := right.(float64); ok {
			return float64(lv) == rv
		}
	case float64:
		if rv, ok := right.(float64); ok {
			return lv == rv
		}
		if rv, ok := right.(int); ok {
			return lv == float64(rv)
		}
	case string:
		if rv, ok := right.(string); ok {
			return lv == rv
		}
	case bool:
		if rv, ok := right.(bool); ok {
			return lv == rv
		}
	}
	return false
}

func (i *Interpreter) compareValues(left, right interface{}) int {
	if li, ok := left.(int); ok {
		if ri, ok := right.(int); ok {
			return cmp.Compare(li, ri)
		}
	}

	lf, lok := i.toFloat64(left)
	rf, rok := i.toFloat64(right)

	if lok && rok {
		if lf < rf {
			return -1
		}
		if lf > rf {
			return 1
		}
		return 0
	}

	// String comparison
	ls := i.toString(left)
	rs := i.toString(right)
	if ls < rs {
		return -1
	}
	if ls > rs {
		return 1
	}
	return 0
}

// -----------------------------------------------------------------------------
// Type Helpers
// -----------------------------------------------------------------------------

func (i *Interpreter) isTruthy(val interface{}) bool {
	switch v := val.(type) {
	case nil:
		return false
	case bool:
		return v
	case int:
		return v != 0
	case float64:
		return v != 0
	case string:
		return v != ""
	default:
		return true
	}
}

func (i *Interpreter) toFloat64(val interface{}) (float64, bool) {
	switch v := val.(type) {
	case int:
		return float64(v), true
	case float64:
		return v, true
	default:
		return 0, false
	}
}

func (i *Interpreter) toInt(val interface{}) (int, bool) {
	switch v := val.(type) {
	case int:
		return v, true
	case float64:
		return int(v), true
	default:
		return 0, false
	}
}

func (i *Interpreter) toString(val interface{}) string {
	switch v := val.(type) {
	case string:
		return v
	case int:
		return strconv.Itoa(v)
	case float64:
		return strconv.FormatFloat(v, 'g', -1, 64)
	case bool:
		if v {
			return "true"
		}
		return "false"
	case nil:
		return ""
	case map[string]interface{}:
		return stringifyMap(v)
	default:
		return fmt.Sprintf("%v", cycle.Cut(v))
	}
}

// -----------------------------------------------------------------------------
// Scope Management
// -----------------------------------------------------------------------------

func (i *Interpreter) currentScope() map[string]interface{} {
	return i.scopes[len(i.scopes)-1]
}

func (i *Interpreter) pushScope() {
	m := scopePool.Get().(map[string]interface{})
	i.scopes = append(i.scopes, m)
}

func (i *Interpreter) popScope() {
	if len(i.scopes) > 1 {
		top := i.scopes[len(i.scopes)-1]
		i.scopes = i.scopes[:len(i.scopes)-1]
		clear(top)
		scopePool.Put(top)
	}
}

// restoreFrame makes base the current frame again. If a host function used
// Call or Load on this interpreter in the meantime, the scope stack was
// replaced by a shorter one; the frame then starts at the top of what is left.
func (i *Interpreter) restoreFrame(base int) {
	i.frameBase = min(base, len(i.scopes)-1)
}

// lookupVariable searches the current frame from the innermost scope outward,
// then the globals. setVariable repeats the search rather than sharing it:
// this is the hottest path in the interpreter and a helper costs about 5%.
func (i *Interpreter) lookupVariable(name string) (interface{}, bool) {
	scopes := i.scopes
	for j := len(scopes) - 1; j >= i.frameBase; j-- {
		if val, ok := scopes[j][name]; ok {
			return val, true
		}
	}
	for j := min(i.frameBase, i.globalDepth) - 1; j >= 0; j-- {
		if val, ok := scopes[j][name]; ok {
			return val, true
		}
	}
	return nil, false
}

func (i *Interpreter) getVariable(name string) (interface{}, error) {
	if val, ok := i.lookupVariable(name); ok {
		return val, nil
	}
	return nil, undefinedVariable(name)
}

func undefinedVariable(name string) error {
	return fmt.Errorf("undefined variable: %s", name)
}

func (i *Interpreter) setVariable(name string, value interface{}) {
	// Reuse an existing visible variable, or create one in the current scope
	scopes := i.scopes
	for j := len(scopes) - 1; j >= i.frameBase; j-- {
		if _, ok := scopes[j][name]; ok {
			scopes[j][name] = value
			return
		}
	}
	for j := min(i.frameBase, i.globalDepth) - 1; j >= 0; j-- {
		if _, ok := scopes[j][name]; ok {
			scopes[j][name] = value
			return
		}
	}
	i.currentScope()[name] = value
}

// -----------------------------------------------------------------------------
// Error Helpers
// -----------------------------------------------------------------------------

func (i *Interpreter) runtimeError(node Node, format string, args ...interface{}) error {
	line, col := node.Position()
	return &RuntimeError{Line: line, Column: col, msg: fmt.Sprintf(format, args...)}
}

// -----------------------------------------------------------------------------
// Arrays
// -----------------------------------------------------------------------------

// executeDimStatement allocates an array with size+1 slots (indices 0..size).
// Slots default to int(0). DIM always declares in the current scope (like LET).
func (i *Interpreter) executeDimStatement(stmt *DimStatement) error {
	sizeVal, err := i.evaluateExpression(stmt.Size)
	if err != nil {
		return err
	}

	size, ok := i.toInt(sizeVal)
	if !ok {
		return i.runtimeError(stmt, "DIM size must be numeric")
	}
	if size < 0 {
		return i.runtimeError(stmt, "DIM size must be non-negative, got %d", size)
	}

	arr := make([]interface{}, size+1)
	for k := range arr {
		arr[k] = 0
	}

	i.currentScope()[stmt.Name] = arr
	return nil
}
