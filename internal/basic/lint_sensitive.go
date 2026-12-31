package basic

import (
	"fmt"
	"sort"
	"strings"
)

// Lint check that follows sensitive values, such as API keys, from the host
// functions that return them to the places where they could be read. It only
// runs when the host has declared such functions with SetSensitiveValues.
//
// The script is walked in the order it runs, keeping for every variable the
// sources its value may come from. Branches are walked separately and merged,
// and a loop is walked until nothing new turns up. A function is analysed once
// for all its callers: its parameters stand for "whatever the caller passes",
// and each call fills in its own arguments, so a helper used on a sensitive
// value does not make its other results sensitive. Because functions depend on
// each other, the whole script is walked again until the results settle; they
// only ever grow, so they do.

// SensitiveValues tells Lint which values must not become readable and where
// they may go. Function names are not case-sensitive.
type SensitiveValues struct {
	// Sources are the host functions whose result is sensitive.
	Sources []string

	// Allowed are the only host function arguments a sensitive value may be
	// passed to.
	Allowed []AllowedArgument

	// EntryFunctions are the script functions the host calls itself and whose
	// result it uses. Returning a sensitive value from one is reported. When
	// empty, every function that no other part of the script calls counts.
	EntryFunctions []string
}

// AllowedArgument is one argument of a host function.
type AllowedArgument struct {
	Func string
	Arg  int    // position, counted from 1
	Name string // what warnings call it, such as "body"; optional
}

// sensConfig is a SensitiveValues prepared for lookups.
type sensConfig struct {
	sources map[string]bool
	allowed map[string]map[int]bool
	entries map[string]bool
	advice  string // where the values may go, in words
}

// SetSensitiveValues declares the sensitive values Lint follows. It has no
// effect on running scripts. Without any Sources the check is off.
func (i *Interpreter) SetSensitiveValues(decl SensitiveValues) {
	i.sensitive = nil
	if len(decl.Sources) == 0 {
		return
	}
	cfg := &sensConfig{sources: map[string]bool{}, allowed: map[string]map[int]bool{}, entries: map[string]bool{}}
	for _, name := range decl.Sources {
		cfg.sources[strings.ToLower(name)] = true
	}
	for _, name := range decl.EntryFunctions {
		cfg.entries[strings.ToLower(name)] = true
	}
	var order []string
	argNames := map[string][]string{}
	for _, arg := range decl.Allowed {
		name := strings.ToLower(arg.Func)
		if cfg.allowed[name] == nil {
			cfg.allowed[name] = map[int]bool{}
			order = append(order, name)
		}
		if cfg.allowed[name][arg.Arg] {
			continue
		}
		cfg.allowed[name][arg.Arg] = true
		label := arg.Name
		if label == "" {
			label = fmt.Sprintf("argument %d", arg.Arg)
		}
		argNames[name] = append(argNames[name], label)
	}
	for idx, name := range order {
		order[idx] = fmt.Sprintf("%s (%s)", name, wordList(argNames[name], "or"))
	}
	cfg.advice = wordList(order, "or")
	i.sensitive = cfg
}

// MarkLibraryFunctions says that these registered functions belong to the
// language's own library and do nothing but compute a result. Registering a
// function of the same name again removes the mark.
func (i *Interpreter) MarkLibraryFunctions(names ...string) {
	if i.libraryFuncs == nil {
		i.libraryFuncs = make(map[string]bool)
	}
	for _, name := range names {
		i.libraryFuncs[toLowerASCII(name)] = true
	}
}

// contentFree are the built-ins whose result cannot carry the text of their
// arguments. Every other built-in passes sensitivity on.
var contentFree = map[string]bool{
	"len": true, "instr": true, "startswith": true, "endswith": true, "contains": true,
	"has": true, "remove": true, "isnull": true, "typeof": true,
}

// -----------------------------------------------------------------------------
// Values
// -----------------------------------------------------------------------------

// sensSet is a set that is never changed once built. Its members are
// sensOrigin or sensParam values and, for collections, the syntax nodes that
// create them.
type sensSet map[any]struct{}

func setOf(member any) sensSet { return sensSet{member: {}} }

func (s sensSet) contains(other sensSet) bool {
	if len(other) > len(s) {
		return false
	}
	for m := range other {
		if _, ok := s[m]; !ok {
			return false
		}
	}
	return true
}

func (s sensSet) overlaps(other sensSet) bool {
	for m := range other {
		if _, ok := s[m]; ok {
			return true
		}
	}
	return false
}

