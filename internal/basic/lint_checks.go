package basic

import "fmt"

// Lint checks beyond variable shadowing. Each one targets code that runs
// without any error and quietly gives the wrong answer.

// pureBuiltins are built-ins that only return a value. Calling one as a
// statement throws the value away, which is never what was meant.
var pureBuiltins = map[string]bool{
	"len": true, "mid": true, "left": true, "right": true, "upper": true, "lower": true,
	"ucase": true, "lcase": true, "trim": true, "ltrim": true, "rtrim": true, "instr": true,
	"replace": true, "split": true, "join": true, "startswith": true, "endswith": true,
	"contains": true, "str": true, "val": true, "chr": true, "asc": true,
	"push": true, "keys": true, "values": true, "has": true, "get": true,
	"isnull": true, "typeof": true, "json_parse": true, "json_stringify": true,
	"min": true, "max": true, "sum": true, "avg": true, "round": true, "floor": true,
	"ceil": true, "float": true, "sort": true, "sort_by": true, "reverse": true, "slice": true,
}

// wholeBuiltins are built-ins whose result is always a whole number.
var wholeBuiltins = map[string]bool{"len": true, "instr": true, "asc": true, "floor": true, "ceil": true}

// truncatingCalls make a whole-number division deliberate: int(a / b).
var truncatingCalls = map[string]bool{"int": true, "floor": true, "ceil": true, "round": true}

func (l *linter) warn(pos Pos, format string, args ...interface{}) {
	l.warnings = append(l.warnings, Warning{Line: pos.Line, Column: pos.Column, Message: fmt.Sprintf(format, args...)})
}

// isBuiltin reports whether a call to name reaches the built-in of that name
// rather than a host or script function.
func (l *linter) isBuiltin(name string) bool {
	if l.interp == nil {
		return false
	}
	if _, ok := l.interp.externalFuncs[name]; ok {
		return false
	}
	if _, ok := l.userFuncs[name]; ok {
		return false
	}
	_, ok := l.interp.builtinFuncs[name]
	return ok
}

// -----------------------------------------------------------------------------
// Walking
// -----------------------------------------------------------------------------

// walkExpr calls visit on expr and everything inside it.
func walkExpr(expr Expression, visit func(Expression)) {
	if expr == nil {
		return
	}
	visit(expr)
	switch e := expr.(type) {
	case *BinaryExpr:
		walkExpr(e.Left, visit)
		walkExpr(e.Right, visit)
	case *UnaryExpr:
		walkExpr(e.Operand, visit)
	case *CallExpr:
		for _, arg := range e.Args {
			walkExpr(arg, visit)
		}
	case *IndexExpr:
		walkExpr(e.Index, visit)
	case *SubscriptExpr:
		walkExpr(e.Target, visit)
		walkExpr(e.Index, visit)
	case *ArrayLiteral:
		for _, elem := range e.Elements {
			walkExpr(elem, visit)
		}
	case *MapLiteral:
		for idx := range e.Keys {
			walkExpr(e.Keys[idx], visit)
			walkExpr(e.Values[idx], visit)
		}
	}
}

// statementExprs returns the expressions a statement evaluates itself, not
// those of the statements nested in its blocks.
func statementExprs(stmt Statement) []Expression {
	switch s := stmt.(type) {
	case *LetStatement:
		return []Expression{s.Value}
	case *AssignStatement:
		exprs := append([]Expression{s.Index}, s.Path...)
		return append(exprs, s.Value)
	case *DimStatement:
		return []Expression{s.Size}
	case *IfStatement:
		exprs := []Expression{s.Condition}
		for _, clause := range s.ElseIfClauses {
			exprs = append(exprs, clause.Condition)
		}
		return exprs
	case *ForStatement:
		return []Expression{s.Start, s.End, s.Step}
	case *ReturnStatement:
		return []Expression{s.Value}
	case *PrintStatement:
		return append([]Expression{s.Value}, s.Rest...)
	case *ExpressionStatement:
		return []Expression{s.Expr}
	case *WhileStatement:
		return []Expression{s.Condition}
	case *DoLoopStatement:
		return []Expression{s.PreCondition, s.PostCondition}
	case *ForEachStatement:
		return []Expression{s.Collection}
	}
	return nil
}

// statementBlocks returns the blocks nested directly in a statement.
func statementBlocks(stmt Statement) [][]Statement {
	switch s := stmt.(type) {
	case *IfStatement:
		blocks := [][]Statement{s.ThenBlock}
		for _, clause := range s.ElseIfClauses {
			blocks = append(blocks, clause.Block)
		}
		return append(blocks, s.ElseBlock)
	case *ForStatement:
		return [][]Statement{s.Body}
	case *WhileStatement:
		return [][]Statement{s.Body}
	case *DoLoopStatement:
		return [][]Statement{s.Body}
	case *ForEachStatement:
		return [][]Statement{s.Body}
	case *TryStatement:
		return [][]Statement{s.Body, s.CatchBody}
	}
	return nil
}

func walkStatements(block []Statement, visit func(Statement)) {
	for _, stmt := range block {
		visit(stmt)
		for _, inner := range statementBlocks(stmt) {
			walkStatements(inner, visit)
		}
	}
}

// -----------------------------------------------------------------------------
// The checks
// -----------------------------------------------------------------------------

