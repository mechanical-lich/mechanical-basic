package basic

// Parsing for the constructs added after the original language. New keywords
// are contextual: the tokenizer still emits them as identifiers, and the parser
// only treats them as keywords in positions where the original grammar would
// have rejected the script. Scripts written before these keywords existed
// therefore parse exactly as they always did, even when they use words such as
// "while", "end" or "step" as variable or function names.

// -----------------------------------------------------------------------------
// Contextual keyword helpers
// -----------------------------------------------------------------------------

func (p *Parser) peekAt(n int) Token {
	idx := p.pos + n
	if idx < len(p.tokens) {
		return p.tokens[idx]
	}
	return Token{Type: TOKEN_EOF}
}

func isWord(tok Token, word string) bool {
	return tok.Type == TOKEN_IDENTIFIER && tok.Value == word
}

func (p *Parser) curIs(word string) bool {
	return isWord(p.current, word)
}

func isLineEnd(tok Token) bool {
	return tok.Type == TOKEN_NEWLINE || tok.Type == TOKEN_EOF
}

func isAssignOp(t TokenType) bool {
	switch t {
	case TOKEN_EQ, TOKEN_PLUS_EQ, TOKEN_MINUS_EQ, TOKEN_PLUS_PLUS, TOKEN_MINUS_MINUS:
		return true
	}
	return false
}

func (p *Parser) knownFunc(name string) bool {
	if p.scriptFuncs[name] {
		return true
	}
	return p.isFunc != nil && p.isFunc(name)
}

// usedAsName reports whether the identifier at the current position is being
// used as a plain variable or function name, in which case it must not be
// read as a contextual keyword.
func (p *Parser) usedAsName() bool {
	next := p.peekAt(1)
	if isAssignOp(next.Type) || next.Type == TOKEN_LBRACKET {
		return true
	}
	if next.Type == TOKEN_LPAREN {
		return p.knownFunc(p.current.Value)
	}
	return false
}

// -----------------------------------------------------------------------------
// Block terminators
// -----------------------------------------------------------------------------

func (p *Parser) atEndIf() bool {
	return p.current.Type == TOKEN_ENDIF || (p.curIs("end") && p.peekAt(1).Type == TOKEN_IF)
}

func (p *Parser) atIfBranchEnd() bool {
	return p.current.Type == TOKEN_ELSEIF || p.current.Type == TOKEN_ELSE || p.atEndIf()
}

func (p *Parser) atNext() bool {
	return p.current.Type == TOKEN_NEXT
}

func (p *Parser) atEndFunction() bool {
	return p.current.Type == TOKEN_ENDFUNCTION || (p.curIs("end") && p.peekAt(1).Type == TOKEN_FUNCTION)
}

func (p *Parser) atEndWhile() bool {
	if (p.curIs("wend") || p.curIs("endwhile")) && isLineEnd(p.peekAt(1)) {
		return true
	}
	return p.curIs("end") && isWord(p.peekAt(1), "while")
}

func (p *Parser) atLoop() bool {
	if !p.curIs("loop") {
		return false
	}
	next := p.peekAt(1)
	return isLineEnd(next) || isWord(next, "while") || isWord(next, "until")
}

func (p *Parser) atCatch() bool {
	if !p.curIs("catch") {
		return false
	}
	next := p.peekAt(1)
	return isLineEnd(next) || (next.Type == TOKEN_IDENTIFIER && isLineEnd(p.peekAt(2)))
}

func (p *Parser) atEndTry() bool {
	if p.curIs("endtry") && isLineEnd(p.peekAt(1)) {
		return true
	}
	return p.curIs("end") && isWord(p.peekAt(1), "try")
}

// endsBlock reports whether tok begins a block terminator. It lets CONTINUE
// be followed by one on the same line: IF done THEN CONTINUE ENDIF.
func (p *Parser) endsBlock(tok Token) bool {
	switch tok.Type {
	case TOKEN_ENDIF, TOKEN_ELSE, TOKEN_ELSEIF, TOKEN_NEXT:
		return true
	case TOKEN_IDENTIFIER:
		switch tok.Value {
		case "end", "wend", "endwhile", "loop":
			return true
		}
	}
	return false
}

// consumeEnd consumes a block terminator in either its one-word form (ENDIF,
// WEND) or its two-word form (END IF, END WHILE).
func (p *Parser) consumeEnd() {
	if p.curIs("end") {
		p.advance()
	}
	p.advance()
}

// -----------------------------------------------------------------------------
// Statements introduced by contextual keywords
// -----------------------------------------------------------------------------

