package basic

import (
	"fmt"
	"strconv"
	"strings"
)

// Lint check for a / that may drop its fraction.
//
// Dividing two whole numbers gives a whole number, and whether a value is
// whole depends on the data: val("7") is, val("7.5") is not. So the check does
// not try to prove that a division truncates. It reports every division where
// nothing in the code guarantees a decimal operand, and stays quiet where the
// whole-number result is asked for or makes no difference.
//
// Where it cannot tell, a value counts as possibly whole. The message says
// what happens "when both are whole numbers", which is true either way.

// decimalMath are the math library functions. They always return a decimal
// number, even for whole arguments, except int, which is not listed.
var decimalMath = map[string]bool{
	"abs": true, "atn": true, "cos": true, "exp": true, "log": true,
	"pow": true, "rnd": true, "sin": true, "sqr": true, "tan": true,
}

// wholeContext says whether the code around an expression wants a whole number.
type wholeContext int

const (
	// anyNumber: a lost fraction matters.
	anyNumber wholeContext = iota
	// roundedDown: directly inside int() or floor().
	roundedDown
	// position: an array index, a FOR bound and the like, which drop any
	// fraction themselves.
	position
)

// divisionLint checks the divisions of one unit: the top level or a function.
type divisionLint struct {
	*linter
	decimal map[string]bool // see decimalVariables
	vars    map[string]bool // every variable name in the script
}

// checkDivisions checks every division in the script.
func (l *linter) checkDivisions(topLevel []Statement, funcs []*FunctionStatement) {
	vars := map[string]bool{}
	collect := func(stmt Statement) {
		for _, name := range assignedNames(stmt) {
			vars[name] = true
		}
	}
	walkStatements(topLevel, collect)
	for _, fn := range funcs {
		for _, param := range fn.Params {
			vars[param] = true
		}
		walkStatements(fn.Body, collect)
	}

	top := &divisionLint{linter: l, vars: vars}
	top.decimal = top.decimalVariables(topLevel, nil, funcs, nil)
	top.block(topLevel)
	for _, fn := range funcs {
		d := &divisionLint{linter: l, vars: vars}
		d.decimal = d.decimalVariables(fn.Body, fn.Params, nil, top.decimal)
		d.block(fn.Body)
	}
}

func (d *divisionLint) block(body []Statement) {
	walkStatements(body, func(stmt Statement) {
		context := anyNumber
		switch s := stmt.(type) {
		case *ForStatement, *DimStatement:
			context = position
		case *AssignStatement:
			d.check(s.Index, position)
			for _, index := range s.Path {
				d.check(index, position)
			}
			d.check(s.Value, anyNumber)
			return
		}
		for _, expr := range statementExprs(stmt) {
			d.check(expr, context)
		}
	})
}

// check reports the divisions in expr. It returns true if it reported one
// whose value reaches expr through arithmetic alone: making that one decimal
// makes expr decimal too, so a division around it needs no warning of its own.
func (d *divisionLint) check(expr Expression, context wholeContext) bool {
	switch e := expr.(type) {
	case *UnaryExpr:
		reported := d.check(e.Operand, anyNumber)
		return reported && e.Operator == TOKEN_MINUS
	case *BinaryExpr:
		return d.checkBinary(e, context)
	case *CallExpr:
		for idx, arg := range e.Args {
			d.check(arg, d.argumentContext(e, idx))
		}
	case *IndexExpr:
		d.check(e.Index, position)
	case *SubscriptExpr:
		d.check(e.Target, anyNumber)
		d.check(e.Index, position)
	case *ArrayLiteral:
		for _, elem := range e.Elements {
			d.check(elem, anyNumber)
		}
	case *MapLiteral:
		for idx := range e.Keys {
			d.check(e.Keys[idx], anyNumber)
			d.check(e.Values[idx], anyNumber)
		}
	}
	return false
}

