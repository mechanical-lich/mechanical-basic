package basic

import "fmt"

// Single-line IF: "IF cond THEN statement" with no ENDIF.
//
// The original grammar already lets a statement follow THEN on the same line,
// as the first statement of an ordinary block:
//
//	if x > 0 then y = 1
//	    z = 2
//	endif
//
// so a statement after THEN cannot by itself mean "single line". The rule that
// keeps every existing script parsing exactly as before is this:
//
//	An ENDIF (or an ELSE / ELSEIF on a later line) belongs to the nearest IF
//	that is still open, exactly as it always has. An IF with a statement after
//	THEN that never gets one is a single-line IF: it holds only the statements
//	on its own line.
//
// The parser therefore reads such an IF as a single line first and keeps going.
// If an ENDIF, ELSE or ELSEIF turns up later in the same block, the nearest
// such IF is promoted to a block and takes in every statement parsed since.
// That reproduces what the original parser built for any script it accepted,
// because there every IF has an ENDIF and the nearest open IF is the one the
// original parser was still inside.
//
// One case goes beyond the original grammar. A block IF (THEN at the end of
// its line) must have an ENDIF, but a single-line IF inside it may already
// have claimed it:
//
//	if a then
//	    if b then x = 1
//	    y = 2
//	endif
//
// The original parser rejected this ("expected ENDIF" at the end of the
// script). Only at that point, where the script used to be an error, is the
// ENDIF handed back: the inner IF returns to a single line, and the block IF
// closes where the inner one did.

// -----------------------------------------------------------------------------
// Block depth bookkeeping
// -----------------------------------------------------------------------------

func stmtHeight(stmt Statement) int {
	switch s := stmt.(type) {
	case *IfStatement:
		return s.height
	case *ForStatement:
		return s.height
	case *FunctionStatement:
		return s.height
	case *WhileStatement:
		return s.height
	case *DoLoopStatement:
		return s.height
	case *ForEachStatement:
		return s.height
	case *TryStatement:
		return s.height
	}
	return 0
}

// blockHeight is the nesting depth of a statement that owns the given blocks.
func blockHeight(blocks ...[]Statement) int {
	deepest := 0
	for _, block := range blocks {
		for _, stmt := range block {
			if h := stmtHeight(stmt); h > deepest {
				deepest = h
			}
		}
	}
	return deepest + 1
}

func (s *IfStatement) updateHeight() {
	s.height = blockHeight(s.ThenBlock, s.ElseBlock)
	for _, clause := range s.ElseIfClauses {
		if h := blockHeight(clause.Block); h > s.height {
			s.height = h
		}
	}
}

// -----------------------------------------------------------------------------
// Branch access: THEN is branch 0, then each ELSEIF, then ELSE
// -----------------------------------------------------------------------------

func (s *IfStatement) branchCount() int {
	n := 1 + len(s.ElseIfClauses)
	if s.hasElse {
		n++
	}
	return n
}

func (s *IfStatement) branch(k int) *[]Statement {
	switch {
	case k == 0:
		return &s.ThenBlock
	case k <= len(s.ElseIfClauses):
		return &s.ElseIfClauses[k-1].Block
	}
	return &s.ElseBlock
}

func (s *IfStatement) lastBranch() *[]Statement {
	return s.branch(s.branchCount() - 1)
}

func (s *IfStatement) branchLine(k int) int {
	switch {
	case k == 0:
		return s.Line
	case k <= len(s.ElseIfClauses):
		return s.ElseIfClauses[k-1].Line
	}
	return s.elseLine
}

// lineBranches counts the leading branches written on the IF's own line.
func (s *IfStatement) lineBranches() int {
	n := 1
	for n < s.branchCount() && s.branchLine(n) == s.Line {
		n++
	}
	return n
}

// trailingIf returns the IF that ends the last branch, if there is one.
func (s *IfStatement) trailingIf() *IfStatement {
	block := *s.lastBranch()
	if len(block) == 0 {
		return nil
	}
	inner, _ := block[len(block)-1].(*IfStatement)
	return inner
}

