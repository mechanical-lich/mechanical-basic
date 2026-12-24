package basic

// Nodes added after the original language: extra loops, error handling,
// imports, collection literals and chained subscripts.

// WhileStatement represents: WHILE cond ... WEND
type WhileStatement struct {
	Pos
	height    int
	Condition Expression
	Body      []Statement
}

func (s *WhileStatement) node()      {}
func (s *WhileStatement) statement() {}

// DoLoopStatement represents: DO [WHILE|UNTIL cond] ... LOOP [WHILE|UNTIL cond]
type DoLoopStatement struct {
	Pos
	height        int
	PreCondition  Expression // nil if no test at the top
	PreUntil      bool       // true when the top test is UNTIL
	PostCondition Expression // nil if no test at the bottom
	PostUntil     bool       // true when the bottom test is UNTIL
	Body          []Statement
}

func (s *DoLoopStatement) node()      {}
func (s *DoLoopStatement) statement() {}

// ForEachStatement represents: FOR EACH x IN collection ... NEXT
// Arrays yield their elements, maps yield their keys in sorted order.
type ForEachStatement struct {
	Pos
	height     int
	Variable   string
	Collection Expression
	Body       []Statement
}

func (s *ForEachStatement) node()      {}
func (s *ForEachStatement) statement() {}

// ContinueStatement represents: CONTINUE
type ContinueStatement struct {
	Pos
}

func (s *ContinueStatement) node()      {}
func (s *ContinueStatement) statement() {}

// TryStatement represents: TRY ... CATCH [name] ... END TRY
type TryStatement struct {
	Pos
	height    int
	Body      []Statement
	ErrVar    string // empty when the CATCH has no variable
	CatchBody []Statement
}

func (s *TryStatement) node()      {}
func (s *TryStatement) statement() {}

// ImportStatement represents: IMPORT "name"
type ImportStatement struct {
	Pos
	Name string
}

func (s *ImportStatement) node()      {}
func (s *ImportStatement) statement() {}

// ArrayLiteral represents: [a, b, c]
type ArrayLiteral struct {
	Pos
	Elements []Expression
}

func (e *ArrayLiteral) node()       {}
func (e *ArrayLiteral) expression() {}

// MapLiteral represents: {"key": value, ...}
type MapLiteral struct {
	Pos
	Keys   []Expression
	Values []Expression
}

func (e *MapLiteral) node()       {}
func (e *MapLiteral) expression() {}

// SubscriptExpr represents an index applied to any expression: f()[0], a[1]["k"].
// A single index on a plain name is still an IndexExpr.
type SubscriptExpr struct {
	Pos
	Target Expression
	Index  Expression
}

func (e *SubscriptExpr) node()       {}
func (e *SubscriptExpr) expression() {}
