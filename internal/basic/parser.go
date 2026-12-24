package basic

import (
	"fmt"
	"strconv"
)

// Parser converts tokens into an AST
type Parser struct {
	tokens  []Token
	pos     int
	current Token

	// isFunc reports whether the host has registered a function with this name.
	// Contextual keywords step aside for such names, so a host function called
	// "while" keeps working as a call. May be nil.
	isFunc func(name string) bool

	// scriptFuncs holds the names of functions the script itself defines.
	scriptFuncs map[string]bool

	depth      int // nesting of expressions and blocks, to bound recursion
	blockDepth int // 0 at top level

	// blockEnds holds the terminator test of every block being parsed,
	// outermost first.
	blockEnds []func() bool

	// spill holds statements that turned out to follow the IF statement just
	// parsed rather than sit inside it (see parser_if.go). Whoever called
	// parseStatement appends them after that statement.
	spill []Statement
}

// maxParseDepth bounds how deeply expressions and blocks may nest, so a hostile
// or runaway script cannot exhaust the Go stack.
const maxParseDepth = 1000

// NewParser creates a new parser for the given tokens
func NewParser(tokens []Token) *Parser {
	p := &Parser{
		tokens: tokens,
		pos:    0,
	}
	if len(tokens) > 0 {
		p.current = tokens[0]
	}
	for idx := 0; idx+1 < len(tokens); idx++ {
		if tokens[idx].Type == TOKEN_FUNCTION && tokens[idx+1].Type == TOKEN_IDENTIFIER {
			if p.scriptFuncs == nil {
				p.scriptFuncs = make(map[string]bool)
			}
			p.scriptFuncs[tokens[idx+1].Value] = true
		}
	}
	return p
}

// ParseWithFuncs parses like Parse, but treats any name for which isFunc
// returns true as an ordinary function name rather than a contextual keyword.
func ParseWithFuncs(tokens []Token, isFunc func(name string) bool) (*Program, error) {
	p := NewParser(tokens)
	p.isFunc = isFunc
	return p.ParseProgram()
}

// Parse parses the tokens into a Program AST
func Parse(tokens []Token) (*Program, error) {
	p := NewParser(tokens)
	return p.ParseProgram()
}

// ParseProgram parses the entire program
func (p *Parser) ParseProgram() (*Program, error) {
	program := &Program{
		Statements: []Statement{},
	}

	for !p.isAtEnd() {
		// Skip newlines between statements
		p.skipNewlines()
		if p.isAtEnd() {
			break
		}

		if p.atIfBranchEnd() {
			promoted, err := p.promote(&program.Statements)
			if err != nil {
				return nil, err
			}
			if promoted {
				continue
			}
		}

		stmt, err := p.parseStatement()
		if err != nil {
			return nil, err
		}
		if stmt != nil {
			program.Statements = append(program.Statements, stmt)
		}
		program.Statements = append(program.Statements, p.takeSpill()...)
	}

	return program, nil
}

// parseStatement parses a single statement
func (p *Parser) parseStatement() (Statement, error) {
	switch p.current.Type {
	case TOKEN_LET:
		// LET x += 1, LET a[i] = 2: LET in front of an update is allowed and
		// changes nothing. Only "LET name = value" declares.
		if p.peekAt(1).Type == TOKEN_IDENTIFIER {
			switch p.peekAt(2).Type {
			case TOKEN_PLUS_EQ, TOKEN_MINUS_EQ, TOKEN_PLUS_PLUS, TOKEN_MINUS_MINUS, TOKEN_LBRACKET:
				p.advance() // consume LET
				return p.parseIdentifierStatement()
			}
		}
		return p.parseLetStatement()
	case TOKEN_IF:
		return p.parseIfStatement()
	case TOKEN_FOR:
		return p.parseForStatement()
	case TOKEN_BREAK:
		return p.parseBreakStatement()
	case TOKEN_FUNCTION:
		return p.parseFunctionStatement()
	case TOKEN_RETURN:
		return p.parseReturnStatement()
	case TOKEN_PRINT:
		return p.parsePrintStatement()
	case TOKEN_DIM:
		return p.parseDimStatement()
	case TOKEN_IDENTIFIER:
		if stmt, ok, err := p.parseSoftStatement(); ok || err != nil {
			return stmt, err
		}
		return p.parseIdentifierStatement()
	default:
		return nil, p.error("unexpected token %s", p.current.Type)
	}
}