func (d *divisionLint) checkBinary(e *BinaryExpr, context wholeContext) bool {
	left, right := anyNumber, anyNumber
	switch e.Operator {
	case TOKEN_SLASH:
		return d.checkDivision(e, context)
	case TOKEN_PLUS, TOKEN_MINUS:
		if context == position {
			left, right = position, position
		} else if context == roundedDown {
			// int(w / 2 + 1) is int(w / 2) + 1, but int(a / b + 0.5) rounds,
			// int(9 - a / b) rounds the other way, and int(a / b + c / d) may
			// have lost a whole unit.
			if !d.isDecimal(e.Right) && !hasDivision(e.Right) {
				left = roundedDown
			}
			if e.Operator == TOKEN_PLUS && !d.isDecimal(e.Left) && !hasDivision(e.Left) {
				right = roundedDown
			}
		}
	case TOKEN_STAR:
		// n / 10 * 10 rounds down to a multiple; it would be pointless otherwise.
		if dividesBy(e.Left, e.Right) {
			left = roundedDown
		}
		if dividesBy(e.Right, e.Left) {
			right = roundedDown
		}
	case TOKEN_MOD:
		// n / 10 mod 10 picks out a digit. x mod 1 is the fraction itself.
		if one, ok := e.Right.(*IntLiteral); !ok || one.Value != 1 {
			left = roundedDown
		}
	case TOKEN_CARET:
	default:
		// Comparisons, AND, OR and & do not pass a number through.
		d.check(e.Left, anyNumber)
		d.check(e.Right, anyNumber)
		return false
	}
	reportedLeft := d.check(e.Left, left)
	reportedRight := d.check(e.Right, right)
	return reportedLeft || reportedRight
}

// checkDivision checks a chain of divisions, a / b / c, as one.
func (d *divisionLint) checkDivision(e *BinaryExpr, context wholeContext) bool {
	chain := []*BinaryExpr{e} // innermost first: a / b, then a / b / c
	for {
		inner, ok := chain[0].Left.(*BinaryExpr)
		if !ok || inner.Operator != TOKEN_SLASH {
			break
		}
		chain = append([]*BinaryExpr{inner}, chain...)
	}

	first := chain[0].Left
	reported := d.check(first, anyNumber)
	decimal := reported || d.isDecimal(first) || neverNumber(first)
	var lossy *BinaryExpr // the longest part of the chain that may truncate
	for _, div := range chain {
		if d.check(div.Right, anyNumber) {
			reported, decimal = true, true
		}
		decimal = decimal || d.isDecimal(div.Right) || neverNumber(div.Right)
		if !decimal && (lossy != nil || !dividesExactly(div)) {
			lossy = div
		}
	}
	if lossy == nil || context != anyNumber {
		return reported
	}
	d.report(lossy, chain[0])
	return true
}

// maxQuoted is the longest expression a message repeats in full.
const maxQuoted = 70

// report warns about div, whose fraction is saved by making one side of
// first, the innermost division of its chain, a decimal.
func (d *divisionLint) report(div, first *BinaryExpr) {
	var fixed string
	leftLit, rightLit := isWholeLiteral(first.Left), isWholeLiteral(first.Right)
	switch {
	case rightLit:
		fixed = exprText(first.Left, precFactor) + " / " + exprText(first.Right, precUnary) + ".0"
	case leftLit:
		fixed = exprText(first.Left, precFactor) + ".0 / " + exprText(first.Right, precUnary)
	case d.isBuiltin("float"):
		fixed = "float(" + exprText(first.Left, precNone) + ") / " + exprText(first.Right, precUnary)
	default: // the script or host has a float of its own
		fixed = exprText(first.Left, precFactor) + " * 1.0 / " + exprText(first.Right, precUnary)
	}
	text := exprText(div, precNone)
	fixed += strings.TrimPrefix(text, exprText(first, precNone)) // the rest of the chain

	if len(text) > maxQuoted {
		how := "Put float(...) around the left side"
		if rightLit {
			how = "Write the " + exprText(first.Right, precUnary) + " as " + exprText(first.Right, precUnary) + ".0"
		}
		d.warn(div.Pos, "this division drops the fraction when both sides are whole numbers. "+
			"%s to keep it, or put int(...) around the whole division if you want a whole number", how)
		return
	}
	if leftLit && rightLit && div == first {
		d.warn(div.Pos, "%s drops the fraction because both are whole numbers. "+
			"Write %s to keep it, or int(%s) if you want a whole number", text, fixed, text)
		return
	}
	d.warn(div.Pos, "%s drops the fraction when both are whole numbers. "+
		"Write %s to keep it, or int(%s) if you want a whole number", text, fixed, text)
}

