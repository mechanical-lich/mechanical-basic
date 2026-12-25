# TODO

- `SELECT CASE`, `SUB`
- `:` as a statement separator on one line (`if x then a = 1 : b = 2`).
  Statements can already share a line with nothing between them.
- A new built-in takes priority over QBasic-style `name(i)` indexing of an
  array variable with the same name (`floor(i)` when `floor` is an array).
  `name[i]` is unaffected.
- Calling a function as a whole statement without parentheses (`beep`). Left
  out on purpose: contextual keywords rely on a bare identifier never being a
  valid statement, and a misspelt keyword would turn from a syntax error into
  a runtime one.
