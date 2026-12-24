---
layout: default
title: Extended Language
nav_order: 5
---

# Extended Language

These features were added on top of the original language. Every script that
ran before still runs the same way: the new keywords are *contextual*, so
names like `while`, `end`, `step` or `mod` keep working as variables and
functions, and the new built-in functions give way to any host or script
function with the same name.

## More loops

```basic
while n < 10
    n++
wend                      ' also: END WHILE, ENDWHILE

do
    n++
loop until n >= 10        ' DO [WHILE|UNTIL cond] ... LOOP [WHILE|UNTIL cond]

for i = 10 to 0 step -2   ' STEP must be a non-zero whole number
    print i
next i

for each item in ["a", "b"]   ' arrays yield elements, maps yield sorted keys
    print item
next
```

`continue` skips to the next iteration. `exit for`, `exit while` and `exit do`
leave the loop, the same as `break`. All loops count toward the iteration limit.

## QBasic-style spellings

| Original | Also accepted |
|---|---|
| `# comment` | `' comment` |
| `endif` | `end if` |
| `endfunction` | `end function` |
| `return` (no value) | `exit function` |
| `a[i]` | `a(i)` for reading and assigning array or map elements |
| `print x` | `print a, b; c` (comma adds a space, semicolon does not), bare `print` |
| `a = b` (comparison) | `a == b` |
| `if cond then` | `if cond` with `then` left off, when the condition ends the line |
| `for each x in list` | `for x in list` |
| | `a mod b`, `a ^ b` |
| | names ending in `$`, such as `name$` and `mid$(...)` |

`^` binds tighter than unary minus and is right-associative: `-2 ^ 2` is `-4`.

Not supported: single-line `IF cond THEN statement` without `ENDIF`,
`SUB`, `SELECT CASE`, `DIM x AS type`, and returning a value by assigning to
the function's name.

## Maps and array literals

```basic
let user = {"name": "igor", "tags": ["a", "b"], "address": {"city": "Leeds"}}
let list = [1, 2, 3]

print user["address"]["city"]
user["address"]["city"] = "York"
user["age"] = 40               ' assigning a new key creates it
list = push(list, 4)           ' arrays have a fixed size; push returns a longer copy
```

Literals may span several lines. Reading a key that does not exist is a
runtime error; use `has(m, key)` or `get(m, key, default)` when a key is
optional. Maps print as JSON.

## Error handling

```basic
try
    let data = json_parse(text)
catch e
    print "bad input: " + e
end try                        ' also: ENDTRY

error("something went wrong")  ' raise your own error
```

`catch` may omit the variable. Runtime errors, errors returned by host
functions and `error(...)` can all be caught. The host's safety limits
(iteration limit, call depth, cancelled context) can not.

## Import

```basic
import "helpers"
print double(4)
```

`import` is only allowed at the top level. It makes the other script's
functions callable and runs its top-level code once; a script's own functions
win over imported ones of the same name, and repeated or circular imports are
ignored. The host decides what a name means by setting an import resolver.

## Built-in functions

String positions start at 1 and count characters.

| Function | Result |
|---|---|
| `len(x)` | characters in a string, slots in an array, keys in a map |
| `mid(s, start [, count])`, `left(s, n)`, `right(s, n)` | part of a string |
| `upper(s)` / `ucase(s)`, `lower(s)` / `lcase(s)` | change case |
| `trim(s)`, `ltrim(s)`, `rtrim(s)` | strip whitespace |
| `instr(s, sub)`, `instr(start, s, sub)` | position of `sub`, or 0 |
| `replace(s, old, new)` | replace every occurrence |
| `split(s, sep)`, `join(array, sep)` | string to array and back |
| `startswith(s, p)`, `endswith(s, p)` | true or false |
| `contains(x, y)` | substring of a string, or value in an array |
| `str(x)`, `val(s)` | to string; to number (0 if not numeric) |
| `chr(n)`, `asc(s)` | character code conversions |
| `push(array, value, ...)` | new array with values appended |
| `keys(m)`, `values(m)` | arrays, ordered by sorted key |
| `has(c, key)`, `get(c, key [, default])` | safe lookups in a map or array |
| `remove(m, key)` | delete a key in place |
| `isnull(x)`, `typeof(x)` | inspect a value |
| `json_parse(s)` | JSON text to maps, arrays, numbers, strings, booleans, null |
| `json_stringify(x [, true])` | value to JSON text, optionally indented |
| `error(message)` | raise an error |

The string functions also answer to their `$` names: `mid$`, `left$`,
`right$`, `ucase$`, `lcase$`, `trim$`, `ltrim$`, `rtrim$`, `str$`, `chr$`.

## Host API

```go
mb := basic.NewMechanicalBasic()

mb.SetMaxIterations(1_000_000)   // total loop iterations per Run/Load/Call
mb.SetMaxCallDepth(500)          // nested script function calls

mb.SetImportResolver(func(name string) (string, error) {
    return loadPluginSource(name)
})

ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
defer cancel()
err := mb.RunContext(ctx, code)  // also LoadContext, CallContext

var limit *basic.LimitError
if errors.As(err, &limit) {
    // stopped by a limit or by the context, not by a bug in the script
}
```

`Lint(code)` reports likely mistakes without running the script. It currently
flags a `LET` or `DIM` inside a `FOR` loop that re-declares a variable from the
surrounding code. A `FOR` body has its own scope, so that `LET` makes a second
variable and the outer one is silently left unchanged; write `x = ...` without
`LET` to change it. (`WHILE`, `DO` and `IF` bodies share the surrounding scope.)

Host functions can pass and return `map[string]any` and `[]any` values, which
scripts can index directly. `Validate(code)` checks syntax without running.