func (s sensSet) union(other sensSet) sensSet {
	if s.contains(other) {
		return s
	}
	if other.contains(s) {
		return other
	}
	out := make(sensSet, len(s)+len(other))
	for m := range s {
		out[m] = struct{}{}
	}
	for m := range other {
		out[m] = struct{}{}
	}
	return out
}

// sensOrigin is a call to a source function.
type sensOrigin struct {
	module *sensModule
	pos    Pos
	label  string // the call as written, such as secret("github")
}

// sensParam stands for whatever is passed as a function's parameter.
type sensParam struct {
	fn  *sensFunc
	idx int
}

// sensValue is what is known about a value. Arrays and maps are shared, not
// copied, when they are assigned or passed, so storing into one must reach the
// other variables that hold it. For that, a collection is identified by the
// syntax node that created it.
type sensValue struct {
	taint sensSet // the sources (or parameters) it may contain a value from
	same  sensSet // the collections it may be
	part  sensSet // the collections it may have been read out of
	holds sensSet // the collections it may contain
}

func (v sensValue) union(o sensValue) sensValue {
	return sensValue{v.taint.union(o.taint), v.same.union(o.same), v.part.union(o.part), v.holds.union(o.holds)}
}

func (v sensValue) contains(o sensValue) bool {
	return v.taint.contains(o.taint) && v.same.contains(o.same) && v.part.contains(o.part) && v.holds.contains(o.holds)
}

// element is the value read out of collection v by node.
func (v sensValue) element(node Node) sensValue {
	return sensValue{taint: v.taint, same: v.holds.union(setOf(node)), part: v.same.union(v.part), holds: v.holds}
}

// fill replaces the parameters of fn in v by the values passed for them.
func (v sensValue) fill(fn *sensFunc, args []sensValue) sensValue {
	var out sensValue
	each := func(set sensSet, target *sensSet, arg func(sensValue)) {
		kept := make(sensSet, len(set))
		var passed []sensValue
		for m := range set {
			if p, ok := m.(sensParam); !ok || p.fn != fn {
				kept[m] = struct{}{}
			} else if p.idx < len(args) {
				passed = append(passed, args[p.idx])
			}
		}
		*target = target.union(kept)
		for _, val := range passed {
			arg(val)
		}
	}
	each(v.taint, &out.taint, func(a sensValue) { out.taint = out.taint.union(a.taint) })
	each(v.same, &out.same, func(a sensValue) {
		out.same, out.part, out.holds = out.same.union(a.same), out.part.union(a.part), out.holds.union(a.holds)
	})
	each(v.part, &out.part, func(a sensValue) { out.part = out.part.union(a.same).union(a.part) })
	each(v.holds, &out.holds, func(a sensValue) { out.holds = out.holds.union(a.same).union(a.holds) })
	return out
}

// -----------------------------------------------------------------------------
// Variables at one point of the script
// -----------------------------------------------------------------------------

type sensVar struct {
	val   sensValue
	maybe bool // only some of the ways to get here create it
}

// sensState holds the visible variables, one map per runtime scope. Inside a
// function scopes[0] holds the globals the function has assigned so far; any
// other global has the value in sensLint.globals. A nil state means the code
// cannot be reached.
type sensState struct {
	scopes []*sensScope
}

// sensScope is shared between states until one of them changes it.
type sensScope struct {
	vars   map[string]sensVar
	shared bool
}

func newSensScope() *sensScope { return &sensScope{vars: map[string]sensVar{}} }

func (s *sensState) clone() *sensState {
	for _, scope := range s.scopes {
		scope.shared = true
	}
	return &sensState{scopes: append([]*sensScope(nil), s.scopes...)}
}

// set changes a variable in the scope at depth j.
func (s *sensState) set(j int, name string, v sensVar) {
	if s.scopes[j].shared {
		own := newSensScope()
		for other, w := range s.scopes[j].vars {
			own.vars[other] = w
		}
		s.scopes[j] = own
	}
	s.scopes[j].vars[name] = v
}

// outTo is the state after leaving the scopes beyond depth.
func (s *sensState) outTo(depth int) *sensState {
	return &sensState{scopes: s.scopes[:depth:depth]}
}

func (s *sensState) equal(o *sensState) bool {
	for idx, scope := range s.scopes {
		other := o.scopes[idx]
		if scope == other {
			continue
		}
		if len(scope.vars) != len(other.vars) {
			return false
		}
		for name, v := range scope.vars {
			w, ok := other.vars[name]
			if !ok || v.maybe != w.maybe || !v.val.contains(w.val) || !w.val.contains(v.val) {
				return false
			}
		}
	}
	return true
}