// ifTail is a run of ELSEIF / ELSE branches being moved from one IF to another.
type ifTail struct {
	elseIfs   []ElseIfClause
	hasElse   bool
	elseBlock []Statement
	elseLine  int
}

// cutBranches removes every branch after the first keep and returns them.
func (s *IfStatement) cutBranches(keep int) ifTail {
	var tail ifTail
	if keep >= s.branchCount() {
		return tail
	}
	if s.hasElse {
		tail.hasElse, tail.elseBlock, tail.elseLine = true, s.ElseBlock, s.elseLine
		s.hasElse, s.ElseBlock, s.elseLine = false, nil, 0
	}
	if keep-1 < len(s.ElseIfClauses) {
		tail.elseIfs = append([]ElseIfClause(nil), s.ElseIfClauses[keep-1:]...)
		s.ElseIfClauses = s.ElseIfClauses[: keep-1 : keep-1]
	}
	return tail
}

func (s *IfStatement) adopt(tail ifTail) {
	s.ElseIfClauses = append(s.ElseIfClauses, tail.elseIfs...)
	if tail.hasElse {
		s.hasElse, s.ElseBlock, s.elseLine = true, tail.elseBlock, tail.elseLine
	}
}

// -----------------------------------------------------------------------------
// Parsing
// -----------------------------------------------------------------------------

// parseInlineIf parses an IF whose THEN is followed by a statement, starting
// at that statement. It reads only the IF's own line: the statements there,
// any ELSEIF / ELSE on the line, and an ENDIF if the line has one. Without an
// ENDIF the statement is left open, to be promoted later or to stay a
// single-line IF.
func (p *Parser) parseInlineIf(stmt *IfStatement) (*IfStatement, error) {
	stmt.inline = true
	line := stmt.Line

	var err error
	if stmt.ThenBlock, err = p.parseLine(line); err != nil {
		return nil, err
	}

	for p.current.Type == TOKEN_ELSEIF && p.current.Line == line && len(p.spill) == 0 {
		clause := ElseIfClause{Pos: Pos{Line: p.current.Line, Column: p.current.Column}}
		p.advance() // consume ELSEIF

		if clause.Condition, err = p.parseExpression(); err != nil {
			return nil, err
		}
		if err := p.consumeThen("ELSEIF"); err != nil {
			return nil, err
		}
		if clause.Block, err = p.parseLine(line); err != nil {
			return nil, err
		}
		stmt.ElseIfClauses = append(stmt.ElseIfClauses, clause)
	}

	if p.current.Type == TOKEN_ELSE && p.current.Line == line && len(p.spill) == 0 {
		stmt.hasElse, stmt.elseLine = true, line
		p.advance() // consume ELSE
		if stmt.ElseBlock, err = p.parseLine(line); err != nil {
			return nil, err
		}
	}

	if p.atEndIf() && p.current.Line == line && len(p.spill) == 0 {
		p.closeIf(stmt)
	}
	stmt.updateHeight()
	return stmt, nil
}

// parseLine parses the statements of one IF branch that sit on the given line.
func (p *Parser) parseLine(line int) ([]Statement, error) {
	p.depth++
	p.blockDepth++
	defer func() { p.depth--; p.blockDepth-- }()
	if p.depth > maxParseDepth {
		return nil, p.error("blocks are nested too deeply")
	}

	var statements []Statement
	for !isLineEnd(p.current) && p.current.Line == line && !p.atIfBranchEnd() && len(p.spill) == 0 {
		stmt, err := p.parseStatement()
		if err != nil {
			return nil, err
		}
		if stmt != nil {
			statements = append(statements, stmt)
		}
	}
	return statements, nil
}

