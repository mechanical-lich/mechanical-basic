---
layout: default
title: Extended Language
nav_order: 5
---

# Extended Language

These features were added on top of the original language. With one exception, listed in [Upgrading](upgrading.md), every script that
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
| `# comment` | `' comment`, `// comment` |
| `endif` | `end if` |
| `endfunction` | `end function` |
| `return` (no value) | `exit function` |
| `a[i]` | `a(i)` for reading and assigning array or map elements |
| `print x` | `print a, b; c` (comma adds a space, semicolon does not), bare `print` |
| `a = b` (comparison) | `a == b` |
| `"a" + b` (joining text) | `"a" & b`. `&` always produces text, even from two numbers, and binds more loosely than `+` and `-`: `"total: " & a + b` adds first. |
| `if cond then` | `if cond` with `then` left off, when the condition ends the line |
| `for each x in list` | `for x in list` |
| `if cond then` ... `endif` | `if cond then statement` on one line, with no `endif` (see below) |
| `x += 1`, `a[i] = 2` | `let x += 1`, `let a[i] = 2` (`let` in front of an update changes nothing) |
| `rnd()` | `rnd`: a function that needs no arguments, without its parentheses (see below) |
| | `a mod b`, `a ^ b` |
| | names ending in `$`, such as `name$` and `mid$(...)` |

`^` binds tighter than unary minus and is right-associative: `-2 ^ 2` is `-4`.

Not supported: `SUB`, `SELECT CASE`, `DIM x AS type`, and returning a value
by assigning to the function's name.

## Calling a function without parentheses

```basic
let n = rnd * 10
let word = words[int(rnd * len(words))]

function lives()
    return 3
endfunction
print lives + 1          ' 4
```

A bare name in an expression is a variable if there is one of that name.
Only if there is none is it looked up as a function, in the usual order (host,
script, built-in), and called with no arguments, each time the expression is
evaluated.

**Variables always win.** After `let rnd = 5`, `rnd` is `5` and only `rnd()`
is a random number. Inside a function that includes a global `rnd`, but not a
variable of the function that called it. `Lint` warns when a script uses a
name both ways.

A function that needs arguments has to be called with them, and the error says
so: `area is a function that needs 2 arguments: call it as area(w, h)`. When a
host or built-in function fails because it was given none, its own message is
included. `sum` and `error` accept empty parentheses but are never called by
their bare names, so that a variable `sum` that was never set is still an
error rather than `0`.

Parentheses are still required when the call is the whole statement: `beep()`,
not `beep`. A bare name is not a call either as the target of an assignment,
or in front of `[`: `f[0]` is an element of a variable `f`, while `f()[0]`
calls `f`.

## Single-line IF

```basic
if n < 0 then return
if x > max then max = x
if ok then print "yes" else print "no"
for each row in rows
    if row["skip"] then continue
    total += row["amount"]
next
```

An `IF` with a statement after `THEN` and no `ENDIF` covers only its own line.
`ELSEIF` and `ELSE` may follow on that line.

A statement after `THEN` has always been allowed as the first line of an
ordinary block, and that still works exactly as it did:

```basic
if x > 0 then y = 1      ' a block: it has an ENDIF
    z = 2                ' so this line is part of it
endif
```

The rule that decides between the two: **an `ENDIF` (or an `ELSE` / `ELSEIF`
on a later line) belongs to the nearest `IF` that is still open, as it always
has; an `IF` with a statement after `THEN` that never gets one is a
single-line `IF`.** A block `IF`, whose `THEN` ends its line, must have an
`ENDIF`, so a single-line `IF` inside it never takes the block's `ENDIF`:

```basic
if a then
    if b then x = 1      ' single line
    y = 2                ' runs whenever a is true
endif                    ' closes "if a"
```

Scripts written before this was added are unaffected, because in them every
`IF` has its own `ENDIF`. The one thing to avoid in new code is a stray
`ENDIF` under a single-line `IF`: it turns the lines in between into that
`IF`'s block. `Lint` warns about an `IF` that has both a statement after
`THEN` and an `ENDIF` on a later line.

## AND and OR stop early

`and` and `or` short-circuit: the right side is only evaluated when the left
side has not already settled the answer. That makes guards work:

```basic
if len(row) > col and row[col] = "x" then    ' row[col] is not read when the row is short
if not has(m, "k") or m["k"] = 0 then        ' m["k"] is not read when the key is missing
if d <> 0 and total / d > 1 then
```

The result is always `true` or `false`. `and then` and `or else` are accepted
as longer spellings of the same operators.

**This changed.** Before, both sides were always evaluated. A script that
calls a function with a side effect on the right of `and` / `or` behaves
differently now: see [Upgrading](upgrading.md).

## Whole-number division

Numbers keep their type, so dividing two whole numbers gives a whole number:
`7 / 2` is `3`. To keep the fraction, make either side a decimal:

```basic
print 7 / 2              ' 3
print 7 / 2.0            ' 3.5
print float(total) / n   ' float() converts a whole number or numeric string
print avg(values)        ' avg() always keeps the fraction
print int(total / n)     ' says the whole-number result is intended
```

Whether a number is whole depends on the data, not on the code: `val("7")`, a
`7` in JSON, a count and a `sum` of whole numbers are whole; `val("7.5")` is
not. So `total / count` and `percent / 100` can work in a test and drop the
fraction later. The two safe spellings are:

- `float(total) / count` when dividing by a variable;
- `percent / 100.0` when dividing by a constant.