// checkUnit runs the checks over one unit of code: the top level, or one
// function body. assigned is every statement that may assign the unit's
// variables (for the top level that includes the functions, which can assign
// globals).
func (l *linter) checkUnit(body []Statement, assigned [][]Statement, params []string) {
	whole := l.wholeVariables(assigned, params)

	walkStatements(body, func(stmt Statement) {
		l.checkDiscardedResult(stmt)
		l.checkTrailingEndIf(stmt)

		deliberate := map[*BinaryExpr]bool{}
		for _, root := range statementExprs(stmt) {
			walkExpr(root, func(expr Expression) {
				switch e := expr.(type) {
				case *CallExpr:
					if truncatingCalls[e.Name] && len(e.Args) > 0 {
						if div, ok := e.Args[0].(*BinaryExpr); ok {
							deliberate[div] = true
						}
					}
				case *BinaryExpr:
					if e.Operator == TOKEN_SLASH && !deliberate[e] {
						l.checkWholeDivision(e, whole)
					}
				}
			})
		}
	})
}

// checkDiscardedResult flags push(arr, v) and friends used as a statement.
func (l *linter) checkDiscardedResult(stmt Statement) {
	es, ok := stmt.(*ExpressionStatement)
	if !ok {
		return
	}
	call, ok := es.Expr.(*CallExpr)
	if !ok || !pureBuiltins[call.Name] || !l.isBuiltin(call.Name) {
		return
	}
	if len(call.Args) > 0 {
		if target, ok := call.Args[0].(*Identifier); ok && (call.Name == "push" || call.Name == "sort" ||
			call.Name == "sort_by" || call.Name == "reverse" || call.Name == "slice") {
			l.warn(es.Pos, "%[1]s(...) returns a new array and leaves %[2]s unchanged, so this line has no effect. "+
				"Keep the result: %[2]s = %[1]s(%[2]s, ...)", call.Name, target.Name)
			return
		}
	}
	l.warn(es.Pos, "%s(...) only returns a value, and the value is not used here, so this line has no effect. "+
		"Assign the result to a variable", call.Name)
}

// checkTrailingEndIf flags an IF that has a statement after THEN and still
// runs on to an ENDIF on a later line. That is a valid block, but when the
// first line was meant as a single-line IF the ENDIF silently pulls every
// line in between into it.
func (l *linter) checkTrailingEndIf(stmt Statement) {
	s, ok := stmt.(*IfStatement)
	if !ok || !s.inline || !s.closed || s.endLine == s.Line {
		return
	}
	l.warn(s.Pos, "this IF has a statement after THEN and is also closed by the ENDIF on line %d, so every line "+
		"up to there is part of it. For a single-line IF, remove that ENDIF; for a block, start the statements on the next line",
		s.endLine)
}

// checkWholeDivision flags a / b where both sides are known to be whole
// numbers: the result is truncated.
func (l *linter) checkWholeDivision(e *BinaryExpr, whole map[string]bool) {
	if !l.isWhole(e.Left, whole) || !l.isWhole(e.Right, whole) {
		return
	}
	left, leftLit := e.Left.(*IntLiteral)
	right, rightLit := e.Right.(*IntLiteral)
	if leftLit && rightLit && right.Value != 0 && left.Value%right.Value == 0 {
		return
	}
	l.warn(e.Pos, "both sides of this / are whole numbers, so the result is cut down to a whole number (7 / 2 is 3). "+
		"To keep the fraction make one side a decimal, as in float(a) / b or a / 2.0; "+
		"to say the whole-number result is intended, write int(a / b)")
}

// isWhole reports whether expr is certain to be a whole number.
func (l *linter) isWhole(expr Expression, whole map[string]bool) bool {
	switch e := expr.(type) {
	case *IntLiteral:
		return true
	case *Identifier:
		return whole[e.Name]
	case *UnaryExpr:
		return e.Operator == TOKEN_MINUS && l.isWhole(e.Operand, whole)
	case *BinaryExpr:
		switch e.Operator {
		case TOKEN_PLUS, TOKEN_MINUS, TOKEN_STAR, TOKEN_SLASH, TOKEN_MOD:
			return l.isWhole(e.Left, whole) && l.isWhole(e.Right, whole)
		}
	case *CallExpr:
		return wholeBuiltins[e.Name] && l.isBuiltin(e.Name)
	}
	return false
}

// wholeVariables works out which variables only ever hold whole numbers:
// those whose every assignment is a whole-number expression. Parameters, and
// anything assigned from a function or an element, are not assumed whole.
func (l *linter) wholeVariables(assigned [][]Statement, params []string) map[string]bool {
	type assignment struct {
		name  string
		value Expression // nil when the assignment keeps the variable whole
	}
	var assignments []assignment
	never := map[string]bool{}
	for _, param := range params {
		never[param] = true
	}
	for _, block := range assigned {
		walkStatements(block, func(stmt Statement) {
			switch s := stmt.(type) {
			case *LetStatement:
				assignments = append(assignments, assignment{s.Name, s.Value})
			case *AssignStatement:
				if s.Index != nil {
					never[s.Name] = true // a collection
				} else {
					assignments = append(assignments, assignment{s.Name, s.Value})
				}
			case *DimStatement:
				never[s.Name] = true
			case *ForStatement:
				assignments = append(assignments, assignment{s.Variable, nil})
			case *ForEachStatement:
				never[s.Variable] = true
			case *TryStatement:
				if s.ErrVar != "" {
					never[s.ErrVar] = true
				}
			case *FunctionStatement:
				for _, param := range s.Params {
					never[param] = true
				}
			}
		})
	}

	// Start by assuming every assigned variable is whole, then drop any with
	// an assignment that is not, until nothing changes.
	whole := map[string]bool{}
	for _, a := range assignments {
		whole[a.name] = !never[a.name]
	}
	for changed := true; changed; {
		changed = false
		for _, a := range assignments {
			if whole[a.name] && a.value != nil && !l.isWhole(a.value, whole) {
				whole[a.name] = false
				changed = true
			}
		}
	}
	return whole
}
