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
- Bug: a host function that uses `Call` on the interpreter already running the
  script breaks the function that called it. That function loses its local
  variables, because `Call` clears and replaces the scope stack, and it stops
  early if the inner function used `RETURN`, because `returnFlag` stays set.
  `Call` should save the outer run's state and restore it afterwards. Check
  `Load` and `Run` for the same problem: they reset some of the same state.
