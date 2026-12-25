package basic

import (
	"fmt"
	"sort"
)

// Warning describes code that is valid but probably not what its author meant.
type Warning struct {
	Line    int
	Column  int
	Message string
}

func (w Warning) String() string {
	return fmt.Sprintf("line %d, column %d: %s", w.Line, w.Column, w.Message)
}

// Lint parses code and reports likely mistakes without running it. A syntax
// error is returned as the error; warnings are only produced for code that
// parses.
//
// The first check, here, is a LET (or DIM) inside a FOR loop that re-declares
// a variable from the surrounding code. A FOR body has its own scope, so that
// LET creates a second variable which vanishes when the loop ends, and the
// outer variable keeps its old value. Nothing fails at runtime, which makes
// the mistake hard to find. The other checks are in lint_checks.go and
// lint_bare.go.
func (i *Interpreter) Lint(code string) ([]Warning, error) {
	cp, err := i.getOrParseProgram(code)
	if err != nil {
		return nil, err
	}

	l := &linter{interp: i, userFuncs: cp.userFuncs, topUnit: newLintUnit()}
	l.unit = l.topUnit
	funcUnits := map[string]*lintUnit{}
	// Top-level code and each function start with a scope of their own.
	// Functions do not see each other's locals, and shadowing a global from
	// inside a function is a documented, deliberate feature, so globals are
	// not carried into function bodies.
	l.block(cp.topLevel, &lintScope{names: map[string]int{}})
	everything := [][]Statement{cp.topLevel}
	for _, stmt := range cp.program.Statements {
		if fn, ok := stmt.(*FunctionStatement); ok {
			scope := &lintScope{names: map[string]int{}}
			for _, param := range fn.Params {
				scope.names[param] = fn.Line
			}
			l.unit = newLintUnit()
			funcUnits[fn.Name] = l.unit
			for _, param := range fn.Params {
				l.creates(param, fn.Pos, scope)
			}
			l.block(fn.Body, scope)
			everything = append(everything, fn.Body)
		}
	}
	l.checkHiddenFunctions(funcUnits)

	// A function can assign a global, so the top level is checked against
	// every assignment in the script; a function only against its own.
	l.checkUnit(cp.topLevel, everything, nil)
	for _, stmt := range cp.program.Statements {
		if fn, ok := stmt.(*FunctionStatement); ok {
			l.checkUnit(fn.Body, [][]Statement{fn.Body}, fn.Params)
		}
	}

	sort.SliceStable(l.warnings, func(a, b int) bool {
		if l.warnings[a].Line != l.warnings[b].Line {
			return l.warnings[a].Line < l.warnings[b].Line
		}
		return l.warnings[a].Column < l.warnings[b].Column
	})
	return l.warnings, nil
}

// lintScope mirrors a runtime scope: the names declared in it and the line
// each was first declared on.
type lintScope struct {
	names  map[string]int
	parent *lintScope
	isLoop bool // a FOR or FOR EACH body
}

// outer finds name in an enclosing scope and returns the line it was declared on.
func (s *lintScope) outer(name string) (line int, found bool) {
	for p := s.parent; p != nil; p = p.parent {
		if line, ok := p.names[name]; ok {
			return line, true
		}
	}
	return 0, false
}

func (s *lintScope) visible(name string) bool {
	for p := s; p != nil; p = p.parent {
		if _, ok := p.names[name]; ok {
			return true
		}
	}
	return false
}

type linter struct {
	warnings  []Warning
	interp    *Interpreter
	userFuncs map[string]*FunctionStatement

	// For the check in lint_bare.go.
	unit    *lintUnit // the unit being walked
	topUnit *lintUnit // the script's top level
}

func (l *linter) block(stmts []Statement, scope *lintScope) {
	for _, stmt := range stmts {
		l.statement(stmt, scope)
	}
}

// declare records a LET or DIM, warning if it shadows from inside a loop.
func (l *linter) declare(keyword, name string, pos Pos, scope *lintScope) {
	if _, already := scope.names[name]; !already && scope.isLoop {
		if line, shadows := scope.outer(name); shadows {
			l.warnings = append(l.warnings, Warning{
				Line:   pos.Line,
				Column: pos.Column,
				Message: fmt.Sprintf(
					"%s %s inside a FOR loop creates a separate variable that only exists inside the loop; "+
						"the %s declared on line %d is left unchanged. To change that one, assign without %s",
					keyword, name, name, line, keyword),
			})
		}
	}
	if _, already := scope.names[name]; !already {
		scope.names[name] = pos.Line
		l.creates(name, pos, scope)
	}
}

func (l *linter) statement(stmt Statement, scope *lintScope) {
	// Expressions are read before the statement creates any variable. The one
	// exception is the test at the bottom of a DO loop, handled below.
	if loop, ok := stmt.(*DoLoopStatement); ok {
		l.reads(scope, loop.PreCondition)
	} else {
		l.reads(scope, statementExprs(stmt)...)
	}

	switch s := stmt.(type) {
	case *LetStatement:
		l.declare("LET", s.Name, s.Pos, scope)
	case *DimStatement:
		l.declare("DIM", s.Name, s.Pos, scope)
	case *AssignStatement:
		// Plain assignment to an unknown name creates it in the current scope.
		if s.Index == nil && !scope.visible(s.Name) {
			scope.names[s.Name] = s.Line
			l.creates(s.Name, s.Pos, scope)
		}
	case *IfStatement:
		// IF, WHILE, DO and TRY bodies share the surrounding scope.
		l.block(s.ThenBlock, scope)
		for _, clause := range s.ElseIfClauses {
			l.block(clause.Block, scope)
		}
		l.block(s.ElseBlock, scope)
	case *WhileStatement:
		l.block(s.Body, scope)
	case *DoLoopStatement:
		l.block(s.Body, scope)
		l.reads(scope, s.PostCondition)
	case *TryStatement:
		l.block(s.Body, scope)
		if s.ErrVar != "" {
			if _, already := scope.names[s.ErrVar]; !already {
				scope.names[s.ErrVar] = s.Line
				l.creates(s.ErrVar, s.Pos, scope)
			}
		}
		l.block(s.CatchBody, scope)
	case *ForStatement:
		inner := &lintScope{names: map[string]int{s.Variable: s.Line}, parent: scope, isLoop: true}
		l.creates(s.Variable, s.Pos, inner)
		l.block(s.Body, inner)
	case *ForEachStatement:
		inner := &lintScope{names: map[string]int{s.Variable: s.Line}, parent: scope, isLoop: true}
		l.creates(s.Variable, s.Pos, inner)
		l.block(s.Body, inner)
	}
}