// parseSoftStatement parses a statement that starts with a contextual keyword.
// ok is false when the identifier is not acting as a keyword here.
func (p *Parser) parseSoftStatement() (stmt Statement, ok bool, err error) {
	if p.usedAsName() {
		return nil, false, nil
	}

	pos := Pos{Line: p.current.Line, Column: p.current.Column}
	next := p.peekAt(1)

	switch p.current.Value {
	case "while":
		stmt, err = p.parseWhileStatement(pos)
		return stmt, true, err

	case "do":
		if isLineEnd(next) || isWord(next, "while") || isWord(next, "until") {
			stmt, err = p.parseDoLoopStatement(pos)
			return stmt, true, err
		}

	case "try":
		if isLineEnd(next) {
			stmt, err = p.parseTryStatement(pos)
			return stmt, true, err
		}

	case "import":
		if next.Type == TOKEN_STRING {
			if p.blockDepth > 0 {
				return nil, true, p.error("IMPORT is only allowed at the top level of a script")
			}
			p.advance() // consume IMPORT
			name := p.current.Value
			p.advance()
			p.consumeNewlineOrEOF()
			return &ImportStatement{Pos: pos, Name: name}, true, nil
		}

	case "continue":
		if isLineEnd(next) || p.endsBlock(next) {
			p.advance()
			p.consumeNewlineOrEOF()
			return &ContinueStatement{Pos: pos}, true, nil
		}

	case "exit":
		// EXIT FOR / EXIT WHILE / EXIT DO leave the innermost loop, like BREAK.
		if next.Type == TOKEN_FOR || isWord(next, "while") || isWord(next, "do") {
			p.advance()
			p.advance()
			p.consumeNewlineOrEOF()
			return &BreakStatement{Pos: pos}, true, nil
		}
		// EXIT FUNCTION returns without a value.
		if next.Type == TOKEN_FUNCTION {
			p.advance()
			p.advance()
			p.consumeNewlineOrEOF()
			return &ReturnStatement{Pos: pos}, true, nil
		}
	}

	return nil, false, nil
}

// parseWhileStatement parses: WHILE cond ... WEND  (also END WHILE, ENDWHILE)
func (p *Parser) parseWhileStatement(pos Pos) (*WhileStatement, error) {
	stmt := &WhileStatement{Pos: pos}
	p.advance() // consume WHILE

	cond, err := p.parseExpression()
	if err != nil {
		return nil, err
	}
	stmt.Condition = cond
	p.consumeNewline()

	stmt.Body, err = p.parseBlock(p.atEndWhile)
	if err != nil {
		return nil, err
	}
	if !p.atEndWhile() {
		return nil, p.error("expected WEND")
	}
	p.consumeEnd()
	p.consumeNewlineOrEOF()
	stmt.height = blockHeight(stmt.Body)
	return stmt, nil
}

// parseDoLoopStatement parses: DO [WHILE|UNTIL cond] ... LOOP [WHILE|UNTIL cond]
func (p *Parser) parseDoLoopStatement(pos Pos) (*DoLoopStatement, error) {
	stmt := &DoLoopStatement{Pos: pos}
	p.advance() // consume DO

	var err error
	if p.curIs("while") || p.curIs("until") {
		stmt.PreUntil = p.curIs("until")
		p.advance()
		stmt.PreCondition, err = p.parseExpression()
		if err != nil {
			return nil, err
		}
	}
	p.consumeNewline()

	stmt.Body, err = p.parseBlock(p.atLoop)
	if err != nil {
		return nil, err
	}
	if !p.atLoop() {
		return nil, p.error("expected LOOP")
	}
	p.advance() // consume LOOP

	if p.curIs("while") || p.curIs("until") {
		stmt.PostUntil = p.curIs("until")
		p.advance()
		stmt.PostCondition, err = p.parseExpression()
		if err != nil {
			return nil, err
		}
	}
	p.consumeNewlineOrEOF()
	stmt.height = blockHeight(stmt.Body)
	return stmt, nil
}

// parseForEach parses the rest of FOR [EACH] name IN collection ... NEXT [name],
// starting at the variable name.
func (p *Parser) parseForEach(pos Pos) (*ForEachStatement, error) {
	stmt := &ForEachStatement{Pos: pos}

	stmt.Variable = p.current.Value
	p.advance()

	if !p.curIs("in") {
		return nil, p.error("expected IN after FOR EACH variable")
	}
	p.advance()

	coll, err := p.parseExpression()
	if err != nil {
		return nil, err
	}
	stmt.Collection = coll
	p.consumeNewline()

	stmt.Body, err = p.parseBlock(p.atNext)
	if err != nil {
		return nil, err
	}
	if p.current.Type != TOKEN_NEXT {
		return nil, p.error("expected NEXT")
	}
	p.advance()

	if p.current.Type == TOKEN_IDENTIFIER {
		if p.current.Value != stmt.Variable {
			return nil, p.error("NEXT variable '%s' doesn't match FOR variable '%s'", p.current.Value, stmt.Variable)
		}
		p.advance()
	}

	p.consumeNewlineOrEOF()
	stmt.height = blockHeight(stmt.Body)
	return stmt, nil
}

