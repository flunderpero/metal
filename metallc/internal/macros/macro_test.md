# Macro Tests

A macro is a public function of a module whose name ends in `_macro` and whose
last parameter is a `&mut StrWriter`. A call to it, written where a declaration
or a statement goes, is replaced by the source text it writes.

Each case expands one program, `test.met`, against the modules the setup case
declares. A `module.<name>` fence is served as a file, a dotted name being a
library module, so `module.std.comp` is what `use std.comp` finds. Expanding a
call compiles and runs the macro program, and the suite supplies that
program's result directly: the `expander` fence is the text the macro writes,
`expander_error` fails the run instead, and `error` holds what expansion
reports. A case with no `error` fence expands clean.

**setup macro modules**

The modules the cases below import. `hello_macro` writes a `greet` function,
`param_macro` writes back the number it is passed, `no_macro_funs_macro`
declares nothing public, and `describe_macro` takes a `comp.Type` from
`std.comp`.

```metall
```

```module.hello_macro
pub fun apply(sw &mut StrWriter) void {
    sw.write("fun greet() void { DebugIntern.print_str(\"hi\") }")
}
```

```module.no_macro_funs_macro
-- A private writer function is a helper, not a macro.
fun helper(sw &mut StrWriter) void {
    sw.write("noop")
}
```

```module.std.comp

pub struct BoolType {}
pub struct StrType {}
pub struct IntType { pub name Str pub signed Bool pub bits Int }
pub struct Field { pub name Str pub typ &Type pub is_mut Bool }
pub struct StructType { pub name Str pub fields []Field }
pub union Type = BoolType | StrType | IntType | StructType

pub fun type_of<T>() Type {
    panic("comp.type_of must only be used as a macro argument")
}
```

```module.other

pub struct Thing {
    pub n Int
}
```

```module.describe_macro

use std.comp

pub fun describe(info comp.Type, sw &mut StrWriter) void {
    sw.write("fun described() void { }")
}
```

```module.param_macro
pub fun apply(n Int, sw &mut StrWriter) void {
    sw.write("fun value() Int { ")
    sw.write(n)
    sw.write(" }")
}
```

## Errors

**A macro module must declare at least one macro function**

`helper` takes a `&mut StrWriter` but is private, and a private writer function
is an ordinary helper. The `_macro` ending is what turns calls into expansions,
so a module carrying that name with nothing to call is reported at the module
itself rather than at each call that fails to find a macro.

```metall
use local.no_macro_funs_macro

fun main() void {}
```

```error
local/no_macro_funs_macro.met:2:1: macro modules must contain at least one macro function
    -- A private writer function is a helper, not a macro.
    fun helper(sw &mut StrWriter) void {
    ^
        sw.write("noop")
    }
    ^
```

**A call at the top level must be a macro call**

`foo()` stands beside the declarations of `test.met`, where only an expansion
may stand. The same call inside a function body is an ordinary statement.

```metall
fun foo() void {}

foo()

fun main() void {}
```

```error
test.met:3:1: only macro calls are allowed at the top level
    
    foo()
    ^^^^^
```

**Any other statement at the top level must be a macro call too**

A macro call is written like any other statement, so a statement is taken
wherever one could begin a macro's name. `x` and `a.b` are not calls at all,
and neither is anything a program may write beside its declarations.

```metall
x

a.b

fun main() void {}
```

```error
test.met:1:1: only macro calls are allowed at the top level
    x
    ^
    

test.met:3:1: only macro calls are allowed at the top level
    
    a.b
    ^^^
```

**A macro cannot write a `use`**

Imports are resolved before any macro runs, and nothing resolves them again,
so an import that appears in what one writes would never be looked up. It is
reported at the call, the only place the author can act on.

```metall
use local.hello_macro

hello_macro.apply()

fun main() void {}
```

```expander
use std.list
```

```error
test.met:3:1: a macro cannot write `use`: imports are resolved before it runs
    
    hello_macro.apply()
    ^^^^^^^^^^^^^^^^^^^
```

**A macro cannot write a `#if`, at any depth**

`#if` is eliminated before any macro runs, so one that appears in what a macro
writes would reach the stages after it unresolved. Here it is inside a
function the macro writes rather than beside it, and is still reported.

```metall
use local.hello_macro

hello_macro.apply()

fun main() void {}
```

```expander
fun inner() Int {
#if os.darwin
    1
#end
}
```

```error
test.met:3:1: a macro cannot write `#if`: conditions are resolved before it runs
    
    hello_macro.apply()
    ^^^^^^^^^^^^^^^^^^^
```

**A name the macro module does not declare is reported at the call**

`hello_macro` declares `apply` and nothing else, so `hello_macro.nope()` names
no macro. The name is looked up in the macro module before any program is
generated, so the position is the call the author wrote and not a line of
generated source.

```metall
use local.hello_macro

hello_macro.nope()

fun main() void {}
```

```expander
```

```error
test.met:3:1: macro module hello_macro has no macro nope
    
    hello_macro.nope()
    ^^^^^^^^^^^^^^^^^^
    
```

**A macro's StrWriter parameter is not one of its arguments**

A macro is called with the arguments written plus the StrWriter it writes
into, so it declares one parameter more than the call passes. `apply` declares
`sw` alone and therefore takes no arguments, and `hello_macro.apply(1)` passes
one too many.

```metall
use local.hello_macro