// parseIfTail parses what follows an IF's THEN block: ELSEIF and ELSE
// branches, then ENDIF.
func (p *Parser) parseIfTail(stmt *IfStatement) (*IfStatement, error) {
	for p.current.Type == TOKEN_ELSEIF {
		elseIfPos := Pos{Line: p.current.Line, Column: p.current.Column}
		p.advance() // consume ELSEIF

		elseIfCond, err := p.parseExpression()
		if err != nil {
			return nil, err
		}

		if err := p.consumeThen("ELSEIF"); err != nil {
			return nil, err
		}

		stmt.ElseIfClauses = append(stmt.ElseIfClauses, ElseIfClause{Pos: elseIfPos, Condition: elseIfCond})
		block, err := p.parseIfBlock(p.atIfBranchEnd, stmt)
		if err != nil {
			return nil, err
		}
		stmt.ElseIfClauses[len(stmt.ElseIfClauses)-1].Block = block
	}

	if p.current.Type == TOKEN_ELSE {
		stmt.hasElse, stmt.elseLine = true, p.current.Line
		p.advance() // consume ELSE
		p.consumeNewline()

		var err error
		stmt.ElseBlock, err = p.parseIfBlock(p.atEndIf, stmt)
		if err != nil {
			return nil, err
		}
	}

	if p.atEndIf() {
		p.closeIf(stmt)
		return stmt, nil
	}

	// No ENDIF. A single-line IF inside the last branch may be holding it.
	if spill, ok := p.reclaimEndIf(stmt); ok {
		p.spill = spill
		return stmt, nil
	}
	if !p.isAtEnd() {
		// Stopped early at an enclosing block's terminator; report it the
		// way parsing the block to its end would have.
		if _, err := p.parseStatement(); err != nil {
			return nil, err
		}
	}
	return nil, p.error("expected ENDIF")
}

func (p *Parser) closeIf(stmt *IfStatement) {
	stmt.closed, stmt.endLine = true, p.current.Line
	p.consumeEnd()
	p.consumeNewlineOrEOF()
	stmt.updateHeight()
}

// promote is called when an ENDIF, ELSE or ELSEIF starts a statement. If the
// block being parsed holds an open single-line IF, the terminator is that
// IF's: it becomes a block IF and takes in the statements parsed after it.
func (p *Parser) promote(statements *[]Statement) (bool, error) {
	list := *statements
	at := -1
	var chain []*IfStatement
	for idx := len(list) - 1; idx >= 0; idx-- {
		if s, ok := list[idx].(*IfStatement); ok && s.inline && !s.closed {
			at, chain = idx, []*IfStatement{s}
			break
		}
	}
	if at < 0 {
		return false, nil
	}
	// "if a then if b then x = 1": the innermost IF is the one still open.
	target := chain[0]
	for {
		inner := target.trailingIf()
		if inner == nil || !inner.inline || inner.closed {
			break
		}
		target = inner
		chain = append(chain, inner)
	}
	if !p.atEndIf() && target.hasElse {
		return false, nil // a second ELSE: not this IF's, and an error as before
	}

	absorbed := list[at+1:]
	for _, s := range absorbed {
		if imp, ok := s.(*ImportStatement); ok {
			return false, fmt.Errorf("line %d, column %d: IMPORT is only allowed at the top level of a script", imp.Line, imp.Column)
		}
	}
	block := target.lastBranch()
	*block = append(*block, absorbed...)
	*statements = list[:at+1]

	if p.atEndIf() {
		p.closeIf(target)
	} else if _, err := p.parseIfTail(target); err != nil {
		return false, err
	}

	for idx := len(chain) - 1; idx >= 0; idx-- {
		chain[idx].updateHeight()
	}
	if p.depth+chain[0].height > maxParseDepth {
		return false, p.error("blocks are nested too deeply")
	}
	*statements = append(*statements, p.takeSpill()...)
	return true, nil
}

func (p *Parser) takeSpill() []Statement {
	spill := p.spill
	p.spill = nil
	return spill
}

// atOuterEnd reports whether the current token ends a block that encloses the
// one being parsed. Such a token can never start a statement.
func (p *Parser) atOuterEnd() bool {
	for idx := len(p.blockEnds) - 2; idx >= 0; idx-- {
		if p.blockEnds[idx]() {
			return true
		}
	}
	return false
}