// -----------------------------------------------------------------------------
// The check
// -----------------------------------------------------------------------------

// sensModule is an imported script.
type sensModule struct {
	name     string
	pos      Pos // of the IMPORT in the script being checked that brings it in
	topLevel []Statement
}

// sensFunc is a script function and what the walk has learnt about it.
type sensFunc struct {
	stmt   *FunctionStatement
	module *sensModule // nil for the script being checked
	entry  bool

	args    []sensValue          // everything the script passes, by parameter
	result  sensValue            // may refer to its parameters, as may the next two
	stores  []sensSet            // what it stores into a collection passed to it
	globals map[string]sensValue // what it assigns to globals
}

// sensSink is an expression whose value becomes readable.
type sensSink struct {
	pos    Pos
	module *sensModule
	fn     *sensFunc
	what   string // completes "the value is ..."
	taint  sensSet
}

type sensLoop struct {
	depth             int
	breaks, continues *sensState
}

type sensTry struct {
	depth int
	state *sensState // merged from every point where the body may fail
}

type sensLint struct {
	*linter
	cfg     *sensConfig
	funcs   map[string]*sensFunc
	modules map[string]*sensModule
	globals map[string]sensValue // everything each global may ever hold
	sinks   map[Expression]*sensSink
	heads   map[Statement]*sensState // the merged state at the top of each loop
	changed bool                     // something above has grown during this walk

	// Where the walk is.
	st       *sensState
	fn       *sensFunc // nil at the top level
	module   *sensModule
	loops    []*sensLoop
	tries    []*sensTry
	imported map[string]bool
}

// checkSensitive warns about sensitive values that become readable.
func (l *linter) checkSensitive(cp *cachedProgram) {
	cfg := l.interp.sensitive
	if cfg == nil {
		return
	}
	c := &sensLint{
		linter: l, cfg: cfg,
		funcs:   map[string]*sensFunc{},
		modules: map[string]*sensModule{},
		globals: map[string]sensValue{},
		sinks:   map[Expression]*sensSink{},
		heads:   map[Statement]*sensState{},
	}
	c.addFunctions(cp, nil)
	c.loadImports(cp.topLevel, nil)
	if !c.usesSource(cp.topLevel) {
		return
	}
	c.markEntries(cp)

	var names []string
	for name := range c.funcs {
		names = append(names, name)
	}
	sort.Strings(names)
	for c.changed = true; c.changed; {
		c.changed = false
		c.imported = map[string]bool{}
		c.fn, c.module, c.loops, c.tries = nil, nil, nil, nil
		c.st = &sensState{scopes: []*sensScope{newSensScope()}}
		c.block(cp.topLevel)
		for _, name := range names {
			c.function(c.funcs[name])
		}
	}
	c.report()
}

func (c *sensLint) addFunctions(cp *cachedProgram, module *sensModule) {
	for name, stmt := range cp.userFuncs {
		if c.funcs[name] != nil {
			continue // the importing script's own functions have priority
		}
		c.funcs[name] = &sensFunc{
			stmt: stmt, module: module,
			args:    make([]sensValue, len(stmt.Params)),
			stores:  make([]sensSet, len(stmt.Params)),
			globals: map[string]sensValue{},
		}
	}
}

// loadImports reads the scripts a script imports, if the host can supply them.
func (c *sensLint) loadImports(topLevel []Statement, from *sensModule) {
	for _, stmt := range topLevel {
		s, ok := stmt.(*ImportStatement)
		if !ok || c.modules[s.Name] != nil || c.interp.importResolver == nil {
			continue
		}
		code, err := c.interp.importResolver(s.Name)
		if err != nil {
			continue
		}
		cp, err := c.interp.getOrParseProgram(code)
		if err != nil {
			continue
		}
		module := &sensModule{name: s.Name, pos: s.Pos, topLevel: cp.topLevel}
		if from != nil {
			module.pos = from.pos
		}
		c.modules[s.Name] = module
		c.addFunctions(cp, module)
		c.loadImports(cp.topLevel, module)
	}
}

// usesSource reports whether a source function is mentioned at all.
func (c *sensLint) usesSource(topLevel []Statement) bool {
	found := false
	look := func(block []Statement) {
		c.namesRead(block, func(name string, _ bool) { found = found || c.cfg.sources[name] })
	}
	look(topLevel)
	for _, module := range c.modules {
		look(module.topLevel)
	}
	for _, fn := range c.funcs {
		look(fn.stmt.Body)
	}
	return found
}