// argumentContext says what a call does with its argument at idx.
func (d *divisionLint) argumentContext(call *CallExpr, idx int) wholeContext {
	name := strings.TrimSuffix(call.Name, "$")
	if name == "int" && d.isMath(call.Name) || name == "floor" && d.isBuiltin(call.Name) {
		return roundedDown
	}
	if d.isBuiltin(call.Name) {
		switch name {
		case "mid", "left", "right", "slice", "get", "round":
			if idx == 1 || idx == 2 && (name == "mid" || name == "slice") {
				return position
			}
		case "chr":
			return position
		}
		return anyNumber
	}
	// a(i) reads an element when a is a variable and not a function.
	_, host := d.interp.externalFuncs[call.Name]
	_, script := d.userFuncs[call.Name]
	if !host && !script && len(call.Args) == 1 && d.vars[call.Name] {
		return position
	}
	return anyNumber
}

// isMath reports whether name is registered by the host, as the math library
// is. A host may have replaced it, which cannot be seen from here.
func (d *divisionLint) isMath(name string) bool {
	_, ok := d.interp.externalFuncs[name]
	return ok
}

// isDecimal reports whether expr is certain to be a decimal number (if it is a
// number at all), so that dividing it or by it keeps the fraction.
func (d *divisionLint) isDecimal(expr Expression) bool {
	switch e := expr.(type) {
	case *FloatLiteral:
		return true
	case *Identifier:
		if e.Name == "rnd" && !d.vars[e.Name] {
			return d.isMath(e.Name) // called without parentheses
		}
		return d.decimal[e.Name]
	case *IndexExpr:
		return d.decimal[elementsOf(e.Name)]
	case *UnaryExpr:
		return e.Operator == TOKEN_MINUS && d.isDecimal(e.Operand)
	case *BinaryExpr:
		switch e.Operator {
		case TOKEN_PLUS, TOKEN_MINUS, TOKEN_STAR, TOKEN_SLASH, TOKEN_MOD, TOKEN_CARET:
			return d.isDecimal(e.Left) || d.isDecimal(e.Right)
		}
	case *CallExpr:
		switch e.Name {
		case "avg", "float":
			return d.isBuiltin(e.Name)
		case "round": // with one argument it returns a whole number
			return len(e.Args) == 2 && d.isBuiltin(e.Name)
		}
		return decimalMath[e.Name] && d.isMath(e.Name)
	}
	return false
}

// -----------------------------------------------------------------------------
// Variables
// -----------------------------------------------------------------------------

// elementsOf is the name under which the elements of a collection are tracked.
func elementsOf(name string) string { return name + "[]" }

// assignedNames returns the variables a statement itself creates or assigns.
func assignedNames(stmt Statement) []string {
	switch s := stmt.(type) {
	case *LetStatement:
		return []string{s.Name}
	case *DimStatement:
		return []string{s.Name}
	case *AssignStatement:
		return []string{s.Name}
	case *ForStatement:
		return []string{s.Variable}
	case *ForEachStatement:
		return []string{s.Variable}
	case *TryStatement:
		if s.ErrVar != "" {
			return []string{s.ErrVar}
		}
	}
	return nil
}

