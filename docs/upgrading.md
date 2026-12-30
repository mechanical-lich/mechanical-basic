---
layout: default
title: Upgrading
nav_order: 6
---

# Upgrading

## From v1.6.0 or earlier

### Required: check functions that use their caller's variables

A function now sees its own variables and the globals, and nothing else.
Before, it could also read and assign the variables of whatever code called
it, including the variables of a `FOR` loop the call was made from.

```basic
function show()
    print score          ' before: 10
                         ' now: error, undefined variable: score
endfunction

function play()
    let score = 10
    show()
endfunction

play()
```

- **Reading** a caller's variable now stops with `undefined variable: name`,
  or calls the function `name` if there is one that takes no arguments. If
  there is also a global of that name, the function now reads the global.
- **Assigning** a caller's variable no longer changes it, with no error. The
  function gets a variable of its own, or assigns the global if there is one.
- **Loops at the top level** count as calling code. A function no longer sees
  the loop variable, or anything created inside the loop's body.

**What to do before updating.** Pass the value as an argument and return the
result, or make the variable a global by creating it at the top level, outside
any `FOR` loop. Both work the same before and after the update.

### Worth knowing

- **Large whole numbers.** `<`, `>`, `<=` and `>=` between two whole numbers
  are now exact. Beyond about 9 quadrillion (2^53), neighbouring numbers used
  to compare as equal.
- **`Lint`** no longer warns that a variable hides a function from the
  functions called while it exists, because it no longer does.

## From v1.5.0 or earlier

Nothing is required, and no script behaves differently. `Lint` now warns about
every division that may drop its fraction, such as `total / count`, where it
used to warn only when both sides were certain to be whole numbers. It also no
longer accepts `round(a / b)` and `ceil(a / b)` as deliberate. A host that
treats warnings as failures may see new ones: see
[Whole-number division](extended-language.md#whole-number-division).

## From v1.4.2 or earlier

Nothing is required. A function can now be called without parentheses when it
is given no arguments: see
[Extended Language](extended-language.md#calling-a-function-without-parentheses).
Only code that stopped with `undefined variable: name` behaves differently,
and only where `name` is also a function:

- The function is called instead, or, if it needs arguments, the error says
  that. A name that is neither a variable nor a function gives the same error
  as before.
- A script that uses `try` to find out whether a variable has been set
  (`try` / `x = level` / `catch` / `level = 1`) no longer reaches the `catch`
  if there is also a function `level`.
- A host function that returns a default instead of an error when it is given
  no arguments hides a misspelt or unset variable of the same name. Return an
  error when arguments are missing.

## From v1.3.1 or earlier

### Required: check the right side of every `and` / `or`

`and` and `or` now short-circuit. The right side is no longer evaluated when
the left side already decides the result (`false and ...`, `true or ...`).
Before, both sides always ran.

Nothing changes for a right side that only computes a value. A script changes
behaviour, with no error, when the right side **does** something:

- draws from a random source, such as `rnd()` or a host function over a seeded generator;
- calls a host function that changes state: moves something, spends something, logs, counts;
- calls a script function that assigns a global.

```basic
if is_wall(x, y) and rnd_int(100) < pct then   ' before: one draw per tile
                                               ' now: one draw per wall tile
```

With a seeded generator that shifts every later draw, so the same seed gives
different results.

**What to do before updating.** Search your scripts for `and` and `or` with a
function call on the right. Where the call has to happen every time, move it
onto its own line first:

```basic
roll = rnd_int(100)
if is_wall(x, y) and roll < pct then
```

That form behaves the same before and after the update, so scripts can be
changed first and the library updated afterwards.

The other direction needs no action: a right side that used to fail when the
left side was false (`len(a) > i and a[i] = x`) now simply is not evaluated.

### Worth knowing

- **Error text.** Runtime errors that had no position now start with
  `runtime error at line L, column C: `, followed by the old text. An error
  returned by a host function comes back wrapped in a `RuntimeError`, so
  compare with `errors.Is` / `errors.As` rather than `==`. What a `catch`
  variable receives is unchanged.
- **New built-in names.** `min`, `max`, `sum`, `avg`, `round`, `floor`,
  `ceil`, `float`, `sort`, `sort_by`, `reverse`, `slice`. Host and script
  functions with these names keep priority, and they still work as variable
  names. The one difference: QBasic-style indexing `name(i)` of an array
  variable with one of these names now calls the built-in. `name[i]` is
  unaffected.
- **`Lint` reports more.** See [Extended Language](extended-language.md).
