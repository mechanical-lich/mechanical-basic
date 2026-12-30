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

// checkStatements runs the checks that look at one statement at a time.
func (l *linter) checkStatements(body []Statement) {
	walkStatements(body, func(stmt Statement) {
		l.checkDiscardedResult(stmt)
		l.checkTrailingEndIf(stmt)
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