// -----------------------------------------------------------------------------
// Handing an ENDIF back to a block IF
// -----------------------------------------------------------------------------

// canRelease reports whether stmt holds an ENDIF it could do without, so that
// the IF enclosing it can close there instead. moves is true when ELSEIF or
// ELSE branches would move to the enclosing IF along with it.
func canRelease(stmt *IfStatement) (moves, ok bool) {
	if stmt.inline {
		if stmt.closed {
			if stmt.endLine == stmt.Line {
				return false, false // "if x then y endif" on one line: the ENDIF is its own
			}
			return stmt.lineBranches() < stmt.branchCount(), true
		}
		if inner := stmt.trailingIf(); inner != nil {
			return canRelease(inner)
		}
		return false, false
	}
	if !stmt.closed {
		return false, false
	}
	k, _ := findReleasable(stmt)
	return k >= 0 && k < stmt.branchCount()-1, k >= 0
}

// releasableIn finds the last IF in block that can release an ENDIF. An IF
// already in its ELSE branch cannot take over further branches.
func releasableIn(block []Statement, inElse bool) int {
	for idx := len(block) - 1; idx >= 0; idx-- {
		if inner, isIf := block[idx].(*IfStatement); isIf {
			if moves, ok := canRelease(inner); ok && !(moves && inElse) {
				return idx
			}
		}
	}
	return -1
}

func findReleasable(stmt *IfStatement) (branch, index int) {
	for k := stmt.branchCount() - 1; k >= 0; k-- {
		inElse := stmt.hasElse && k == stmt.branchCount()-1
		if idx := releasableIn(*stmt.branch(k), inElse); idx >= 0 {
			return k, idx
		}
	}
	return -1, -1
}

// release takes the ENDIF away from stmt. It returns what now falls outside
// stmt: the statements that followed it, and any branches that move to the
// enclosing IF. Call it only after canRelease reported ok.
func release(stmt *IfStatement) (after []Statement, moved ifTail) {
	defer stmt.updateHeight()

	if stmt.inline && !stmt.closed {
		return release(stmt.trailingIf())
	}

	if stmt.inline {
		// Back to a single line: keep the branches and statements on it.
		keep := stmt.lineBranches()
		moved = stmt.cutBranches(keep)
		block := stmt.branch(keep - 1)
		n := 0
		for n < len(*block) {
			if line, _ := (*block)[n].Position(); line != stmt.Line {
				break
			}
			n++
		}
		after = append([]Statement(nil), (*block)[n:]...)
		*block = (*block)[:n:n]
		stmt.closed, stmt.endLine = false, 0
		return after, moved
	}

	// A block IF closes earlier instead, at an ENDIF released inside it.
	k, idx := findReleasable(stmt)
	block := stmt.branch(k)
	inner := (*block)[idx].(*IfStatement)
	after = append([]Statement(nil), (*block)[idx+1:]...)
	moved = stmt.cutBranches(k + 1)

	innerAfter, innerMoved := release(inner)
	block = stmt.branch(k)
	*block = append((*block)[:idx+1:idx+1], innerAfter...)
	stmt.adopt(innerMoved)
	return after, moved
}

// reclaimEndIf closes a block IF that reached the end of its last branch with
// no ENDIF, by taking one back from an IF inside that branch. The statements
// that followed the inner IF's ENDIF are returned: they now come after stmt.
func (p *Parser) reclaimEndIf(stmt *IfStatement) (spill []Statement, ok bool) {
	block := stmt.lastBranch()
	idx := releasableIn(*block, stmt.hasElse)
	if idx < 0 {
		return nil, false
	}
	inner := (*block)[idx].(*IfStatement)
	spill = append([]Statement(nil), (*block)[idx+1:]...)

	after, moved := release(inner)
	block = stmt.lastBranch()
	*block = append((*block)[:idx+1:idx+1], after...)
	stmt.adopt(moved)
	stmt.closed = true
	stmt.updateHeight()
	return spill, true
}