// decimalVariables works out which variables of a unit only ever hold decimal
// numbers: those whose every assignment is visibly decimal. The elements of an
// array or map are tracked together, under elementsOf(name).
//
// A starting value of 0 is allowed, as in total = 0 followed by
// total += float(x): until something is added there is no fraction to lose.
//
// For the top level, funcs are the functions, which can assign globals. For a
// function, globals is the result for the top level.
func (d *divisionLint) decimalVariables(body []Statement, params []string, funcs []*FunctionStatement, globals map[string]bool) map[string]bool {
	values := map[string][]Expression{} // everything assigned to each name
	never := map[string]bool{}
	for _, param := range params {
		never[param], never[elementsOf(param)] = true, true
	}

	add := func(name string, value Expression) {
		values[name] = append(values[name], value)
		elements := elementsOf(name)
		switch v := value.(type) {
		case *ArrayLiteral:
			values[elements] = append(values[elements], v.Elements...)
		case *MapLiteral:
			values[elements] = append(values[elements], v.Values...)
		case *CallExpr:
			// list = push(list, x)
			if v.Name == "push" && d.isBuiltin("push") && len(v.Args) > 0 {
				if list, ok := v.Args[0].(*Identifier); ok && list.Name == name {
					values[elements] = append(values[elements], v.Args[1:]...)
					return
				}
			}
			never[elements] = true
		default:
			never[elements] = true
		}
	}
	record := func(stmt Statement) {
		switch s := stmt.(type) {
		case *LetStatement:
			add(s.Name, s.Value)
		case *AssignStatement:
			value := s.Value
			if s.Operator != TOKEN_EQ {
				if value == nil {
					value = &IntLiteral{Value: 1} // x++ and x--
				}
				var old Expression = &Identifier{Name: s.Name}
				if s.Index != nil {
					old = &IndexExpr{Name: s.Name}
				}
				value = &BinaryExpr{Left: old, Operator: TOKEN_PLUS, Right: value}
			}
			switch {
			case s.Index == nil && s.Operator == TOKEN_EQ:
				add(s.Name, value)
			case s.Index == nil:
				values[s.Name] = append(values[s.Name], value)
			case len(s.Path) == 0:
				values[elementsOf(s.Name)] = append(values[elementsOf(s.Name)], value)
			default:
				never[elementsOf(s.Name)] = true
			}
		case *DimStatement:
			never[s.Name] = true
			values[elementsOf(s.Name)] = append(values[elementsOf(s.Name)], &IntLiteral{Value: 0})
		case *ForStatement, *ForEachStatement, *TryStatement:
			for _, name := range assignedNames(stmt) {
				never[name], never[elementsOf(name)] = true, true
			}
		}
	}
	walkStatements(body, record)
	for _, fn := range funcs {
		// Only what the function does not declare for itself can be a global.
		local := map[string]bool{}
		for _, param := range fn.Params {
			local[param] = true
		}
		walkStatements(fn.Body, func(stmt Statement) {
			if _, assigns := stmt.(*AssignStatement); !assigns {
				for _, name := range assignedNames(stmt) {
					local[name] = true
				}
			}
		})
		walkStatements(fn.Body, func(stmt Statement) {
			if s, ok := stmt.(*AssignStatement); ok && !local[s.Name] {
				record(stmt)
			}
		})
	}

	// First find every name with some decimal assignment, then drop those
	// with an assignment that is not, until nothing changes.
	trial := *d
	decimal := map[string]bool{}
	trial.decimal = decimal
	for name := range globals {
		decimal[name] = globals[name] && !never[name]
	}
	for changed := true; changed; {
		changed = false
		for name, assigned := range values {
			for _, value := range assigned {
				if !decimal[name] && !never[name] && trial.isDecimal(value) {
					decimal[name] = true
					changed = true
				}
			}
		}
	}
	for changed := true; changed; {
		changed = false
		for name, assigned := range values {
			if decimal[name] && !trial.allDecimal(name, assigned) {
				decimal[name] = false
				changed = true
			}
		}
	}
	return decimal
}

// allDecimal reports whether every value assigned to name is decimal, setting
// aside a starting 0.
func (d *divisionLint) allDecimal(name string, values []Expression) bool {
	startsAtZero := false
	for _, value := range values {
		startsAtZero = startsAtZero || isZero(value)
	}
	if startsAtZero {
		// total = total + 1 does not make a total that starts at 0 decimal.
		d.decimal[name] = false
		defer func() { d.decimal[name] = true }()
	}
	for _, value := range values {
		if !isZero(value) && !d.isDecimal(value) {
			return false
		}
	}
	return true
}

// -----------------------------------------------------------------------------
// Expression helpers
// -----------------------------------------------------------------------------

func isZero(expr Expression) bool {
	lit, ok := expr.(*IntLiteral)
	return ok && lit.Value == 0
}

// isWholeLiteral reports whether expr is a number such as 100 or -1.
func isWholeLiteral(expr Expression) bool {
	if neg, ok := expr.(*UnaryExpr); ok && neg.Operator == TOKEN_MINUS {
		expr = neg.Operand
	}
	_, ok := expr.(*IntLiteral)
	return ok
}

// neverNumber reports whether expr is a value that / rejects, so there is no
// fraction to lose.
func neverNumber(expr Expression) bool {
	switch expr.(type) {
	case *StringLiteral, *BoolLiteral, *ArrayLiteral, *MapLiteral:
		return true
	}
	return false
}

// literalFactor returns the product of the whole-number literals expr is
// multiplied by: 20 for x * 20.
func literalFactor(expr Expression) int {
	switch e := expr.(type) {
	case *IntLiteral:
		return e.Value
	case *UnaryExpr:
		if e.Operator == TOKEN_MINUS {
			return literalFactor(e.Operand)
		}
	case *BinaryExpr:
		if e.Operator == TOKEN_STAR {
			return literalFactor(e.Left) * literalFactor(e.Right)
		}
	}
	return 1
}

