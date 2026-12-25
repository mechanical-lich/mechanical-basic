package basic

// Lint check for a variable that hides a function called without parentheses.
//
// A variable always wins over a function of the same name, so once a script
// that writes "rnd" for a random number also creates a variable called rnd,
// the bare name quietly stops being random. A variable that merely shares a
// function's name is not reported: reading it is what the author meant. The
// check needs evidence, a bare use of the name where no variable exists, and
// a later use that the variable takes over.

// lintUnit records how one unit of code, the top level or one function body,
// uses the names of functions that can be called bare.
type lintUnit struct {
	funcCalls map[string]bool  // every function called by name, for reach
	bareCalls map[string]bool  // names read where no variable is visible
	hides     []*lintHidingVar // variables that share a function's name
	hiding    map[string]*lintHidingVar
}

type lintHidingVar struct {
	name        string
	pos         Pos
	global      bool // created in the script's global scope
	calledAbove bool // the unit called the function bare before this
	readBelow   bool // the unit reads the variable
}

func newLintUnit() *lintUnit {
	return &lintUnit{
		funcCalls: map[string]bool{},
		bareCalls: map[string]bool{},
		hiding:    map[string]*lintHidingVar{},
	}
}

// callableBare reports whether name is a function that a bare name could
// sensibly call: a host function, which may take no arguments, or a script
// function that takes none. Every built-in needs arguments.
func (l *linter) callableBare(name string) bool {
	if _, ok := l.interp.externalFuncs[name]; ok {
		return true
	}
	fn, ok := l.userFuncs[name]
	return ok && len(fn.Params) == 0
}

// reads records the names used by expressions evaluated in scope.
func (l *linter) reads(scope *lintScope, exprs ...Expression) {
	for _, root := range exprs {
		walkExpr(root, func(expr Expression) {
			switch e := expr.(type) {
			case *CallExpr:
				l.unit.funcCalls[e.Name] = true
			case *Identifier:
				if !l.callableBare(e.Name) {
					return
				}
				if !scope.visible(e.Name) {
					l.unit.bareCalls[e.Name] = true
					l.unit.funcCalls[e.Name] = true
				} else if v := l.unit.hiding[e.Name]; v != nil {
					v.readBelow = true
				}
			}
		})
	}
}

// creates records a variable that has just come into existence in scope.
func (l *linter) creates(name string, pos Pos, scope *lintScope) {
	if !l.callableBare(name) || l.unit.hiding[name] != nil {
		return
	}
	v := &lintHidingVar{
		name:        name,
		pos:         pos,
		global:      l.unit == l.topUnit && scope.parent == nil,
		calledAbove: l.unit.bareCalls[name],
	}
	l.unit.hiding[name] = v
	l.unit.hides = append(l.unit.hides, v)
}

// checkHiddenFunctions reports the variables found by reads and creates.
func (l *linter) checkHiddenFunctions(funcUnits map[string]*lintUnit) {
	globals := map[string]*lintHidingVar{}
	for _, v := range l.topUnit.hides {
		if v.global {
			globals[v.name] = v
		}
	}

	// A function reads the script's global of that name, if there is one.
	for _, unit := range funcUnits {
		for name := range unit.bareCalls {
			if v := globals[name]; v != nil {
				v.readBelow = true
			}
		}
	}

	check := func(unit *lintUnit) {
		for _, v := range unit.hides {
			if !v.global && globals[v.name] != nil {
				continue // what looks like a call reads the global instead
			}
			if v.calledAbove && v.readBelow {
				l.warn(v.pos, "%[1]s is also a function, which this script calls above without parentheses. "+
					"From here on %[1]s means this variable and no longer calls the function. "+
					"Give the variable another name, or write %[1]s() where the function is meant", v.name)
				continue
			}
			if v.global {
				continue // functions that read this name read this variable
			}
			if reader := findBareCaller(unit, v.name, funcUnits); reader != "" {
				l.warn(v.pos, "%[1]s is also a function, which %[2]s calls without parentheses. A function sees the "+
					"variables of the code that calls it, so when %[2]s is called from here its %[1]s reads this "+
					"variable instead. Give the variable another name, or write %[1]s() in %[2]s", v.name, reader)
			}
		}
	}
	check(l.topUnit)
	for _, unit := range funcUnits {
		check(unit)
	}
}

// findBareCaller looks through the functions reachable from unit for one that
// calls name without parentheses, and returns the alphabetically first.
func findBareCaller(unit *lintUnit, name string, funcUnits map[string]*lintUnit) string {
	found := ""
	seen := map[*lintUnit]bool{unit: true}
	queue := []*lintUnit{unit}
	for len(queue) > 0 {
		next := queue[0]
		queue = queue[1:]
		for called := range next.funcCalls {
			callee := funcUnits[called]
			if callee == nil || seen[callee] {
				continue
			}
			seen[callee] = true
			queue = append(queue, callee)
			if callee.bareCalls[name] && (found == "" || called < found) {
				found = called
			}
		}
	}
	return found
}