// parseTryStatement parses: TRY ... CATCH [name] ... END TRY  (also ENDTRY)
func (p *Parser) parseTryStatement(pos Pos) (*TryStatement, error) {
	stmt := &TryStatement{Pos: pos}
	p.advance() // consume TRY
	p.consumeNewline()

	var err error
	stmt.Body, err = p.parseBlock(p.atCatch)
	if err != nil {
		return nil, err
	}
	if !p.atCatch() {
		return nil, p.error("expected CATCH")
	}
	p.advance() // consume CATCH

	if p.current.Type == TOKEN_IDENTIFIER {
		stmt.ErrVar = p.current.Value
		p.advance()
	}
	p.consumeNewline()

	stmt.CatchBody, err = p.parseBlock(p.atEndTry)
	if err != nil {
		return nil, err
	}
	if !p.atEndTry() {
		return nil, p.error("expected END TRY")
	}
	p.consumeEnd()
	p.consumeNewlineOrEOF()
	stmt.height = blockHeight(stmt.Body, stmt.CatchBody)
	return stmt, nil
}

// parseIndexedAssign parses the rest of an element assignment once the first
// index has been read: further [index] steps, then the assignment operator.
func (p *Parser) parseIndexedAssign(pos Pos, name string, first Expression) (Statement, error) {
	stmt := &AssignStatement{Pos: pos, Name: name, Index: first}

	for p.current.Type == TOKEN_LBRACKET {
		p.advance() // consume [
		idx, err := p.parseExpression()
		if err != nil {
			return nil, err
		}
		if p.current.Type != TOKEN_RBRACKET {
			return nil, p.error("expected ']' after array index")
		}
		p.advance() // consume ]
		stmt.Path = append(stmt.Path, idx)
	}

	switch p.current.Type {
	case TOKEN_EQ, TOKEN_PLUS_EQ, TOKEN_MINUS_EQ:
		stmt.Operator = p.current.Type
		p.advance()
		value, err := p.parseExpression()
		if err != nil {
			return nil, err
		}
		stmt.Value = value
	case TOKEN_PLUS_PLUS, TOKEN_MINUS_MINUS:
		stmt.Operator = p.current.Type
		p.advance()
	default:
		return nil, p.error("expected assignment operator after array index")
	}

	p.consumeNewlineOrEOF()
	return stmt, nil
}

// -----------------------------------------------------------------------------
// Collection literals
// -----------------------------------------------------------------------------

// parseArrayLiteral parses: [a, b, c]. Line breaks are allowed inside.
func (p *Parser) parseArrayLiteral(pos Pos) (Expression, error) {
	lit := &ArrayLiteral{Pos: pos, Elements: []Expression{}}
	p.advance() // consume [
	p.skipNewlines()

	for p.current.Type != TOKEN_RBRACKET {
		elem, err := p.parseExpression()
		if err != nil {
			return nil, err
		}
		lit.Elements = append(lit.Elements, elem)
		p.skipNewlines()

		if p.current.Type == TOKEN_COMMA {
			p.advance()
			p.skipNewlines()
		} else if p.current.Type != TOKEN_RBRACKET {
			return nil, p.error("expected ',' or ']' in array literal")
		}
	}
	p.advance() // consume ]
	return lit, nil
}

// parseMapLiteral parses: {"key": value, ...}. Line breaks are allowed inside.
func (p *Parser) parseMapLiteral(pos Pos) (Expression, error) {
	lit := &MapLiteral{Pos: pos}
	p.advance() // consume {
	p.skipNewlines()

	for p.current.Type != TOKEN_RBRACE {
		key, err := p.parseExpression()
		if err != nil {
			return nil, err
		}
		if p.current.Type != TOKEN_COLON {
			return nil, p.error("expected ':' after map key")
		}
		p.advance()
		p.skipNewlines()

		value, err := p.parseExpression()
		if err != nil {
			return nil, err
		}
		lit.Keys = append(lit.Keys, key)
		lit.Values = append(lit.Values, value)
		p.skipNewlines()

		if p.current.Type == TOKEN_COMMA {
			p.advance()
			p.skipNewlines()
		} else if p.current.Type != TOKEN_RBRACE {
			return nil, p.error("expected ',' or '}' in map literal")
		}
	}
	p.advance() // consume }
	return lit, nil
}

// consumeThen consumes the THEN after an IF or ELSEIF condition. THEN is
// optional when the condition is the last thing on its line.
func (p *Parser) consumeThen(keyword string) error {
	if p.current.Type == TOKEN_THEN {
		p.advance()
		p.consumeNewline()
		return nil
	}
	if p.current.Type == TOKEN_NEWLINE {
		p.advance()
		return nil
	}
	return p.error("expected THEN after %s condition", keyword)
}