// dividesExactly reports whether div never leaves a fraction, as in 6 / 2 and
// x * 10 / 5, or always fails, as in x / 0.
func dividesExactly(div *BinaryExpr) bool {
	if !isWholeLiteral(div.Right) {
		return false
	}
	divisor := literalFactor(div.Right)
	return divisor == 0 || literalFactor(div.Left)%divisor == 0
}

// dividesBy reports whether expr is a division by divisor.
func dividesBy(expr, divisor Expression) bool {
	div, ok := expr.(*BinaryExpr)
	return ok && div.Operator == TOKEN_SLASH && exprText(div.Right, precNone) == exprText(divisor, precNone)
}

func hasDivision(expr Expression) bool {
	found := false
	walkExpr(expr, func(inner Expression) {
		if div, ok := inner.(*BinaryExpr); ok && div.Operator == TOKEN_SLASH {
			found = true
		}
	})
	return found
}

// operatorText gives the spelling and binding strength of infix operators.
var operatorText = map[TokenType]struct {
	text string
	prec precedence
}{
	TOKEN_OR: {"or", precOr}, TOKEN_AND: {"and", precAnd},
	TOKEN_EQ: {"=", precEquality}, TOKEN_NEQ: {"<>", precEquality},
	TOKEN_LT: {"<", precComparison}, TOKEN_GT: {">", precComparison},
	TOKEN_LTE: {"<=", precComparison}, TOKEN_GTE: {">=", precComparison},
	TOKEN_AMP: {"&", precConcat}, TOKEN_PLUS: {"+", precTerm}, TOKEN_MINUS: {"-", precTerm},
	TOKEN_STAR: {"*", precFactor}, TOKEN_SLASH: {"/", precFactor}, TOKEN_MOD: {"mod", precFactor},
	TOKEN_CARET: {"^", precCall},
}

var stringEscaper = strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`, "\t", `\t`, "\r", `\r`)

// exprText writes expr as source code, in parentheses if it binds more
// loosely than min. Names come out in lower case, as the tokenizer stores them.
func exprText(expr Expression, min precedence) string {
	list := func(exprs []Expression) string {
		parts := make([]string, len(exprs))
		for idx, e := range exprs {
			parts[idx] = exprText(e, precNone)
		}
		return strings.Join(parts, ", ")
	}
	text, prec := "", precCall
	switch e := expr.(type) {
	case *IntLiteral:
		text = strconv.Itoa(e.Value)
	case *FloatLiteral:
		text = strconv.FormatFloat(e.Value, 'f', -1, 64)
		if !strings.Contains(text, ".") {
			text += ".0"
		}
	case *StringLiteral:
		text = `"` + stringEscaper.Replace(e.Value) + `"`
	case *BoolLiteral:
		text = strconv.FormatBool(e.Value)
	case *Identifier:
		text = e.Name
	case *UnaryExpr:
		prec = precUnary
		text = "-" + exprText(e.Operand, precUnary)
		if e.Operator == TOKEN_NOT {
			text = "not " + exprText(e.Operand, precUnary)
		}
	case *BinaryExpr:
		op := operatorText[e.Operator]
		prec = op.prec
		if e.Operator == TOKEN_CARET { // binds tightest, and to the right
			prec = precUnary
			text = exprText(e.Left, precCall) + " ^ " + exprText(e.Right, precUnary)
		} else {
			text = exprText(e.Left, prec) + " " + op.text + " " + exprText(e.Right, prec+1)
		}
	case *CallExpr:
		text = e.Name + "(" + list(e.Args) + ")"
	case *IndexExpr:
		text = e.Name + "[" + exprText(e.Index, precNone) + "]"
	case *SubscriptExpr:
		text = exprText(e.Target, precCall) + "[" + exprText(e.Index, precNone) + "]"
	case *ArrayLiteral:
		text = "[" + list(e.Elements) + "]"
	case *MapLiteral:
		parts := make([]string, len(e.Keys))
		for idx := range e.Keys {
			parts[idx] = fmt.Sprintf("%s: %s", exprText(e.Keys[idx], precNone), exprText(e.Values[idx], precNone))
		}
		text = "{" + strings.Join(parts, ", ") + "}"
	}
	if prec < min {
		return "(" + text + ")"
	}
	return text
}
