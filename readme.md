# Mechanical Basic

A BASIC interpreter built to add scriptable customizability to other projects.    


## Features
- BASIC-like syntax
- Ability to register functions to extend the syntax
    - You can use these functions to grab information from an entity/environemnt for example to provide realtime information to the script or to allow the script to update entities/environment


## Thoughts
The intent is that the MechBasic interpreter is light enough to support multiple instances of it dedicated for specific purposes.   IE, each entity that has events has a MechBasic interpeter instnace that has been registered with functions to update that particular entity.   Or there can be a central MechBasic instance that controls game events like weather, story triggers, etc.    


## Registering External Functions
Go:
```
mBasic := basic.NewMechanicalBasic()

getX := func(args ...interface{}) (interface{}, error) {
		if len(args) > 0 {
			return nil, nil
		}
		return 0, nil
	}

pow := func(args ...interface{}) (interface{}, error) {
    if len(args) != 2 {
        return nil, nil
    }
    a, aOk := args[0].(float64)
    b, bOk := args[1].(float64)
    if !aOk || !bOk {
        return nil, nil
    }
    math.Pow(a, b)
    return nil, nil
}

// RegisterFunc(name, arguementCount, function pointer)
mBasic.RegisterFunc("getX", getX)
mBasic.RegisterFunc("pow", pow)

code := "let x = getX()\nprint x\nx = pow(2,2)\nprint x"
mBasic.Run(code)
```

## Syntax Overview
### Conditionals:
```
if <condition> then
    ...
endif

if <condition> then
    ...
else
    ...
endif

if <condition> then
    ...
elseif <condition> then
    ...
else
    ...
endif
```

### Looping:
```
for I=1 to 10
    ...
next I
```
`break` - Special command to exit a for loop early.

### Variables:
Use `LET` to establish a new scoped version of a variable.  If done in a function this will overwrite any global variables that may be floating in.
```
LET X = 5
```
Will reuse scope if available:
```
X = 5
```

### Arrays
Declare an array with `DIM`. As in classic BASIC, `DIM A(N)` allocates **N+1 slots** with valid indices `0..N`. Read and write slots with bracket syntax `A[i]`. Slots default to `0` and may hold any value type (int, float, string, bool).
```
DIM scores(10)         # 11 slots: indices 0..10
scores[0] = 100
scores[1] = scores[0] + 5
FOR I = 0 TO 10
    scores[I] = I * I
NEXT I
PRINT scores[5]        # 25

scores[5] += 1         # Compound assignment works on slots
scores[5]++            # As does ++ and --
```
Arrays follow the same scoping rules as scalar variables — `DIM` inside a function creates a local array; `DIM` at top level creates a global one. Indexing out of bounds is a runtime error.

### Operations
Supported operations
Numeric:
```
x = 1 + 5 / 5 - 1 * 1 # Basic math
x = x + 5 # Variable math
x += 1 # Operate on x
x++ # Increment x
x-- # Decrement x
```
Numbers stay their data type.   If an int and a float are added together the result is an int.  

When strings are involved, types are always converted to a string.
```
x = "Hello" + " " + "World" # "Hello World"
x = "Test " + 1 # "Test 1"
```


### Functions
```
function add(x, y):
    let z = x + y
    return z
endfunction

let result = add(10,10)
print result # Prints 20
```


### Debug
Output to terminal console or supported logger if configured.
`print "Hello world"`

Comments:
```
# Use a pound or hash as a comment 
```

## Extended language
While/do loops, `FOR ... STEP`, `FOR EACH`, maps and array literals, JSON, string functions, `TRY`/`CATCH`, `IMPORT`, and host-side limits and cancellation are documented in [docs/extended-language.md](docs/extended-language.md). They are additive, with one exception: `and` / `or` now short-circuit. **Read [docs/upgrading.md](docs/upgrading.md) before updating from v1.3.1 or earlier.**

Dividing two whole numbers gives a whole number: `7 / 2` is `3`. Write `float(total) / count` or `percent / 100.0` to keep the fraction. `Lint` warns about divisions that may drop it.

## Following sensitive values
If a host function returns something that must stay private, such as an API key, `Lint` can follow the value through a script and warn when it reaches a place where it could be read. This is off until the host says which functions return such values and where the values may go:

```go
mb.RegisterFunc("secret", secret)
mb.RegisterFunc("http_request", httpRequest) // (method, url, body, headers)

mb.SetSensitiveValues(basic.SensitiveValues{
    Sources: []string{"secret"},
    Allowed: []basic.AllowedArgument{
        {Func: "http_request", Arg: 3, Name: "body"}, // Arg counts from 1
        {Func: "http_request", Arg: 4, Name: "headers"},
    },
    EntryFunctions: []string{"run"}, // the functions the host calls
})
warnings, err := mb.Lint(code)
```

```
function run(args)
    let token = secret("github")
    let headers = {"Authorization": "Bearer " & token}
    http_request("GET", args["url"], "", headers)   # fine
    return headers
endfunction
```

> line 5, column 12: the value from secret("github") on line 2 is returned by run; it should only be passed to http_request (body or headers)

The declaration only affects `Lint`: scripts run the same with and without it, and with nothing declared `Lint` reports what it always has.

**What makes a value sensitive.** The result of a source function is. So is anything made from a sensitive value by joining, arithmetic or a built-in that keeps content (`mid`, `replace`, `str`, `split`, `json_stringify` and so on), any array or map it is put into, and any variable it is assigned to. It is followed into the parameters of the script's own functions, through their results, through globals, and into imported scripts the import resolver can supply. Results that cannot contain it are not sensitive: `len`, `instr`, `contains`, `startswith`, `endswith`, `has`, `isnull`, `typeof`, comparisons, `and`, `or` and `not`. Assigning a clean value makes a variable clean again. If only some branches or loop rounds make a value sensitive, it counts as sensitive afterwards.

**What warns.** A sensitive value that is

- printed;
- returned by an entry function. If `EntryFunctions` is empty, every function that nothing else in the script calls counts as one;
- passed to a host function in an argument that is not in `Allowed`;
- passed to `error(...)`, whose message ends up with the host;
- passed to a function that cannot be found, for example because its import cannot be resolved.

A problem inside an imported script is reported at the `IMPORT` line, and the message gives the line in the imported script.

**Limits.** The check reads code as written; it is advice, not a security boundary.

- It only knows about values from the source functions. A key typed into the script, read from a file or contained in a web response is not followed. What a host function returns counts as clean, whatever it was given.
- It does not see a value that is revealed bit by bit through tests, such as `if left(token, 1) = "a" then print "a"`, or one that turns up in the text of a runtime error, such as a missing map key.
- It does not check where an allowed argument is sent: `http_request` to any address is fine.
- An array or map is sensitive as a whole. With `cfg = {"url": u, "key": secret("k")}`, using `cfg["url"]` as a URL also warns; keep the key in a variable of its own.