// namesRead calls visit with every name that is called or read in a block.
func (c *sensLint) namesRead(block []Statement, visit func(name string, call bool)) {
	walkStatements(block, func(stmt Statement) {
		for _, root := range statementExprs(stmt) {
			walkExpr(root, func(expr Expression) {
				switch e := expr.(type) {
				case *CallExpr:
					visit(e.Name, true)
				case *Identifier:
					visit(e.Name, false)
				}
			})
		}
	})
}

// markEntries finds the functions whose result goes to the host.
func (c *sensLint) markEntries(cp *cachedProgram) {
	if len(c.cfg.entries) > 0 {
		for name, fn := range c.funcs {
			fn.entry = c.cfg.entries[name]
		}
		return
	}
	called := map[string]bool{}
	look := func(block []Statement, self string) {
		c.namesRead(block, func(name string, call bool) {
			fn := c.funcs[name]
			if fn != nil && name != self && (call || len(fn.stmt.Params) == 0) {
				called[name] = true
			}
		})
	}
	look(cp.topLevel, "")
	for _, module := range c.modules {
		look(module.topLevel, "")
	}
	for name, fn := range c.funcs {
		look(fn.stmt.Body, name)
	}
	for name, fn := range c.funcs {
		fn.entry = fn.module == nil && !called[name]
	}
}

func (c *sensLint) function(fn *sensFunc) {
	c.fn, c.module, c.loops, c.tries = fn, fn.module, nil, nil
	locals := newSensScope()
	for idx, param := range fn.stmt.Params {
		self := setOf(sensParam{fn, idx})
		locals.vars[param] = sensVar{val: sensValue{taint: self, same: self}}
	}
	c.st = &sensState{scopes: []*sensScope{newSensScope(), locals}}
	c.block(fn.stmt.Body)
}

// resolve replaces the current function's parameters in v by everything the
// script passes for them, for a value that outlives the call.
func (c *sensLint) resolve(v sensValue) sensValue {
	if c.fn == nil {
		return v
	}
	return v.fill(c.fn, c.fn.args)
}

// grow adds v to *target and notes whether that changed anything.
func (c *sensLint) grow(target *sensValue, v sensValue) {
	if !target.contains(v) {
		*target = target.union(v)
		c.changed = true
	}
}

// -----------------------------------------------------------------------------
// Reading and assigning variables
// -----------------------------------------------------------------------------

// read returns the value of a variable. exists is false if no variable of that
// name can be visible, and certain is true if one always is.
func (c *sensLint) read(name string) (val sensValue, exists, certain bool) {
	for j := len(c.st.scopes) - 1; j >= 0; j-- {
		if v, ok := c.st.scopes[j].vars[name]; ok {
			val, exists = val.union(v.val), true
			if !v.maybe {
				return val, true, true
			}
		}
	}
	if c.fn != nil {
		if v, ok := c.globals[name]; ok {
			return val.union(v), true, true
		}
	}
	return val, exists, false
}

// global records a value a global may hold from now on.
func (c *sensLint) global(name string, v sensValue) {
	known, ok := c.globals[name]
	if !ok {
		c.changed = true
	}
	c.grow(&known, c.resolve(v))
	c.globals[name] = known
	if c.fn != nil {
		c.functionAssigns(name, v)
	}
}

func (c *sensLint) functionAssigns(name string, v sensValue) {
	known, ok := c.fn.globals[name]
	if !ok {
		c.changed = true
	}
	c.grow(&known, v)
	c.fn.globals[name] = known
}

// declare creates or replaces a variable in the innermost scope.
func (c *sensLint) declare(name string, v sensValue) {
	depth := len(c.st.scopes)
	c.st.set(depth-1, name, sensVar{val: v})
	if depth == 1 {
		c.global(name, v)
	}
}

// assign follows the runtime: it changes the innermost visible variable, or
// creates one. Where that one only may exist, the next one out may be meant.
func (c *sensLint) assign(name string, v sensValue) {
	found := false
	for j := len(c.st.scopes) - 1; j >= 0; j-- {
		old, ok := c.st.scopes[j].vars[name]
		if !ok {
			continue
		}
		val := v
		if found {
			val = old.val.union(v)
		}
		c.st.set(j, name, sensVar{val: val, maybe: old.maybe})
		if j == 0 {
			c.global(name, v)
		}
		if !old.maybe {
			return
		}
		found = true
	}
	if c.fn != nil {
		if old, ok := c.globals[name]; ok {
			val := v
			if found {
				val = old.union(v)
			}
			c.st.set(0, name, sensVar{val: val})
			c.global(name, v)
			return
		}
	}
	if !found {
		c.declare(name, v)
	}
}