// parseLetStatement parses: LET name = expr
func (p *Parser) parseLetStatement() (*LetStatement, error) {
	stmt := &LetStatement{
		Pos: Pos{Line: p.current.Line, Column: p.current.Column},
	}

	p.advance() // consume LET

	if p.current.Type != TOKEN_IDENTIFIER {
		return nil, p.error("expected identifier after LET")
	}
	stmt.Name = p.current.Value
	p.advance()

	if p.current.Type != TOKEN_EQ {
		return nil, p.error("expected '=' after variable name")
	}
	p.advance()

	expr, err := p.parseExpression()
	if err != nil {
		return nil, err
	}
	stmt.Value = expr

	p.consumeNewlineOrEOF()
	return stmt, nil
}

// parseIdentifierStatement parses assignment or expression statement starting with identifier
func (p *Parser) parseIdentifierStatement() (Statement, error) {
	pos := Pos{Line: p.current.Line, Column: p.current.Column}
	name := p.current.Value
	p.advance()

	// Array slot assignment: A[i] = expr (and +=, -=, ++, --)
	if p.current.Type == TOKEN_LBRACKET {
		p.advance() // consume [
		indexExpr, err := p.parseExpression()
		if err != nil {
			return nil, err
		}
		if p.current.Type != TOKEN_RBRACKET {
			return nil, p.error("expected ']' after array index")
		}
		p.advance() // consume ]

		return p.parseIndexedAssign(pos, name, indexExpr)
	}

	// Check for assignment operators
	switch p.current.Type {
	case TOKEN_EQ, TOKEN_PLUS_EQ, TOKEN_MINUS_EQ:
		op := p.current.Type
		p.advance()
		expr, err := p.parseExpression()
		if err != nil {
			return nil, err
		}
		p.consumeNewlineOrEOF()
		return &AssignStatement{Pos: pos, Name: name, Operator: op, Value: expr}, nil

	case TOKEN_PLUS_PLUS:
		p.advance()
		p.consumeNewlineOrEOF()
		return &AssignStatement{Pos: pos, Name: name, Operator: TOKEN_PLUS_PLUS, Value: nil}, nil

	case TOKEN_MINUS_MINUS:
		p.advance()
		p.consumeNewlineOrEOF()
		return &AssignStatement{Pos: pos, Name: name, Operator: TOKEN_MINUS_MINUS, Value: nil}, nil

	case TOKEN_LPAREN:
		// Function call as statement
		p.advance() // consume (
		args, err := p.parseArguments()
		if err != nil {
			return nil, err
		}
		// QBasic-style element assignment: A(i) = expr
		if len(args) == 1 && (p.current.Type == TOKEN_LBRACKET || isAssignOp(p.current.Type)) {
			return p.parseIndexedAssign(pos, name, args[0])
		}
		p.consumeNewlineOrEOF()
		return &ExpressionStatement{
			Pos:  pos,
			Expr: &CallExpr{Pos: pos, Name: name, Args: args},
		}, nil

	default:
		return nil, p.error("expected assignment operator or function call after identifier")
	}
}

// parseDimStatement parses: DIM name(size)
func (p *Parser) parseDimStatement() (*DimStatement, error) {
	stmt := &DimStatement{
		Pos: Pos{Line: p.current.Line, Column: p.current.Column},
	}

	p.advance() // consume DIM

	if p.current.Type != TOKEN_IDENTIFIER {
		return nil, p.error("expected identifier after DIM")
	}
	stmt.Name = p.current.Value
	p.advance()

	if p.current.Type != TOKEN_LPAREN {
		return nil, p.error("expected '(' after array name in DIM")
	}
	p.advance()

	sizeExpr, err := p.parseExpression()
	if err != nil {
		return nil, err
	}
	stmt.Size = sizeExpr

	if p.current.Type != TOKEN_RPAREN {
		return nil, p.error("expected ')' after array size in DIM")
	}
	p.advance()

	p.consumeNewlineOrEOF()
	return stmt, nil
}