hello_macro.apply(1)

fun main() void {}
```

```expander
```

```error
test.met:3:1: macro apply takes 0 arguments, got 1
    
    hello_macro.apply(1)
    ^^^^^^^^^^^^^^^^^^^^
    
```

**A macro program that fails to build is reported at the call**

Expanding `hello_macro.apply()` builds and runs a program made of the macro
module plus a generated `main`. That program is not something the author wrote,
so its failure is reported at the call, quoting what the run reported.

```metall
use local.hello_macro

hello_macro.apply()

fun main() void {}
```

```expander_error
compilation failed
```

```error
test.met:3:1: macro expansion failed: compilation failed
    
    hello_macro.apply()
    ^^^^^^^^^^^^^^^^^^^
```

**A macro argument is a literal, not a binding**

The macro runs as a program of its own, which has none of `main`'s bindings, so
`x` cannot be passed even though `1` is bound to it on the line above. Only a
literal can be written into that program, and the position is the argument.

```metall
use local.param_macro

fun main() void {
    let x = 1
    param_macro.apply(x)
}
```

```expander
```

```error
test.met:5:23: macro arguments must be compile-time constants
        let x = 1
        param_macro.apply(x)
                          ^
    }
```

**Text a macro writes that does not parse is reported inside the expansion**

What the macro wrote takes the call's place, so it must parse as declarations.
The position names the file `hello_macro.met.expanded` and the offset within
the written text, so the author sees which macro produced the text and where
it went wrong.

```metall
use local.hello_macro

hello_macro.apply()

fun main() void {}
```

```expander
this is not valid metall code }{][
```

```error
local/hello_macro.met.expanded:1:6: unexpected token: <is>
    this is not valid metall code }{][
         ^^
```

## Success

**The declarations a macro writes take the call's place**

`hello_macro.apply()` is replaced by the `greet` function the macro wrote, and
`main` calls `greet` as it would any other declaration of `test.met`.

```metall
use local.hello_macro

hello_macro.apply()

fun main() void {
    greet()
}
```

```expander
fun greet() void { DebugIntern.print_str("hi") }
```

## Reflected type arguments

`comp.type_of.<T>()` names a type rather than a value, and a macro is passed
values, so the argument becomes the `comp.Type` value describing `T`: its
name, and a field for each field it declares. Only a built-in type and a type
the calling module itself declares can be described that way. Each case below
names a type outside that limit, and the message says which type and why.

**A type from another module cannot be described**

`Holder` is declared here, but its field `borrowed` has the type `other.Thing`,
which belongs to another module. The position is that field's type, so a struct
with many fields names the one that cannot be described.

```metall
use std.comp
use local.describe_macro
use local.other

struct Holder {
    borrowed other.Thing
}

describe_macro.describe(comp.type_of.<Holder>())

fun main() void {}
```

```expander
```

```error
test.met:6:14: comp.type_of cannot describe other.Thing: it describes built-in types and types the calling module declares
    struct Holder {
        borrowed other.Thing
                 ^^^^^^^^^^^
    }
```

**A generic type cannot be described**

Describing `Box<Int>` would mean substituting `Int` for `T` through every
field, so a generic type is not described at all. The position is `Box<Int>`
inside the `type_of` call.

```metall
use std.comp
use local.describe_macro

struct Box<T> {
    v T
}

describe_macro.describe(comp.type_of.<Box<Int>>())

fun main() void {}
```

```expander
```

```error
test.met:8:39: comp.type_of cannot describe Box: it is a generic type
    
    describe_macro.describe(comp.type_of.<Box<Int>>())
                                          ^^^^^^^
```

**An unknown type name cannot be described**

`test.met` declares no type named `Nowhere`, so there is nothing to describe.
The message is reported at the type argument, not at the macro call around it.

```metall
use std.comp
use local.describe_macro

describe_macro.describe(comp.type_of.<Nowhere>())

fun main() void {}
```

```expander
```

```error
test.met:4:39: comp.type_of cannot describe Nowhere: no type of that name is declared here
    
    describe_macro.describe(comp.type_of.<Nowhere>())
                                          ^^^^^^^
```

**Only a named type can be described**

A described type carries a name, and `[]Int` is a slice written in place with
no name to carry. Built-in types and the structs, unions and enums the calling
module declares are the named types `comp.type_of` accepts.

```metall
use std.comp
use local.describe_macro

describe_macro.describe(comp.type_of.<[]Int>())

fun main() void {}
```

```expander
```

```error
test.met:4:39: comp.type_of describes named types only
    
    describe_macro.describe(comp.type_of.<[]Int>())
                                          ^^^^^
```

**A type that holds itself cannot be described**

A `Chain` holds a `Chain`, and describing one would describe its `next` field,
whose type is a `Chain` to be described again, forever. A `Pair` holds two
`Leaf`s side by side, which is no cycle, so only `Chain` is reported, where its
field names it again.

```metall
use std.comp
use local.describe_macro

struct Leaf {
    n Int
}

struct Pair {
    left Leaf
    right Leaf
}

struct Chain {
    next Chain
}

describe_macro.describe(comp.type_of.<Pair>())
describe_macro.describe(comp.type_of.<Chain>())

fun main() void {}
```

```expander
```

```error
test.met:14:10: comp.type_of cannot describe Chain: it holds itself
    struct Chain {
        next Chain
             ^^^^^
    }
```