// store adds v to the collections in targets, wherever they are held.
func (c *sensLint) store(targets sensSet, v sensValue) {
	added := sensValue{taint: v.taint, holds: v.same.union(v.holds)}
	if len(added.taint) == 0 && len(added.holds) == 0 {
		return
	}
	hit := func(held sensValue) bool { return held.same.overlaps(targets) || held.holds.overlaps(targets) }
	for j, scope := range c.st.scopes {
		for name, old := range scope.vars {
			if hit(old.val) {
				c.st.set(j, name, sensVar{val: old.val.union(added), maybe: old.maybe})
				if j == 0 {
					c.global(name, added)
				}
			}
		}
	}
	if c.fn == nil {
		return
	}
	for name, val := range c.globals {
		if hit(val) {
			c.global(name, added)
		}
	}
	for m := range targets {
		if p, ok := m.(sensParam); ok && p.fn == c.fn && !c.fn.stores[p.idx].contains(added.taint) {
			c.fn.stores[p.idx] = c.fn.stores[p.idx].union(added.taint)
			c.changed = true
		}
	}
}

// -----------------------------------------------------------------------------
// Statements
// -----------------------------------------------------------------------------

// merge combines the states of two ways to reach the same point.
func (c *sensLint) merge(a, b *sensState) *sensState {
	if a == nil {
		return b
	}
	if b == nil {
		return a
	}
	out := a.clone()
	for idx := range out.scopes {
		mine, other := a.scopes[idx], b.scopes[idx]
		if mine == other {
			continue
		}
		missing := func(v sensVar, name string) sensVar {
			if idx == 0 && c.fn != nil {
				return sensVar{val: v.val.union(c.globals[name])} // not assigned on that way
			}
			return sensVar{val: v.val, maybe: true}
		}
		both := newSensScope()
		for name, v := range mine.vars {
			if w, ok := other.vars[name]; ok {
				both.vars[name] = sensVar{val: v.val.union(w.val), maybe: v.maybe || w.maybe}
			} else {
				both.vars[name] = missing(v, name)
			}
		}
		for name, w := range other.vars {
			if _, ok := mine.vars[name]; !ok {
				both.vars[name] = missing(w, name)
			}
		}
		out.scopes[idx] = both
	}
	return out
}

// mayFail records the current state for the CATCH of the surrounding TRY.
func (c *sensLint) mayFail() {
	if len(c.tries) == 0 || c.st == nil {
		return
	}
	try := c.tries[len(c.tries)-1]
	here := c.st.outTo(try.depth)
	if try.state == nil {
		try.state = here.clone()
	} else {
		try.state = c.merge(try.state, here)
	}
}

func (c *sensLint) block(stmts []Statement) {
	for _, stmt := range stmts {
		if c.st == nil {
			return // after a RETURN, BREAK or CONTINUE
		}
		c.statement(stmt)
		c.mayFail()
	}
}