Fix the division itself. `round(a / b, 2)` and `a / b * 100.0` are too late:
the fraction is already gone.

`Lint` warns about a `/` when neither side is visibly decimal:

```
total / count drops the fraction when both are whole numbers. Write float(total) / count to keep it, or int(total / count) if you want a whole number
```

A side is visibly decimal when it is a literal with a decimal point, a call to
`float`, `avg`, `round(x, digits)` or a math function other than `int` (`sqr`,
`abs`, `pow`, `sin`, ...), arithmetic with such a value in it, or a variable or
collection that is only ever given such values (a starting `0` is allowed).

It stays quiet where a whole number is asked for or makes no difference:
directly inside `int(...)` or `floor(...)`; in an array index, a `FOR` bound, a
`DIM` size or a position for `mid`, `left`, `right`, `slice` or `get`; in
`n / 10 * 10` and `n / 10 mod 10`; and for literals that divide exactly, as in
`6 / 2`. `ceil(a / b)` and `round(a / b)` do get a warning, because they
receive a number that has already been cut down: `ceil(7 / 2)` is `3`.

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

An error that reaches the host says where it happened:
`runtime error at line 12, column 5: division by zero`. That now includes
errors returned by built-in and host functions, arithmetic errors and
undefined variables, which used to carry no position. The text after the
position is the same as before, and it is all a `catch` variable receives.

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
| `float(x)` | number, or numeric string, as a decimal number |
| `min(a, b, ...)`, `max(a, b, ...)` | smallest / largest; also `min(array)`, `max(array)` |
| `sum(array)`, `avg(array)` | total; mean (always keeps its fraction). Also take separate arguments |
| `round(x [, digits])` | nearest whole number, halves away from zero; or to `digits` decimals |
| `floor(x)`, `ceil(x)` | round down / up to a whole number |
| `push(array, value, ...)` | new array with values appended |
| `sort(array [, true])` | sorted copy of numbers and strings; `true` for descending |
| `sort_by(array, key [, true])` | copy of an array of maps (or arrays) ordered by one key (or index) |
| `reverse(x)` | reversed copy of an array, or a reversed string |
| `slice(array, start [, end])` | part of an array; positions count from 0, `end` is not included, negatives count from the end |
| `keys(m)`, `values(m)` | arrays, ordered by sorted key |
| `has(c, key)`, `get(c, key [, default])` | safe lookups in a map or array |
| `remove(m, key)` | delete a key in place |
| `isnull(x)`, `typeof(x)` | inspect a value |
| `json_parse(s)` | JSON text to maps, arrays, numbers, strings, booleans, null |
| `json_stringify(x [, true])` | value to JSON text, optionally indented |
| `error(message)` | raise an error |

`round`, `floor` and `ceil` return whole numbers that work as array indices
and loop bounds. Like `push`, the functions `sort`, `sort_by`, `reverse` and
`slice` return a new array and leave their argument alone.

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

var failure *basic.RuntimeError
if errors.As(err, &failure) {
    // failure.Line, failure.Column, failure.Message()
}
```

An error returned by a host function comes back wrapped in a `RuntimeError`
that adds the line. Use `errors.Is` / `errors.As` to reach the original; it is
no longer `==` to the error `Run` or `Call` returns.

A script can call a host function by its bare name, with no arguments, so a
function should check `len(args)` and return an error when it is given too
few. The error a script author sees includes that message.

`Lint(code)` reports likely mistakes without running the script. Everything
it flags is valid code that runs without an error and may quietly do the wrong
thing:

| Warning | Example | Why |
|---|---|---|
| `LET` or `DIM` in a `FOR` loop re-declares an outer variable | `let total = total + x` inside the loop | A `FOR` body has its own scope, so the outer variable is left unchanged. Assign without `LET`. (`WHILE`, `DO` and `IF` bodies share the surrounding scope.) |
| Result of a built-in thrown away | `push(arr, x)` on its own line | `push`, `sort`, `replace`, `trim` and the rest return a new value and change nothing. Write `arr = push(arr, x)`. |
| Division that may drop its fraction | `total / count`, `percent / 100` | Two whole numbers give a whole number. Write `float(total) / count` or `percent / 100.0`, or `int(total / count)` if that is what you want. See *Whole-number division* above. |
| `IF` with a statement after `THEN` and a later `ENDIF` | `if x then y = 1` ... `endif` | Valid, but if the first line was meant as a single-line `IF` the `ENDIF` pulls every line in between into it. |
| Variable that hides a function | `x = rnd` and later `let rnd = 5`, `print rnd` | Once the variable exists, the bare name means the variable. Rename the variable or write `rnd()`. |

The checks on built-ins only apply to the built-in functions themselves: a host or script
function named `push` is not second-guessed. Warnings are advice, not errors;
the division and `IF` warnings in particular also fire on code that means
exactly what it says.

`SetSensitiveValues` adds a check that follows API keys and the like through a
script and warns where one could be read. See *Following sensitive values* in
the [readme](https://github.com/mechanical-lich/mechanical-basic#following-sensitive-values).

Host functions can pass and return `map[string]any` and `[]any` values, which
scripts can index directly. An array or map can contain itself (`a[0] = a`).
As text it shows each collection once and `...` where one comes up again, and
the print function receives a copy cut off in the same way. A value returned
by `Call` or passed to a host function is not cut: formatting one that contains
itself with `fmt` overflows the stack and ends the process, while
`json.Marshal` returns an error. `Validate(code)` checks syntax without running.