// parseIfStatement parses: IF cond THEN ... [ELSEIF cond THEN ...] [ELSE ...] ENDIF
func (p *Parser) parseIfStatement() (*IfStatement, error) {
	stmt := &IfStatement{
		Pos: Pos{Line: p.current.Line, Column: p.current.Column},
	}

	p.advance() // consume IF

	// Parse condition
	cond, err := p.parseExpression()
	if err != nil {
		return nil, err
	}
	stmt.Condition = cond

	// A statement after THEN on the same line: possibly a single-line IF.
	inline := p.current.Type == TOKEN_THEN && !isLineEnd(p.peekAt(1))

	// THEN may be left out when the condition ends the line.
	if err := p.consumeThen("IF"); err != nil {
		return nil, err
	}

	if inline {
		return p.parseInlineIf(stmt)
	}

	// Parse THEN block
	stmt.ThenBlock, err = p.parseIfBlock(p.atIfBranchEnd, stmt)
	if err != nil {
		return nil, err
	}

	return p.parseIfTail(stmt)
}

// parseForStatement parses: FOR var = start TO end ... NEXT var
func (p *Parser) parseForStatement() (Statement, error) {
	stmt := &ForStatement{
		Pos: Pos{Line: p.current.Line, Column: p.current.Column},
	}

	p.advance() // consume FOR

	// FOR EACH name IN collection. "each" stays a legal loop variable:
	// FOR each = 1 TO 3 is still a counting loop.
	if p.curIs("each") && p.peekAt(1).Type == TOKEN_IDENTIFIER {
		p.advance() // consume EACH
		return p.parseForEach(stmt.Pos)
	}
	// FOR name IN collection, with EACH left out. A counting loop always has
	// "=" after its variable, so "in" there can only mean this.
	if p.current.Type == TOKEN_IDENTIFIER && isWord(p.peekAt(1), "in") {
		return p.parseForEach(stmt.Pos)
	}

	if p.current.Type != TOKEN_IDENTIFIER {
		return nil, p.error("expected identifier after FOR")
	}
	stmt.Variable = p.current.Value
	p.advance()

	if p.current.Type != TOKEN_EQ {
		return nil, p.error("expected '=' after loop variable")
	}
	p.advance()

	start, err := p.parseExpression()
	if err != nil {
		return nil, err
	}
	stmt.Start = start

	if p.current.Type != TOKEN_TO {
		return nil, p.error("expected TO in FOR loop")
	}
	p.advance()

	end, err := p.parseExpression()
	if err != nil {
		return nil, err
	}
	stmt.End = end

	if p.curIs("step") && !p.usedAsName() {
		p.advance()
		step, err := p.parseExpression()
		if err != nil {
			return nil, err
		}
		stmt.Step = step
	}

	p.consumeNewline()

	// Parse body
	stmt.Body, err = p.parseBlock(p.atNext)
	if err != nil {
		return nil, err
	}

	// Expect NEXT
	if p.current.Type != TOKEN_NEXT {
		return nil, p.error("expected NEXT")
	}
	p.advance()

	// Optional variable name after NEXT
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

// parseBreakStatement parses: BREAK
func (p *Parser) parseBreakStatement() (*BreakStatement, error) {
	stmt := &BreakStatement{
		Pos: Pos{Line: p.current.Line, Column: p.current.Column},
	}
	p.advance()
	p.consumeNewlineOrEOF()
	return stmt, nil
}

// parseFunctionStatement parses: FUNCTION name(params): ... ENDFUNCTION
func (p *Parser) parseFunctionStatement() (*FunctionStatement, error) {
	stmt := &FunctionStatement{
		Pos: Pos{Line: p.current.Line, Column: p.current.Column},
	}

	p.advance() // consume FUNCTION

	if p.current.Type != TOKEN_IDENTIFIER {
		return nil, p.error("expected function name")
	}
	stmt.Name = p.current.Value
	p.advance()

	if p.current.Type != TOKEN_LPAREN {
		return nil, p.error("expected '(' after function name")
	}
	p.advance()

	// Parse parameters
	stmt.Params = []string{}
	for p.current.Type != TOKEN_RPAREN {
		if p.current.Type != TOKEN_IDENTIFIER {
			return nil, p.error("expected parameter name")
		}
		stmt.Params = append(stmt.Params, p.current.Value)
		p.advance()

		if p.current.Type == TOKEN_COMMA {
			p.advance()
		} else if p.current.Type != TOKEN_RPAREN {
			return nil, p.error("expected ',' or ')' in parameter list")
		}
	}
	p.advance() // consume )

	// Optional colon
	if p.current.Type == TOKEN_COLON {
		p.advance()
	}
	p.consumeNewline()

	// Parse body
	var err error
	stmt.Body, err = p.parseBlock(p.atEndFunction)
	if err != nil {
		return nil, err
	}

	if !p.atEndFunction() {
		return nil, p.error("expected ENDFUNCTION")
	}
	p.consumeEnd()
	p.consumeNewlineOrEOF()
	stmt.height = blockHeight(stmt.Body)

	return stmt, nil
}

// parseReturnStatement parses: RETURN [expr]
func (p *Parser) parseReturnStatement() (*ReturnStatement, error) {
	stmt := &ReturnStatement{
		Pos: Pos{Line: p.current.Line, Column: p.current.Column},
	}
	p.advance() // consume RETURN

	// Check if there's an expression (not newline or EOF)
	if p.current.Type != TOKEN_NEWLINE && p.current.Type != TOKEN_EOF {
		expr, err := p.parseExpression()
		if err != nil {
			return nil, err
		}
		stmt.Value = expr
	}

	p.consumeNewlineOrEOF()
	return stmt, nil
}

// parsePrintStatement parses: PRINT expr
func (p *Parser) parsePrintStatement() (*PrintStatement, error) {
	stmt := &PrintStatement{
		Pos: Pos{Line: p.current.Line, Column: p.current.Column},
	}
	p.advance() // consume PRINT

	// Bare PRINT emits an empty line.
	if isLineEnd(p.current) {
		p.consumeNewlineOrEOF()
		return stmt, nil
	}

	expr, err := p.parseExpression()
	if err != nil {
		return nil, err
	}
	stmt.Value = expr

	// PRINT a, b; c  (comma joins with a space, semicolon joins directly)
	for p.current.Type == TOKEN_COMMA || p.current.Type == TOKEN_SEMICOLON {
		sep := p.current.Type
		p.advance()
		if isLineEnd(p.current) {
			break // trailing separator
		}
		item, err := p.parseExpression()
		if err != nil {
			return nil, err
		}
		stmt.Rest = append(stmt.Rest, item)
		stmt.Seps = append(stmt.Seps, sep)
	}

	p.consumeNewlineOrEOF()
	return stmt, nil
}

// parseBlock parses statements until atEnd reports a block terminator
func (p *Parser) parseBlock(atEnd func() bool) ([]Statement, error) {
	return p.parseIfBlock(atEnd, nil)
}

// parseIfBlock is parseBlock for a branch of the IF statement owner (nil for
// any other block).
func (p *Parser) parseIfBlock(atEnd func() bool, owner *IfStatement) ([]Statement, error) {
	var statements []Statement

	p.depth++
	p.blockDepth++
	p.blockEnds = append(p.blockEnds, atEnd)
	defer func() {
		p.depth--
		p.blockDepth--
		p.blockEnds = p.blockEnds[:len(p.blockEnds)-1]
	}()
	if p.depth > maxParseDepth {
		return nil, p.error("blocks are nested too deeply")
	}

	for !p.isAtEnd() {
		p.skipNewlines()
		if p.isAtEnd() {
			break
		}

		// An open single-line IF in this block is nearer than the block's
		// owner, so an ENDIF, ELSE or ELSEIF is offered to it first.
		if p.atIfBranchEnd() {
			promoted, err := p.promote(&statements)
			if err != nil {
				return nil, err
			}
			if promoted {
				continue
			}
		}

		if atEnd() {
			return statements, nil
		}

		// The terminator of an enclosing block where this IF still has no
		// ENDIF was always an error. Stop so the IF can take one back from
		// a single-line IF inside it.
		if owner != nil && p.atOuterEnd() && releasableIn(statements, owner.hasElse) >= 0 {
			return statements, nil
		}

		stmt, err := p.parseStatement()
		if err != nil {
			return nil, err
		}
		if stmt != nil {
			statements = append(statements, stmt)
		}
		statements = append(statements, p.takeSpill()...)
	}

	return statements, nil
}

// -----------------------------------------------------------------------------
// Expression Parsing (Pratt parser / precedence climbing)
// -----------------------------------------------------------------------------

type precedence int

const (
	precNone       precedence = iota
	precOr                    // OR
	precAnd                   // AND
	precEquality              // = <> !=
	precComparison            // < > <= >=
	precConcat                // &
	precTerm                  // + -
	precFactor                // * /
	precUnary                 // NOT -
	precCall                  // ()
)

func (p *Parser) parseExpression() (Expression, error) {
	return p.parsePrecedence(precOr)
}

func (p *Parser) parsePrecedence(minPrec precedence) (Expression, error) {
	left, err := p.parseUnary()
	if err != nil {
		return nil, err
	}

	for {
		prec := p.getInfixPrecedence()
		if prec < minPrec {
			break
		}

		op := p.current.Type
		switch op {
		case TOKEN_IDENTIFIER:
			op = TOKEN_MOD // the only infix word operator
		case TOKEN_EQ_EQ:
			op = TOKEN_EQ // == is another spelling of the equality test
		}
		p.advance()

		// AND THEN and OR ELSE are accepted as longer spellings of AND and
		// OR. THEN and ELSE are reserved words that could never follow AND
		// or OR before, so no existing script reads differently.
		if (op == TOKEN_AND && p.current.Type == TOKEN_THEN) || (op == TOKEN_OR && p.current.Type == TOKEN_ELSE) {
			p.advance()
		}

		right, err := p.parsePrecedence(prec + 1)
		if err != nil {
			return nil, err
		}

		line, col := left.Position()
		left = &BinaryExpr{
			Pos:      Pos{Line: line, Column: col},
			Left:     left,
			Operator: op,
			Right:    right,
		}
	}

	return left, nil
}

func (p *Parser) getInfixPrecedence() precedence {
	switch p.current.Type {
	case TOKEN_OR:
		return precOr
	case TOKEN_AND:
		return precAnd
	case TOKEN_EQ, TOKEN_NEQ, TOKEN_EQ_EQ:
		return precEquality
	case TOKEN_LT, TOKEN_GT, TOKEN_LTE, TOKEN_GTE:
		return precComparison
	case TOKEN_AMP:
		return precConcat
	case TOKEN_PLUS, TOKEN_MINUS:
		return precTerm
	case TOKEN_STAR, TOKEN_SLASH:
		return precFactor
	case TOKEN_IDENTIFIER:
		if p.current.Value == "mod" && !p.usedAsName() {
			return precFactor
		}
		return precNone
	default:
		return precNone
	}
}

func (p *Parser) parseUnary() (Expression, error) {
	p.depth++
	defer func() { p.depth-- }()
	if p.depth > maxParseDepth {
		return nil, p.error("expression is nested too deeply")
	}

	if p.current.Type == TOKEN_NOT || p.current.Type == TOKEN_MINUS {
		pos := Pos{Line: p.current.Line, Column: p.current.Column}
		op := p.current.Type
		p.advance()

		operand, err := p.parseUnary()
		if err != nil {
			return nil, err
		}

		return &UnaryExpr{Pos: pos, Operator: op, Operand: operand}, nil
	}

	return p.parsePower()
}

// parsePower parses base ^ exponent. It binds tighter than unary minus on the
// left (-2 ^ 2 is -4) and is right-associative (2 ^ 3 ^ 2 is 2 ^ 9).
func (p *Parser) parsePower() (Expression, error) {
	base, err := p.parseCall()
	if err != nil {
		return nil, err
	}
	if p.current.Type != TOKEN_CARET {
		return base, nil
	}
	p.advance()
	exponent, err := p.parseUnary()
	if err != nil {
		return nil, err
	}
	line, col := base.Position()
	return &BinaryExpr{Pos: Pos{Line: line, Column: col}, Left: base, Operator: TOKEN_CARET, Right: exponent}, nil
}

func (p *Parser) parseCall() (Expression, error) {
	expr, err := p.parsePostfixBase()
	if err != nil {
		return nil, err
	}

	// Further subscripts chain onto any value: a[1]["k"], f()[0]
	for p.current.Type == TOKEN_LBRACKET {
		line, col := expr.Position()
		p.advance() // consume [
		indexExpr, err := p.parseExpression()
		if err != nil {
			return nil, err
		}
		if p.current.Type != TOKEN_RBRACKET {
			return nil, p.error("expected ']' after index")
		}
		p.advance() // consume ]
		expr = &SubscriptExpr{Pos: Pos{Line: line, Column: col}, Target: expr, Index: indexExpr}
	}

	return expr, nil
}

func (p *Parser) parsePostfixBase() (Expression, error) {
	expr, err := p.parsePrimary()
	if err != nil {
		return nil, err
	}

	// Check for function call
	if ident, ok := expr.(*Identifier); ok && p.current.Type == TOKEN_LPAREN {
		pos := ident.Pos
		p.advance() // consume (

		args, err := p.parseArguments()
		if err != nil {
			return nil, err
		}

		return &CallExpr{Pos: pos, Name: ident.Name, Args: args}, nil
	}

	// Check for array index read: A[i]
	if ident, ok := expr.(*Identifier); ok && p.current.Type == TOKEN_LBRACKET {
		pos := ident.Pos
		p.advance() // consume [

		indexExpr, err := p.parseExpression()
		if err != nil {
			return nil, err
		}

		if p.current.Type != TOKEN_RBRACKET {
			return nil, p.error("expected ']' after array index")
		}
		p.advance() // consume ]

		return &IndexExpr{Pos: pos, Name: ident.Name, Index: indexExpr}, nil
	}

	return expr, nil
}

func (p *Parser) parseArguments() ([]Expression, error) {
	args := []Expression{}

	if p.current.Type == TOKEN_RPAREN {
		p.advance()
		return args, nil
	}

	for {
		arg, err := p.parseExpression()
		if err != nil {
			return nil, err
		}
		args = append(args, arg)

		if p.current.Type == TOKEN_COMMA {
			p.advance()
		} else {
			break
		}
	}

	if p.current.Type != TOKEN_RPAREN {
		return nil, p.error("expected ')' after arguments")
	}
	p.advance()

	return args, nil
}

func (p *Parser) parsePrimary() (Expression, error) {
	pos := Pos{Line: p.current.Line, Column: p.current.Column}

	switch p.current.Type {
	case TOKEN_INT:
		value, err := strconv.Atoi(p.current.Value)
		if err != nil {
			return nil, p.error("invalid integer: %s", p.current.Value)
		}
		p.advance()
		return &IntLiteral{Pos: pos, Value: value}, nil

	case TOKEN_FLOAT:
		value, err := strconv.ParseFloat(p.current.Value, 64)
		if err != nil {
			return nil, p.error("invalid float: %s", p.current.Value)
		}
		p.advance()
		return &FloatLiteral{Pos: pos, Value: value}, nil

	case TOKEN_STRING:
		value := p.current.Value
		p.advance()
		return &StringLiteral{Pos: pos, Value: value}, nil

	case TOKEN_TRUE:
		p.advance()
		return &BoolLiteral{Pos: pos, Value: true}, nil

	case TOKEN_FALSE:
		p.advance()
		return &BoolLiteral{Pos: pos, Value: false}, nil

	case TOKEN_IDENTIFIER:
		name := p.current.Value
		p.advance()
		return &Identifier{Pos: pos, Name: name}, nil

	case TOKEN_LPAREN:
		p.advance() // consume (
		expr, err := p.parseExpression()
		if err != nil {
			return nil, err
		}
		if p.current.Type != TOKEN_RPAREN {
			return nil, p.error("expected ')' after expression")
		}
		p.advance()
		return expr, nil

	case TOKEN_LBRACKET:
		return p.parseArrayLiteral(pos)

	case TOKEN_LBRACE:
		return p.parseMapLiteral(pos)

	default:
		return nil, p.error("unexpected token in expression: %s", p.current.Type)
	}
}

// -----------------------------------------------------------------------------
// Helper methods
// -----------------------------------------------------------------------------

func (p *Parser) isAtEnd() bool {
	return p.current.Type == TOKEN_EOF
}

func (p *Parser) advance() {
	p.pos++
	if p.pos < len(p.tokens) {
		p.current = p.tokens[p.pos]
	}
}

func (p *Parser) skipNewlines() {
	for p.current.Type == TOKEN_NEWLINE {
		p.advance()
	}
}

func (p *Parser) consumeNewline() {
	if p.current.Type == TOKEN_NEWLINE {
		p.advance()
	}
}

func (p *Parser) consumeNewlineOrEOF() {
	if p.current.Type == TOKEN_NEWLINE {
		p.advance()
	}
	// EOF is also acceptable at end of statement
}

func (p *Parser) error(format string, args ...interface{}) error {
	msg := fmt.Sprintf(format, args...)
	return fmt.Errorf("line %d, column %d: %s", p.current.Line, p.current.Column, msg)
}