func (c *sensLint) statement(stmt Statement) {
	switch s := stmt.(type) {
	case *LetStatement:
		c.declare(s.Name, c.eval(s.Value))
	case *DimStatement:
		c.eval(s.Size)
		c.declare(s.Name, sensValue{same: setOf(s)})
	case *AssignStatement:
		c.assignment(s)
	case *PrintStatement:
		c.sink(s.Value, c.eval(s.Value), "printed")
		for _, item := range s.Rest {
			c.sink(item, c.eval(item), "printed")
		}
	case *ExpressionStatement:
		c.eval(s.Expr)
	case *ReturnStatement:
		v := c.eval(s.Value)
		if c.fn == nil {
			return // nobody receives it, and Load carries on after it
		}
		c.grow(&c.fn.result, v)
		if c.fn.entry {
			c.sink(s.Value, v, "returned by "+c.fn.stmt.Name)
		}
		c.st = nil
	case *IfStatement:
		c.eval(s.Condition)
		var end *sensState
		branch := func(body []Statement) {
			before := c.st.clone()
			c.block(body)
			end = c.merge(end, c.st)
			c.st = before
		}
		branch(s.ThenBlock)
		for _, clause := range s.ElseIfClauses {
			c.eval(clause.Condition)
			branch(clause.Block)
		}
		branch(s.ElseBlock)
		c.st = end
	case *ForStatement:
		v := c.eval(s.Start).union(c.eval(s.End)).union(c.eval(s.Step))
		c.st.scopes = append(c.st.scopes, newSensScope())
		c.loop(s, s.Body, true, func() { c.declare(s.Variable, sensValue{taint: v.taint}) }, nil)
	case *ForEachStatement:
		v := c.eval(s.Collection)
		c.st.scopes = append(c.st.scopes, newSensScope())
		c.loop(s, s.Body, true, func() { c.declare(s.Variable, v.element(s)) }, nil)
	case *WhileStatement:
		c.loop(s, s.Body, true, func() { c.eval(s.Condition) }, nil)
	case *DoLoopStatement:
		c.loop(s, s.Body, s.PreCondition != nil, func() { c.eval(s.PreCondition) }, s.PostCondition)
	case *BreakStatement:
		if n := len(c.loops); n > 0 {
			loop := c.loops[n-1]
			loop.breaks = c.merge(loop.breaks, c.st.outTo(loop.depth))
			c.st = nil
		}
	case *ContinueStatement:
		if n := len(c.loops); n > 0 {
			loop := c.loops[n-1]
			loop.continues = c.merge(loop.continues, c.st.outTo(loop.depth))
			c.st = nil
		}
	case *TryStatement:
		try := &sensTry{depth: len(c.st.scopes)}
		c.tries = append(c.tries, try)
		c.mayFail()
		c.block(s.Body)
		c.tries = c.tries[:len(c.tries)-1]
		end := c.st
		c.st = try.state
		c.mayFail() // for a TRY around this one
		if s.ErrVar != "" {
			c.declare(s.ErrVar, sensValue{})
		}
		c.block(s.CatchBody)
		c.st = c.merge(end, c.st)
	case *ImportStatement:
		module := c.modules[s.Name]
		if module == nil || c.imported[s.Name] {
			return
		}
		c.imported[s.Name] = true
		outer := c.module
		c.module = module
		c.block(module.topLevel)
		c.module = outer
	}
}

// loop walks a loop body until the state at its top settles. A FOR loop's own
// scope is already open and is closed here. top runs before each round, and
// mayStop says whether the loop can end there; bottom is the test of a
// DO ... LOOP WHILE, or nil.
//
// The state at the top is kept for the next time the walk comes past, so that
// deeply nested loops do not multiply the work.
func (c *sensLint) loop(stmt Statement, body []Statement, mayStop bool, top func(), bottom Expression) {
	depth := len(c.st.scopes)
	head := c.merge(c.st, c.heads[stmt])
	var end *sensState
	for {
		loop := &sensLoop{depth: depth}
		c.loops = append(c.loops, loop)
		c.st, end = head.clone(), nil
		top()
		if mayStop {
			end = c.st.clone()
		}
		c.block(body)
		c.st = c.merge(c.st, loop.continues)
		if bottom != nil && c.st != nil {
			c.eval(bottom)
			end = c.merge(end, c.st)
		}
		end = c.merge(end, loop.breaks)
		c.loops = c.loops[:len(c.loops)-1]

		next := c.merge(head, c.st)
		if next.equal(head) {
			break
		}
		head = next
	}
	c.heads[stmt] = head
	c.st = end
	switch stmt.(type) {
	case *ForStatement, *ForEachStatement:
		c.st = end.outTo(depth - 1)
	}
}

func (c *sensLint) assignment(s *AssignStatement) {
	if s.Index == nil {
		var old sensValue
		if s.Operator != TOKEN_EQ {
			old, _, _ = c.read(s.Name)
		}
		v := c.eval(s.Value)
		if s.Operator != TOKEN_EQ {
			v = sensValue{taint: old.taint.union(v.taint)}
		}
		c.assign(s.Name, v)
		return
	}

	key := c.eval(s.Index)
	for _, index := range s.Path {
		key = c.eval(index)
	}
	v := c.eval(s.Value)
	v.taint = v.taint.union(key.taint) // the key becomes part of the map
	target, _, _ := c.read(s.Name)
	targets := target.same.union(target.part)
	if len(s.Path) > 0 {
		// a[i]["k"] = v changes a collection inside a. Only those written out
		// in the script are certain to be collections; the rest may be text.
		for m := range target.holds {
			switch m.(type) {
			case *ArrayLiteral, *MapLiteral, *DimStatement:
				targets = targets.union(setOf(m))
			}
		}
	}
	c.store(targets, v)
}

// -----------------------------------------------------------------------------
// Expressions
// -----------------------------------------------------------------------------

func (c *sensLint) eval(expr Expression) sensValue {
	switch e := expr.(type) {
	case *Identifier:
		v, _, certain := c.read(e.Name)
		if !certain {
			v = v.union(c.bareCall(e))
		}
		return v
	case *IndexExpr:
		c.eval(e.Index)
		v, _, _ := c.read(e.Name)
		return v.element(e)
	case *SubscriptExpr:
		v := c.eval(e.Target)
		c.eval(e.Index)
		return v.element(e)
	case *UnaryExpr:
		v := c.eval(e.Operand)
		if e.Operator == TOKEN_NOT {
			return sensValue{}
		}
		return sensValue{taint: v.taint}
	case *BinaryExpr:
		left, right := c.eval(e.Left), c.eval(e.Right)
		switch e.Operator {
		case TOKEN_EQ, TOKEN_NEQ, TOKEN_LT, TOKEN_GT, TOKEN_LTE, TOKEN_GTE, TOKEN_AND, TOKEN_OR:
			return sensValue{}
		}
		return sensValue{taint: left.taint.union(right.taint)}
	case *ArrayLiteral:
		return c.collection(e, e.Elements)
	case *MapLiteral:
		v := c.collection(e, e.Values)
		for _, key := range e.Keys {
			v.taint = v.taint.union(c.eval(key).taint)
		}
		return v
	case *CallExpr:
		return c.call(e)
	}
	return sensValue{}
}

func (c *sensLint) collection(node Node, elements []Expression) sensValue {
	out := sensValue{same: setOf(node)}
	for _, elem := range elements {
		v := c.eval(elem)
		out.taint = out.taint.union(v.taint)
		out.holds = out.holds.union(v.same).union(v.holds)
	}
	return out
}

// isSource reports whether calling name reaches a declared source function,
// which the host may not have registered yet, rather than a script function.
func (c *sensLint) isSource(name string) bool {
	return c.cfg.sources[name] && c.isHost(name)
}

// isHost reports whether calling name reaches a function of the host.
func (c *sensLint) isHost(name string) bool {
	if _, ok := c.interp.externalFuncs[name]; ok {
		return !c.interp.libraryFuncs[name] || c.cfg.sources[name] || c.cfg.allowed[name] != nil
	}
	return c.funcs[name] == nil && (c.cfg.sources[name] || c.cfg.allowed[name] != nil)
}

func (c *sensLint) origin(e Expression, name string) sensValue {
	line, column := e.Position()
	label := name + "()"
	if call, ok := e.(*CallExpr); ok && len(call.Args) > 0 {
		label = exprText(call, precNone)
		if len(label) > maxQuoted {
			label = name + "(...)"
		}
	}
	return sensValue{taint: setOf(sensOrigin{c.module, Pos{line, column}, label}), same: setOf(e)}
}

// bareCall is a name that is not, or not certainly, a variable.
func (c *sensLint) bareCall(e *Identifier) sensValue {
	if c.isSource(e.Name) {
		return c.origin(e, e.Name)
	}
	if _, ok := c.interp.externalFuncs[e.Name]; ok {
		return sensValue{}
	}
	if fn := c.funcs[e.Name]; fn != nil && len(fn.stmt.Params) == 0 {
		return c.callFunction(fn, nil)
	}
	return sensValue{}
}

func (c *sensLint) call(e *CallExpr) sensValue {
	args := make([]sensValue, len(e.Args))
	var all sensValue
	for idx, arg := range e.Args {
		args[idx] = c.eval(arg)
		all.taint = all.taint.union(args[idx].taint)
	}

	// The same order as evaluateCallExpr.
	if c.isHost(e.Name) {
		for idx, arg := range e.Args {
			if !c.cfg.allowed[e.Name][idx+1] {
				c.sink(arg, args[idx], fmt.Sprintf("passed to %s as argument %d", e.Name, idx+1))
			}
		}
		if c.isSource(e.Name) {
			return c.origin(e, e.Name)
		}
		return sensValue{same: setOf(e)}
	}
	if _, ok := c.interp.externalFuncs[e.Name]; ok {
		return all // the math library
	}
	if fn := c.funcs[e.Name]; fn != nil {
		return c.callFunction(fn, args)
	}
	if _, ok := c.interp.builtinFuncs[e.Name]; ok {
		return c.callBuiltin(e, args, all)
	}
	if v, exists, _ := c.read(e.Name); exists && len(args) == 1 {
		return v.element(e) // a(i) reads an element
	}
	for idx, arg := range e.Args {
		c.sink(arg, args[idx], fmt.Sprintf("passed to %s, a function this check cannot find and look into", e.Name))
	}
	return sensValue{same: setOf(e)}
}

func (c *sensLint) callBuiltin(e *CallExpr, args []sensValue, all sensValue) sensValue {
	switch {
	case contentFree[e.Name]:
		return sensValue{}
	case e.Name == "error":
		for idx, arg := range e.Args {
			c.sink(arg, args[idx], "used as an error message")
		}
		return sensValue{}
	case e.Name == "get" && len(args) >= 2:
		v := args[0].element(e)
		if len(args) > 2 {
			v = v.union(args[2])
		}
		return v
	}
	all.same = setOf(e)
	switch e.Name {
	case "push", "values", "slice", "reverse", "sort", "sort_by":
		// A new array with the same elements in it.
		for idx, arg := range args {
			all.holds = all.holds.union(arg.holds)
			if idx > 0 {
				all.holds = all.holds.union(arg.same)
			}
		}
	}
	return all
}

func (c *sensLint) callFunction(fn *sensFunc, args []sensValue) sensValue {
	for idx := range fn.args {
		if idx < len(args) {
			c.grow(&fn.args[idx], c.resolve(args[idx]))
		}
	}
	for idx, stored := range fn.stores {
		if idx < len(args) {
			added := sensValue{taint: stored}.fill(fn, args)
			c.store(args[idx].same.union(args[idx].part), added)
		}
	}
	for name, v := range fn.globals {
		v = v.fill(fn, args)
		if old, ok := c.st.scopes[0].vars[name]; ok {
			c.st.set(0, name, sensVar{val: old.val.union(v), maybe: old.maybe})
		}
		if c.fn != nil {
			c.functionAssigns(name, v)
		}
	}
	c.mayFail() // the function may have failed after doing all that
	return fn.result.fill(fn, args)
}

// -----------------------------------------------------------------------------
// Reporting
// -----------------------------------------------------------------------------

func (c *sensLint) sink(expr Expression, v sensValue, what string) {
	if len(v.taint) == 0 {
		return
	}
	s := c.sinks[expr]
	if s == nil {
		line, column := expr.Position()
		s = &sensSink{pos: Pos{line, column}, module: c.module, fn: c.fn, what: what}
		c.sinks[expr] = s
	}
	s.taint = s.taint.union(v.taint)
}

func (c *sensLint) report() {
	for _, s := range c.sinks {
		v := sensValue{taint: s.taint}
		if s.fn != nil {
			v = v.fill(s.fn, s.fn.args)
		}
		if len(v.taint) == 0 {
			continue // no caller passes anything sensitive
		}

		var origins []sensOrigin
		for m := range v.taint {
			origins = append(origins, m.(sensOrigin))
		}
		sort.Slice(origins, func(a, b int) bool {
			x, y := origins[a], origins[b]
			if x.module.label() != y.module.label() {
				return x.module.label() < y.module.label()
			}
			if x.pos.Line != y.pos.Line {
				return x.pos.Line < y.pos.Line
			}
			return x.pos.Column < y.pos.Column
		})
		var from []string
		for _, o := range origins {
			text := fmt.Sprintf("%s on line %d%s", o.label, o.pos.Line, o.module.label())
			if len(from) == 0 || from[len(from)-1] != text {
				from = append(from, text)
			}
		}

		value, is, they := "value", "is", "it"
		if len(from) > 1 {
			value, is, they = "values", "are", "they"
		}
		pos, where := s.pos, ""
		if s.module != nil {
			pos = s.module.pos
			where = fmt.Sprintf(" on line %d%s", s.pos.Line, s.module.label())
		}
		advice := fmt.Sprintf("%s should only be passed to %s", they, c.cfg.advice)
		if c.cfg.advice == "" {
			advice = fmt.Sprintf("%s should not leave the script", they)
		}
		c.warn(pos, "the %s from %s %s %s%s; %s", value, wordList(from, "and"), is, s.what, where, advice)
	}
}

// label names the module after a line number; the script being checked needs
// no name.
func (m *sensModule) label() string {
	if m == nil {
		return ""
	}
	return fmt.Sprintf(" of the imported %q", m.name)
}

// wordList joins words as in "a, b or c".
func wordList(words []string, last string) string {
	if n := len(words); n > 1 {
		return strings.Join(words[:n-1], ", ") + " " + last + " " + words[n-1]
	}
	return strings.Join(words, "")
}
