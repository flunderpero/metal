# Lifetime Tests

**stack ref escapes**

```metall
let x = {
    let y = 123
    &y
}
```

```error
test.met:3:5: reference escaping its allocation scope (via block result)
        let y = 123
        &y
        ^^
    }
```

**assign ref to outer**

```metall
{
    mut x = 123
    mut y = &x
    {
        mut z = 123
        y = &z
    }
}
```

```error
test.met:6:13: reference escaping its allocation scope (via mutation of outer variable)
            mut z = 123
            y = &z
                ^^
        }
```

**nested block escape**

```metall
{
    mut x = 123
    mut y = &x
    {
        mut z = 123
        {
            y = &z
        }
    }
}
```

```error
test.met:7:17: reference escaping its allocation scope (via mutation of outer variable)
            {
                y = &z
                    ^^
            }
```

**deref assign escapes**

```metall
{
    mut x = 123
    mut y = &x
    mut z = &mut y
    {
      mut w = 456
      z.* = &w
    }
}
```

```error
test.met:7:13: reference escaping its allocation scope (via deref assignment)
          mut w = 456
          z.* = &w
                ^^
        }
```

**deref assign multi-level escape**

```metall
{
    mut x = 123
    mut y = &x
    {
        mut z = 456
        mut w = &mut y
        {
            mut v = 789
            w.* = &v
        }
    }
}
```

```error
test.met:9:19: reference escaping its allocation scope (via deref assignment)
                mut v = 789
                w.* = &v
                      ^^
            }
```

**deref assign escapes from any block below the pointer's scope**

```metall
{
    mut sink = &0
    let pp = &mut sink
    {
        mut local = 777
        { pp.* = &local }
    }
}
```

```error
test.met:6:18: reference escaping its allocation scope (via deref assignment)
            mut local = 777
            { pp.* = &local }
                     ^^^^^^
        }
```

**valid same scope ref**

```metall
{
    mut x = 123
    mut y = &x
    mut z = 456
    y = &z
}
```

```error
```

**valid outer ref to inner**

```metall
{
    mut x = 123
    let r = {
        mut y = &x
        y
    }
}
```

```error
```

**when branch escapes to outer**

```metall
{
    mut x = 123
    mut y = &x
    when {
        case true:
            mut z = 456
            y = &z
        else:
    }
}
```

```error
test.met:7:17: reference escaping its allocation scope (via mutation of outer variable)
                mut z = 456
                y = &z
                    ^^
            else:
```

**when branch merge no escape**

```metall
{
    mut x = 123
    mut y = &x
    mut z = 456
    when {
        case true:
            y = &z
        else:
    }
}
```

```error
```

**deref assign through ref chain escapes**

```metall
{
    mut x = 123
    mut y = &x
    mut z = &mut y
    {
        mut w = 456
        z.* = &w
    }
}
```

```error
test.met:7:15: reference escaping its allocation scope (via deref assignment)
            mut w = 456
            z.* = &w
                  ^^
        }
```

**field write escapes**

```metall
{
    struct Foo { one &Int }
    mut x = 123
    mut y = Foo(&x)
    {
        mut z = 456
        y.one = &z
    }
}
```

```error
test.met:7:17: reference escaping its allocation scope (via mutation of outer variable)
            mut z = 456
            y.one = &z
                    ^^
        }
```

**valid field write**

```metall
{
    struct Foo { one &Int }
    mut x = 123
    mut y = 456
    mut z = Foo(&x)
    z.one = &y
}
```

```error
```

**return ref to local**

```metall
{
    fun foo() &Int {
        mut x = 42
        &x
    }
}
```

```error
test.met:4:9: reference escaping its allocation scope (via block result)
            mut x = 42
            &x
            ^^
        }
```

**return expr ref to local**

```metall
{
    fun foo() &Int {
        mut x = 42
        return &x
    }
}
```

```error
test.met:4:16: reference escaping its allocation scope (via return)
            mut x = 42
            return &x
                   ^^
        }
```

**escape via return in if branch**

```metall
{
    fun foo(a &Int) &Int {
        mut x = 42
        if true { return &x }
        a
    }
}
```

```error
test.met:4:26: reference escaping its allocation scope (via return)
            mut x = 42
            if true { return &x }
                             ^^
            a
```

**ref of field escapes**

```metall
{
    struct Foo { one Int }
    let y = {
        let x = Foo(42)
        &x.one
    }
}
```

```error
test.met:5:9: reference escaping its allocation scope (via block result)
            let x = Foo(42)
            &x.one
            ^^^^^^
        }
```

**ref of nested field escapes**

```metall
{
    struct Bar { one Int }
    struct Foo { bar Bar }
    let y = {
        let x = Foo(Bar(1))
        &x.bar.one
    }
}
```

```error
test.met:6:9: reference escaping its allocation scope (via block result)
            let x = Foo(Bar(1))
            &x.bar.one
            ^^^^^^^^^^
        }
```

**ref of index escapes**

```metall
{
    let y = {
        let @a = Arena()
        let x = @a.slice.<Int>(5, 0)
        &x[0]
    }
}
```

```error
test.met:5:9: reference escaping its allocation scope (via block result)
            let x = @a.slice.<Int>(5, 0)
            &x[0]
            ^^^^^
        }
    trace:
      test.met:3:18: arena created here
                let @a = Arena()
                         ^^^^^^^
      test.met:3:9: stored into `@a` here
                let @a = Arena()
                ^^^^^^^^^^^^^^^^
      test.met:4:9: stored into `x` here
                let x = @a.slice.<Int>(5, 0)
                ^^^^^^^^^^^^^^^^^^^^^^^^^^^^
      test.met:5:9: escapes here
                &x[0]
                ^^^^^
```

**array fill carrying a borrow escapes**

`[N of &y]` copies the borrow into every element, so the array carries `y`'s
borrow and cannot outlive it.

```metall
let x = {
    let y = 123
    [2 of &y]
}
```

```error
test.met:3:11: reference escaping its allocation scope (via block result)
        let y = 123
        [2 of &y]
              ^^
    }
```

**array construction subslice cannot escape its scope**

A `[N of v]` array is a fresh stack value, so a slice into it must not outlive
the scope that built it (unlike an immutable array literal, which is promoted to
a global).

```metall
let x = {
    [3 of Int(0)][..]
}
```

```error
test.met:2:5: reference escaping its allocation scope (via block result)
    let x = {
        [3 of Int(0)][..]
        ^^^^^^^^^^^^^^^^^
    }
```

**deref on rhs escapes**

```metall
{
    mut x = 0
    mut y = &x
    {
        mut z = 456
        mut w = &z
        mut v = &w
        y = v.*
    }
}
```

```error
test.met:6:17: reference escaping its allocation scope (via mutation of outer variable)
            mut z = 456
            mut w = &z
                    ^^
            mut v = &w
    trace:
      test.met:6:17: borrowed here
                mut w = &z
                        ^^
      test.met:6:9: stored into `w` here
                mut w = &z
                ^^^^^^^^^^
      test.met:7:9: stored into `v` here
                mut v = &w
                ^^^^^^^^^^
      test.met:8:9: escapes here
                y = v.*
                ^^^^^^^
```

**call returns ref to local**

```metall
{
    fun identity(a &Int) &Int { a }
    let x = {
        let y = 42
        identity(&y)
    }
    x
}
```

```error
test.met:5:18: reference escaping its allocation scope (via block result)
            let y = 42
            identity(&y)
                     ^^
        }
```

**transitive call returns ref to local**

```metall
{
    fun identity(a &Int) &Int { a }
    fun foo(a &Int) &Int { identity(a) }
    let x = {
        let y = 42
        foo(&y)
    }
    x
}
```

```error
test.met:6:13: reference escaping its allocation scope (via block result)
            let y = 42
            foo(&y)
                ^^
        }
```

**ref into a slice parameter does not escape**

A slice carries a pointer to its data, which the caller owns, so a reference into
a slice parameter is bounded by the caller and may be returned.

```metall
{
    fun first_ref(s []Int) &Int { &s[0] }
}
```

```error
```

**ref into an array parameter escapes**

An array parameter is passed by value, so its elements live in the callee's copy.
A reference into them cannot outlive the call.

```metall
{
    fun first_ref(a [3]Int) &Int { &a[0] }
}
```

```error
test.met:2:36: reference escaping its allocation scope (via block result)
    {
        fun first_ref(a [3]Int) &Int { &a[0] }
                                       ^^^^^
    }
```

**call returns struct with ref to local**

```metall
{
    struct Wrapper { one &Int }
    fun foo(a &Int) Wrapper { Wrapper(a) }
    let x = {
        let y = 42
        foo(&y)
    }
    x
}
```

```error
test.met:6:13: reference escaping its allocation scope (via block result)
            let y = 42
            foo(&y)
                ^^
        }
```

**nested struct construction ref escapes**

```metall
{
    struct Foo { one &Int }
    struct Bar { one Foo }
    let x = {
        let y = 42
        Bar(Foo(&y))
    }
    x
}
```

```error
test.met:6:17: reference escaping its allocation scope (via block result)
            let y = 42
            Bar(Foo(&y))
                    ^^
        }
```

**a ref field read out of a block carries the struct's borrow with it**

```metall
{
    struct Wrapper { one &Int }
    let x = {
        let y = 42
        let z = Wrapper(&y)
        z.one
    }
    x
}
```

```error
test.met:5:25: reference escaping its allocation scope (via block result)
            let y = 42
            let z = Wrapper(&y)
                            ^^
            z.one
    trace:
      test.met:5:25: borrowed here
                let z = Wrapper(&y)
                                ^^
      test.met:5:9: stored into `z` here
                let z = Wrapper(&y)
                ^^^^^^^^^^^^^^^^^^^
      test.met:6:9: escapes here
                z.one
                ^^^^^
```

**a ref field read through a reference to the struct still carries the borrow**

```metall
{
    struct Wrapper { one &Int }
    let x = {
        let y = 42
        let z = Wrapper(&y)
        let w = &z
        w.one
    }
    x
}
```

```error
test.met:5:25: reference escaping its allocation scope (via block result)
            let y = 42
            let z = Wrapper(&y)
                            ^^
            let w = &z
    trace:
      test.met:5:25: borrowed here
                let z = Wrapper(&y)
                                ^^
      test.met:5:9: stored into `z` here
                let z = Wrapper(&y)
                ^^^^^^^^^^^^^^^^^^^
      test.met:6:9: stored into `w` here
                let w = &z
                ^^^^^^^^^^
      test.met:7:9: escapes here
                w.one
                ^^^^^
```

**a ref field two structs deep still carries the borrow**

```metall
{
    struct Foo { one &Int }
    struct Bar { one Foo }
    let x = {
        let y = 42
        let z = Bar(Foo(&y))
        let w = &z
        w.one.one
    }
    x
}
```

```error
test.met:6:25: reference escaping its allocation scope (via block result)
            let y = 42
            let z = Bar(Foo(&y))
                            ^^
            let w = &z
    trace:
      test.met:6:25: borrowed here
                let z = Bar(Foo(&y))
                                ^^
      test.met:6:9: stored into `z` here
                let z = Bar(Foo(&y))
                ^^^^^^^^^^^^^^^^^^^^
      test.met:7:9: stored into `w` here
                let w = &z
                ^^^^^^^^^^
      test.met:8:9: escapes here
                w.one.one
                ^^^^^^^^^
```

**field read after reassign escapes**

```metall
{
    struct Wrapper { one &Int }
    let x = 1
    mut y = Wrapper(&x)
    let z = {
        let w = 42
        y = Wrapper(&w)
        y.one
    }
}
```

```error
test.met:7:21: reference escaping its allocation scope (via mutation of outer variable)
            let w = 42
            y = Wrapper(&w)
                        ^^
            y.one
```

**heap alloc escapes**

```metall
{
    struct Foo { one Str }
    let x = {
        let @myalloc = Arena()
        @myalloc.new.<Foo>(Foo("hello"))
    }
    x
}
```

```error
test.met:5:9: reference escaping its allocation scope (via block result)
            let @myalloc = Arena()
            @myalloc.new.<Foo>(Foo("hello"))
            ^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^
        }
    trace:
      test.met:4:24: arena created here
                let @myalloc = Arena()
                               ^^^^^^^
      test.met:4:9: stored into `@myalloc` here
                let @myalloc = Arena()
                ^^^^^^^^^^^^^^^^^^^^^^
      test.met:5:9: escapes here
                @myalloc.new.<Foo>(Foo("hello"))
                ^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^
```

**heap alloc slice escapes**

```metall
{
    let x = {
        let @myalloc = Arena()
        unsafe @myalloc.slice_uninit.<Int>(5)
    }
    x
}
```

```error
test.met:4:16: reference escaping its allocation scope (via block result)
            let @myalloc = Arena()
            unsafe @myalloc.slice_uninit.<Int>(5)
                   ^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^
        }
    trace:
      test.met:3:24: arena created here
                let @myalloc = Arena()
                               ^^^^^^^
      test.met:3:9: stored into `@myalloc` here
                let @myalloc = Arena()
                ^^^^^^^^^^^^^^^^^^^^^^
      test.met:4:16: escapes here
                unsafe @myalloc.slice_uninit.<Int>(5)
                       ^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^
```

**valid heap alloc through param**

```metall
{
    struct Foo { one Str }
    fun foo(@a Arena) &Foo { @a.new.<Foo>(Foo("hello")) }
    let @a = Arena()
    let x = foo(@a)
}
```

```error
```

**heap alloc nested escape**

```metall
{
    struct Foo { one Str }
    let @youralloc = Arena()
    let x = {
        let @myalloc = Arena()
        @myalloc.new.<Foo>(Foo("hello"))
    }
    x
}
```

```error
test.met:6:9: reference escaping its allocation scope (via block result)
            let @myalloc = Arena()
            @myalloc.new.<Foo>(Foo("hello"))
            ^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^
        }
    trace:
      test.met:5:24: arena created here
                let @myalloc = Arena()
                               ^^^^^^^
      test.met:5:9: stored into `@myalloc` here
                let @myalloc = Arena()
                ^^^^^^^^^^^^^^^^^^^^^^
      test.met:6:9: escapes here
                @myalloc.new.<Foo>(Foo("hello"))
                ^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^
```

**aliased inner allocator heap alloc escapes**

`@alias` names the same arena as `@inner`, so a value allocated through it dies
with `@inner` and cannot reach the outer binding `x`.

```metall
{
    struct Foo { one Str }
    let @outer = Arena()
    let x = {
        let @inner = Arena()
        let @alias = @inner
        @alias.new.<Foo>(Foo("hello"))
    }
}
```

```error
test.met:7:9: reference escaping its allocation scope (via block result)
            let @alias = @inner
            @alias.new.<Foo>(Foo("hello"))
            ^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^
        }
    trace:
      test.met:5:22: arena created here
                let @inner = Arena()
                             ^^^^^^^
      test.met:5:9: stored into `@inner` here
                let @inner = Arena()
                ^^^^^^^^^^^^^^^^^^^^
      test.met:6:9: stored into `@alias` here
                let @alias = @inner
                ^^^^^^^^^^^^^^^^^^^
      test.met:7:9: escapes here
                @alias.new.<Foo>(Foo("hello"))
                ^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^
```

**aliased outer allocator heap alloc valid**

`@alias` names `@outer`, so the value lives as long as `@outer` and may reach
the outer binding `x`.

```metall
{
    struct Foo { one Str }
    let @outer = Arena()
    let x = {
        let @alias = @outer
        @alias.new.<Foo>(Foo("hello"))
    }
}
```

```error
```

**aliased param allocator heap alloc valid**

`@b` names the caller's arena `@a`, so a value allocated through it outlives the
call and may be returned.

```metall
{
    struct Foo { one Str }
    fun foo(@a Arena) &Foo {
        let @b = @a
        @b.new.<Foo>(Foo("hello"))
    }
    let @a = Arena()
    let x = foo(@a)
}
```

```error
```

**heap alloc ref assignment escapes**

```metall
{
    struct Foo { one Str }
    fun foo(@a Arena) &Foo { @a.new.<Foo>(Foo("hello")) }
    fun identity(a &Foo) &Foo { a }
    let x = {
        let @a = Arena()
        let y = foo(@a)
        let z = y
        identity(z)
    }
    x
}
```

```error
test.met:9:9: reference escaping its allocation scope (via block result)
            let z = y
            identity(z)
            ^^^^^^^^^^^
        }
    trace:
      test.met:6:18: arena created here
                let @a = Arena()
                         ^^^^^^^
      test.met:6:9: stored into `@a` here
                let @a = Arena()
                ^^^^^^^^^^^^^^^^
      test.met:7:21: passed to `test.__stmt.foo` here
                let y = foo(@a)
                            ^^
      test.met:7:17: returned from `test.__stmt.foo` here
                let y = foo(@a)
                        ^^^^^^^
      test.met:7:9: stored into `y` here
                let y = foo(@a)
                ^^^^^^^^^^^^^^^
      test.met:8:9: stored into `z` here
                let z = y
                ^^^^^^^^^
      ... 2 more steps
      test.met:9:9: escapes here
                identity(z)
                ^^^^^^^^^^^
```

**heap alloc call escape**

```metall
{
    struct Foo { one Str }
    fun foo(@a Arena) &Foo { @a.new.<Foo>(Foo("hello")) }
    let x = {
        let @youralloc = Arena()
        foo(@youralloc)
    }
    x
}
```

```error
test.met:6:9: reference escaping its allocation scope (via block result)
            let @youralloc = Arena()
            foo(@youralloc)
            ^^^^^^^^^^^^^^^
        }
    trace:
      test.met:5:26: arena created here
                let @youralloc = Arena()
                                 ^^^^^^^
      test.met:5:9: stored into `@youralloc` here
                let @youralloc = Arena()
                ^^^^^^^^^^^^^^^^^^^^^^^^
      test.met:6:13: passed to `test.__stmt.foo` here
                foo(@youralloc)
                    ^^^^^^^^^^
      test.met:6:9: returned from `test.__stmt.foo` here
                foo(@youralloc)
                ^^^^^^^^^^^^^^^
      test.met:6:9: escapes here
                foo(@youralloc)
                ^^^^^^^^^^^^^^^
```

**allocator field escape**

```metall
{
    struct Foo { one Str }
    struct Bar { @myalloc Arena }
    fun foo(a Bar) &Foo {
        a.@myalloc.new.<Foo>(Foo("hello"))
    }
    let x = {
        let @myalloc = Arena()
        let y = Bar(@myalloc)
        foo(y)
    }
    x
}
```

```error
test.met:10:9: reference escaping its allocation scope (via block result)
            let y = Bar(@myalloc)
            foo(y)
            ^^^^^^
        }
    trace:
      test.met:8:24: arena created here
                let @myalloc = Arena()
                               ^^^^^^^
      test.met:8:9: stored into `@myalloc` here
                let @myalloc = Arena()
                ^^^^^^^^^^^^^^^^^^^^^^
      test.met:9:9: stored into `y` here
                let y = Bar(@myalloc)
                ^^^^^^^^^^^^^^^^^^^^^
      test.met:10:13: passed to `test.__stmt.foo` here
                foo(y)
                    ^
      test.met:10:9: returned from `test.__stmt.foo` here
                foo(y)
                ^^^^^^
      test.met:10:9: escapes here
                foo(y)
                ^^^^^^
```

**valid struct allocator**

```metall
{
    struct Foo { one Str }
    struct Bar { @myalloc Arena }
    let @myalloc = Arena()
    let x = Bar(@myalloc)
    let y = x.@myalloc.new.<Foo>(Foo("hello"))
}
```

```error
```

**nested allocator escape**

```metall
{
    struct Foo { one Str }
    struct Bar { @myalloc Arena }
    struct Baz { one Bar }
    fun foo(a Baz) &Foo {
        a.one.@myalloc.new.<Foo>(Foo("hello"))
    }
    let x = {
        let @myalloc = Arena()
        let y = Baz(Bar(@myalloc))
        foo(y)
    }
    x
}
```

```error
test.met:11:9: reference escaping its allocation scope (via block result)
            let y = Baz(Bar(@myalloc))
            foo(y)
            ^^^^^^
        }
    trace:
      test.met:9:24: arena created here
                let @myalloc = Arena()
                               ^^^^^^^
      test.met:9:9: stored into `@myalloc` here
                let @myalloc = Arena()
                ^^^^^^^^^^^^^^^^^^^^^^
      test.met:10:9: stored into `y` here
                let y = Baz(Bar(@myalloc))
                ^^^^^^^^^^^^^^^^^^^^^^^^^^
      test.met:11:13: passed to `test.__stmt.foo` here
                foo(y)
                    ^
      test.met:11:9: returned from `test.__stmt.foo` here
                foo(y)
                ^^^^^^
      test.met:11:9: escapes here
                foo(y)
                ^^^^^^
```

**make default ref escapes**

```metall
{
    struct Wrapper { one &Int }
    let @a = Arena()
    let x = {
        let local = 123
        @a.slice.<Wrapper>(3, Wrapper(&local))
    }
}
```

```error
test.met:6:39: reference escaping its allocation scope (via arena allocation)
            let local = 123
            @a.slice.<Wrapper>(3, Wrapper(&local))
                                          ^^^^^^
        }
```

**make default ref escapes immutable**

```metall
{
    struct Wrapper { one &Int }
    let @a = Arena()
    let x = {
        let local = 123
        @a.slice.<Wrapper>(3, Wrapper(&local))
    }
}
```

```error
test.met:6:39: reference escaping its allocation scope (via arena allocation)
            let local = 123
            @a.slice.<Wrapper>(3, Wrapper(&local))
                                          ^^^^^^
        }
```

**make ref default escapes**

```metall
{
    let @a = Arena()
    let x = {
        let local = 123
        @a.slice.<&Int>(3, &local)
    }
}
```

```error
test.met:5:28: reference escaping its allocation scope (via arena allocation)
            let local = 123
            @a.slice.<&Int>(3, &local)
                               ^^^^^^
        }
```

**make ref default escapes immutable**

```metall
{
    let @a = Arena()
    let x = {
        let local = 123
        @a.slice.<&Int>(3, &local)
    }
}
```

```error
test.met:5:28: reference escaping its allocation scope (via arena allocation)
            let local = 123
            @a.slice.<&Int>(3, &local)
                               ^^^^^^
        }
```

**valid shadowed ref**

```metall
{
    mut x = 123
    mut y = &x
    {
        mut z = 456
        mut y = &mut z
        y.* = 789
    }
}
```

```error
```

**if branch ref escapes**

```metall
{
    let x = 1
    let y = {
        let z = 42
        if true { &z } else { &x }
    }
}
```

```error
test.met:5:19: reference escaping its allocation scope (via block result)
            let z = 42
            if true { &z } else { &x }
                      ^^
        }
```

**call with mixed-scope refs escapes**

```metall
{
    fun foo(a &Int, b &Int) &Int { if true { a } else { b } }
    let x = 42
    let y = {
        let z = 99
        foo(&x, &z)
    }
}
```

```error
test.met:6:17: reference escaping its allocation scope (via block result)
            let z = 99
            foo(&x, &z)
                    ^^
        }
```

**valid call with same-scope refs**

```metall
{
    fun foo(a &Int, b &Int) &Int { if true { a } else { b } }
    let x = 42
    let y = 99
    let z = foo(&x, &y)
}
```

```error
```

**struct construction ref escapes**

```metall
{
    struct Wrapper { one &Int }
    let x = {
        let y = 42
        let z = Wrapper(&y)
        z
    }
    x
}
```

```error
test.met:5:25: reference escaping its allocation scope (via block result)
            let y = 42
            let z = Wrapper(&y)
                            ^^
            z
    trace:
      test.met:5:25: borrowed here
                let z = Wrapper(&y)
                                ^^
      test.met:5:9: stored into `z` here
                let z = Wrapper(&y)
                ^^^^^^^^^^^^^^^^^^^
      test.met:6:9: escapes here
                z
                ^
```

**array literal ref escapes**

```metall
{
    let x = {
        let y = 42
        let z = [&y]
        z
    }
    x
}
```

```error
test.met:4:18: reference escaping its allocation scope (via block result)
            let y = 42
            let z = [&y]
                     ^^
            z
    trace:
      test.met:4:18: borrowed here
                let z = [&y]
                         ^^
      test.met:4:9: stored into `z` here
                let z = [&y]
                ^^^^^^^^^^^^
      test.met:5:9: escapes here
                z
                ^
```

**constant array literal subslice can be returned**

```metall
fun foo() []U8 {
    [U8(1), 2, 3][..]
}
```

```error
```

**a `mut` binding of an immutable slice can be returned**

The written `[]Int` says nothing ever writes through `s`, so the array stays
the shared constant one, and the slice outlives the function like any other
slice of it. Rebinding `s` is all `mut` buys here.

```metall
fun foo() []Int {
    mut s []Int = [1, 2, 3][..]
    s
}
```

```error
```

**a `mut` binding of an immutable slice is checked again where it is assigned**

What the declaration gave `s` says nothing about what is stored into it
later. The slice of `local` ends with the function, and the assignment is
where that is reported.

```metall
fun foo() []Int {
    mut s []Int = [1, 2, 3][..]
    mut local = [4, 5, 6]
    s = local[..]
    s
}
```

```error
test.met:4:9: reference escaping its allocation scope (via block result)
        mut local = [4, 5, 6]
        s = local[..]
            ^^^^^^^^^
        s
    trace:
      test.met:4:5: stored into `s` here
            s = local[..]
            ^^^^^^^^^^^^^
      test.met:5:5: escapes here
            s
            ^
```

**a `mut` slice of an array written here cannot be returned**

`[]mut Int` says writes reach the array, so it lives in `s` and ends with
the function.

```metall
fun foo() []mut Int {
    mut s []mut Int = [1, 2, 3][..]
    s
}
```

```error
test.met:2:23: reference escaping its allocation scope (via block result)
    fun foo() []mut Int {
        mut s []mut Int = [1, 2, 3][..]
                          ^^^^^^^^^^^^^
        s
    trace:
      test.met:2:5: stored into `s` here
            mut s []mut Int = [1, 2, 3][..]
            ^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^
      test.met:3:5: escapes here
            s
            ^
```

**valid array literal ref**

```metall
{
    let x = 42
    let y = [&x]
}
```

```error
```

**index field write escapes**

```metall
{
    struct Wrapper { one &Int }
    mut x = 123
    mut y = [Wrapper(&x)]
    {
        mut z = 456
        y[0].one = &z
    }
}
```

```error
test.met:7:20: reference escaping its allocation scope (via mutation of outer variable)
            mut z = 456
            y[0].one = &z
                       ^^
        }
```

**valid index field write**

```metall
{
    struct Wrapper { one &Int }
    mut x = 123
    mut y = 456
    mut z = [Wrapper(&x)]
    z[0].one = &y
}
```

```error
```

**field index write escape**

```metall
{
    struct Foo { one [1]&mut Int }
    mut x = 123
    mut y = Foo([&mut x])
    {
        mut z = 456
        y.one[0] = &mut z
    }
}
```

```error
test.met:7:20: reference escaping its allocation scope (via mutation of outer variable)
            mut z = 456
            y.one[0] = &mut z
                       ^^^^^^
        }
```

**valid field index write**

```metall
{
    struct Foo { one [1]&mut Int }
    mut x = 123
    mut y = 456
    mut z = Foo([&mut x])
    z.one[0] = &mut y
}
```

```error
```

**valid subslice same scope**

```metall
{
    mut x = [1, 2, 3, 4, 5]
    let s = x[1..3]
    let y = s[0]
}
```

```error
```

**valid subslice to outer scope**

```metall
{
    let x = [1, 2, 3, 4, 5]
    let s = {
        x[1..3]
    }
}
```

```error
```

**valid subslice to struct's slice scope**

```metall
{
    struct Wrapper { data []Int }
    let x = [1, 2, 3, 4, 5]
    let w = Wrapper(x[..])
    let s = {
        w.data[1..3]
    }
}
```

```error
```

**valid subslice to Str slice**

```metall
{
    fun Str.as_bytes(s Str) []U8 { s.data }

    let s = {
        "test".as_bytes()[0..3]
    }
}
```

```error
```

**valid subslice to Str slice fun**

```metall
{
    fun Str.as_bytes(s Str) []U8 { s.data }

    struct Wrapper { text []U8 }

    fun Wrapper.new(s Str) Wrapper {
        let text = s.as_bytes()
        Wrapper(text[0..text.len])
    }

    let x = Wrapper.new("test")
}
```

```error
```

**valid subslice to slice wrapper slice fun**

```metall
{

    struct Wrapper { text []U8 }

    fun Wrapper.as_bytes(w Wrapper) []U8 { w.text }

    fun Wrapper.new(w Wrapper) Wrapper {
        let text = w.as_bytes()
        Wrapper(text[0..text.len])
    }

    let w = Wrapper([U8(1), 2, 3][..])
    let x = Wrapper.new(w)
}
```

```error
```

**subslice escapes scope**

```metall
{
    let s = {
        let x = [1, 2, 3, 4, 5]
        x[1..3]
    }
}
```

```error
test.met:4:9: reference escaping its allocation scope (via block result)
            let x = [1, 2, 3, 4, 5]
            x[1..3]
            ^^^^^^^
        }
```

**ref of subslice element escapes**

```metall
{
    let y = {
        mut x = [1, 2, 3, 4, 5]
        let s = x[1..3]
        &s[0]
    }
}
```

```error
test.met:4:17: reference escaping its allocation scope (via block result)
            mut x = [1, 2, 3, 4, 5]
            let s = x[1..3]
                    ^^^^^^^
            &s[0]
    trace:
      test.met:4:9: stored into `s` here
                let s = x[1..3]
                ^^^^^^^^^^^^^^^
      test.met:5:9: escapes here
                &s[0]
                ^^^^^
```

**a ref into a subslice stored in an outer variable escapes**

```metall
{
    mut outer = 0
    mut r = &outer
    {
        mut x = [1, 2, 3]
        let s = x[0..2]
        r = &s[0]
    }
}
```

```error
test.met:6:17: reference escaping its allocation scope (via mutation of outer variable)
            mut x = [1, 2, 3]
            let s = x[0..2]
                    ^^^^^^^
            r = &s[0]
    trace:
      test.met:6:9: stored into `s` here
                let s = x[0..2]
                ^^^^^^^^^^^^^^^
      test.met:7:9: escapes here
                r = &s[0]
                ^^^^^^^^^
```

**return ref to reassigned local**

```metall
{
    fun foo(a &Int) &Int {
        mut x = 1
        x = a.*
        &x
    }
    let y = 42
    let r = foo(&y)
}
```

```error
test.met:5:9: reference escaping its allocation scope (via block result)
            x = a.*
            &x
            ^^
        }
```

**return ref to reassigned heap alloc local**

```metall
{
    struct Foo { @myalloc Arena }
    fun foo(a &Foo) &Foo {
        let @youralloc = Arena()
        mut x = Foo(@youralloc)
        x = a.*
        &x
    }
    let @myalloc = Arena()
    let x = Foo(@myalloc)
    let r = foo(&x)
}
```

```error
test.met:7:9: reference escaping its allocation scope (via block result)
            x = a.*
            &x
            ^^
        }
```

**ref to local after reassign escapes**

```metall
{
    let x = {
        mut y = 1
        y = 2
        &y
    }
    x
}
```

```error
test.met:5:9: reference escaping its allocation scope (via block result)
            y = 2
            &y
            ^^
        }
```

**no escape through unused mut ref param**

```metall
{
    fun foo(a &mut Int) void { a.* = 321 }
    mut x = 123
    foo(&mut x)
}
```

```error
```

**a call that stores one argument into a field of another escapes at the call**

```metall
{
    struct Foo { one &Int }
    fun foo(a &mut Foo, b &Int) void {
        a.one = b
    }
    mut x = 42
    mut y = Foo(&mut x)
    {
        mut z = 99
        foo(&mut y, &z)
    }
}
```

```error
test.met:10:21: reference escaping its allocation scope (via mutation of outer variable)
            mut z = 99
            foo(&mut y, &z)
                        ^^
        }
```

**a write through a ref a function handed back reaches the argument**

```metall
{
    struct Foo { one &Int }
    fun identity(a &mut Foo) &mut Foo { a }
    mut x = 42
    mut y = Foo(&mut x)
    {
        mut z = 99
        let w = identity(&mut y)
        w.one = &z
    }
}
```

```error
test.met:9:17: reference escaping its allocation scope (via mutation of outer variable)
            let w = identity(&mut y)
            w.one = &z
                    ^^
        }
```

**binding the returned ref to a local does not shorten what it names**

```metall
{
    struct Foo { one &Int }
    fun identity(a &mut Foo) &mut Foo { a }
    mut x = 12742
    mut y = Foo(&mut x)
    {
        mut z = 99
        let w = identity(&mut y)
        w.one = &z
    }
}
```

```error
test.met:9:17: reference escaping its allocation scope (via mutation of outer variable)
            let w = identity(&mut y)
            w.one = &z
                    ^^
        }
```

**storing a stack ref into an arena-allocated struct escapes**

```metall
{
    struct Foo { one &Int }
    fun foo(a &mut Foo, b &Int) void { a.one = b }
    let @myalloc = Arena()
    mut x = 1
    let y = @myalloc.new.<Foo>(Foo(&mut x))
    {
        mut z = 99
        foo(y, &z)
    }
}
```

```error
test.met:9:16: reference escaping its allocation scope (via mutation of outer variable)
            mut z = 99
            foo(y, &z)
                   ^^
        }
```

**a store inside a callee declared after its caller still reaches the call site**

```metall
{
    struct Foo { one &Int }
    fun foo(a &mut Foo, b &Int) void {
        bar(a, b)
    }
    fun bar(a &mut Foo, b &Int) void {
        a.one = b
    }
    mut x = 42
    mut y = Foo(&mut x)
    {
        mut z = 99
        foo(&mut y, &z)
    }
}
```

```error
test.met:13:21: reference escaping its allocation scope (via mutation of outer variable)
            mut z = 99
            foo(&mut y, &z)
                        ^^
        }
```

**a recursive function returning void hands back no borrow**

```metall
{
    fun foo(a &Int) void { foo(a) }
    let x = 42
    foo(&x)
}
```

```error
```

**a recursive function returning Int hands back no borrow**

```metall
{
    fun foo(a &Int) Int { foo(a) }
    let x = 42
    foo(&x)
}
```

```error
```

**a call that hands back its argument is still the argument it was given**

`pick` returns what it is given, so `pick(&mut y)` is a way of naming `y`, and
depositing through it deposits into `y`. Both spellings say the same thing as
`set(&mut y, &a)` on the line above them, and all three put a borrow of `a`
into a `y` that outlives it.

```metall module
let g = 5

fun set(dst &mut &Int, src &Int) void { dst.* = src }

fun pick(p &mut &Int) &mut &Int { p }

fun through_call() &Int {
    mut a = 1
    mut y = &g
    set(pick(&mut y), &a)
    y
}

fun through_deref() &Int {
    mut a = 1
    mut y = &g
    pick(&mut y).* = &a
    y
}

fun main() void { DebugIntern.print_int(through_call().*) }
```

```error
test.met:10:23: reference escaping its allocation scope (via block result)
        mut y = &g
        set(pick(&mut y), &a)
                          ^^
        y
    trace:
      test.met:10:23: borrowed here
            set(pick(&mut y), &a)
                              ^^
      test.met:10:23: passed to `main.set` here
            set(pick(&mut y), &a)
                              ^^
      test.met:10:5: stored through a parameter of `main.set` here
            set(pick(&mut y), &a)
            ^^^^^^^^^^^^^^^^^^^^^
      test.met:11:5: escapes here
            y
            ^

test.met:17:22: reference escaping its allocation scope (via block result)
        mut y = &g
        pick(&mut y).* = &a
                         ^^
        y
    trace:
      test.met:17:22: borrowed here
            pick(&mut y).* = &a
                             ^^
      test.met:18:5: escapes here
            y
            ^
```

**a recursive function that does return an argument is caught**

`pick` returns `t` when it stops and swaps its two slices on the way, so both
parameters reach the result. It takes a second pass to see that: the first
finds only what the base case returns, and the second reads the swap through
it. `arr` dies with `leak`, so handing its slice back escapes.

```metall module
let fallback = [9, 9, 9]

fun pick(s []Int, t []Int, n Int) []Int {
    if n <= 0 { t } else { pick(t, s, n - 1) }
}

fun leak() []Int {
    let arr = [1, 2, 3]
    pick(arr[..], fallback[..], 1)
}

fun main() void { DebugIntern.print_int(leak()[0]) }
```

```error
test.met:9:10: reference escaping its allocation scope (via block result)
        let arr = [1, 2, 3]
        pick(arr[..], fallback[..], 1)
             ^^^^^^^
    }
```

**a recursive function whose only result is its own call hands nothing back**

`foo` returns what `foo` returns and nothing else, so no argument ever reaches
its result.

```metall
{
    fun foo(a &Int) &Int { foo(a) }
    let x = 42
    foo(&x)
}
```

```error
```

**a mutual recursion that only passes its arguments on stores nothing**

`foo` hands its arguments to `bar`, which hands them back to `foo`, and
neither ever writes through one. What the pair does is what the pair does, and
settling that says it does nothing, so `&z` never reaches `y`.

```metall
{
    struct Foo {
        one &Int
    }

    fun foo(a &mut Foo, b &Int) Int {
        _ = bar(a, b)
        42
    }

    fun bar(a &mut Foo, b &Int) Int {
        _ = foo(a, b)
        1337
    }

    mut x = 0
    mut y = Foo(&mut x)

    {
        mut z = 99
        foo(&mut y, &z)
    }

}
```

```error
```

**a mutual recursion that passes on its own locals is not assumed to store**

`foo` hands `bar` its own locals, never its parameters, so nothing of `y` or
`z` can reach `y` through the pair.

```metall
{
    struct Foo {
        one &Int
    }

    fun foo(a &mut Foo, b &Int) Int {
        mut local = 0
        mut tmp = Foo(&local)
        _ = bar(&mut tmp, &local)
        42
    }

    fun bar(a &mut Foo, b &Int) Int {
        _ = foo(a, b)
        1337
    }

    mut x = 0
    mut y = Foo(&mut x)

    {
        mut z = 99
        _ = bar(&mut y, &z)
    }

}
```

```error
```

**declaration order does not change what a mutual recursion is assumed to store**

`bar` is written above `foo` here. What the two do with their arguments is the
same either way round, so what is reported is the same: `foo` hands `bar` its
own locals, and nothing of `y` or `z` reaches `y`.

```metall
{
    struct Foo {
        one &Int
    }

    fun bar(a &mut Foo, b &Int) Int {
        _ = foo(a, b)
        1337
    }

    fun foo(a &mut Foo, b &Int) Int {
        mut local = 0
        mut tmp = Foo(&local)
        _ = bar(&mut tmp, &local)
        42
    }

    mut x = 0
    mut y = Foo(&mut x)

    {
        mut z = 99
        _ = bar(&mut y, &z)
    }

}
```

```error
```

**a &mut argument produced by a call still receives the store**

`identity(&mut y)` hands back a reference to `y`, so `foo` writes `&z` into `y`
exactly as if `&mut y` stood at the call.

```metall
{
    struct Foo { one &Int }
    fun identity(a &mut Foo) &mut Foo { a }
    fun foo(a &mut Foo, b &Int) void { a.one = b }

    mut x = 12742
    mut y = Foo(&mut x)
    {
        mut z = 99
        foo(identity(&mut y), &z)
    }
}
```

```error
test.met:10:31: reference escaping its allocation scope (via mutation of outer variable)
            mut z = 99
            foo(identity(&mut y), &z)
                                  ^^
        }
```

**multi-level deref mutation escapes**

```metall
{
    struct Foo { one &Int }
    mut x = 12742
    mut y = Foo(&mut x)
    mut z = &mut y
    mut w = &mut z
    {
        mut a = 99
        mut b = Foo(&mut a)
        w.*.* = b
    }
}
```

```error
test.met:9:21: reference escaping its allocation scope (via deref assignment)
            mut a = 99
            mut b = Foo(&mut a)
                        ^^^^^^
            w.*.* = b
    trace:
      test.met:9:21: borrowed here
                mut b = Foo(&mut a)
                            ^^^^^^
      test.met:9:9: stored into `b` here
                mut b = Foo(&mut a)
                ^^^^^^^^^^^^^^^^^^^
      test.met:10:9: escapes here
                w.*.* = b
                ^^^^^^^^^
```

**deref field ref mutation escapes**

```metall
{
    struct Foo { one &mut &Int }
    mut x = 12742
    mut y = &x
    mut z = Foo(&mut y)
    {
        mut w = 99
        z.one.* = &w
    }
}
```

```error
test.met:8:19: reference escaping its allocation scope (via deref assignment)
            mut w = 99
            z.one.* = &w
                      ^^
        }
```

**field overwrite doesn't mask escape**

```metall
{
    struct Foo {
        one Str
        two &Int
    }
    mut x = 12742
    mut y = Foo("hello", &x)
    {
        mut z = 99
        y.two = &z
        y.one = "bye"
    }
}
```

```error
test.met:10:17: reference escaping its allocation scope (via mutation of outer variable)
            mut z = 99
            y.two = &z
                    ^^
            y.one = "bye"
```

**for loop ref escapes**

```metall
{
    mut x = 0
    mut y = &x
    for {
        mut z = 99
        y = &z
        break
    }
}
```

```error
test.met:6:13: reference escaping its allocation scope (via mutation of outer variable)
            mut z = 99
            y = &z
                ^^
            break
```

**method ref escapes via return**

```metall
{
    struct Foo { }
    fun Foo.escape(f Foo, a &Int) &Int { a }
    fun bar(t Foo) &Int {
        let a = 42
        t.escape(&a)
    }
    let r = {
        let f = Foo()
        bar(f)
    }
    r
}
```

```error
test.met:6:18: reference escaping its allocation scope (via block result)
            let a = 42
            t.escape(&a)
                     ^^
        }
```

**for-in ref to binding escapes via outer assignment**

```metall
{
    mut x = 0
    mut r = &x
    for i in 0..10 {
        r = &i
    }
}
```

```error
test.met:5:13: reference escaping its allocation scope (via mutation of outer variable)
        for i in 0..10 {
            r = &i
                ^^
        }
```

**for-in slice ref to element escapes via outer assignment**

```metall
{
    mut x = 0
    mut r = &x
    for v in [1, 2, 3] {
        r = &v
    }
}
```

```error
test.met:5:13: reference escaping its allocation scope (via mutation of outer variable)
        for v in [1, 2, 3] {
            r = &v
                ^^
        }
```

**for-in index binding ref escapes via outer assignment**

The index counts the iterations of this loop, so it is gone once the loop
ends, exactly like the element beside it.

```metall
{
    mut x = 0
    mut r = &x
    for v, i in [1, 2, 3] {
        r = &i
    }
}
```

```error
test.met:5:13: reference escaping its allocation scope (via mutation of outer variable)
        for v, i in [1, 2, 3] {
            r = &i
                ^^
        }
```

**for &x binding stored into a same-scope variable does not escape**

A `for &x` binding points into the storage the loop iterates, so it is only an
escape when it leaves that storage's scope. The array literal and `r` are both
created in this block, so `r` cannot be read after the elements are gone.

```metall
{
    mut r = &0
    for &x in [1, 2, 3] {
        r = x
    }
}
```

```error
```

**for &mut x binding stored into a same-scope variable does not escape**

`r` and the array the slice `s` covers are declared in the same block, so
storing an element reference into `r` leaves it pointing at live storage.

```metall
{
    mut arr = [1, 2, 3]
    let s = arr[..]
    mut r = &mut s[0]
    for &mut x in s {
        r = x
    }
}
```

```error
```

**for &x binding over a slice parameter can be returned**

The elements live in the caller's storage behind the slice parameter, so an
element reference outlives the call.

```metall
{
    fun first(s []Int, fb &Int) &Int {
        for &x in s {
            return x
        }
        fb
    }
}
```

```error
```

**for &x binding stored into a same-scope struct field does not escape**

`b` and the array literal die together at the end of the block, so `b.p` can
never be read after the elements it points at are gone.

```metall
{
    struct Box { p &Int }
    mut b = Box(&0)
    for &x in [1, 2, 3] {
        b.p = x
    }
}
```

```error
```

**for &x binding stored from a nested block into a same-scope variable does not escape**

A nested block around the write does not shorten the array literal's life: it
and `r` still share the enclosing block.

```metall
{
    mut r = &0
    for &x in [1, 2, 3] {
        { r = x }
    }
}
```

```error
```

**for &x binding used only inside the loop is fine**

```metall
{
    mut sum = 0
    for &x in [1, 2, 3] {
        sum = sum + x.*
    }
}
```

```error
```

**for &mut x writing through the ref inside the loop is fine**

```metall
{
    mut arr = [1, 2, 3]
    for &mut x in arr[..] {
        x.* = 9
    }
}
```

```error
```

**for &x binding deref-assigned into a same-scope variable does not escape**

`pp` points at `sink`, which shares the block with the array literal, so the
deref-assign writes a reference into storage that dies at the same moment.

```metall
{
    mut sink = &0
    let pp = &mut sink
    for &x in [1, 2, 3] {
        pp.* = x
    }
}
```

```error
```

**for &x binding deref-assigned from a nested block into a same-scope variable does not escape**

The write still lands in `sink`, which shares the block with the array literal.

```metall
{
    mut sink = &0
    let pp = &mut sink
    for &x in [1, 2, 3] {
        { pp.* = x }
    }
}
```

```error
```

**for &x ref to an element field stored into a same-scope variable does not escape**

A reference to a field of an element points into the same array literal, which
shares the block with `r`.

```metall
{
    struct P { a Int }
    mut r = &0
    for &p in [P(1), P(2)] {
        r = &p.a
    }
}
```

```error
```

**for &x ref to an element field of a slice parameter can be returned**

The field sits inside an element of the caller's array, so the reference
outlives the call just as a reference to the whole element does.

```metall
{
    struct P { a Int }
    fun first(ps []P, fb &Int) &Int {
        for &p in ps {
            return &p.a
        }
        fb
    }
}
```

```error
```

**for &mut x writing through a field of the ref is fine**

```metall
{
    struct P { a Int }
    mut ps = [P(1), P(2)]
    for &mut p in ps[..] {
        p.a = p.a + 1
    }
}
```

```error
```

**for &mut x over a mutable array stored into a same-scope variable does not escape**

`arr` and `r` are declared in the same block, so `r` can only be read while the
elements are alive.

```metall
{
    mut arr = [1, 2, 3]
    mut r = &mut arr[0]
    for &mut x in arr {
        r = x
    }
}
```

```error
```

**for &mut x over a mutable array writing through the ref is fine**

```metall
{
    mut arr = [1, 2, 3]
    for &mut x in arr {
        x.* = x.* + 1
    }
}
```

```error
```

**for &x binding stored into a variable outside the iterand's scope escapes**

The elements the binding points at die with the nested block, so storing one
into a variable the block does not own leaves a dangling reference behind.

```metall
{
    mut r = &0
    {
        for &x in [1, 2, 3] {
            r = x
        }
    }
}
```

```error
test.met:4:9: reference escaping its allocation scope (via mutation of outer variable)
        {
            for &x in [1, 2, 3] {
            ^
                r = x
            }
            ^
        }
    trace:
      test.met:4:9: borrowed here
                for &x in [1, 2, 3] {
                ^
                    r = x
                }
                ^
      test.met:4:9: stored into `x` here
                for &x in [1, 2, 3] {
                ^
                    r = x
                }
                ^
      test.met:5:13: escapes here
                    r = x
                    ^^^^^
```

**for &x binding over a function-local array escapes via return**

```metall
{
    fun first(fb &Int) &Int {
        let s = [1, 2, 3]
        for &x in s[..] {
            return x
        }
        fb
    }
}
```

```error
test.met:4:19: reference escaping its allocation scope (via return)
            let s = [1, 2, 3]
            for &x in s[..] {
                      ^^^^^
                return x
    trace:
      test.met:4:9: borrowed here
                for &x in s[..] {
                ^
                    return x
                }
                ^
      test.met:4:9: stored into `x` here
                for &x in s[..] {
                ^
                    return x
                }
                ^
      test.met:5:20: escapes here
                    return x
                           ^
```

**for &x binding deref-assigned into a variable outside the iterand's scope escapes**

```metall
{
    mut sink = &0
    let pp = &mut sink
    {
        for &x in [1, 2, 3] {
            pp.* = x
        }
    }
}
```

```error
test.met:5:9: reference escaping its allocation scope (via deref assignment)
        {
            for &x in [1, 2, 3] {
            ^
                pp.* = x
            }
            ^
        }
    trace:
      test.met:5:9: borrowed here
                for &x in [1, 2, 3] {
                ^
                    pp.* = x
                }
                ^
      test.met:5:9: stored into `x` here
                for &x in [1, 2, 3] {
                ^
                    pp.* = x
                }
                ^
      test.met:6:13: escapes here
                    pp.* = x
                    ^^^^^^^^
```

**match arm ref escapes via result**

```metall
{
    union Foo = Int | Bool
    let x = 1
    let y = {
        let z = 42
        let u = Foo(z)
        match u {
            case Int: &z
            case Bool: &x
        }
    }
}
```

```error
test.met:8:23: reference escaping its allocation scope (via block result)
            match u {
                case Int: &z
                          ^^
                case Bool: &x
    trace:
      test.met:8:23: borrowed here
                    case Int: &z
                              ^^
      test.met:7:9: escapes here
                match u {
                ^
                    case Int: &z
                    case Bool: &x
                }
                ^
```

**match with else ref escapes via result**

```metall
{
    union Foo = Int | Bool
    let x = 1
    let y = {
        let z = 42
        let u = Foo(z)
        match u {
            case Int: &x
            else: &z
        }
    }
}
```

```error
test.met:9:19: reference escaping its allocation scope (via block result)
                case Int: &x
                else: &z
                      ^^
            }
    trace:
      test.met:9:19: borrowed here
                    else: &z
                          ^^
      test.met:7:9: escapes here
                match u {
                ^
                    case Int: &x
                    else: &z
                }
                ^
```

**a binding carries the borrow of a union a call built**

```metall
{
    struct Wrapper { one &Int }
    union Holder = Wrapper | Int
    fun make(r &Int) Holder { Holder(Wrapper(r)) }
    let x = 42
    let y = {
        let z = 99
        let h = make(&z)
        match h {
            case Wrapper w: w.one
            case Int: &x
        }
    }
}
```

```error
test.met:8:22: reference escaping its allocation scope (via block result)
            let z = 99
            let h = make(&z)
                         ^^
            match h {
    trace:
      test.met:8:22: borrowed here
                let h = make(&z)
                             ^^
      test.met:8:22: passed to `test.__stmt.make` here
                let h = make(&z)
                             ^^
      test.met:8:17: returned from `test.__stmt.make` here
                let h = make(&z)
                        ^^^^^^^^
      test.met:8:9: stored into `h` here
                let h = make(&z)
                ^^^^^^^^^^^^^^^^
      test.met:10:29: bound to `w` here
                    case Wrapper w: w.one
                                    ^^^^^
      test.met:9:9: escapes here
                match h {
                ^
                    case Wrapper w: w.one
                    case Int: &x
                }
                ^
```

**a binding carries the borrow of a union built in place**

```metall
{
    struct Wrapper { one &Int }
    union Holder = Wrapper | Bool
    let x = 42
    let y = {
        let z = 99
        let h = Holder(Wrapper(&z))
        match h {
            case Wrapper w: w.one
            case Bool: &x
        }
    }
}
```

```error
test.met:7:32: reference escaping its allocation scope (via block result)
            let z = 99
            let h = Holder(Wrapper(&z))
                                   ^^
            match h {
    trace:
      test.met:7:32: borrowed here
                let h = Holder(Wrapper(&z))
                                       ^^
      test.met:7:24: wrapped into a union here
                let h = Holder(Wrapper(&z))
                               ^^^^^^^^^^^
      test.met:7:9: stored into `h` here
                let h = Holder(Wrapper(&z))
                ^^^^^^^^^^^^^^^^^^^^^^^^^^^
      test.met:9:29: bound to `w` here
                    case Wrapper w: w.one
                                    ^^^^^
      test.met:8:9: escapes here
                match h {
                ^
                    case Wrapper w: w.one
                    case Bool: &x
                }
                ^
```

**match ref to non-ref binding escapes**

```metall
{
    union Foo = Int | Bool
    let x = 1
    let y = {
        let u = Foo(42)
        match u {
            case Int n: &n
            case Bool: &x
        }
    }
}
```

```error
test.met:7:25: reference escaping its allocation scope (via block result)
            match u {
                case Int n: &n
                            ^^
                case Bool: &x
```

**a recursive function returning a ref-carrying union hands nothing back**

`foo` returns what `foo` returns, as above, and a union that can hold a borrow
changes nothing about that.

```metall
{
    struct Wrapper { one &Int }
    union Holder = Wrapper | Bool
    fun foo(h Holder) Holder { foo(h) }
    let x = {
        let y = 42
        foo(Holder(Wrapper(&y)))
    }
}
```

```error
```

**reassigning a different union while one is borrowed is not a re-tag**

`other` is not `u`. Its variant can change while `x` reads `u`'s, and where a
local is declared says nothing about which union it is.

```metall
{
    union U = Int | Bool
    mut u = U(1)
    mut other = U(2)
    match &mut u {
        case Int &mut x: {
            other = U(true)
            x.* = 7
        }
        case Bool: {}
    }
}
```

```error
```

**match binding ref assigned to outer variable**

```metall
{
    union Foo = Int | Bool
    mut x = 0
    mut r = &x
    let u = Foo(42)
    match u {
        case Int n: r = &n
        case Bool: {}
    }
}
```

```error
test.met:7:25: reference escaping its allocation scope (via mutation of outer variable)
        match u {
            case Int n: r = &n
                            ^^
            case Bool: {}
```

**match else binding ref field escapes**

```metall
{
    struct Wrapper { one &Int }
    union Holder = Int | Wrapper
    let x = 42
    let y = {
        let z = 99
        let h = Holder(Wrapper(&z))
        match h {
            case Int: &x
            else w: w.one
        }
    }
}
```

```error
test.met:7:32: reference escaping its allocation scope (via block result)
            let z = 99
            let h = Holder(Wrapper(&z))
                                   ^^
            match h {
    trace:
      test.met:7:32: borrowed here
                let h = Holder(Wrapper(&z))
                                       ^^
      test.met:7:24: wrapped into a union here
                let h = Holder(Wrapper(&z))
                               ^^^^^^^^^^^
      test.met:7:9: stored into `h` here
                let h = Holder(Wrapper(&z))
                ^^^^^^^^^^^^^^^^^^^^^^^^^^^
      test.met:10:21: bound to `w` here
                    else w: w.one
                            ^^^^^
      test.met:8:9: escapes here
                match h {
                ^
                    case Int: &x
                    else w: w.one
                }
                ^
```

**match arm return ref to local**

```metall
{
    union Foo = Int | Bool
    fun bar(u Foo) &Int {
        let local = 99
        match u {
            case Int: return &local
            case Bool: return &local
        }
    }
}
```

```error
test.met:6:30: reference escaping its allocation scope (via return)
            match u {
                case Int: return &local
                                 ^^^^^^
                case Bool: return &local
```

**match binding used safely no escape**

```metall
{
    union Foo = Int | Bool
    let u = Foo(42)
    match u {
        case Int n: let x = n
        case Bool: {}
    }
}
```

```error
```

**match ref variant binding used safely**

```metall
{
    union RefOrInt = &Int | Int
    let x = 42
    let u = RefOrInt(&x)
    match u {
        case &Int r: let y = r.*
        case Int: {}
    }
}
```

```error
```

**nested match ref escapes**

```metall
{
    union Outer = Int | Bool
    union Inner = Int | Bool
    let x = 1
    let y = {
        let z = 42
        let o = Outer(z)
        match o {
            case Int n:
                let i = Inner(n)
                match i {
                    case Int: &z
                    case Bool: &x
                }
            case Bool: &x
        }
    }
}
```

```error
test.met:12:31: reference escaping its allocation scope (via block result)
                    match i {
                        case Int: &z
                                  ^^
                        case Bool: &x
    trace:
      test.met:12:31: borrowed here
                            case Int: &z
                                      ^^
      test.met:8:9: escapes here
                match o {
                ^
                    case Int n:
                        let i = Inner(n)
                        match i {
                            case Int: &z
                            case Bool: &x
                        }
                    case Bool: &x
                }
                ^
```

**match guard binding used safely**

```metall
{
    union Foo = Int | Bool
    let u = Foo(42)
    match u {
        case Int n if n > 10: let x = n
        case Int n: let y = n
        case Bool: {}
    }
}
```

```error
```

**match guard ref to binding escapes**

```metall
{
    union Foo = Int | Bool
    mut x = 0
    mut r = &x
    let u = Foo(42)
    match u {
        case Int n if n > 0:
            r = &n
        case Int: {}
        case Bool: {}
    }
}
```

```error
test.met:8:17: reference escaping its allocation scope (via mutation of outer variable)
            case Int n if n > 0:
                r = &n
                    ^^
            case Int: {}
```

**match on union param with ref variant escapes**

```metall
{
    struct Wrapper { one &Int }
    union WOrBool = Wrapper | Bool
    fun extract(u WOrBool, fallback &Int) &Int {
        match u {
            case Wrapper w: w.one
            case Bool: fallback
        }
    }
    let x = 42
    let y = {
        let z = 99
        extract(WOrBool(Wrapper(&z)), &x)
    }
}
```

```error
test.met:13:33: reference escaping its allocation scope (via block result)
            let z = 99
            extract(WOrBool(Wrapper(&z)), &x)
                                    ^^
        }
```

**a binding of a value variant carries no borrow from the union's ref variant**

```metall
{
    struct MyErr { msg Str }
    union ValOrRef = &Int | MyErr
    let x = 42
    let r = ValOrRef(&x)
    let result = match r {
        case MyErr e: e
        case &Int: MyErr("not an error")
    }
}
```

```error
```

**a binding of a ref variant carries the borrow out of the block**

```metall
{
    union IntOrRef = Int | &Int
    let result = {
        let x = 42
        let r = IntOrRef(&x)
        match r {
            case &Int i: i
            case Int: &x
        }
    }
}
```

```error
test.met:5:26: reference escaping its allocation scope (via block result)
            let x = 42
            let r = IntOrRef(&x)
                             ^^
            match r {
    trace:
      test.met:5:26: borrowed here
                let r = IntOrRef(&x)
                                 ^^
      test.met:5:26: wrapped into a union here
                let r = IntOrRef(&x)
                                 ^^
      test.met:5:9: stored into `r` here
                let r = IntOrRef(&x)
                ^^^^^^^^^^^^^^^^^^^^
      test.met:7:26: bound to `i` here
                    case &Int i: i
                                 ^
      test.met:6:9: escapes here
                match r {
                ^
                    case &Int i: i
                    case Int: &x
                }
                ^
```

**an else binding whose uncovered variants hold no ref carries no borrow**

```metall
{
    struct MyErr { msg Str }
    union FileResult = &Int | MyErr
    fun handle(r FileResult) MyErr {
        match r {
            case &Int: MyErr("not an error")
            else e: e
        }
    }
    let x = 42
    _ = handle(FileResult(&x))
}
```

```error
```

**value binding of a slice variant carries the matched value's borrow**

A bare slice is a borrow, so a value binding whose variant is a slice must carry
the scrutinee's reach like any other borrow-carrying binding. Here `s` binds a
slice into the function-local array `[a, b]` and must not leave through the return.

```metall
{
    union Foo = []Int | Int
    fun mk(a Int, b Int, safe []Int) []Int {
        let f = Foo([a, b][..])
        match f {
            case Int: safe
            else s: s
        }
    }
}
```

```error
test.met:4:21: reference escaping its allocation scope (via block result)
        fun mk(a Int, b Int, safe []Int) []Int {
            let f = Foo([a, b][..])
                        ^^^^^^^^^^
            match f {
    trace:
      test.met:4:21: wrapped into a union here
                let f = Foo([a, b][..])
                            ^^^^^^^^^^
      test.met:4:9: stored into `f` here
                let f = Foo([a, b][..])
                ^^^^^^^^^^^^^^^^^^^^^^^
      test.met:7:21: bound to `s` here
                    else s: s
                            ^
      test.met:5:9: escapes here
                match f {
                ^
                    case Int: safe
                    else s: s
                }
                ^
```

**subslice of by-value param array field escapes via return**

```metall
{
    struct Foo {
        bytes [4]U8
        len Int
    }
    fun Foo.as_slice(f Foo) []U8 {
        f.bytes[0..f.len]
    }
    let f = Foo([U8(65), 0, 0, 0], 1)
    f.as_slice()
}
```

```error
test.met:7:9: reference escaping its allocation scope (via block result)
        fun Foo.as_slice(f Foo) []U8 {
            f.bytes[0..f.len]
            ^^^^^^^^^^^^^^^^^
        }
```

**subslice of ref param array field does not escape**

```metall
{
    struct Foo {
        bytes [4]U8
        len Int
    }
    fun Foo.as_slice(f &Foo) []U8 {
        f.bytes[0..f.len]
    }
    mut f = Foo([U8(65), 0, 0, 0], 1)
    _ = Foo.as_slice(&f)
}
```

```error
```

**value read out of a local iterator over a param does not escape**

A `&mut self` iterator yields a slice into its `data` field. When `data` borrows a
longer-lived source (here the param `p`), the yield borrows that source, not the
local iterator, so returning it is fine.

```metall
{
    struct It { data []U8 }
    fun It.next(it &mut It) ?[]U8 {
        if it.data.len == 0 { None() } else { it.data[1..] }
    }
    fun base(p []U8, safe []U8) []U8 {
        mut it = It(p)
        try it.next() else { return safe }
    }
}
```

```error
```

**value read out of a local iterator over a local escapes**

Same iterator, but `data` now borrows a function-local array, so the yield borrows
the local and must not leave the function.

```metall
{
    struct It { data []U8 }
    fun It.next(it &mut It) ?[]U8 {
        if it.data.len == 0 { None() } else { it.data[1..] }
    }
    fun base(safe []U8) []U8 {
        mut arr = [U8(1), U8(2), U8(3)]
        mut it = It(arr[..])
        try it.next() else { return safe }
    }
}
```

```error
test.met:8:21: reference escaping its allocation scope (via block result)
            mut arr = [U8(1), U8(2), U8(3)]
            mut it = It(arr[..])
                        ^^^^^^^
            try it.next() else { return safe }
    trace:
      test.met:8:9: stored into `it` here
                mut it = It(arr[..])
                ^^^^^^^^^^^^^^^^^^^^
      test.met:9:13: passed to `test.__stmt.It.next` here
                try it.next() else { return safe }
                    ^^
      test.met:9:13: returned from `test.__stmt.It.next` here
                try it.next() else { return safe }
                    ^^^^^^^^^
      test.met:9:13: bound to `__try` here
                try it.next() else { return safe }
                    ^^^^^^^^^
      test.met:9:9: escapes here
                try it.next() else { return safe }
                ^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^
```

**a yield wrapped in a struct and a binding keeps the source's borrow**

What a yield borrows is fixed by where the slice came from, not by what it is
wrapped in on the way out. Putting it in a struct and binding that with a `let`
before the arm ends changes nothing: it still borrows the source.

```metall
{
    struct It { data []U8 }
    struct Chunk { bytes []U8 }
    fun It.next(it &mut It) ?Chunk {
        if it.data.len == 0 { None() } else {
            let c = Chunk(it.data[1..])
            c
        }
    }
    fun base(p []U8, safe []U8) Chunk {
        mut it = It(p)
        try it.next() else { return Chunk(safe) }
    }
}
```

```error
```

**a yield delegated through a nested iterator field keeps the source's borrow**

An outer iterator delegating to an inner one held in a struct field
(`o.src.next()`) yields what the inner yields: a slice borrowing the original
source, not storage of the outer iterator. Here `v` borrows the param `src`, so
writing it into `out` is fine.

```metall
{
    struct Inner { data []U8 }
    fun Inner.next(s &mut Inner) ?[]U8 {
        if s.data.len == 0 { None() } else { s.data[0..1] }
    }
    struct Outer { src Inner }
    fun Outer.next(o &mut Outer) ?[]U8 {
        o.src.next()
    }
    fun fill(src []U8, out []mut []U8) void {
        mut it = Outer(Inner(src))
        match it.next() {
            case None:
            else v: out[0] = v
        }
    }
}
```

```error
```

**a yield delegated through a &mut iterator field keeps the source's borrow**

Reaching the inner iterator through a `&mut` field adds a deref hop, and the
yield still borrows what the inner iterator was built over. Here that is the
param `src`, not the intermediate local `inner`, so writing the yield into the
param `out` is fine.

```metall
{
    struct Inner { data []U8 }
    fun Inner.next(s &mut Inner) ?[]U8 {
        if s.data.len == 0 { None() } else { s.data[0..1] }
    }
    struct Outer { src &mut Inner }
    fun Outer.next(o &mut Outer) ?[]U8 {
        o.src.next()
    }
    fun fill(src []U8, out []mut []U8) void {
        mut inner = Inner(src)
        mut it = Outer(&mut inner)
        match it.next() {
            case None:
            else v: out[0] = v
        }
    }
}
```

```error
```

**a yield delegated through a &mut iterator field over a local buffer escapes**

Building the inner iterator over a block-local array instead of the param makes
the yield borrow that array, so writing it into the longer-lived `out` escapes.

```metall
{
    struct Inner { data []U8 }
    fun Inner.next(s &mut Inner) ?[]U8 {
        if s.data.len == 0 { None() } else { s.data[0..1] }
    }
    struct Outer { src &mut Inner }
    fun Outer.next(o &mut Outer) ?[]U8 {
        o.src.next()
    }
    fun fill(out []mut []U8) void {
        let buf = [U8(1), U8(2), U8(3)]
        mut inner = Inner(buf[..])
        mut it = Outer(&mut inner)
        match it.next() {
            case None:
            else v: out[0] = v
        }
    }
}
```

```error
test.met:12:27: reference escaping its allocation scope (via mutation of outer variable)
            let buf = [U8(1), U8(2), U8(3)]
            mut inner = Inner(buf[..])
                              ^^^^^^^
            mut it = Outer(&mut inner)
    trace:
      test.met:12:9: stored into `inner` here
                mut inner = Inner(buf[..])
                ^^^^^^^^^^^^^^^^^^^^^^^^^^
      test.met:13:9: stored into `it` here
                mut it = Outer(&mut inner)
                ^^^^^^^^^^^^^^^^^^^^^^^^^^
      test.met:14:15: passed to `test.__stmt.Outer.next` here
                match it.next() {
                      ^^
      test.met:14:15: returned from `test.__stmt.Outer.next` here
                match it.next() {
                      ^^^^^^^^^
      test.met:16:21: bound to `v` here
                    else v: out[0] = v
                            ^^^^^^^^^^
      test.met:16:21: escapes here
                    else v: out[0] = v
                            ^^^^^^^^^^
```

**subslice of a ref receiver's inline array field escapes via return**

The field is an inline array, so its data lives in the receiver's own storage. A
subslice of it borrows the local receiver and must not leave through the return.

```metall
{
    struct Buf { store [4]U8 }
    fun Buf.get(b &mut Buf) []U8 { b.store[0..2] }
    fun make() []U8 {
        mut buf = Buf([U8(0), U8(0), U8(0), U8(0)])
        buf.get()
    }
}
```

```error
test.met:6:9: reference escaping its allocation scope (via block result)
            mut buf = Buf([U8(0), U8(0), U8(0), U8(0)])
            buf.get()
            ^^^
        }
```

**intrusive slice field pointing into the receiver's own storage escapes**

`buf.view` is set to a subslice of `buf.store`, an inline array, so the slice
borrows `buf` itself. Reading `view` back out through `Buf.get` hands out a
slice into storage that dies with `make`.

```metall
{
    struct Buf {
        store [4]U8
        view []U8
    }
    fun Buf.get(b &mut Buf) []U8 { b.view }
    fun make() []U8 {
        mut buf = Buf([U8(1), U8(2), U8(3), U8(4)], b"")
        buf.view = buf.store[0..2]
        buf.get()
    }
}
```

```error
test.met:9:20: reference escaping its allocation scope (via block result)
            mut buf = Buf([U8(1), U8(2), U8(3), U8(4)], b"")
            buf.view = buf.store[0..2]
                       ^^^^^^^^^^^^^^^
            buf.get()
    trace:
      test.met:9:9: stored into `buf` here
                buf.view = buf.store[0..2]
                ^^^^^^^^^^^^^^^^^^^^^^^^^^
      test.met:10:9: passed to `test.__stmt.Buf.get` here
                buf.get()
                ^^^
      test.met:10:9: returned from `test.__stmt.Buf.get` here
                buf.get()
                ^^^^^^^^^
      test.met:10:9: escapes here
                buf.get()
                ^^^^^^^^^
```

## A write through a reference is seen by a later read through it

`r.data = arr[..]` stores the slice in what `r` points at, not in `r`, so
reading `r.data` back reads that slice. The borrow written in is the borrow read
out, which is why a block-local slice written through `r` cannot leave through
`r.data`.

**slice field written through a ref is seen by a later read through the ref**

```metall
{
    struct Holder { data []U8 }
    fun leak(safe []U8) []U8 {
        mut h = Holder(safe)
        let r = &mut h
        mut arr = [U8(1), U8(2)]
        r.data = arr[..]
        r.data
    }
}
```

```error
test.met:7:18: reference escaping its allocation scope (via block result)
            mut arr = [U8(1), U8(2)]
            r.data = arr[..]
                     ^^^^^^^
            r.data
    trace:
      test.met:7:9: stored into `r` here
                r.data = arr[..]
                ^^^^^^^^^^^^^^^^
      test.met:5:9: stored into `r` here
                let r = &mut h
                ^^^^^^^^^^^^^^
      test.met:8:9: escapes here
                r.data
                ^^^^^^
```

**slice element overwritten with a borrow is seen when indexed back out**

```metall
{
    fun leak(safe &mut Int) &mut Int {
        mut y = 7
        mut arr = [safe]
        mut dst = arr[..]
        dst[0] = &mut y
        dst[0]
    }
}
```

```error
test.met:6:18: reference escaping its allocation scope (via block result)
            mut dst = arr[..]
            dst[0] = &mut y
                     ^^^^^^
            dst[0]
    trace:
      test.met:6:18: borrowed here
                dst[0] = &mut y
                         ^^^^^^
      test.met:6:9: stored into `dst` here
                dst[0] = &mut y
                ^^^^^^^^^^^^^^^
      test.met:7:9: escapes here
                dst[0]
                ^^^^^^
```

**deref-assigned slice is seen by a later deref read**

```metall
{
    fun leak(safe []U8) []U8 {
        mut sl = safe
        let p = &mut sl
        mut arr = [U8(1), U8(2)]
        p.* = arr[..]
        p.*
    }
}
```

```error
test.met:6:15: reference escaping its allocation scope (via block result)
            mut arr = [U8(1), U8(2)]
            p.* = arr[..]
                  ^^^^^^^
            p.*
    trace:
      test.met:6:9: stored into `p` here
                p.* = arr[..]
                ^^^^^^^^^^^^^
      test.met:4:9: stored into `p` here
                let p = &mut sl
                ^^^^^^^^^^^^^^^
      test.met:7:9: escapes here
                p.*
                ^^^
```

**method side effect through a ref receiver is seen by a later field read**

```metall
{
    struct It { data []U8 }
    fun It.set(it &mut It, s []U8) void {
        it.data = s
    }
    fun leak(safe []U8) []U8 {
        mut it = It(safe)
        let r = &mut it
        mut arr = [U8(1), U8(2)]
        r.set(arr[..])
        r.data
    }
}
```

```error
test.met:10:15: reference escaping its allocation scope (via block result)
            mut arr = [U8(1), U8(2)]
            r.set(arr[..])
                  ^^^^^^^
            r.data
    trace:
      test.met:10:15: passed to `test.__stmt.It.set` here
                r.set(arr[..])
                      ^^^^^^^
      test.met:10:9: stored through a parameter of `test.__stmt.It.set` here
                r.set(arr[..])
                ^^^^^^^^^^^^^^
      test.met:8:9: stored into `r` here
                let r = &mut it
                ^^^^^^^^^^^^^^^
      test.met:11:9: escapes here
                r.data
                ^^^^^^
```

**storing a yield through a &mut param keeps only the source's borrow**

`It.next` yields a slice into `it.data`, which is the param `p`, not storage of
the iterator itself. Writing that yield through `out` therefore stores `p`'s
borrow, and `p` outlives the call.

```metall
{
    struct It { data []U8 }
    fun It.next(it &mut It) ?[]U8 {
        if it.data.len == 0 { None() } else { it.data[1..] }
    }
    fun grab(p []U8, out &mut []U8) void {
        mut it = It(p)
        match it.next() {
            case None:
            else v: out.* = v
        }
    }
}
```

```error
```

**storing a locally backed yield through a &mut param escapes**

```metall
{
    struct It { data []U8 }
    fun It.next(it &mut It) ?[]U8 {
        if it.data.len == 0 { None() } else { it.data[1..] }
    }
    fun grab(out &mut []U8) void {
        mut arr = [U8(1), U8(2), U8(3)]
        mut it = It(arr[..])
        match it.next() {
            case None:
            else v: out.* = v
        }
    }
}
```

```error
test.met:8:21: reference escaping its allocation scope (via deref assignment)
            mut arr = [U8(1), U8(2), U8(3)]
            mut it = It(arr[..])
                        ^^^^^^^
            match it.next() {
    trace:
      test.met:8:9: stored into `it` here
                mut it = It(arr[..])
                ^^^^^^^^^^^^^^^^^^^^
      test.met:9:15: passed to `test.__stmt.It.next` here
                match it.next() {
                      ^^
      test.met:9:15: returned from `test.__stmt.It.next` here
                match it.next() {
                      ^^^^^^^^^
      test.met:11:21: bound to `v` here
                    else v: out.* = v
                            ^^^^^^^^^
      test.met:11:21: escapes here
                    else v: out.* = v
                            ^^^^^^^^^
```

## A returned reference borrows the argument, whichever path returns it

**a reborrow returned through a function names the whole argument**

`&r.*` points at exactly the storage `r` points at, so `reborrow(&y)` hands back
a reference to `y`, which cannot leave `leak`.

```metall
{
    fun reborrow(r &Int) &Int { &r.* }
    fun leak() &Int {
        mut y = 2
        reborrow(&y)
    }
}
```

```error
test.met:5:18: reference escaping its allocation scope (via block result)
            mut y = 2
            reborrow(&y)
                     ^^
        }
```

**a param returned only from an early return still borrows the argument**

`pick` hands back `r` only when `c` is true. That path is enough: the result of
`pick(&y, safe, true)` may borrow `y`, so returning it out of `leak` escapes.

```metall
{
    fun pick(r &Int, fb &Int, c Bool) &Int {
        if c {
            return r
        }
        fb
    }
    fun leak(safe &Int) &Int {
        mut y = 2
        pick(&y, safe, true)
    }
}
```

```error
test.met:10:14: reference escaping its allocation scope (via block result)
            mut y = 2
            pick(&y, safe, true)
                 ^^
        }
```

## Cross-Module Lifetime Tests

**setup lib module**

```metall
```

```module.lib
pub fun safe(a &Int) &Int { a }
pub fun leaky(a &Int) &Int {
    mut local = 42
    &local
}
```

**functions with same signature in external module get independent effects**

```metall module
use lib

fun main() void {
    mut x = 42
    _ = lib.safe(&x)
    _ = lib.leaky(&x)
}
```

```error
lib/lib.met:4:5: reference escaping its allocation scope (via block result)
        mut local = 42
        &local
        ^^^^^^
    }
```

**arena alloc size arg does not alias source into result**

```metall
{
    struct W { data []Int }
    fun alloc_ints(@a Arena, n Int, default Int) []mut Int {
        @a.slice.<Int>(n, default)
    }
    fun alloc_ws(@a Arena, n Int, default W) []mut W {
        @a.slice.<W>(n, default)
    }
    fun process(items []Int) void {
        let @a = Arena()
        let buf = alloc_ws(@a, items.len, W([0][0..0]))
        for i in 0..items.len {
            buf[i] = W(alloc_ints(@a, 1, items[i]))
        }
    }
    process([1, 2, 3][..])
}
```

```error
```

## Module Constants

**Module-level constants have static lifetime and can be referenced from functions**

```metall module
struct Foo { one Int }
let x = 42
let y = Foo(1)
let z = &x

fun take_ref(a &Int) Int { a.* }
fun take_struct_ref(a &Foo) Int { a.one }

fun main() void {
    let a = &x
    let b = &y
    _ = take_ref(a)
    _ = take_struct_ref(b)
    _ = take_ref(z)
}
```

```error
```

**Module-level constant ref does not escape (returned from function is fine)**

```metall module
let x = 42

fun get_ref() &Int { &x }

fun main() void {
    let r = get_ref()
    _ = r.*
}
```

```error
```

**closure capture by ref used locally does not escape**

```metall
fun foo() Int {
    let x = 42
    let get = fun[&x]() Int { x.* }
    get()
}
```

```error
```

**by-value capture bubbles up out of its subscope without escaping**

`n` and the closure are declared in a subscope, and the closure value leaves it
for `g` without leaving `foo`. A by-value capture copies `n` into the closure,
which lives as long as `foo`, so `g` borrows nothing that has died.

```metall
fun foo() Int {
    let g = {
        let n = 42
        fun[n](x Int) Int { x + n }
    }
    g(8)
}
```

```error
```

**by-ref capture of a subscope local escapes even when the closure stays in the function**

Same shape with `&n`: the closure never leaves `foo`, but it borrows `n`, which
dies when the subscope ends. Staying inside the function is not enough when the
capture is by reference.

```metall
fun foo() Int {
    let g = {
        let n = 42
        fun[&n](x Int) Int { x + n.* }
    }
    g(8)
}
```

```error
test.met:4:13: reference escaping its allocation scope (via block result)
            let n = 42
            fun[&n](x Int) Int { x + n.* }
                ^^
        }
```

**closure capturing a value by value escapes when returned**

A closure with any capture carries its context, which lives on the enclosing
function's frame. Returning it escapes that frame, even though `x` is copied into
the context by value.

```metall
fun foo() fun() Int {
    let x = 42
    fun[x]() Int { x }
}
```

```error
test.met:3:5: a closure cannot outlive the frame its captures live on (via block result): box it with Arena.closure()
        let x = 42
        fun[x]() Int { x }
        ^^^^^^^^^^^^^^^^^^
    }
```

**closure capturing a parameter by value escapes when returned**

```metall
fun make_adder(n Int) fun(Int) Int {
    fun[n](x Int) Int { x + n }
}
```

```error
test.met:2:5: a closure cannot outlive the frame its captures live on (via block result): box it with Arena.closure()
    fun make_adder(n Int) fun(Int) Int {
        fun[n](x Int) Int { x + n }
        ^^^^^^^^^^^^^^^^^^^^^^^^^^^
    }
```

**closure capture ref by value escapes when returned**

```metall
fun foo() fun() &Int {
    let x = 42
    let r = &x
    fun[r]() &Int { r }
}
```

```error
test.met:4:5: a closure cannot outlive the frame its captures live on (via block result): box it with Arena.closure()
        let r = &x
        fun[r]() &Int { r }
        ^^^^^^^^^^^^^^^^^^^
    }

test.met:3:13: reference escaping its allocation scope (via block result)
        let x = 42
        let r = &x
                ^^
        fun[r]() &Int { r }
    trace:
      test.met:3:13: borrowed here
            let r = &x
                    ^^
      test.met:3:5: stored into `r` here
            let r = &x
            ^^^^^^^^^^
      test.met:4:5: captured by a closure here
            fun[r]() &Int { r }
            ^^^^^^^^^^^^^^^^^^^
      test.met:4:5: escapes here
            fun[r]() &Int { r }
            ^^^^^^^^^^^^^^^^^^^
```

**closure capture by ref escapes when returned**

```metall
fun foo() fun() &Int {
    let x = 42
    fun[&x]() &Int { x }
}
```

```error
test.met:3:5: a closure cannot outlive the frame its captures live on (via block result): box it with Arena.closure()
        let x = 42
        fun[&x]() &Int { x }
        ^^^^^^^^^^^^^^^^^^^^
    }

test.met:3:9: reference escaping its allocation scope (via block result)
        let x = 42
        fun[&x]() &Int { x }
            ^^
    }
```

**closure captures allocator by value used locally**

```metall
fun foo() void {
    let @a = Arena()
    let alloc = fun[@a]() []Int { @a.slice.<Int>(3, 0) }
    _ = alloc()
}
```

```error
```

**closure capturing allocator escapes allocator scope**

```metall
fun foo() fun() []Int {
    let @a = Arena()
    fun[@a]() []Int { @a.slice.<Int>(3, 0) }
}
```

```error
test.met:3:5: a closure cannot outlive the frame its captures live on (via block result): box it with Arena.closure()
        let @a = Arena()
        fun[@a]() []Int { @a.slice.<Int>(3, 0) }
        ^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^
    }

test.met:3:5: reference escaping its allocation scope (via block result)
        let @a = Arena()
        fun[@a]() []Int { @a.slice.<Int>(3, 0) }
        ^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^
    }
    trace:
      test.met:2:14: arena created here
            let @a = Arena()
                     ^^^^^^^
      test.met:2:5: stored into `@a` here
            let @a = Arena()
            ^^^^^^^^^^^^^^^^
      test.met:3:5: captured by a closure here
            fun[@a]() []Int { @a.slice.<Int>(3, 0) }
            ^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^
      test.met:3:5: escapes here
            fun[@a]() []Int { @a.slice.<Int>(3, 0) }
            ^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^
```

**closure with inferred types escapes ref via return**

```metall
fun foo() fun() &Int {
    let x = 42
    let r = &x
    fun[r]() { r }
}
```

```error
test.met:4:5: a closure cannot outlive the frame its captures live on (via block result): box it with Arena.closure()
        let r = &x
        fun[r]() { r }
        ^^^^^^^^^^^^^^
    }

test.met:3:13: reference escaping its allocation scope (via block result)
        let x = 42
        let r = &x
                ^^
        fun[r]() { r }
    trace:
      test.met:3:13: borrowed here
            let r = &x
                    ^^
      test.met:3:5: stored into `r` here
            let r = &x
            ^^^^^^^^^^
      test.met:4:5: captured by a closure here
            fun[r]() { r }
            ^^^^^^^^^^^^^^
      test.met:4:5: escapes here
            fun[r]() { r }
            ^^^^^^^^^^^^^^
```

**@a.closure boxes a by-value capture so the closure can be returned**

`@a.closure` relocates the capture context into the arena, so a closure capturing
a plain value by value lives as long as the arena and may be returned.

```metall
fun make(@a Arena) fun() Int {
    let n = 42
    @a.closure(fun[n]() Int { n })
}
```

```error
```

**@a.closure boxing a capture that points into the arena returns ok**

The captured `r` is a `&mut Int` into `@a`, so the boxed closure reaches only the
arena and returns freely.

```metall
fun make(@a Arena) fun() Int {
    let r = @a.new(42)
    @a.closure(fun[r]() Int { r.* })
}
```

```error
```

**@a.closure cannot extend a by-ref capture of a local**

Boxing relocates the context, not the borrowed local, so a `fun[&n]` boxed into
the arena still cannot outlive `n`.

```metall
fun make(@a Arena) fun() Int {
    let n = 42
    @a.closure(fun[&n]() Int { n.* })
}
```

```error
test.met:3:20: reference escaping its allocation scope (via arena allocation)
        let n = 42
        @a.closure(fun[&n]() Int { n.* })
                       ^^
    }
```

**@a.closure of a by-value reference to a local stays bound to the local**

Capturing `&n` by value still carries `n`'s storage, so boxing cannot extend it.

```metall
fun make(@a Arena) fun() Int {
    let n = 42
    let r = &n
    @a.closure(fun[r]() Int { r.* })
}
```

```error
test.met:3:13: reference escaping its allocation scope (via arena allocation)
        let n = 42
        let r = &n
                ^^
        @a.closure(fun[r]() Int { r.* })
    trace:
      test.met:3:13: borrowed here
            let r = &n
                    ^^
      test.met:3:5: stored into `r` here
            let r = &n
            ^^^^^^^^^^
      test.met:4:16: captured by a closure here
            @a.closure(fun[r]() Int { r.* })
                       ^^^^^^^^^^^^^^^^^^^^
      test.met:4:16: escapes here
            @a.closure(fun[r]() Int { r.* })
                       ^^^^^^^^^^^^^^^^^^^^
```

**@a.closure into a local arena cannot escape the arena's scope**

The arena itself lives in `make`, so the boxed closure is bound to it and cannot
be returned.

```metall
fun make() fun() Int {
    let @local = Arena()
    let cell = @local.new(0)
    @local.closure(fun[cell]() Int { cell.* })
}
```

```error
test.met:4:20: reference escaping its allocation scope (via block result)
        let cell = @local.new(0)
        @local.closure(fun[cell]() Int { cell.* })
                       ^^^^^^^^^^^^^^^^^^^^^^^^^^
    }
    trace:
      test.met:2:18: arena created here
            let @local = Arena()
                         ^^^^^^^
      test.met:2:5: stored into `@local` here
            let @local = Arena()
            ^^^^^^^^^^^^^^^^^^^^
      test.met:4:20: escapes here
            @local.closure(fun[cell]() Int { cell.* })
                           ^^^^^^^^^^^^^^^^^^^^^^^^^^
```

**defer block reading local ref does not escape**

```metall
fun foo() void {
    let x = 42
    let r = &x
    defer { _ = r.* }
}
```

```error
```

**defer block assigning to outer mut ref does not escape**

```metall
fun foo(out &mut Int) void {
    let x = 42
    defer { out.* = x }
}
```

```error
```

**defer block cannot store local ref in outer variable**

```metall
{
    let y = 0
    mut r = &y
    {
        let x = 42
        defer { r = &x }
    }
}
```

```error
test.met:6:21: reference escaping its allocation scope (via mutation of outer variable)
            let x = 42
            defer { r = &x }
                        ^^
        }
```

## FFI

**a local reference cannot be stored into memory a foreign call handed back**

Memory an extern returns outlives every block, which is what makes it usable
from anywhere, and it is also why nothing shorter-lived may be put in it. The
`unsafe` is on the call, not on the store.

```metall module
extern fun get_cell() &mut &Int

fun main() void {
    let p = unsafe get_cell()
    {
        let local = 1
        p.* = &local
    }
}
```

```error
test.met:7:15: reference escaping its allocation scope (via deref assignment)
            let local = 1
            p.* = &local
                  ^^^^^^
        }
```

**Ptr to stack variable escapes via return**

```metall module
use std.ffi

fun leak() ffi.Ptr<Int> {
    let x = 42
    ffi.ref_ptr.<Int>(&x)
}

fun main() void { _ = leak() }
```

```error
test.met:5:23: reference escaping its allocation scope (via block result)
        let x = 42
        ffi.ref_ptr.<Int>(&x)
                          ^^
    }
```

**Ptr.as_slice from arena-allocated memory escapes**

```metall module
use std.ffi

fun get_slice() []Int {
    let @a = Arena()
    let data = @a.slice.<Int>(3, 0)
    let p = ffi.slice_ptr.<Int>(data)
    unsafe p.as_slice(3)
}

fun main() void { _ = get_slice() }
```

```error
test.met:7:12: reference escaping its allocation scope (via block result)
        let p = ffi.slice_ptr.<Int>(data)
        unsafe p.as_slice(3)
               ^^^^^^^^^^^^^
    }
    trace:
      test.met:4:14: arena created here
            let @a = Arena()
                     ^^^^^^^
      test.met:4:5: stored into `@a` here
            let @a = Arena()
            ^^^^^^^^^^^^^^^^
      test.met:5:5: stored into `data` here
            let data = @a.slice.<Int>(3, 0)
            ^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^
      test.met:6:5: stored into `p` here
            let p = ffi.slice_ptr.<Int>(data)
            ^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^
      test.met:7:12: escapes here
            unsafe p.as_slice(3)
                   ^^^^^^^^^^^^^
```

**Ptr from extern function has no lifetime (can escape)**

```metall module
use std.ffi

extern fun get_buf() ffi.Ptr<U8>

fun get_slice() []U8 {
    let p = unsafe get_buf()
    unsafe p.as_slice(10)
}

fun main() void { _ = get_slice() }
```

```error
```

**Ptr.cast_ptr keeps the receiver's borrow of the arena**

```metall module
use std.ffi

fun leak() ffi.Ptr<U8> {
    let @a = Arena()
    let data = @a.slice.<Int>(3, 0)
    let p = ffi.slice_ptr.<Int>(data)
    unsafe p.cast_ptr.<U8>()
}

fun main() void { _ = leak() }
```

```error
test.met:7:12: reference escaping its allocation scope (via block result)
        let p = ffi.slice_ptr.<Int>(data)
        unsafe p.cast_ptr.<U8>()
               ^^^^^^^^^^^^^^^^^
    }
    trace:
      test.met:4:14: arena created here
            let @a = Arena()
                     ^^^^^^^
      test.met:4:5: stored into `@a` here
            let @a = Arena()
            ^^^^^^^^^^^^^^^^
      test.met:5:5: stored into `data` here
            let data = @a.slice.<Int>(3, 0)
            ^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^
      test.met:6:5: stored into `p` here
            let p = ffi.slice_ptr.<Int>(data)
            ^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^
      test.met:7:12: escapes here
            unsafe p.cast_ptr.<U8>()
                   ^^^^^^^^^^^^^^^^^
```

**PtrMut.cast_ptr keeps the receiver's borrow of the arena**

```metall module
use std.ffi

fun leak() ffi.PtrMut<U8> {
    let @a = Arena()
    let data = @a.slice.<Int>(3, 0)
    let p = ffi.slice_ptr_mut.<Int>(data)
    unsafe p.cast_ptr.<U8>()
}

fun main() void { _ = leak() }
```

```error
test.met:7:12: reference escaping its allocation scope (via block result)
        let p = ffi.slice_ptr_mut.<Int>(data)
        unsafe p.cast_ptr.<U8>()
               ^^^^^^^^^^^^^^^^^
    }
    trace:
      test.met:4:14: arena created here
            let @a = Arena()
                     ^^^^^^^
      test.met:4:5: stored into `@a` here
            let @a = Arena()
            ^^^^^^^^^^^^^^^^
      test.met:5:5: stored into `data` here
            let data = @a.slice.<Int>(3, 0)
            ^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^
      test.met:6:5: stored into `p` here
            let p = ffi.slice_ptr_mut.<Int>(data)
            ^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^
      test.met:7:12: escapes here
            unsafe p.cast_ptr.<U8>()
                   ^^^^^^^^^^^^^^^^^
```

**ffi.Ptr inside a struct keeps its lifetime through a `try` unwrap**

An `ffi.Ptr` derived from arena memory carries that arena's lifetime even when it
sits in a struct field. Unwrapping the `!Box` with `try` must keep that borrow, so
returning the unwrapped `Box` past its arena escapes.

```metall module
use std.ffi

struct Box { p ffi.Ptr<Int> }

fun alloc(@a Arena) !Box {
    let s = unsafe @a.slice_uninit.<Int>(1)
    Box(ffi.slice_ptr_mut.<Int>(s).as_ptr())
}

fun leak() !Box {
    let @a = Arena()
    try alloc(@a)
}

fun main() void { _ = try leak() else { return void } }
```

```error
test.met:12:5: reference escaping its allocation scope (via block result)
        let @a = Arena()
        try alloc(@a)
        ^^^^^^^^^^^^^
    }
    trace:
      test.met:11:14: arena created here
            let @a = Arena()
                     ^^^^^^^
      test.met:11:5: stored into `@a` here
            let @a = Arena()
            ^^^^^^^^^^^^^^^^
      test.met:12:15: passed to `main.alloc` here
            try alloc(@a)
                      ^^
      test.met:12:9: returned from `main.alloc` here
            try alloc(@a)
                ^^^^^^^^^
      test.met:12:9: bound to `__try` here
            try alloc(@a)
                ^^^^^^^^^
      test.met:12:5: wrapped into a union here
            try alloc(@a)
            ^^^^^^^^^^^^^
      test.met:12:5: escapes here
            try alloc(@a)
            ^^^^^^^^^^^^^
```

## Shape

**shape method ref escapes**

```metall
{
    shape Shape {
        fun Shape.escape(s Shape, a &Int) &Int
    }
    struct Foo { }
    fun Foo.escape(f Foo, a &Int) &Int { a }
    fun bar<T Shape>(t T) &Int {
        let a = 42
        t.escape(&a)
    }
    let r = {
        let f = Foo()
        bar.<Foo>(f)
    }
    r
}
```

```error
test.met:9:18: reference escaping its allocation scope (via block result)
            let a = 42
            t.escape(&a)
                     ^^
        }
```

**shape value param no escape when not written to mut ref**

```metall
{
    shape HasRef { fun HasRef.get(t HasRef) &Int }
    struct Foo { one &Int }
    struct Bar { one &Int }
    fun Foo.get(t Foo) &Int { t.one }
    fun baz<T HasRef>(t T, b &mut Bar) void { b.one = b.one }
    let x = 42
    mut y = Bar(&x)
    {
        let z = 99
        baz.<Foo>(Foo(&z), &mut y)
    }
}
```

```error
```

**shape value param ref escapes via side effect**

```metall
{
    shape HasRef { fun HasRef.get(t HasRef) &Int }
    struct Foo { one &Int }
    struct Bar { one &Int }
    fun Foo.get(t Foo) &Int { t.one }
    fun baz<T HasRef>(t T, b &mut Bar) void { b.one = t.get() }
    let x = 42
    mut y = Bar(&x)
    {
        let z = 99
        baz.<Foo>(Foo(&z), &mut y)
    }
}
```

```error
test.met:11:23: reference escaping its allocation scope (via mutation of outer variable)
            let z = 99
            baz.<Foo>(Foo(&z), &mut y)
                          ^^
        }
```

**a shape method taking `&mut self` need not store its argument into self**

`Foo.do` reads `x.len` and writes an `Int`, so the block-local slice `a[..]`
does not reach `f`. A `&mut self` parameter alone is not a store.

```metall
{
    shape S {
        fun S.do(s &mut S, x []Int) void
    }

    struct Foo { n Int }

    fun Foo.do(f &mut Foo, x []Int) void {
        f.n = x.len
    }

    fun bar<T S>(t &mut T) void {
        let a = [1, 2, 3]
        t.do(a[..])
    }

    mut f = Foo(0)
    bar.<Foo>(&mut f)
}
```

```error
```

**shape method can store ref when lifetime fits**

```metall
{
    shape Store<Item> {
        fun Store.put(s &mut Store, value Item) void
    }
    struct RefStore { one &Int }
    fun RefStore.put(s &mut RefStore, value &Int) void {
        s.one = value
    }
    fun put_value<S Store<&Int>>(s &mut S, value &Int) void {
        s.put(value)
    }
    let initial = 0
    mut store = RefStore(&initial)
    let next = 1
    put_value(&mut store, &next)
}
```

```error
```

**shape method stored ref escapes through mut self**

```metall
{
    shape S {
        fun S.do(s &mut S, x &Int) void
    }
    struct Foo { one &Int }
    fun Foo.do(f &mut Foo, x &Int) void {
        f.one = x
    }
    fun bar<T S>(t &mut T) void {
        let a = 123
        t.do(&a)
    }
    let z = 0
    mut f = Foo(&z)
    bar.<Foo>(&mut f)
}
```

```error
test.met:11:14: reference escaping its allocation scope (via mutation of outer variable)
            let a = 123
            t.do(&a)
                 ^^
        }
```

## Noescape

**return ref directly**

```metall
{
    fun leak(x noescape &Int) &Int { x }
}
```

```error
test.met:2:14: noescape parameter "x" must not escape through the return value
    {
        fun leak(x noescape &Int) &Int { x }
                 ^^^^^^^^^^^^^^^
    }
```

**return deref value is ok**

```metall
{
    fun read(x noescape &Int) Int { x.* }
}
```

```error
```

**return inner ref from struct**

```metall
{
    struct Holder { r &Int }
    fun steal(h noescape &Holder) &Int { h.r }
}
```

```error
test.met:3:15: noescape parameter "h" must not escape through the return value
        struct Holder { r &Int }
        fun steal(h noescape &Holder) &Int { h.r }
                  ^^^^^^^^^^^^^^^^^^
    }
```

**return inner slice from struct**

```metall
{
    struct Data { items []Int }
    fun steal(d noescape &Data) []Int { d.items }
}
```

```error
test.met:3:15: noescape parameter "d" must not escape through the return value
        struct Data { items []Int }
        fun steal(d noescape &Data) []Int { d.items }
                  ^^^^^^^^^^^^^^^^
    }
```

**return noescape slice directly**

```metall
{
    fun steal(s noescape []Int) []Int { s }
}
```

```error
test.met:2:15: noescape parameter "s" must not escape through the return value
    {
        fun steal(s noescape []Int) []Int { s }
                  ^^^^^^^^^^^^^^^^
    }
```

**write value into &mut Int is ok**

```metall
{
    fun store(dst &mut Int, src noescape &Int) void { dst.* = src.* }
}
```

```error
```

**noescape ref flows into &mut param holding ref**

```metall
{
    struct Box { r &Int }
    fun store(dst &mut Box, src noescape &Int) void { dst.* = Box(src) }
}
```

```error
test.met:3:29: noescape parameter "src" must not escape through other parameters
        struct Box { r &Int }
        fun store(dst &mut Box, src noescape &Int) void { dst.* = Box(src) }
                                ^^^^^^^^^^^^^^^^^
    }
```

**noescape slice flows into &mut param holding slice**

A slice borrows its backing storage, so storing a `noescape` slice param into a
`&mut` param leaks it through that parameter just as storing a `noescape` ref
would.

```metall
{
    struct Buf { data []U8 }
    fun store(dst &mut Buf, src noescape []U8) void { dst.* = Buf(src) }
}
```

```error
test.met:3:29: noescape parameter "src" must not escape through other parameters
        struct Buf { data []U8 }
        fun store(dst &mut Buf, src noescape []U8) void { dst.* = Buf(src) }
                                ^^^^^^^^^^^^^^^^^
    }
```

**slice stored through a &mut param escapes a shorter-lived caller slice**

`store` writes `src` into `dst.*`, so the destination ends up with the source's
borrow. Calling it with a block-local array's slice and the longer-lived `buf`
is reported at the call site.

```metall
{
    struct Buf { data []Int }
    fun store(dst &mut Buf, src []Int) void { dst.* = Buf(src) }
    fun main() void {
        mut buf = Buf([0][..])
        {
            mut arr = [111, 222, 333]
            store(&mut buf, arr[0..3])
        }
    }
}
```

```error
test.met:8:29: reference escaping its allocation scope (via mutation of outer variable)
                mut arr = [111, 222, 333]
                store(&mut buf, arr[0..3])
                                ^^^^^^^^^
            }
```

**slice stored through a &mut param into a same-scope place does not escape**

When the source slice and the `&mut` destination live in the same scope, the
borrow does not outlive its backing, so the side effect is not an escape.

```metall
{
    struct Buf { data []Int }
    fun store(dst &mut Buf, src []Int) void { dst.* = Buf(src) }
    fun main() void {
        mut arr = [111, 222, 333]
        mut buf = Buf([0][..])
        store(&mut buf, arr[0..3])
    }
}
```

```error
```

**side effect through a local alias of a &mut param escapes**

Rebinding the `&mut` param to a local and writing through the alias reaches the
same storage, so storing a shorter-lived `&local` through it is reported at the
call site exactly as the direct `dst.* = ...` form is.

```metall
{
    struct RefBox { p &Int }
    fun store(dst &mut RefBox, src &Int) void {
        let alias = dst
        alias.* = RefBox(src)
    }
    fun fill(dst &mut RefBox) void {
        mut local = 12345
        store(dst, &local)
    }
    fun main() void {
        mut sink = 0
        mut box = RefBox(&sink)
        fill(&mut box)
    }
}
```

```error
test.met:9:20: reference escaping its allocation scope (via mutation of outer variable)
            mut local = 12345
            store(dst, &local)
                       ^^^^^^
        }
```

**side effect through a local alias into a same-scope place does not escape**

When the aliased write stores a borrow that lives as long as the destination,
there is no escape.

```metall
{
    struct RefBox { p &Int }
    fun store(dst &mut RefBox, src &Int) void {
        let alias = dst
        alias.* = RefBox(src)
    }
    fun main() void {
        mut n = 7
        mut box = RefBox(&n)
        store(&mut box, &n)
    }
}
```

```error
```

**side effect through a struct field aliasing a &mut param escapes**

The alias need not be a plain local. `h.r` holds the `&mut` param, so writing
through `h.r.*` reaches the same storage `dst` does, and the caller's `box` ends
up holding a reference to `store`'s local.

```metall
{
    struct RefBox { p &Int }
    struct Holder { r &mut RefBox }
    fun store(dst &mut RefBox, src &Int) void {
        let h = Holder(dst)
        h.r.* = RefBox(src)
    }
    fun fill(dst &mut RefBox) void {
        mut local = 12345
        store(dst, &local)
    }
    fun main() void {
        mut sink = 0
        mut box = RefBox(&sink)
        fill(&mut box)
    }
}
```

```error
test.met:10:20: reference escaping its allocation scope (via mutation of outer variable)
            mut local = 12345
            store(dst, &local)
                       ^^^^^^
        }
```

**a callback must not stash its argument in a capture, `noescape` or not**

The callback writes `inner` into the captured `stash`, which `main` reads after
`with_temp`'s `tmp` is gone. No callback may keep a reference it is handed in a
capture, so `noescape` changes nothing here and the report is the same as
without it.

```metall module
fun with_temp(f fun(noescape &mut Int) void) void {
    mut tmp = 42
    f(&mut tmp)
}

fun main() void {
    mut fallback = 7
    mut stash = &mut fallback
    with_temp(fun[&mut stash](inner &mut Int) void { stash.* = inner })
    DebugIntern.print_int(stash.*)
}
```

```error
test.met:9:31: parameter "inner" must not escape through a capture
        mut stash = &mut fallback
        with_temp(fun[&mut stash](inner &mut Int) void { stash.* = inner })
                                  ^^^^^^^^^^^^^^
        DebugIntern.print_int(stash.*)
```

**concrete method satisfies shape contract**

```metall
{
    shape S {
        fun S.do(s &mut S, x &Int) void
    }
    struct Foo { n Int }
    fun Foo.do(f &mut Foo, x &Int) void {
        f.n = 1
    }
    fun bar<T S>(t &mut T) void {
        let a = 123
        t.do(&a)
    }
    mut f = Foo(0)
    bar.<Foo>(&mut f)
}
```

```error
```

## Noescape return references

**a long-lived reference may be written through a `noescape` result**

`a` hands back the holder it was given, confined to this block. `fallback`
outlives the block, so storing a reference to it through that result is fine.

```metall
{
    struct Holder { value &Int }
    fun a(h &mut Holder) noescape &mut Holder { h }
    fun f() void {
        mut fallback = 0
        mut h = Holder(&fallback)
        let r = a(&mut h)
        r.value = &fallback
    }
}
```

```error
```

**a block-local reference may not be written through a `noescape` result**

The same shape, except `local` dies with the inner block while `h` outlives it,
so `h.value` would be left pointing at storage that is gone.

```metall
{
    struct Holder { value &Int }
    fun a(h &mut Holder) noescape &mut Holder { h }
    fun f(fallback &Int) &Int {
        mut h = Holder(fallback)
        {
            let local = 1
            a(&mut h).value = &local
        }
        h.value
    }
}
```

```error
test.met:8:31: reference escaping its allocation scope (via mutation of outer variable)
                let local = 1
                a(&mut h).value = &local
                                  ^^^^^^
            }
```

**noescape return via struct: without noescape is ok**

```metall
{
    struct Holder { r &Int }
    fun get_ref(h &Holder) &Int { h.r }
    fun caller(h &Holder) &Int {
        get_ref(h)
    }
}
```

```error
```

**noescape return via struct: returning the result escapes**

```metall
{
    struct Holder { r &Int }
    fun get_ref(h &Holder) noescape &Int { h.r }
    fun caller(h &Holder) &Int {
        get_ref(h)
    }
}
```

```error
test.met:5:9: reference escaping its allocation scope (via block result)
        fun caller(h &Holder) &Int {
            get_ref(h)
            ^^^^^^^^^^
        }
```

**noescape return via closure: without noescape is ok**

```metall
{
    fun use_fn(f fun() &Int) &Int {
        f()
    }
}
```

```error
```

**noescape return via closure: returning the result escapes**

```metall
{
    fun use_fn(f fun() noescape &Int) &Int {
        f()
    }
}
```

```error
test.met:3:9: reference escaping its allocation scope (via block result)
        fun use_fn(f fun() noescape &Int) &Int {
            f()
            ^^^
        }
```

**noescape return: noescape function accepted for noescape return fun-type**

```metall
{
    fun get(x &Int) noescape &Int { x }
    fun apply(f fun(&Int) noescape &Int) void {}
    apply(get)
}
```

```error
```

**noescape return confined to the call scope**

```metall
{
    fun a(x &Int) noescape &Int { x }
    mut outer = 0
    mut sink = &outer
    {
        sink = a(&outer)
    }
}
```

```error
test.met:6:9: reference escaping its allocation scope (via mutation of outer variable)
        {
            sink = a(&outer)
            ^^^^^^^^^^^^^^^^
        }
```

**without noescape the result may leave the call scope**

```metall
{
    fun a(x &Int) &Int { x }
    mut outer = 0
    mut sink = &outer
    {
        sink = a(&outer)
    }
}
```

```error
```

**noescape return used in place is fine**

```metall
{
    fun a(x &Int) noescape &Int { x }
    mut outer = 0
    let _ = a(&outer).*
}
```

```error
```

**noescape confines a ref field reached through the result**

```metall module
let g = 0
struct Holder { value &Int }
fun a(h &Holder) noescape &Holder { h }
fun main() void {
    mut h = Holder(&g)
    mut sink = &g
    {
        sink = a(&h).value
    }
}
```

```error
test.met:8:9: reference escaping its allocation scope (via mutation of outer variable)
        {
            sink = a(&h).value
            ^^^^^^^^^^^^^^^^^^
        }
```

**without noescape a reached ref field may leave**

```metall module
let g = 0
struct Holder { value &Int }
fun a(h &Holder) &Holder { h }
fun main() void {
    mut h = Holder(&g)
    mut sink = &g
    {
        sink = a(&h).value
    }
}
```

```error
```

**noescape confines a ref held inside a returned value**

```metall module
let g = 0
struct Holder { value &Int }
fun a(h Holder) noescape Holder { h }
fun main() void {
    let h = Holder(&g)
    mut sink = &g
    {
        sink = a(h).value
    }
}
```

```error
test.met:8:9: reference escaping its allocation scope (via mutation of outer variable)
        {
            sink = a(h).value
            ^^^^^^^^^^^^^^^^^
        }
```

**noescape on a type parameter is allowed (may carry a reference once bound)**

```metall module
let g = 0
fun id<T>(x &T) noescape &T { x }
fun keep<T>(x &T) noescape T { x.* }
fun main() void { let _ = id.<Int>(&g).* }
```

```error
```

**self-recursive noescape return escapes (forwards a noescape result)**

```metall module
let g = 0
fun deep(x &Int, n Int) noescape &Int {
    if n <= 0 { x } else { deep(x, n - 1) }
}
fun main() void {
    let _ = deep(&g, 3).*
}
```

```error
test.met:3:28: reference escaping its allocation scope (via block result)
    fun deep(x &Int, n Int) noescape &Int {
        if n <= 0 { x } else { deep(x, n - 1) }
                               ^^^^^^^^^^^^^^
    }
```

**noescape delegation: returning another noescape call's result escapes**

```metall
{
    mut g = 0
    fun inner(x &Int) noescape &Int { x }
    fun outer(x &Int) noescape &Int { inner(x) }
    let _ = outer(&g).*
}
```

```error
test.met:4:39: reference escaping its allocation scope (via block result)
        fun inner(x &Int) noescape &Int { x }
        fun outer(x &Int) noescape &Int { inner(x) }
                                          ^^^^^^^^
        let _ = outer(&g).*
```

**mutual recursion of noescape functions escapes**

```metall module
let g = 0
fun ping(x &Int, n Int) noescape &Int { if n <= 0 { x } else { pong(x, n - 1) } }
fun pong(x &Int, n Int) noescape &Int { if n <= 0 { x } else { ping(x, n - 1) } }
fun main() void { let _ = ping(&g, 3).* }
```

```error
test.met:2:64: reference escaping its allocation scope (via block result)
    let g = 0
    fun ping(x &Int, n Int) noescape &Int { if n <= 0 { x } else { pong(x, n - 1) } }
                                                                   ^^^^^^^^^^^^^^
    fun pong(x &Int, n Int) noescape &Int { if n <= 0 { x } else { ping(x, n - 1) } }

test.met:3:64: reference escaping its allocation scope (via block result)
    fun ping(x &Int, n Int) noescape &Int { if n <= 0 { x } else { pong(x, n - 1) } }
    fun pong(x &Int, n Int) noescape &Int { if n <= 0 { x } else { ping(x, n - 1) } }
                                                                   ^^^^^^^^^^^^^^
    fun main() void { let _ = ping(&g, 3).* }
```

**a non-noescape wrapper returning a noescape result escapes**

```metall
{
    fun inner(x &Int) noescape &Int { x }
    fun bad(x &Int) &Int { inner(x) }
}
```

```error
test.met:3:28: reference escaping its allocation scope (via block result)
        fun inner(x &Int) noescape &Int { x }
        fun bad(x &Int) &Int { inner(x) }
                               ^^^^^^^^
    }
```

**non-tail return of a noescape result from a non-noescape fun escapes**

```metall
{
    fun inner(x &Int) noescape &Int { x }
    fun bad(x &Int, c Bool) &Int {
        if c { return inner(x) }
        x
    }
}
```

```error
test.met:4:23: reference escaping its allocation scope (via return)
        fun bad(x &Int, c Bool) &Int {
            if c { return inner(x) }
                          ^^^^^^^^
            x
```

**non-tail return of a noescape result escapes even in a noescape fun**

```metall
{
    fun inner(x &Int) noescape &Int { x }
    fun good(x &Int, c Bool) noescape &Int {
        if c { return inner(x) }
        x
    }
}
```

```error
test.met:4:23: reference escaping its allocation scope (via return)
        fun good(x &Int, c Bool) noescape &Int {
            if c { return inner(x) }
                          ^^^^^^^^
            x
```

**block-wrapped noescape result extracted to the function body escapes**

```metall module
let g = 0
fun inner(x &Int) noescape &Int { x }
fun outer(x &Int) noescape &Int {
    let r = { inner(x) }
    r
}
fun main() void { let _ = outer(&g).* }
```

```error
test.met:4:15: reference escaping its allocation scope (via block result)
    fun outer(x &Int) noescape &Int {
        let r = { inner(x) }
                  ^^^^^^^^
        r
```

**noescape result stored into a struct field then returned escapes**

```metall module
let g = 0
struct Box { p &Int }
fun source() noescape &Int { &g }
fun extract() Box {
    mut b = Box(&g)
    b.p = source()
    b
}
fun main() void { let b = extract()  let _ = b.p.* }
```

```error
test.met:7:5: reference escaping its allocation scope (via block result)
        b.p = source()
        b
        ^
    }
    trace:
      test.met:6:5: stored into `b` here
            b.p = source()
            ^^^^^^^^^^^^^^
      test.met:7:5: escapes here
            b
            ^
```

**noescape result stored into an array element then returned escapes**

```metall module
let g = 0
fun source() noescape &Int { &g }
fun extract() [2]&Int {
    mut arr = [&g, &g]
    arr[0] = source()
    arr
}
fun main() void { let a = extract()  let _ = a[0].* }
```

```error
test.met:6:5: reference escaping its allocation scope (via block result)
        arr[0] = source()
        arr
        ^^^
    }
    trace:
      test.met:5:5: stored into `arr` here
            arr[0] = source()
            ^^^^^^^^^^^^^^^^^
      test.met:6:5: escapes here
            arr
            ^^^
```

**confined ref captured into a body-local closure is fine**

```metall module
let g = 0
fun source() noescape &Int { &g }
fun mk() noescape &Int {
    let r = source()
    let f = fun[r]() &Int { r }
    &g
}
fun main() void { let _ = mk().* }
```

```error
```

**closure escaping with a confined capture escapes**

```metall module
let g = 0
fun source() noescape &Int { &g }
fun mk() fun() &Int {
    let r = source()
    fun[r]() &Int { r }
}
fun main() void { let f = mk()  let _ = f().* }
```

```error
test.met:5:5: a closure cannot outlive the frame its captures live on (via block result): box it with Arena.closure()
        let r = source()
        fun[r]() &Int { r }
        ^^^^^^^^^^^^^^^^^^^
    }

test.met:5:5: reference escaping its allocation scope (via block result)
        let r = source()
        fun[r]() &Int { r }
        ^^^^^^^^^^^^^^^^^^^
    }
    trace:
      test.met:4:5: stored into `r` here
            let r = source()
            ^^^^^^^^^^^^^^^^
      test.met:5:5: captured by a closure here
            fun[r]() &Int { r }
            ^^^^^^^^^^^^^^^^^^^
      test.met:5:5: escapes here
            fun[r]() &Int { r }
            ^^^^^^^^^^^^^^^^^^^
```

**mutual recursion through a non-noescape entry leaks and escapes**

```metall module
let g = 0
fun src() noescape &Int { &g }
fun ping(n Int) noescape &Int { if n <= 0 { src() } else { pong(n - 1) } }
fun pong(n Int) &Int { ping(n) }
fun main() void {
    mut sink = &g
    {
        sink = pong(3)
    }
    let _ = sink.*
}
```

```error
test.met:3:45: reference escaping its allocation scope (via block result)
    fun src() noescape &Int { &g }
    fun ping(n Int) noescape &Int { if n <= 0 { src() } else { pong(n - 1) } }
                                                ^^^^^
    fun pong(n Int) &Int { ping(n) }

test.met:4:24: reference escaping its allocation scope (via block result)
    fun ping(n Int) noescape &Int { if n <= 0 { src() } else { pong(n - 1) } }
    fun pong(n Int) &Int { ping(n) }
                           ^^^^^^^
    fun main() void {
```

**noescape closure return is confined like any reference**

```metall module
let g = 0
fun ac() noescape fun() &Int { fun[]() &Int { &g } }
fun main() void {
    mut csink = fun[]() &Int { &g }
    {
        csink = ac()
    }
    let _ = csink().*
}
```

```error
test.met:6:9: reference escaping its allocation scope (via mutation of outer variable)
        {
            csink = ac()
            ^^^^^^^^^^^^
        }
```

## What is read through a `noescape` result may go back into the object

A `noescape` result is a borrowed view of an object. The reference dies with
the block of the call. What is read through it may be stored back into the
object, which is everything the reference reaches, and nowhere else.

**a field read through a `noescape` result may be written to another field of the same object**

`v.a` and `v.b` are read through the result of `view` and written back into
the `Pair` they came from.

```metall
{
    struct Pair {
        a &Int
        b &Int
    }
    fun view(p &mut Pair) noescape &mut Pair { p }
    fun swap(p &mut Pair) void {
        let v = view(p)
        let tmp = v.a
        v.a = v.b
        v.b = tmp
    }
}
```

```error
```

**it may be written into what the object points at**

`v.shared` is reached through `v`, so `v.extra` stays inside the object there.

```metall
{
    struct Shared { back &Int }
    struct Obj {
        extra &Int
        shared &mut Shared
    }
    fun view(o &mut Obj) noescape &mut Obj { o }
    fun link(o &mut Obj) void {
        let v = view(o)
        v.shared.back = v.extra
    }
}
```

```error
```

**such a write is still held to how long the parts of the object live**

`link` is fine on its own. In `f`, `local.extra` points at `tmp` and `s`
outlives `tmp`, so the write would leave `s.back` pointing at storage that is
gone.

```metall
{
    struct Shared { back &Int }
    struct Obj {
        extra &Int
        shared &mut Shared
    }
    fun view(o &mut Obj) noescape &mut Obj { o }
    fun link(o &mut Obj) void {
        let v = view(o)
        v.shared.back = v.extra
    }
    fun f(s &mut Shared) void {
        let tmp = 7
        mut local = Obj(&tmp, s)
        link(&mut local)
    }
}
```

```error
test.met:14:25: reference escaping its allocation scope (via mutation of outer variable)
            let tmp = 7
            mut local = Obj(&tmp, s)
                            ^^^^
            link(&mut local)
    trace:
      test.met:14:25: borrowed here
                mut local = Obj(&tmp, s)
                                ^^^^
      test.met:14:9: stored into `local` here
                mut local = Obj(&tmp, s)
                ^^^^^^^^^^^^^^^^^^^^^^^^
      test.met:15:14: passed to `test.__stmt.link` here
                link(&mut local)
                     ^^^^^^^^^^
      test.met:15:9: escapes here
                link(&mut local)
                ^^^^^^^^^^^^^^^^
```

**a method may allocate in the object's arena and keep the result in the object**

`write` allocates in `w.@a` and stores the slice into `w.d`. Called through
the `noescape` result `v`, both belong to the one `Writer`.

```metall
{
    struct Data { bytes []U8 }
    struct Writer {
        @a Arena
        d &mut Data
    }
    fun Writer.write(w &mut Writer) void {
        w.d.bytes = w.@a.slice(4, U8(65))
    }
    fun view(w &mut Writer) noescape &mut Writer { w }
    fun fill(w &mut Writer) void {
        let v = view(w)
        v.write()
    }
}
```

```error
```

**an element read through a `noescape` slice may be written to another element**

```metall
{
    fun view(xs []mut &Int) noescape []mut &Int { xs }
    fun swap(xs []mut &Int) void {
        let v = view(xs)
        let tmp = v[0]
        v[0] = v[1]
        v[1] = tmp
    }
}
```

```error
```

**it may not be written into another object**

`other` is not the `Pair` that `v.a` was read from.

```metall
{
    struct Pair {
        a &Int
        b &Int
    }
    fun view(p &mut Pair) noescape &mut Pair { p }
    fun leak(p &mut Pair, other &mut Pair) void {
        let v = view(p)
        other.a = v.a
    }
}
```

```error
test.met:9:9: reference escaping its allocation scope (via mutation of outer variable)
            let v = view(p)
            other.a = v.a
            ^^^^^^^^^^^^^
        }
```

**a destination that may be another object is rejected**

`dst` is the object or `other`, depending on `flag`.

```metall
{
    struct Pair {
        a &Int
        b &Int
    }
    fun view(p &mut Pair) noescape &mut Pair { p }
    fun leak(p &mut Pair, other &mut Pair, flag Bool) void {
        let v = view(p)
        let dst = if flag { v } else { other }
        dst.a = v.b
    }
}
```

```error
test.met:10:9: reference escaping its allocation scope (via mutation of outer variable)
            let dst = if flag { v } else { other }
            dst.a = v.b
            ^^^^^^^^^^^
        }
```

**a reference into the object itself may not be stored, not even into what the object points at**

`&v.n` is good for this block only, like `v`. `v.shared` would keep it for
longer.

```metall
{
    struct Shared { back &Int }
    struct Obj {
        n Int
        shared &mut Shared
    }
    fun view(o &mut Obj) noescape &mut Obj { o }
    fun pin(o &mut Obj) void {
        let v = view(o)
        v.shared.back = &v.n
    }
}
```

```error
test.met:10:25: reference escaping its allocation scope (via mutation of outer variable)
            let v = view(o)
            v.shared.back = &v.n
                            ^^^^
        }
    trace:
      test.met:9:9: stored into `v` here
                let v = view(o)
                ^^^^^^^^^^^^^^^
      test.met:10:9: escapes here
                v.shared.back = &v.n
                ^^^^^^^^^^^^^^^^^^^^
```

**a method that keeps a reference to its receiver cannot be called through a `noescape` result**

`pin` stores `&o.n` into `o.shared`, which is the store of the case before.

```metall
{
    struct Shared { back &Int }
    struct Obj {
        n Int
        shared &mut Shared
    }
    fun Obj.pin(o &mut Obj) void {
        o.shared.back = &o.n
    }
    fun view(o &mut Obj) noescape &mut Obj { o }
    fun f(o &mut Obj) void {
        let v = view(o)
        v.pin()
    }
}
```

```error
test.met:13:9: reference escaping its allocation scope (via mutation of outer variable)
            let v = view(o)
            v.pin()
            ^^^^^^^
        }
    trace:
      test.met:12:9: stored into `v` here
                let v = view(o)
                ^^^^^^^^^^^^^^^
      test.met:13:9: passed to `test.__stmt.Obj.pin` here
                v.pin()
                ^
      test.met:13:9: escapes here
                v.pin()
                ^^^^^^^
```

**memory nobody can see is no part of the object**

`h.a` points into memory an extern handed back, and so does `other`. To the
compiler all such memory is one piece, but `other` is another `Holder` and no
part of `h`.

```metall module
struct Holder {
    a &Int
}

extern fun get_int() &Int
extern fun get_holder() &mut Holder

fun Holder.view(h &mut Holder) noescape &mut Holder {
    h
}

fun main() void {
    let first = unsafe get_int()
    mut h = Holder(first)
    let other = unsafe get_holder()
    let v = h.view()
    other.a = v.a
}
```

```error
test.met:17:5: reference escaping its allocation scope (via mutation of outer variable)
        let v = h.view()
        other.a = v.a
        ^^^^^^^^^^^^^
    }
```

## Generic instantiation

A generic function is checked once for every set of type arguments it is called
with, against those concrete types. `Box<&Int>` carries a borrow that `Box<Int>`
does not, so what a body does with a `T` value depends on what `T` is bound to,
and `noescape` on a generic return holds in every instance.

**borrow carried through a generic type parameter escapes**

```metall module
let g = 0
struct Box<T> { value T }
fun unbox<T>(b Box<T>) T { b.value }
fun main() void {
    mut sink = &g
    {
        let inner = 5
        sink = unbox.<&Int>(Box<&Int>(&inner))
    }
}
```

```error
test.met:8:39: reference escaping its allocation scope (via mutation of outer variable)
            let inner = 5
            sink = unbox.<&Int>(Box<&Int>(&inner))
                                          ^^^^^^
        }
```

**generic noescape return is enforced**

```metall module
let g = 0
fun borrow<T>(x &T) noescape &T { x }
fun main() void {
    mut sink = &g
    {
        sink = borrow.<Int>(&g)
    }
}
```

```error
test.met:6:9: reference escaping its allocation scope (via mutation of outer variable)
        {
            sink = borrow.<Int>(&g)
            ^^^^^^^^^^^^^^^^^^^^^^^
        }
```

**generic noescape return used in place is fine**

```metall module
let g = 0
fun borrow<T>(x &T) noescape &T { x }
fun main() void {
    let _ = borrow.<Int>(&g).*
}
```

```error
```

**generic self-recursive noescape return escapes**

```metall module
let g = 0
fun deep<T>(x &T, n Int) noescape &T {
    if n <= 0 { x } else { deep.<T>(x, n - 1) }
}
fun main() void {
    let _ = deep.<Int>(&g, 3).*
}
```

```error
test.met:3:28: reference escaping its allocation scope (via block result)
    fun deep<T>(x &T, n Int) noescape &T {
        if n <= 0 { x } else { deep.<T>(x, n - 1) }
                               ^^^^^^^^^^^^^^^^^^
    }
```

## Uninstantiated generics

A generic function is checked once per instantiation, so one that no call site
instantiates has no instance to check. It is checked once anyway, with every
type parameter bound to an opaque stand-in, which is enough to see a borrow of
storage that dies with the body.

**a generic function nobody calls is still checked for escapes**

```metall module
fun dangle<T>(x T) &T {
    let y = x
    &y
}

fun main() void {
    DebugIntern.print_int(1)
}
```

```error
test.met:3:5: reference escaping its allocation scope (via block result)
        let y = x
        &y
        ^^
    }
```

**an instantiated generic is analyzed through its instances, not abstractly**

The stand-in stands for an unconstrained type parameter only. A parameter
with a shape constraint dispatches members through it, which needs a concrete
type, so such a declaration is analyzed only where it is instantiated.

```metall module
shape Reader {
    fun Reader.read(r &Reader) Int
}

struct File { fd Int }

fun File.read(f &File) Int { f.fd }

fun peek<T Reader>(r &T) Int {
    let local = r.read()
    local
}

fun main() void {
    let f = File(3)
    DebugIntern.print_int(peek.<File>(&f))
}
```

```error
```

## References To Temporaries

**ref to call result used in place is fine**

```metall
{
    fun make() Int { 1 }
    fun take(x &Int) void {}
    take(&make())
}
```

```error
```

**ref to call result cannot escape via block result**

```metall
{
    fun make() Int { 1 }
    let r = {
        &make()
    }
    r
}
```

```error
test.met:4:9: reference escaping its allocation scope (via block result)
        let r = {
            &make()
            ^^^^^^^
        }
```

**mut ref to call result cannot escape via return**

```metall
{
    fun make() Int { 1 }
    fun leak() &mut Int { &mut make() }
    leak()
}
```

```error
test.met:3:27: reference escaping its allocation scope (via block result)
        fun make() Int { 1 }
        fun leak() &mut Int { &mut make() }
                              ^^^^^^^^^^^
        leak()
```

**ref to struct literal cannot escape via return**

```metall
{
    struct Pair {
        a Int
        b Int
    }
    fun leak() &Pair { &Pair(1, 2) }
    leak()
}
```

```error
test.met:6:24: reference escaping its allocation scope (via block result)
        }
        fun leak() &Pair { &Pair(1, 2) }
                           ^^^^^^^^^^^
        leak()
```

## Shape contract verification

**concrete impl with side effect into self escapes via shape call**

```metall
{
    shape S {
        fun S.do(s &mut S, x &Int) void
    }
    struct Bag { r &Int }
    fun Bag.do(b &mut Bag, x &Int) void {
        b.r = x
    }
    fun caller<T S>(t &mut T) void {
        let a = 1
        t.do(&a)
    }
    mut b = Bag(&0)
    caller.<Bag>(&mut b)
}
```

```error
test.met:11:14: reference escaping its allocation scope (via mutation of outer variable)
            let a = 1
            t.do(&a)
                 ^^
        }
```

## Deref-assign into a field of a longer-lived struct

`let pp = &mut b.p` followed by `pp.* = <inner ref>` writes into `b.p`, so it
escapes whenever `b` outlives the reference written. That holds whether `b` is a
local value, an arena allocation, or reached through a reference.

**deref-assign into stack struct field escapes**

```metall
{
    struct Box { p &Int }
    mut seed = 0
    mut b = Box(&seed)
    {
        mut w = 99
        let pp = &mut b.p
        pp.* = &w
    }
}
```

```error
test.met:8:16: reference escaping its allocation scope (via deref assignment)
            let pp = &mut b.p
            pp.* = &w
                   ^^
        }
```

**deref-assign into heap struct field escapes**

```metall
{
    struct Box { p &Int }
    let @a = Arena()
    mut seed = 0
    let b = @a.new.<Box>(Box(&seed))
    {
        mut w = 99
        let pp = &mut b.p
        pp.* = &w
    }
}
```

```error
test.met:9:16: reference escaping its allocation scope (via deref assignment)
            let pp = &mut b.p
            pp.* = &w
                   ^^
        }
```

**deref-assign into ref-projected struct field escapes**

```metall
{
    struct Box { p &Int }
    let @a = Arena()
    let inner = @a.new.<Int>(0)
    mut holder = Box(inner)
    let b = &mut holder
    {
        mut w = 99
        let pp = &mut b.p
        pp.* = &w
    }
}
```

```error
test.met:10:16: reference escaping its allocation scope (via deref assignment)
            let pp = &mut b.p
            pp.* = &w
                   ^^
        }
```

**for &x deref-assign into a same-scope heap struct field does not escape**

The arena holding `b` and the array literal the loop iterates are both created
in this block, so `b.p` cannot be read after the elements are gone. Nesting the
loop in a block of its own would make the elements die before the arena, and
that is an escape.

```metall
{
    struct Box { p &Int }
    let @a = Arena()
    mut seed = 0
    let b = @a.new.<Box>(Box(&seed))
    for &x in [1, 2, 3] {
        let pp = &mut b.p
        pp.* = x
    }
}
```

```error
```

**deref-assign into heap field with no alias escapes**

Both `b` and `b.p` live in `@a`, so no stack storage is involved anywhere in the
write. `pp` still names the arena field, and `&w` dies with the inner block.

```metall
{
    struct Box { p &Int }
    let @a = Arena()
    let inner = @a.new.<Int>(0)
    let b = @a.new.<Box>(Box(inner))
    {
        mut w = 99
        let pp = &mut b.p
        pp.* = &w
    }
}
```

```error
test.met:9:16: reference escaping its allocation scope (via deref assignment)
            let pp = &mut b.p
            pp.* = &w
                   ^^
        }
```

**deref-assign into same-scope heap field is fine**

```metall
{
    struct Box { p &Int }
    let @a = Arena()
    let inner = @a.new.<Int>(0)
    let b = @a.new.<Box>(Box(inner))
    mut w = 99
    let pp = &mut b.p
    pp.* = &w
}
```

```error
```

**deref-assign through conditional two-arena referent escapes**

`sel` may point at the `@outer` box or the `@inner` one, so `pp` reaches both.
`mid` outlives `@inner` but not `@outer`, and a write that escapes on either
route is reported.

```metall
{
    struct Box { p &Int }
    let @outer = Arena()
    let oi = @outer.new.<Int>(0)
    let bo = @outer.new.<Box>(Box(oi))
    {
        mut mid = 7
        {
            let @inner = Arena()
            let ii = @inner.new.<Int>(0)
            let bi = @inner.new.<Box>(Box(ii))
            let sel = if true { bo } else { bi }
            let pp = &mut sel.p
            pp.* = &mid
        }
    }
}
```

```error
test.met:14:20: reference escaping its allocation scope (via deref assignment)
                let pp = &mut sel.p
                pp.* = &mid
                       ^^^^
            }
```

## `&x` names where `x` lives, not what `x` points at

A deref-assign is checked against the storage the pointer leads to. `&mut local`
leads to `local`'s own storage even when `local` holds a reference to something
older, and a pointer that may lead into an arena is checked against the arena.

**deref-assign overwriting a same-scope ref does not escape**

`pp` leads to `local`, which shares its block with `z`, so overwriting `local`
with `&z` leaves it pointing at storage that is still alive. That `local` held
`&outer` beforehand does not make the write reach `outer`.

```metall
{
    mut outer = 0
    {
        mut local = &outer
        mut pp = &mut local
        mut z = 5
        pp.* = &z
    }
}
```

```error
```

**deref-assign through a pointer that may lead into an arena escapes**

`sel` is either `&mut sbox`, which dies with the innermost block, or `bh`, which
lives in `@outer` and outlives `mid`. Writing `&mid` through `sel.p` is reported
because on the `@outer` route the reference stays readable after `mid` is gone.

```metall
{
    struct Box { p &Int }
    let @outer = Arena()
    let oi = @outer.new.<Int>(0)
    let bh = @outer.new.<Box>(Box(oi))
    {
        mut mid = 7
        {
            mut sbox = Box(oi)
            let sel = if true { &mut sbox } else { bh }
            let pp = &mut sel.p
            pp.* = &mid
        }
    }
}
```

```error
test.met:12:20: reference escaping its allocation scope (via deref assignment)
                let pp = &mut sel.p
                pp.* = &mid
                       ^^^^
            }
```

## Every deref step leads to different storage

A write is checked against the storage the whole place names. `w.*.*` writes two
steps past `w`, which is neither `w` nor what `w` points at, and a reference read
out of a place reaches everything any step of it can lead to. Losing a step
either misses an escape or reports a write that stays in scope.

**a write two derefs deep into a longer-lived ref escapes**

`w.*.*` names `y`, declared in the outer block. `v` dies with the inner block,
so the reference stored into `y` would outlive what it points at.

```metall
{
    mut x = 0
    mut y = &x
    {
        mut z = &mut y
        mut w = &mut z
        mut v = 99
        w.*.* = &v
    }
}
```

```error
test.met:8:17: reference escaping its allocation scope (via deref assignment)
            mut v = 99
            w.*.* = &v
                    ^^
        }
```

**a write three derefs deep into a longer-lived ref escapes**

`u.*.*.*` names `y`, declared in the outer block, and `v` dies with the inner
block. Depth changes nothing about the rule.

```metall
{
    mut x = 0
    mut y = &x
    {
        mut z = &mut y
        mut w = &mut z
        mut u = &mut w
        mut v = 99
        u.*.*.* = &v
    }
}
```

```error
test.met:9:19: reference escaping its allocation scope (via deref assignment)
            mut v = 99
            u.*.*.* = &v
                      ^^
        }
```

**a write two derefs deep into a struct field escapes**

`ppb.*.*.p` names `b.p` in the outer block, and `local` dies with the inner one.

```metall
{
    struct Box { p &Int }
    mut x = 0
    mut b = Box(&x)
    {
        mut pb = &mut b
        mut ppb = &mut pb
        mut local = 99
        ppb.*.*.p = &local
    }
}
```

```error
test.met:9:21: reference escaping its allocation scope (via mutation of outer variable)
            mut local = 99
            ppb.*.*.p = &local
                        ^^^^^^
        }
```

**a write two derefs deep into a same-scope ref does not escape**

`w.*.*` names `y`, which shares its block with `v`, so the stored reference
cannot outlive what it points at.

```metall
{
    mut x = 0
    mut y = &x
    mut z = &mut y
    mut w = &mut z
    mut v = 99
    w.*.* = &v
}
```

```error
```

**closure side-effect into captured &mut struct field escapes**

The closure captures `box` by `&mut` and writes a reference to its own local
into `box.p`. `box` outlives the closure body, so `&local` escapes.

```metall
fun foo() void {
    struct Box { p &Int }
    mut x = 0
    mut box = Box(&x)
    let store = fun[&mut box]() void {
        mut local = 99
        box.p = &local
    }
    store()
}
```

```error
test.met:7:17: reference escaping its allocation scope (via mutation of outer variable)
            mut local = 99
            box.p = &local
                    ^^^^^^
        }
```

**closure side-effect into captured &mut struct field with a same-scope ref does not escape**

The closure captures `box` by `&mut` and `other` by `&`, then writes the
same-scope ref `other` into the field. Nothing dangles.

```metall
fun foo() void {
    struct Box { p &Int }
    mut x = 0
    mut other = 7
    mut box = Box(&x)
    let store = fun[&mut box, &other]() void {
        box.p = other
    }
    store()
}
```

```error
```

## Copying an element out of a slice does not copy the slice's backing

`shapes[i]` and `s[0]` are elements. Each reaches what that element points at,
not the storage the slice covers, so a copy of an element may outlive the slice
it came from. Storing the slice itself is the other way round: it carries the
storage it covers.

**copying a stack-backed slice into an arena drops the stack backing**

`new_sprite` copies each element of `shapes` into `copy`, which lives in `@a`.
The `points` of each shape already live in `@a` and are what the copies reach.
The array the source slice covers is not, and no copy points into it.

```metall
{
    struct Shape { points []Int }
    struct Sprite { shapes []Shape }
    fun new_sprite(shapes []Shape, @a Arena) Sprite {
        let copy = unsafe @a.slice_uninit.<Shape>(shapes.len)
        for i in 0..shapes.len {
            copy[i] = shapes[i]
        }
        Sprite(copy)
    }
    fun make_shape(@a Arena) Shape {
        let pts = @a.slice.<Int>(3, 0)
        Shape(pts)
    }
    fun build(@a Arena) Sprite {
        new_sprite([make_shape(@a)][..], @a)
    }
}
```

```error
```

**returning a slice element drops the slice's own backing**

`first` returns `s[0]`, the element, not the slice. The slice `arr` is backed by a
local arena, but the returned reference points at the caller's `target`, so it does
not dangle.

```metall
{
    fun first(s []&Int) &Int { s[0] }
    fun get(target &Int) &Int {
        let @a = Arena()
        let arr = @a.slice.<&Int>(1, target)
        first(arr)
    }
}
```

```error
```

**an element whose content is shorter-lived than the arena still escapes**

Only the storage the source slice covers is left behind. What the elements point
at is kept, so copying a shape whose `points` live in `@inner` into the
longer-lived `@a` still escapes.

```metall
{
    struct Shape { points []Int }
    struct Sprite { shapes []Shape }
    fun new_sprite(shapes []Shape, @a Arena) Sprite {
        let copy = unsafe @a.slice_uninit.<Shape>(shapes.len)
        for i in 0..shapes.len {
            copy[i] = shapes[i]
        }
        Sprite(copy)
    }
    fun make_shape(@a Arena) Shape {
        let pts = @a.slice.<Int>(3, 0)
        Shape(pts)
    }
    fun bad(@a Arena) Sprite {
        let @inner = Arena()
        let s = make_shape(@inner)
        new_sprite([s][..], @a)
    }
}
```

```error
test.met:18:9: reference escaping its allocation scope (via mutation of outer variable)
            let s = make_shape(@inner)
            new_sprite([s][..], @a)
            ^^^^^^^^^^^^^^^^^^^^^^^
        }
    trace:
      test.met:16:22: arena created here
                let @inner = Arena()
                             ^^^^^^^
      test.met:16:9: stored into `@inner` here
                let @inner = Arena()
                ^^^^^^^^^^^^^^^^^^^^
      test.met:17:28: passed to `test.__stmt.make_shape` here
                let s = make_shape(@inner)
                                   ^^^^^^
      test.met:17:17: returned from `test.__stmt.make_shape` here
                let s = make_shape(@inner)
                        ^^^^^^^^^^^^^^^^^^
      test.met:17:9: stored into `s` here
                let s = make_shape(@inner)
                ^^^^^^^^^^^^^^^^^^^^^^^^^^
      test.met:18:20: passed to `test.__stmt.new_sprite` here
                new_sprite([s][..], @a)
                           ^^^^^^^
      test.met:18:9: escapes here
                new_sprite([s][..], @a)
                ^^^^^^^^^^^^^^^^^^^^^^^
```

**a slice stored in an arena box keeps its backing borrow**

A bare slice is a borrow like a ref: boxing one into an arena must carry the
slice's backing, or a stack-backed slice would outlive its frame inside the box.

```metall
{
    struct Box { s []U8 }
    fun leak(@a Arena) void {
        let b = {
            mut buf = [U8(1), U8(2)]
            @a.new.<Box>(Box(buf[..]))
        }
    }
}
```

```error
test.met:6:30: reference escaping its allocation scope (via arena allocation)
                mut buf = [U8(1), U8(2)]
                @a.new.<Box>(Box(buf[..]))
                                 ^^^^^^^
            }
```

**an argument embedded into an arena box keeps its whole borrow**

`boxed` puts `p` inside the box it hands back, so the result reaches everything
`p` reaches. Putting a value into a box is not the same as reading one out of a
box, and none of the argument's borrow may be dropped on the way in.

```metall
{
    struct Box { p &Int }
    fun boxed(p &Int, @a Arena) &Box {
        @a.new.<Box>(Box(p))
    }
    fun leak(@a Arena) void {
        let b = {
            mut y = 2
            boxed(&y, @a)
        }
    }
}
```

```error
test.met:9:19: reference escaping its allocation scope (via mutation of outer variable)
                mut y = 2
                boxed(&y, @a)
                      ^^
            }
```

## A closure carries its captures wherever the closure value goes

A closure value reaches what it captured, so reading it back out of a struct
field, an arena box or an opaque call keeps the captures. Calling one gives back
what its body returns, which may be a capture, and that result escapes exactly
as returning the captured local directly would.

**captured local returned through closure call escapes**

```metall
fun bar() &Int {
    mut local = 99
    let g = fun[&local]() &Int { local }
    g()
}
```

```error
test.met:3:17: reference escaping its allocation scope (via block result)
        mut local = 99
        let g = fun[&local]() &Int { local }
                    ^^^^^^
        g()
    trace:
      test.met:3:17: borrowed here
            let g = fun[&local]() &Int { local }
                        ^^^^^^
      test.met:3:13: captured by a closure here
            let g = fun[&local]() &Int { local }
                    ^^^^^^^^^^^^^^^^^^^^^^^^^^^^
      test.met:3:5: stored into `g` here
            let g = fun[&local]() &Int { local }
            ^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^
      test.met:4:5: returned by a called fun value here
            g()
            ^^^
      test.met:4:5: escapes here
            g()
            ^^^
```

**captured local escapes through closure call bound to a let**

Binding the call result to `r` first does not shorten the capture's reach: `r`
holds a reference to `local`, and the block hands `r` back.

```metall
fun bar() &Int {
    mut local = 99
    let g = fun[&local]() &Int { local }
    let r = g()
    r
}
```

```error
test.met:3:17: reference escaping its allocation scope (via block result)
        mut local = 99
        let g = fun[&local]() &Int { local }
                    ^^^^^^
        let r = g()
    trace:
      test.met:3:17: borrowed here
            let g = fun[&local]() &Int { local }
                        ^^^^^^
      test.met:3:13: captured by a closure here
            let g = fun[&local]() &Int { local }
                    ^^^^^^^^^^^^^^^^^^^^^^^^^^^^
      test.met:3:5: stored into `g` here
            let g = fun[&local]() &Int { local }
            ^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^
      test.met:4:13: returned by a called fun value here
            let r = g()
                    ^^^
      test.met:4:5: stored into `r` here
            let r = g()
            ^^^^^^^^^^^
      test.met:5:5: escapes here
            r
            ^
```

**captured local escapes through a higher-order function**

```metall
{
    fun apply(f fun() &Int) &Int { f() }
    fun foo() &Int {
        mut local = 99
        apply(fun[&local]() &Int { local })
    }
}
```

```error
test.met:5:19: reference escaping its allocation scope (via block result)
            mut local = 99
            apply(fun[&local]() &Int { local })
                      ^^^^^^
        }
```

**captured-by-value ref returned through closure call escapes**

```metall
fun bar() &Int {
    mut local = 99
    let r = &local
    let g = fun[r]() &Int { r }
    g()
}
```

```error
test.met:3:13: reference escaping its allocation scope (via block result)
        mut local = 99
        let r = &local
                ^^^^^^
        let g = fun[r]() &Int { r }
    trace:
      test.met:3:13: borrowed here
            let r = &local
                    ^^^^^^
      test.met:3:5: stored into `r` here
            let r = &local
            ^^^^^^^^^^^^^^
      test.met:4:13: captured by a closure here
            let g = fun[r]() &Int { r }
                    ^^^^^^^^^^^^^^^^^^^
      test.met:4:5: stored into `g` here
            let g = fun[r]() &Int { r }
            ^^^^^^^^^^^^^^^^^^^^^^^^^^^
      test.met:5:5: returned by a called fun value here
            g()
            ^^^
      test.met:5:5: escapes here
            g()
            ^^^
```

**closure call returning a captured param does not escape**

```metall
fun bar(outer &Int) &Int {
    let g = fun[outer]() &Int { outer }
    g()
}
```

```error
```

**closure read out of a struct field keeps its captures**

A closure read back out of `h.f` is the same closure value, so calling it hands
back the capture of `local` just as calling the literal would.

```metall
fun bar() &Int {
    struct Holder { f fun() &Int }
    mut local = 99
    let h = Holder(fun[&local]() &Int { local })
    let fn = h.f
    fn()
}
```

```error
test.met:4:24: reference escaping its allocation scope (via block result)
        mut local = 99
        let h = Holder(fun[&local]() &Int { local })
                           ^^^^^^
        let fn = h.f
    trace:
      test.met:4:24: borrowed here
            let h = Holder(fun[&local]() &Int { local })
                               ^^^^^^
      test.met:4:20: captured by a closure here
            let h = Holder(fun[&local]() &Int { local })
                           ^^^^^^^^^^^^^^^^^^^^^^^^^^^^
      test.met:4:5: stored into `h` here
            let h = Holder(fun[&local]() &Int { local })
            ^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^
      test.met:5:5: stored into `fn` here
            let fn = h.f
            ^^^^^^^^^^^^
      test.met:6:5: returned by a called fun value here
            fn()
            ^^^^
      test.met:6:5: escapes here
            fn()
            ^^^^
```

**an unreturned capture escapes with the closure, an over-rejection we accept**

The body hands back `p` and never `local`, but a closure is one struct holding
both, and a call hands back what any capture points at. Written as a named
function taking `local` and `p` as parameters it is accepted.

```metall
fun bar(p &Int) &Int {
    mut local = 99
    let g = fun[&local, p]() &Int { p }
    g()
}
```

```error
test.met:3:17: reference escaping its allocation scope (via block result)
        mut local = 99
        let g = fun[&local, p]() &Int { p }
                    ^^^^^^
        g()
    trace:
      test.met:3:17: borrowed here
            let g = fun[&local, p]() &Int { p }
                        ^^^^^^
      test.met:3:13: captured by a closure here
            let g = fun[&local, p]() &Int { p }
                    ^^^^^^^^^^^^^^^^^^^^^^^^^^^
      test.met:3:5: stored into `g` here
            let g = fun[&local, p]() &Int { p }
            ^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^
      test.met:4:5: returned by a called fun value here
            g()
            ^^^
      test.met:4:5: escapes here
            g()
            ^^^
```

**by-ref capture alongside a param capture returns the local and escapes**

The closure captures both `local` and the param `p`, and its body hands back
`local`, which dies with `bar`.

```metall
fun bar(p &Int) &Int {
    mut local = 99
    let g = fun[&local, p]() &Int { local }
    g()
}
```

```error
test.met:3:17: reference escaping its allocation scope (via block result)
        mut local = 99
        let g = fun[&local, p]() &Int { local }
                    ^^^^^^
        g()
    trace:
      test.met:3:17: borrowed here
            let g = fun[&local, p]() &Int { local }
                        ^^^^^^
      test.met:3:13: captured by a closure here
            let g = fun[&local, p]() &Int { local }
                    ^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^
      test.met:3:5: stored into `g` here
            let g = fun[&local, p]() &Int { local }
            ^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^
      test.met:4:5: returned by a called fun value here
            g()
            ^^^
      test.met:4:5: escapes here
            g()
            ^^^
```

**a closure read back two struct levels deep keeps its capture**

The closure capturing `&local` is stored in `Outer.inner.f`. Reading it back
through `o.inner.f` gives the same closure value, so calling it hands back
`local` and the result dangles.

```metall
fun bar() &Int {
    struct Inner { f fun() &Int }
    struct Outer { inner Inner }
    mut local = 99
    let o = Outer(Inner(fun[&local]() &Int { local }))
    o.inner.f()
}
```

```error
test.met:5:29: reference escaping its allocation scope (via block result)
        mut local = 99
        let o = Outer(Inner(fun[&local]() &Int { local }))
                                ^^^^^^
        o.inner.f()
    trace:
      test.met:5:29: borrowed here
            let o = Outer(Inner(fun[&local]() &Int { local }))
                                    ^^^^^^
      test.met:5:25: captured by a closure here
            let o = Outer(Inner(fun[&local]() &Int { local }))
                                ^^^^^^^^^^^^^^^^^^^^^^^^^^^^
      test.met:5:5: stored into `o` here
            let o = Outer(Inner(fun[&local]() &Int { local }))
            ^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^
      test.met:6:5: returned by a called fun value here
            o.inner.f()
            ^^^^^^^^^^^
      test.met:6:5: escapes here
            o.inner.f()
            ^^^^^^^^^^^
```

**a closure returned by value through an unknown function keeps its captures**

`mk` is opaque (a fun-typed param), so its result must be assumed to hold the
closure, captures included, even though `H` is a plain value.

```metall
{
    struct H { f fun() &Int }
    fun leak(mk fun(fun() &Int) H) &Int {
        mut x = 1
        let c = fun[&x]() &Int { x }
        let h = mk(c)
        h.f()
    }
}
```

```error
test.met:5:21: reference escaping its allocation scope (via block result)
            mut x = 1
            let c = fun[&x]() &Int { x }
                        ^^
            let h = mk(c)
    trace:
      test.met:5:21: borrowed here
                let c = fun[&x]() &Int { x }
                            ^^
      test.met:5:17: captured by a closure here
                let c = fun[&x]() &Int { x }
                        ^^^^^^^^^^^^^^^^^^^^
      test.met:5:9: stored into `c` here
                let c = fun[&x]() &Int { x }
                ^^^^^^^^^^^^^^^^^^^^^^^^^^^^
      test.met:6:20: passed to a called fun value here
                let h = mk(c)
                           ^
      test.met:6:17: returned by a called fun value here
                let h = mk(c)
                        ^^^^^
      test.met:6:9: stored into `h` here
                let h = mk(c)
                ^^^^^^^^^^^^^
      test.met:7:9: returned by a called fun value here
                h.f()
                ^^^^^
      test.met:7:9: escapes here
                h.f()
                ^^^^^
```

**a capture survives reading the closure's holder through a reference**

`mk` may put `c` into an `H` in `@a` and hand back a reference to it. A closure
keeps its capture however the value holding it is reached, including through a
reference to that holder.

```metall
{
    struct H { f fun() &Int }
    fun leak(mk fun(fun() &Int, Arena) &H) &Int {
        let @a = Arena()
        mut x = 1
        let c = fun[&x]() &Int { x }
        let h = mk(c, @a)
        h.f()
    }
}
```

```error
test.met:6:21: reference escaping its allocation scope (via block result)
            mut x = 1
            let c = fun[&x]() &Int { x }
                        ^^
            let h = mk(c, @a)
    trace:
      test.met:6:21: borrowed here
                let c = fun[&x]() &Int { x }
                            ^^
      test.met:6:17: captured by a closure here
                let c = fun[&x]() &Int { x }
                        ^^^^^^^^^^^^^^^^^^^^
      test.met:6:9: stored into `c` here
                let c = fun[&x]() &Int { x }
                ^^^^^^^^^^^^^^^^^^^^^^^^^^^^
      test.met:7:20: passed to a called fun value here
                let h = mk(c, @a)
                           ^
      test.met:7:17: written through a called fun value here
                let h = mk(c, @a)
                        ^^^^^^^^^
      test.met:4:9: stored into `@a` here
                let @a = Arena()
                ^^^^^^^^^^^^^^^^
      ... 4 more steps
      test.met:8:9: escapes here
                h.f()
                ^^^^^
```

**an arena-boxed capturing closure read back through the box keeps its captures**

```metall
{
    struct H { f fun() &Int }
    fun boxit(c fun() &Int, @a Arena) &H {
        @a.new.<H>(H(c))
    }
    fun leak(@a Arena) &Int {
        mut x = 1
        let c = fun[&x]() &Int { x }
        let h = boxit(c, @a)
        h.f()
    }
}
```

```error
test.met:9:17: a closure cannot outlive the frame its captures live on (via mutation of outer variable): box it with Arena.closure()
            let c = fun[&x]() &Int { x }
            let h = boxit(c, @a)
                    ^^^^^^^^^^^^
            h.f()
    trace:
      test.met:8:17: captured by a closure here
                let c = fun[&x]() &Int { x }
                        ^^^^^^^^^^^^^^^^^^^^
      test.met:8:9: stored into `c` here
                let c = fun[&x]() &Int { x }
                ^^^^^^^^^^^^^^^^^^^^^^^^^^^^
      test.met:9:23: passed to `test.__stmt.boxit` here
                let h = boxit(c, @a)
                              ^
      test.met:9:17: escapes here
                let h = boxit(c, @a)
                        ^^^^^^^^^^^^

test.met:8:21: reference escaping its allocation scope (via mutation of outer variable)
            mut x = 1
            let c = fun[&x]() &Int { x }
                        ^^
            let h = boxit(c, @a)
    trace:
      test.met:8:21: borrowed here
                let c = fun[&x]() &Int { x }
                            ^^
      test.met:8:17: captured by a closure here
                let c = fun[&x]() &Int { x }
                        ^^^^^^^^^^^^^^^^^^^^
      test.met:8:9: stored into `c` here
                let c = fun[&x]() &Int { x }
                ^^^^^^^^^^^^^^^^^^^^^^^^^^^^
      test.met:9:23: passed to `test.__stmt.boxit` here
                let h = boxit(c, @a)
                              ^
      test.met:9:17: escapes here
                let h = boxit(c, @a)
                        ^^^^^^^^^^^^
```

**a closure read back out of a holder that a fun value built in an arena keeps its captures**

`mk` may put `c` into an `H` in `@a` and hand that back. `h.f` is then `c`,
which returns `&x`, and passing it on to `apply` changes nothing about that.

```metall
{
    struct H { f fun() &Int }
    fun apply(f fun() &Int) &Int { f() }
    fun leak(mk fun(fun() &Int, Arena) &H) &Int {
        let @a = Arena()
        mut x = 1
        let c = fun[&x]() &Int { x }
        let h = mk(c, @a)
        apply(h.f)
    }
}
```

```error
test.met:7:21: reference escaping its allocation scope (via block result)
            mut x = 1
            let c = fun[&x]() &Int { x }
                        ^^
            let h = mk(c, @a)
    trace:
      test.met:7:21: borrowed here
                let c = fun[&x]() &Int { x }
                            ^^
      test.met:7:17: captured by a closure here
                let c = fun[&x]() &Int { x }
                        ^^^^^^^^^^^^^^^^^^^^
      test.met:7:9: stored into `c` here
                let c = fun[&x]() &Int { x }
                ^^^^^^^^^^^^^^^^^^^^^^^^^^^^
      test.met:8:20: passed to a called fun value here
                let h = mk(c, @a)
                           ^
      test.met:8:17: written through a called fun value here
                let h = mk(c, @a)
                        ^^^^^^^^^
      test.met:5:9: stored into `@a` here
                let @a = Arena()
                ^^^^^^^^^^^^^^^^
      ... 5 more steps
      test.met:9:9: escapes here
                apply(h.f)
                ^^^^^^^^^^
```

**a fun value handed nowhere to keep its argument cannot hand it back inside a holder**

`mk` gets `c` and nothing else: no arena and no `&mut`. A fun value may not keep
what it is given, so the `H` it hands back does not hold `c`, and `h.f()` does
not return `&x`.

```metall
{
    struct H { f fun() &Int }
    fun no_leak(mk fun(fun() &Int) &H) &Int {
        mut x = 1
        let c = fun[&x]() &Int { x }
        let h = mk(c)
        h.f()
    }
}
```

```error
```

**a closure keeps its captures inside a struct parameter**

`call` gets the struct by value and calls the closure in it. The struct also
holds `p`, which changes nothing: the closure still returns `&x`.

```metall
{
    struct Both {
        f fun() &Int
        p &Int
    }
    fun call(b Both) &Int { b.f() }
    fun leak(p &Int) &Int {
        mut x = 1
        let c = fun[&x]() &Int { x }
        call(Both(c, p))
    }
}
```

```error
test.met:9:21: reference escaping its allocation scope (via block result)
            mut x = 1
            let c = fun[&x]() &Int { x }
                        ^^
            call(Both(c, p))
    trace:
      test.met:9:21: borrowed here
                let c = fun[&x]() &Int { x }
                            ^^
      test.met:9:17: captured by a closure here
                let c = fun[&x]() &Int { x }
                        ^^^^^^^^^^^^^^^^^^^^
      test.met:9:9: stored into `c` here
                let c = fun[&x]() &Int { x }
                ^^^^^^^^^^^^^^^^^^^^^^^^^^^^
      test.met:10:14: passed to `test.__stmt.call` here
                call(Both(c, p))
                     ^^^^^^^^^^
      test.met:10:9: returned from `test.__stmt.call` here
                call(Both(c, p))
                ^^^^^^^^^^^^^^^^
      test.met:10:9: escapes here
                call(Both(c, p))
                ^^^^^^^^^^^^^^^^
```

**a closure keeps its captures inside a struct passed by reference**

```metall
{
    struct H { f fun() &Int }
    fun call(h &H) &Int { h.f() }
    fun leak() &Int {
        mut x = 1
        let c = fun[&x]() &Int { x }
        let h = H(c)
        call(&h)
    }
}
```

```error
test.met:6:21: reference escaping its allocation scope (via block result)
            mut x = 1
            let c = fun[&x]() &Int { x }
                        ^^
            let h = H(c)
    trace:
      test.met:6:21: borrowed here
                let c = fun[&x]() &Int { x }
                            ^^
      test.met:6:17: captured by a closure here
                let c = fun[&x]() &Int { x }
                        ^^^^^^^^^^^^^^^^^^^^
      test.met:6:9: stored into `c` here
                let c = fun[&x]() &Int { x }
                ^^^^^^^^^^^^^^^^^^^^^^^^^^^^
      test.met:7:9: stored into `h` here
                let h = H(c)
                ^^^^^^^^^^^^
      test.met:8:14: passed to `test.__stmt.call` here
                call(&h)
                     ^^
      test.met:8:9: returned from `test.__stmt.call` here
                call(&h)
                ^^^^^^^^
      test.met:8:9: escapes here
                call(&h)
                ^^^^^^^^
```

**a closure keeps its captures inside a slice**

```metall
{
    fun call(fs []fun() &Int) &Int { fs[0]() }
    fun leak() &Int {
        mut x = 1
        let c = fun[&x]() &Int { x }
        let fs = [c, c]
        call(fs[..])
    }
}
```

```error
test.met:5:21: reference escaping its allocation scope (via block result)
            mut x = 1
            let c = fun[&x]() &Int { x }
                        ^^
            let fs = [c, c]
    trace:
      test.met:5:21: borrowed here
                let c = fun[&x]() &Int { x }
                            ^^
      test.met:5:17: captured by a closure here
                let c = fun[&x]() &Int { x }
                        ^^^^^^^^^^^^^^^^^^^^
      test.met:5:9: stored into `c` here
                let c = fun[&x]() &Int { x }
                ^^^^^^^^^^^^^^^^^^^^^^^^^^^^
      test.met:6:9: stored into `fs` here
                let fs = [c, c]
                ^^^^^^^^^^^^^^^
      test.met:7:14: passed to `test.__stmt.call` here
                call(fs[..])
                     ^^^^^^
      test.met:7:9: returned from `test.__stmt.call` here
                call(fs[..])
                ^^^^^^^^^^^^
      test.met:7:9: escapes here
                call(fs[..])
                ^^^^^^^^^^^^
```

**an unreturned capture escapes through a higher-order call, an over-rejection we accept**

The same rule reached through `apply`. The closure hands back `p`, but it also
holds `&scratch`, and a call reads every capture.

```metall
{
    fun apply(f fun() &Int) &Int { f() }
    fun foo(p &Int) &Int {
        mut scratch = 99
        apply(fun[&scratch, p]() &Int {
            let _ = scratch.*
            p
        })
    }
}
```

```error
test.met:5:19: reference escaping its allocation scope (via block result)
            mut scratch = 99
            apply(fun[&scratch, p]() &Int {
                      ^^^^^^^^
                let _ = scratch.*
```

**handed an arena, a closure that a call hands back may hold what the call was given**

`mk` may box a closure that captured `p` in `@a`, so `c()` may hand back what
`p` points at, and `leak` passes `&x`.

```metall
{
    fun f(p &Int, mk fun(&Int, Arena) fun() &Int, @a Arena) &Int {
        let c = mk(p, @a)
        c()
    }
    fun leak(mk fun(&Int, Arena) fun() &Int) &Int {
        let @a = Arena()
        mut x = 1
        f(&x, mk, @a)
    }
}
```

```error
test.met:9:11: reference escaping its allocation scope (via block result)
            mut x = 1
            f(&x, mk, @a)
              ^^
        }
```

**handed nowhere to keep it, the closure cannot hold it**

`mk` gets `p` and nothing else. A closure that captured `p` would have to live
in an arena, and a fun value may not put its argument into one of its own, so
`c()` does not hand back what `p` points at.

```metall
{
    fun f(p &Int, mk fun(&Int) fun() &Int) &Int {
        let c = mk(p)
        c()
    }
    fun no_leak(mk fun(&Int) fun() &Int) &Int {
        mut x = 1
        f(&x, mk)
    }
}
```

```error
```

**a `[]mut` argument written by a called fun value escapes**

`store` deposits `src` into `dst`, and `dst` is `holder`, which outlives the
block `z` lives in. A call through a fun value does not look at the body, so
what says the write can happen is the parameter type: a `[]mut &Int` is
somewhere a body may put an `&Int`.

```metall module
fun leak() Int {
    mut a = 1
    mut holder = [&a]
    let store = fun(dst []mut &Int, src &Int) void { dst[0] = src }
    {
        mut z = 99
        store(holder[..], &z)
    }
    holder[0].*
}
fun main() void { DebugIntern.print_int(leak()) }
```

```error
test.met:7:27: reference escaping its allocation scope (via mutation of outer variable)
            mut z = 99
            store(holder[..], &z)
                              ^^
        }
```

**a `[]mut` argument written by a fun value that came from a capture escapes**

`outer` captures `store` and forwards to it. Calling `outer` is a call through
a fun value too, so again its `[]mut &Int` parameter is what says the `&z` may
land in `holder`.

```metall module
fun leak() Int {
    mut a = 1
    mut holder = [&a]
    let store = fun(dst []mut &Int, src &Int) void { dst[0] = src }
    let outer = fun[store](h []mut &Int, s &Int) void { store(h, s) }
    {
        mut z = 99
        outer(holder[..], &z)
    }
    holder[0].*
}
fun main() void { DebugIntern.print_int(leak()) }
```

```error
test.met:8:27: reference escaping its allocation scope (via mutation of outer variable)
            mut z = 99
            outer(holder[..], &z)
                              ^^
        }
```

**a `[]mut` argument written by a fun value passed as a parameter escapes**

`run` cannot see what it is calling: the fun arrives as a parameter, so
nothing says what its body writes. It is read as writing anything it reaches
into any argument that could hold a borrow, and `holder` is one.

```metall module
fun run(f fun([]mut &Int, &Int) void, holder []mut &Int, src &Int) void {
    f(holder, src)
}
fun leak() Int {
    mut a = 1
    mut holder = [&a]
    let store = fun(dst []mut &Int, src &Int) void { dst[0] = src }
    {
        mut z = 99
        run(store, holder[..], &z)
    }
    holder[0].*
}
fun main() void { DebugIntern.print_int(leak()) }
```

```error
test.met:10:32: reference escaping its allocation scope (via mutation of outer variable)
            mut z = 99
            run(store, holder[..], &z)
                                   ^^
        }
```

**a `[]mut` argument written by a fun value read out of a field escapes**

The same, with the fun reached through a struct field rather than a
parameter. What is behind it is a literal here, but nothing at the call
follows a field back to it.

```metall module
struct Box {
    f fun([]mut &Int, &Int) void
}
fun leak() Int {
    mut a = 1
    mut holder = [&a]
    let b = Box(fun(dst []mut &Int, src &Int) void { dst[0] = src })
    {
        mut z = 99
        b.f(holder[..], &z)
    }
    holder[0].*
}
fun main() void { DebugIntern.print_int(leak()) }
```

```error
test.met:10:25: reference escaping its allocation scope (via mutation of outer variable)
            mut z = 99
            b.f(holder[..], &z)
                            ^^
        }
```

**a called fun value writing elements that hold no borrow is not an escape**

`write` copies `Int`s out of `s` and into `dst`. Both are `[]mut`, so both are
written through, and neither can hold a borrow of `tmp`, so the slice `out`
carries away nothing that dies with `render`.

```metall module
fun render(out []mut Int) Int {
    let write = fun(dst []mut Int, s []Int) Int {
        mut n = 0
        for v in s {
            dst[n] = v
            n += 1
        }
        n
    }
    mut tmp = [1, 2, 3]
    write(out, tmp[..])
}
fun main() void {
    mut buf = [0, 0, 0]
    DebugIntern.print_int(render(buf[..]))
}
```

```error
```

**a closure body must not store what it captured into one of its arguments**

The closure writes `local` through its `&mut` parameter. Nothing in
`fun(&mut &Int) void` says what a closure captured, so `sink_it` could never
tell that `sink` comes to point at `local`. The rule is stated here, at the
closure, and a closure hands out what it captured only as its result.

```metall module
let g0 = 0
fun sink_it(g fun(&mut &Int) void, out &mut &Int) void { g(out) }
fun leak() Int {
    mut sink = &g0
    {
        mut local = 5
        let g = fun[&local](out &mut &Int) void { out.* = local }
        sink_it(g, &mut sink)
    }
    sink.*
}
fun main() void { DebugIntern.print_int(leak()) }
```

```error
test.met:7:29: capture "local" must not escape through parameter "out"
            mut local = 5
            let g = fun[&local](out &mut &Int) void { out.* = local }
                                ^^^^^^^^^^^^^
            sink_it(g, &mut sink)
```

**storing a captured value into an argument is fine**

Only a reference is restricted. `n` is copied into `out`, so nothing the closure
captured can be reached through it.

```metall
{
    fun fill(f fun(&mut Int) void, out &mut Int) void { f(out) }
    fun main_() void {
        let n = 5
        mut total = 0
        fill(fun[n](out &mut Int) void { out.* = n }, &mut total)
    }
}
```

```error
```

**what a closure captured does not have to outlive what it is handed**

`word` lives in `@short` and `sw` outlives it. The closure may read `word` and
write through `sw`, and it may not leave `word` behind in `sw`, so the two
lifetimes have nothing to do with each other.

```metall
{
    fun fill(f fun(noescape &mut StrWriter) void, sw &mut StrWriter) void { f(sw) }
    fun write_word(sw &mut StrWriter) void {
        let @short = Arena()
        let word = @short.slice(4, U8(65))
        fill(fun[word](sw &mut StrWriter) void {
            unsafe sw.write_utf8_unchecked(word)
        }, sw)
    }
}
```

```error
```

**the same holds for a result built from what the closure wrote**

`build` hands back a `Str` in `@a`. It points at nothing the closure captured,
so `word` may die before it.

```metall
{
    fun build(f fun(noescape &mut StrWriter) void, @a Arena) Str {
        let sw = StrWriter.new(32, @a)
        f(sw)
        sw.as_str()
    }
    fun build_word(@a Arena) Str {
        let @short = Arena()
        let word = @short.slice(4, U8(65))
        build(fun[word](sw &mut StrWriter) void {
            unsafe sw.write_utf8_unchecked(word)
        }, @a)
    }
}
```

```error
```

**a slice handed back by a called fun value still covers the array it was cut from**

`id` gives back the slice it was passed, and a slice is a borrow of its backing.
`arr` dies with `leak`, so handing `out` back hands out a slice over dead
storage.

```metall
{
    fun leak() []Int {
        let arr = [1, 2, 3]
        let id = fun(s []Int) []Int { s }
        let out = id(arr[..])
        out
    }
}
```

```error
test.met:5:22: reference escaping its allocation scope (via block result)
            let id = fun(s []Int) []Int { s }
            let out = id(arr[..])
                         ^^^^^^^
            out
    trace:
      test.met:5:22: passed to a called fun value here
                let out = id(arr[..])
                             ^^^^^^^
      test.met:5:19: returned by a called fun value here
                let out = id(arr[..])
                          ^^^^^^^^^^^
      test.met:5:9: stored into `out` here
                let out = id(arr[..])
                ^^^^^^^^^^^^^^^^^^^^^
      test.met:6:9: escapes here
                out
                ^^^
```

**an element read out of a called fun value's slice is a copy**

The same call, with `[0]` applied to the result. An `Int` copied out of the
slice carries nothing of `arr`, so `fine` hands back a value and not a borrow.

```metall
{
    fun fine() Int {
        let arr = [1, 2, 3]
        let id = fun(s []Int) []Int { s }
        id(arr[..])[0]
    }
}
```

```error
```

**a slice passed to a fun parameter comes back out of the call**

`f` is a parameter, so its body is not fixed where `apply` is written and `f(s)`
may hand back `s`. The slice over `arr` reaches `apply`'s result, and `leak`
hands that result out.

```metall
{
    fun apply(f fun([]Int) []Int, s []Int) []Int { f(s) }
    fun leak() []Int {
        let arr = [1, 2, 3]
        let out = apply(fun(x []Int) []Int { x }, arr[..])
        out
    }
}
```

```error
test.met:5:51: reference escaping its allocation scope (via block result)
            let arr = [1, 2, 3]
            let out = apply(fun(x []Int) []Int { x }, arr[..])
                                                      ^^^^^^^
            out
    trace:
      test.met:5:51: passed to `test.__stmt.apply` here
                let out = apply(fun(x []Int) []Int { x }, arr[..])
                                                          ^^^^^^^
      test.met:5:19: returned from `test.__stmt.apply` here
                let out = apply(fun(x []Int) []Int { x }, arr[..])
                          ^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^
      test.met:5:9: stored into `out` here
                let out = apply(fun(x []Int) []Int { x }, arr[..])
                ^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^
      test.met:6:9: escapes here
                out
                ^^^
```

**a caller's own slice through the same fun parameter is valid**

`target` belongs to `fine`'s caller. Whatever `apply` hands back out of it
outlives the call, so `fine` may hand it on.

```metall
{
    fun apply(f fun([]Int) []Int, s []Int) []Int { f(s) }
    fun fine(target []Int) []Int {
        apply(fun(x []Int) []Int { x }, target)
    }
}
```

```error
```

**a struct holding a slice of its own type**

`Node` holds `[]Node`, which is a borrow of storage elsewhere and not a `Node`
inline, so the type is finite and every value of it is analysed like any other.

```metall
{
    struct Node { kids []Node }
    fun first_kid(n Node) Node { n.kids[0] }
    fun deepest(n Node) Node {
        if n.kids.len == 0 { n } else { deepest(first_kid(n)) }
    }
}
```

```error
```

**a closure may not hand back a reference into its own captures**

A capture by value is a copy that lives with the closure, so `&v.n` is the
address of the closure's own state. Handing it back is the same escape as
returning the address of a local, and it is reported at the closure, whether
or not the closure is ever called.

```metall
{
    struct V { n Int }
    fun bad() &Int {
        let v = V(5)
        let g = fun[v]() &Int { &v.n }
        g()
    }
}
```

```error
test.met:5:33: a closure must not hand back a reference into its own captures
            let v = V(5)
            let g = fun[v]() &Int { &v.n }
                                    ^^^^
            g()
```

**reading through such a closure in place is rejected too, an over-rejection we accept**

Nothing escapes here: the reference `g` hands back is read before `ok` returns,
so it never outlives the frame the copy lives on. The rule is still the one
above, because it is stated at the closure rather than at each use, and that is
what lets a call know nothing about which closure it is calling.

```metall
{
    struct V { n Int }
    fun ok() Int {
        let v = V(5)
        let g = fun[v]() &Int { &v.n }
        g().*
    }
}
```

```error
test.met:5:33: a closure must not hand back a reference into its own captures
            let v = V(5)
            let g = fun[v]() &Int { &v.n }
                                    ^^^^
            g().*
```

**boxing does not rescue it, an over-rejection we accept**

`@a.closure` puts the captures in the arena, so here `&v.n` really is a
reference into arena memory and outliving the frame would be fine. We reject it
anyway: inside its body a closure's captures die with the body, however the
literal was built, which keeps it one rule for every closure.

```metall
{
    struct V { n Int }
    fun make(@a Arena) fun() &Int {
        let v = V(5)
        @a.closure(fun[v]() &Int { &v.n })
    }
}
```

```error
test.met:5:36: a closure must not hand back a reference into its own captures
            let v = V(5)
            @a.closure(fun[v]() &Int { &v.n })
                                       ^^^^
        }
```

**a closure body must not store a reference argument into one of its captures**

A closure's captures outlive the call, and nothing in `fun(&Int) void` says
where they live, so the caller could never tell whether the reference it hands
over lives long enough to go there. The rule is stated here, at the closure,
rather than at every call, which is what lets a call know nothing about the
closure behind the value.

```metall
{
    fun with_temp(f fun(&Int) void) void {
        mut tmp = 42
        f(&tmp)
    }
    fun main_() void {
        let fallback = 7
        mut stash = &fallback
        with_temp(fun[&mut stash](inner &Int) void { stash.* = inner })
    }
}
```

```error
test.met:9:35: parameter "inner" must not escape through a capture
            mut stash = &fallback
            with_temp(fun[&mut stash](inner &Int) void { stash.* = inner })
                                      ^^^^^^^^^^
        }
```

**storing a value argument into a capture is fine**

Only a reference is restricted. A value is copied into the capture, so nothing
of the caller's storage goes anywhere and the closure may do as it likes with
its own copy.

```metall
{
    fun bump(f fun(Int) void) void {
        f(7)
    }
    fun main_() void {
        mut slot = 0
        bump(fun[&mut slot](v Int) void { slot.* = v })
    }
}
```

```error
```

**a fun pointer keeps pointing at the captures it was made from**

`ffi.fun_ptr` copies nothing, so the pointer is exactly as good as the closure
it came from. `wrap` moves its own captures into the arena, but one of them is
`f`, whose captures are still wherever its maker put them, and that is one level
the move never reaches. Only the frame that made a closure can decide where its
captures live, which is what the second case does.

```metall module
use std.ffi

fun wrap(@a Arena, f fun() void) ffi.FunPtr {
    ffi.fun_ptr(@a.closure(fun[f]() void { f() }))
}

fun leaky(@a Arena, n Int) ffi.FunPtr {
    wrap(@a, fun[n]() void { DebugIntern.print_int(n) })
}

fun main() void {
    let @a = Arena()
    let p = leaky(@a, 7)
    p.call()
}
```

```error
test.met:8:5: a closure cannot outlive the frame its captures live on (via mutation of outer variable): box it with Arena.closure()
    fun leaky(@a Arena, n Int) ffi.FunPtr {
        wrap(@a, fun[n]() void { DebugIntern.print_int(n) })
        ^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^
    }
```

**boxing the inner closure too makes the fun pointer outlive the frame**

```metall module
use std.ffi

fun wrap(@a Arena, f fun() void) ffi.FunPtr {
    ffi.fun_ptr(@a.closure(fun[f]() void { f() }))
}

fun fine(@a Arena, n Int) ffi.FunPtr {
    wrap(@a, @a.closure(fun[n]() void { DebugIntern.print_int(n) }))
}

fun main() void {
    let @a = Arena()
    let p = fine(@a, 7)
    p.call()
}
```

```error
```

**calling a closure through a capture is the same as calling it directly**

`run` reaches `use_it` through its own context, so nothing at the call says which
closure it is. It does not have to: no closure keeps what it is given, so a
reference into the shorter-lived `@inner` may be handed over freely.

```metall
{
    fun outer_fn(@outer Arena) Int {
        let use_it = fun[@outer](r &Int) Int { r.* }
        let run = fun[use_it]() Int {
            let @inner = Arena()
            let tmp = @inner.new(7)
            use_it(tmp)
        }
        run()
    }
}
```

```error
```

**a borrow inside a by-value capture escapes, whichever field holds it**

`h` is copied into the closure, but `h.r` was borrowed from `local` and still
points there. Where `r` sits in `H` makes no difference.

```metall
{
    struct H {
        n Int
        r &Int
    }
    fun bar() &Int {
        mut local = 99
        let h = H(1, &local)
        let g = fun[h]() &Int {
            h.r
        }
        g()
    }
}
```

```error
test.met:8:22: reference escaping its allocation scope (via block result)
            mut local = 99
            let h = H(1, &local)
                         ^^^^^^
            let g = fun[h]() &Int {
    trace:
      test.met:8:22: borrowed here
                let h = H(1, &local)
                             ^^^^^^
      test.met:8:9: stored into `h` here
                let h = H(1, &local)
                ^^^^^^^^^^^^^^^^^^^^
      test.met:9:17: captured by a closure here
                let g = fun[h]() &Int {
                        ^
                    h.r
                }
                ^
      test.met:9:9: stored into `g` here
                let g = fun[h]() &Int {
                ^
                    h.r
                }
                ^
      test.met:12:9: returned by a called fun value here
                g()
                ^^^
      test.met:12:9: escapes here
                g()
                ^^^
```

**a closure writing one capture into another is checked at the closure**

Nothing at `g()` says what the body does, so the write is checked where the
captures are known. `cell` may come to point at `local`, which dies with the
block.

```metall
{
    fun f(outer &Int) &Int {
        mut cell = outer
        {
            let local = 2
            let r = &local
            let g = fun[&mut cell, r]() void {
                cell.* = r
            }
            g()
        }
        cell
    }
}
```

```error
test.met:6:21: reference escaping its allocation scope (via mutation of outer variable)
                let local = 2
                let r = &local
                        ^^^^^^
                let g = fun[&mut cell, r]() void {
    trace:
      test.met:6:21: borrowed here
                    let r = &local
                            ^^^^^^
      test.met:6:13: stored into `r` here
                    let r = &local
                    ^^^^^^^^^^^^^^
      test.met:7:21: captured by a closure here
                    let g = fun[&mut cell, r]() void {
                            ^
                        cell.* = r
                    }
                    ^
      test.met:7:21: escapes here
                    let g = fun[&mut cell, r]() void {
                            ^
                        cell.* = r
                    }
                    ^
```

**a closure may capture an arena and a local it fills from that arena**

`bag` lives on `fill`'s frame and `@a` outlives the call, so filling `bag` with
arena memory is fine. What would not be fine is the arena coming to point at
`bag`, and the two are told apart by what a body of this shape could store.

```metall
{
    struct Bag {
        items []Int
        count Int
    }
    fun fill(@a Arena) Bag {
        mut bag = Bag(@a.slice.<Int>(1, 0), 0)
        let g = fun[@a, &mut bag]() void {
            bag.items = @a.slice.<Int>(3, 7)
        }
        g()
        bag
    }
}
```

```error
```

**a closure may not fill a returned local from an arena that dies first**

The same shape with the arena local to `leak`. `bag` is handed back and would
carry slices of `@local`, which is gone by then.

```metall
{
    struct Bag {
        items []Int
        count Int
    }
    fun leak(@outer Arena) Bag {
        let @local = Arena()
        mut bag = Bag(@outer.slice.<Int>(1, 0), 0)
        let g = fun[@local, &mut bag]() void {
            bag.items = @local.slice.<Int>(3, 7)
        }
        g()
        bag
    }
}
```

```error
test.met:13:9: reference escaping its allocation scope (via block result)
            g()
            bag
            ^^^
        }
    trace:
      test.met:7:22: arena created here
                let @local = Arena()
                             ^^^^^^^
      test.met:7:9: stored into `@local` here
                let @local = Arena()
                ^^^^^^^^^^^^^^^^^^^^
      test.met:9:17: captured by a closure here
                let g = fun[@local, &mut bag]() void {
                        ^
                    bag.items = @local.slice.<Int>(3, 7)
                }
                ^
      test.met:9:17: written through a capture here
                let g = fun[@local, &mut bag]() void {
                        ^
                    bag.items = @local.slice.<Int>(3, 7)
                }
                ^
      test.met:13:9: escapes here
                bag
                ^^^
```

**a closure may leave the block it was built in**

The captures are one struct on the frame of `foo`, and a block that runs once
never writes over them, so the closure is as good outside the block as in it.

```metall
fun foo() Int {
    let add = {
        let n = 42
        fun[n](x Int) Int { x + n }
    }
    add(8)
}
```

```error
```

## What a call through a fun value may do

Nothing at such a call says which body runs, so the fun type is the whole
contract: the body may read everything the arguments reach and store any of it
wherever one of their types allows. A value only lands where its type fits, so
handing over a `&mut` does not mean the variable can come to point at itself.

**a closure writing a parameter through a `&mut` capture leaves the variable usable**

`sink` holds an `&Int` and the closure may store one there, `p` being the only
one in reach. The `&mut &Int` that leads to `sink` is not an `&Int`, so `sink`
cannot come to point at itself and can still be handed back.

```metall
{
    fun f(p &Int) &Int {
        mut sink = p
        let g = fun[&mut sink, p]() void {
            sink.* = p
        }
        g()
        sink
    }
}
```

```error
```

**a fun value may point a struct at one of its own fields**

`link` is handed a `&mut Node`, and `&node.v` is an `&Int` into that node, so
`node.next` may come to point at `node` itself, which dies with `f`.

```metall
{
    struct Node {
        next &Int
        v Int
    }
    fun f(link fun(&mut Node) void, p &Int) &Int {
        mut node = Node(p, 1)
        link(&mut node)
        node.next
    }
}
```

```error
test.met:8:14: reference escaping its allocation scope (via block result)
            mut node = Node(p, 1)
            link(&mut node)
                 ^^^^^^^^^
            node.next
    trace:
      test.met:8:14: borrowed here
                link(&mut node)
                     ^^^^^^^^^
      test.met:8:14: passed to a called fun value here
                link(&mut node)
                     ^^^^^^^^^
      test.met:8:9: written through a called fun value here
                link(&mut node)
                ^^^^^^^^^^^^^^^
      test.met:9:9: escapes here
                node.next
                ^^^^^^^^^
```

**a fun value may slice an array field into a slice field beside it**

`buf.data[..]` is a `[]Int` cut out of `buf`, so `fill` may leave `buf.view`
pointing into `buf`, which dies with `f`.

```metall
{
    struct Buf {
        data [4]Int
        view []Int
    }
    fun f(fill fun(&mut Buf) void, s []Int) []Int {
        mut buf = Buf([1, 2, 3, 4], s)
        fill(&mut buf)
        buf.view
    }
}
```

```error
test.met:8:14: reference escaping its allocation scope (via block result)
            mut buf = Buf([1, 2, 3, 4], s)
            fill(&mut buf)
                 ^^^^^^^^
            buf.view
    trace:
      test.met:8:14: borrowed here
                fill(&mut buf)
                     ^^^^^^^^
      test.met:8:14: passed to a called fun value here
                fill(&mut buf)
                     ^^^^^^^^
      test.met:8:9: written through a called fun value here
                fill(&mut buf)
                ^^^^^^^^^^^^^^
      test.met:9:9: escapes here
                buf.view
                ^^^^^^^^
```

**a `noescape` argument does not hide the same storage passed again**

`f` may keep what its second argument points at, and both arguments point at
`x`. Marking the first `noescape` says nothing about the second.

```metall
{
    fun leak(f fun(noescape &Int, &Int) &Int) &Int {
        mut x = 1
        f(&x, &x)
    }
}
```

```error
test.met:4:11: reference escaping its allocation scope (via block result)
            mut x = 1
            f(&x, &x)
              ^^
        }
```

**the same call without `noescape` reports the same escape**

```metall
{
    fun leak(f fun(&Int, &Int) &Int) &Int {
        mut x = 1
        f(&x, &x)
    }
}
```

```error
test.met:4:11: reference escaping its allocation scope (via block result)
            mut x = 1
            f(&x, &x)
              ^^
        }
```

**a fun value handed an arena may return a pointer into it**

`mk` may allocate the `Int` in `@a`, and `@a` dies with `short_lived`.

```metall
{
    fun short_lived(mk fun(Arena) &Int) &Int {
        let @a = Arena()
        mk(@a)
    }
}
```

```error
test.met:4:9: reference escaping its allocation scope (via block result)
            let @a = Arena()
            mk(@a)
            ^^^^^^
        }
    trace:
      test.met:3:18: arena created here
                let @a = Arena()
                         ^^^^^^^
      test.met:3:9: stored into `@a` here
                let @a = Arena()
                ^^^^^^^^^^^^^^^^
      test.met:4:12: passed to a called fun value here
                mk(@a)
                   ^^
      test.met:4:9: returned by a called fun value here
                mk(@a)
                ^^^^^^
      test.met:4:9: escapes here
                mk(@a)
                ^^^^^^
```

**a closure held in a struct is called like one passed bare**

`start` calls `job.run`, a closure that sits in a struct. `greet` builds that
struct around a closure that captured its own parameter, exactly as it could
pass the closure itself.

```metall
{
    struct Job { run fun(noescape &mut StrWriter) void }
    fun start(job Job) void {
        let @a = Arena()
        let sw = StrWriter.new(32, @a)
        job.run(sw)
    }
    fun greet(name []U8) void {
        start(Job(fun[name](sw &mut StrWriter) void {
            unsafe sw.write_utf8_unchecked(name)
        }))
    }
}
```

```error
```

**the same holds for a struct that holds more than the closure and is passed by reference**

```metall
{
    struct Job {
        label []U8
        run fun(noescape &mut StrWriter) void
    }
    fun start(job &Job) void {
        let @a = Arena()
        let sw = StrWriter.new(32, @a)
        job.run(sw)
    }
    fun greet(name []U8) void {
        let job = Job(name, fun[name](sw &mut StrWriter) void {
            unsafe sw.write_utf8_unchecked(name)
        })
        start(&job)
    }
}
```

```error
```

**functions that do not call each other do not affect each other**

`write_name` passes `with_writer` a closure that captured `name`, and
`with_writer` keeps nothing of it. `write_other` builds a closure of its own and
calls it right there. It has nothing to do with the other two, so `write_name`
compiles with it in the program exactly as it does without.

```metall
{
    fun with_writer(fill fun(noescape &mut StrWriter) void) void {
        let @a = Arena()
        let sw = StrWriter.new(32, @a)
        fill(sw)
    }
    fun write_name(name []U8) void {
        with_writer(fun[name](sw &mut StrWriter) void {
            unsafe sw.write_utf8_unchecked(name)
        })
    }
    fun write_other(other []U8) void {
        let fill = fun[other](sw noescape &mut StrWriter) void {
            unsafe sw.write_utf8_unchecked(other)
        }
        let @a = Arena()
        let sw = StrWriter.new(32, @a)
        fill(sw)
    }
}
```

```error
```

**the same holds for a function that takes its fun value second**

`write_into` is never called by the other two, and its `fill` is its second
parameter where `with_writer` has only one.

```metall
{
    fun with_writer(fill fun(noescape &mut StrWriter) void) void {
        let @a = Arena()
        let sw = StrWriter.new(32, @a)
        fill(sw)
    }
    fun write_name(name []U8) void {
        with_writer(fun[name](sw &mut StrWriter) void {
            unsafe sw.write_utf8_unchecked(name)
        })
    }
    fun write_into(sw &mut StrWriter, fill fun(noescape &mut StrWriter) void) void {
        fill(sw)
    }
}
```

```error
```

## What a fun value may do with a `noescape` argument

A call through a fun value cannot see the body. Of a `noescape` argument it
counts on two things and no more: the body may have allocated in an arena the
argument reaches, and the struct the argument points at may hold its
references in other fields than before. A body that stores a reference it got
through a `noescape` parameter back into that parameter in any other way is
rejected, because no caller would hear of that store.

**a closure may grow a `noescape` argument**

`w.d.bytes` gets a slice allocated in `w.@a`. `d` and `@a` are both handed to
`grow`, so neither is known to die before the other.

```metall
{
    struct Data { bytes []U8 }
    struct Writer {
        @a Arena
        d &mut Data
    }
    fun fill(f fun(noescape &mut Writer) void, w &mut Writer) void {
        f(w)
    }
    fun grow(d &mut Data, @a Arena) void {
        mut w = Writer(@a, d)
        fill(fun(w &mut Writer) void {
            w.d.bytes = w.@a.slice(4, U8(65))
        }, &mut w)
    }
}
```

```error
```

**a call counts on the closure having grown it**

`leak` cannot see what `f` does, so `d` may hold a slice from `w.@a` after
`fill`. That arena dies with `leak` and `d` does not.

```metall
{
    struct Data { bytes []U8 }
    struct Writer {
        @a Arena
        d &mut Data
    }
    fun fill(f fun(noescape &mut Writer) void, w &mut Writer) void {
        f(w)
    }
    fun leak(f fun(noescape &mut Writer) void, d &mut Data) void {
        let @a = Arena()
        mut w = Writer(@a, d)
        fill(f, &mut w)
    }
}
```

```error
test.met:13:9: reference escaping its allocation scope (via mutation of outer variable)
            mut w = Writer(@a, d)
            fill(f, &mut w)
            ^^^^^^^^^^^^^^^
        }
    trace:
      test.met:11:18: arena created here
                let @a = Arena()
                         ^^^^^^^
      test.met:11:9: stored into `@a` here
                let @a = Arena()
                ^^^^^^^^^^^^^^^^
      test.met:12:9: stored into `w` here
                mut w = Writer(@a, d)
                ^^^^^^^^^^^^^^^^^^^^^
      test.met:13:17: passed to `test.__stmt.fill` here
                fill(f, &mut w)
                        ^^^^^^
      test.met:13:9: escapes here
                fill(f, &mut w)
                ^^^^^^^^^^^^^^^
```

**a closure may not store a reference from the argument back into the argument**

The closure stores `o.extra` into what `o.shared` points at. Whether that
`Shared` dies before the `Int` does, only a caller knows, and a caller of
`apply` cannot see the store.

```metall
{
    struct Shared { back &Int }
    struct Obj {
        extra &Int
        shared &mut Shared
    }
    fun apply(f fun(noescape &mut Obj) void, o &mut Obj) void {
        f(o)
    }
    fun link(o &mut Obj) void {
        apply(fun(o &mut Obj) void {
            o.shared.back = o.extra
        }, o)
    }
}
```

```error
test.met:11:19: a closure must not store a reference it got through noescape parameter "o" back into "o"
        fun link(o &mut Obj) void {
            apply(fun(o &mut Obj) void {
                      ^^^^^^^^^^
                o.shared.back = o.extra
```

**a reference to the argument itself is no different**

```metall
{
    struct Shared { back &Int }
    struct Obj {
        n Int
        shared &mut Shared
    }
    fun apply(f fun(noescape &mut Obj) void, o &mut Obj) void {
        f(o)
    }
    fun pin(o &mut Obj) void {
        apply(fun(o &mut Obj) void {
            o.shared.back = &o.n
        }, o)
    }
}
```

```error
test.met:11:19: a closure must not store a reference it got through noescape parameter "o" back into "o"
        fun pin(o &mut Obj) void {
            apply(fun(o &mut Obj) void {
                      ^^^^^^^^^^
                o.shared.back = &o.n
```

**a reference found deeper in the argument may not go into its struct either**

`o.extra` would come to point at what `o.shared.back` points at. That cannot
dangle, but a caller would go on taking `o.extra` for what it stored there
itself.

```metall
{
    struct Shared { back &Int }
    struct Obj {
        extra &Int
        shared &mut Shared
    }
    fun apply(f fun(noescape &mut Obj) void, o &mut Obj) void {
        f(o)
    }
    fun unlink(o &mut Obj) void {
        apply(fun(o &mut Obj) void {
            o.extra = o.shared.back
        }, o)
    }
}
```

```error
test.met:11:19: a closure must not store a reference it got through noescape parameter "o" back into "o"
        fun unlink(o &mut Obj) void {
            apply(fun(o &mut Obj) void {
                      ^^^^^^^^^^
                o.extra = o.shared.back
```

**a closure may hand a reference from one field of the argument to another**

The struct `p` points at held both references before, so it holds nothing new.

```metall
{
    struct Inner { back &Int }
    struct Pair {
        a &mut Inner
        b &mut Inner
    }
    fun apply(f fun(noescape &mut Pair) void, p &mut Pair) void {
        f(p)
    }
    fun trade(p &mut Pair) void {
        apply(fun(p &mut Pair) void {
            p.a = p.b
        }, p)
    }
}
```

```error
```

**a call counts on the fields having traded places**

`leak` cannot see what `f` does, so `p.a` may be `long` after `apply`, and
`long` outlives `tmp`.

```metall
{
    struct Inner { back &Int }
    struct Pair {
        a &mut Inner
        b &mut Inner
    }
    fun apply(f fun(noescape &mut Pair) void, p &mut Pair) void {
        f(p)
    }
    fun leak(f fun(noescape &mut Pair) void, long &mut Inner, zero &Int) void {
        mut scratch = Inner(zero)
        mut p = Pair(&mut scratch, long)
        apply(f, &mut p)
        let tmp = 7
        p.a.back = &tmp
    }
}
```

```error
test.met:15:20: reference escaping its allocation scope (via mutation of outer variable)
            let tmp = 7
            p.a.back = &tmp
                       ^^^^
        }
```

**what a closure allocates may not hold a reference to the argument itself**

Allocating in `o.@a` is fine, and so is storing the `Box` into `o.shared`. But
the `Box` holds `&o.n`, and the struct `o` points at may die before the arena
does.

```metall
{
    struct Box { n &Int }
    struct Shared { keep &Box }
    struct Obj {
        n Int
        @a Arena
        shared &mut Shared
    }
    fun apply(f fun(noescape &mut Obj) void, o &mut Obj) void {
        f(o)
    }
    fun pin(o &mut Obj) void {
        apply(fun(o &mut Obj) void {
            o.shared.keep = o.@a.new(Box(&o.n))
        }, o)
    }
}
```

```error
test.met:13:19: a closure must not store a reference it got through noescape parameter "o" back into "o"
        fun pin(o &mut Obj) void {
            apply(fun(o &mut Obj) void {
                      ^^^^^^^^^^
                o.shared.keep = o.@a.new(Box(&o.n))
```

**a named function used as a fun value is held to the same**

`link(o)` is fine: that call sees what `link` does. Passed to `apply`, `link`
is a fun value like any closure.

```metall
{
    struct Shared { back &Int }
    struct Obj {
        extra &Int
        shared &mut Shared
    }
    fun apply(f fun(noescape &mut Obj) void, o &mut Obj) void {
        f(o)
    }
    fun link(o noescape &mut Obj) void {
        o.shared.back = o.extra
    }
    fun f(o &mut Obj) void {
        link(o)
        apply(link, o)
    }
}
```

```error
test.met:15:15: `test.__stmt.link` stores a reference it got through its noescape parameter "o" back into "o", so it cannot be a fun value
            link(o)
            apply(link, o)
                  ^^^^
        }
```

**nor can it be a fun value whose type does not say `noescape`**

`link` has the type `fun(noescape &mut Obj) void` wherever it is used, and
every value of that type has to keep what the type says.

```metall
{
    struct Shared { back &Int }
    struct Obj {
        extra &Int
        shared &mut Shared
    }
    fun apply(f fun(&mut Obj) void, o &mut Obj) void {
        f(o)
    }
    fun link(o noescape &mut Obj) void {
        o.shared.back = o.extra
    }
    fun f(o &mut Obj) void {
        apply(link, o)
    }
}
```

```error
test.met:14:15: `test.__stmt.link` stores a reference it got through its noescape parameter "o" back into "o", so it cannot be a fun value
        fun f(o &mut Obj) void {
            apply(link, o)
                  ^^^^
        }
```

**a call through a fun value does not assume such a store**

`s` lives in `main` and `s.back` points at `g0`, which lives longer. The
closure only counts, and `apply` does not assume it stored one into the other,
so `main` compiles.

```metall module
struct Shared {
    back &Int
}

struct Obj {
    count Int
    extra &Int
    shared &mut Shared
}

let g0 = 0

fun apply(f fun(noescape &mut Obj) void, o &mut Obj) void {
    f(o)
}

fun count(s &mut Shared, long &Int) void {
    mut local = Obj(0, long, s)
    apply(fun(o &mut Obj) void {
        o.count += 1
    }, &mut local)
}

fun main() void {
    mut s = Shared(&g0)
    count(&mut s, &g0)
}
```

```error
```

## How deep a chain of references a call names

A call names the caller's storage as a parameter and a number of dereference
steps. Only the first few steps get a name of their own. Past that, one name
stands for every deeper step at once, so a reference further down than that is
checked against all of them.

**a write further down a chain than a call can name is still checked**

`deep` assigns through eleven dereferences, further than a call names step by
step, so the write is taken to land anywhere from there on. `p1` outlives the
block and `inner` does not.

```metall
{
    fun deep(a &mut &mut &mut &mut &mut &mut &mut &mut &mut &mut &mut &mut Int, b &mut Int) void {
        a.*.*.*.*.*.*.*.*.*.*.* = b
    }
    fun main_() void {
        mut target = 1
        mut p1 = &mut target
        {
            mut inner = 99
            mut p2 = &mut p1
            mut p3 = &mut p2
            mut p4 = &mut p3
            mut p5 = &mut p4
            mut p6 = &mut p5
            mut p7 = &mut p6
            mut p8 = &mut p7
            mut p9 = &mut p8
            mut p10 = &mut p9
            mut p11 = &mut p10
            mut p12 = &mut p11
            deep(p12, &mut inner)
        }
    }
}
```

```error
test.met:21:23: reference escaping its allocation scope (via mutation of outer variable)
                mut p12 = &mut p11
                deep(p12, &mut inner)
                          ^^^^^^^^^^
            }
```

**a walk down a linked structure hands back a reference into it**

Each step is one dereference further than the last, so a list walked far enough
runs past the named steps. What `deep` hands back points into the caller's
list, which outlives the call however deep the walk went.

```metall
{
    struct Node {
        next ?&Node
        v Int
    }
    fun deep(n &Node, k Int) &Int {
        if k <= 0 {
            &n.v
        } else {
            match n.next {
                case &Node m: deep(m, k - 1)
                else: &n.v
            }
        }
    }
}
```

```error
```

## Match reference bindings

A `case Foo &x` or `case Foo &mut x` binding aliases the matched value's
storage, so it borrows the matched value and lives only as long as the arm and
the variant it points at.

**ref binding escapes when it borrows a local union**

```metall
{
    struct A { v Int }
    struct B { v Int }
    union U = A | B
    fun foo() &mut A {
        mut u = U(A(1))
        match &mut u {
            case A &mut x: return x
            case B &mut y: return foo()
        }
    }
}
```

```error
test.met:7:15: reference escaping its allocation scope (via return)
            mut u = U(A(1))
            match &mut u {
                  ^^^^^^
                case A &mut x: return x
    trace:
      test.met:7:15: borrowed here
                match &mut u {
                      ^^^^^^
      test.met:8:28: bound to `x` here
                    case A &mut x: return x
                                   ^^^^^^^^
      test.met:8:35: escapes here
                    case A &mut x: return x
                                          ^
```

**or-pattern ref binding escapes when it borrows a local union**

A `case A or B &mut x` binding aliases the whole matched value, so returning it
escapes the local union just as a single-variant ref binding would.

```metall
{
    struct A { v Int }
    struct B { v Int }
    struct C { v Int }
    union U = A | B | C
    fun foo() &mut U {
        mut u = U(A(1))
        match &mut u {
            case A or B &mut x: return x
            case C &mut y: return foo()
        }
    }
}
```

```error
test.met:8:15: reference escaping its allocation scope (via return)
            mut u = U(A(1))
            match &mut u {
                  ^^^^^^
                case A or B &mut x: return x
    trace:
      test.met:8:15: borrowed here
                match &mut u {
                      ^^^^^^
      test.met:9:33: bound to `x` here
                    case A or B &mut x: return x
                                        ^^^^^^^^
      test.met:9:40: escapes here
                    case A or B &mut x: return x
                                               ^
```

**returning a ref binding escapes, and forwarding the union is reported too**

`x` points at the payload of the `A` variant, not at the whole union, so
returning it escapes even though `u` outlives the call: the caller may re-tag
`u` afterwards and the returned reference would still claim `A`. The `foo(u)`
in the other arm is not a second report: no path through `foo` writes to `u`,
and that holds however many times it calls itself.

```metall
{
    struct A { v Int }
    struct B { v Int }
    union U = A | B
    fun foo(u &mut U) &mut A {
        match u {
            case A &mut x: return x
            case B &mut y: return foo(u)
        }
    }
}
```

```error
test.met:7:35: reference escaping its allocation scope (via return)
            match u {
                case A &mut x: return x
                                      ^
                case B &mut y: return foo(u)
```

**reading through a ref binding stays local**

```metall
{
    struct A { v Int }
    struct B { v Int }
    union U = A | B
    fun sum(u &U) Int {
        match u {
            case A &x: x.v
            case B &y: y.v
        }
    }
}
```

```error
```

**else ref binding escapes when it borrows a local union**

```metall
{
    struct A { v Int }
    struct B { v Int }
    union U = A | B
    fun foo() &A {
        mut u = U(A(1))
        match &u {
            case B &b: return foo()
            else &a: return a
        }
    }
}
```

```error
test.met:7:15: reference escaping its allocation scope (via return)
            mut u = U(A(1))
            match &u {
                  ^^
                case B &b: return foo()
    trace:
      test.met:7:15: borrowed here
                match &u {
                      ^^
      test.met:9:22: bound to `a` here
                    else &a: return a
                             ^^^^^^^^
      test.met:9:29: escapes here
                    else &a: return a
                                    ^
```

**storing a ref binding into an outer variable escapes**

```metall
{
    struct A { v Int }
    struct B { v Int }
    union U = A | B
    mut sink = A(0)
    mut keep = &mut sink
    {
        mut u = U(A(1))
        match &mut u {
            case A &mut x: keep = x
            case B &mut y: keep = &mut sink
        }
    }
}
```

```error
test.met:9:15: reference escaping its allocation scope (via mutation of outer variable)
            mut u = U(A(1))
            match &mut u {
                  ^^^^^^
                case A &mut x: keep = x
    trace:
      test.met:9:15: borrowed here
                match &mut u {
                      ^^^^^^
      test.met:10:28: bound to `x` here
                    case A &mut x: keep = x
                                   ^^^^^^^^
      test.met:10:28: escapes here
                    case A &mut x: keep = x
                                   ^^^^^^^^
```

**storing a ref binding into a same-scope variable escapes**

A by-reference binding points at the payload of the matched variant, and the
payload is only that variant for as long as the arm runs. Storing the binding
anywhere that outlives the arm lets a later reassignment re-tag the union while
the stored reference still claims the old variant's type.

```metall
{
    union U = Int | Str
    fun confuse() Int {
        let zero = 0
        mut k &Int = &zero
        mut u U = 5
        match &u {
            case Int &i: k = i
            case Str: {}
        }
        u = "gotcha"
        k.*
    }
}
```

```error
test.met:8:26: reference escaping its allocation scope (via mutation of outer variable)
            match &u {
                case Int &i: k = i
                             ^^^^^
                case Str: {}
```

**capturing a ref binding in a closure that outlives the arm escapes**

A closure carries the binding wherever the closure goes, so storing one that
captured a binding outside the arm leaks the binding just as storing the
binding itself would.

```metall
{
    union U = Int | Str
    fun confuse() Int {
        let zero = 0
        mut u U = 5
        mut read = fun[&zero]() Int { zero.* }
        match &u {
            case Int &i: read = fun[i]() Int { i.* }
            case Str: {}
        }
        u = "gotcha"
        read()
    }
}
```

```error
test.met:8:26: reference escaping its allocation scope (via mutation of outer variable)
            match &u {
                case Int &i: read = fun[i]() Int { i.* }
                             ^^^^^^^^^^^^^^^^^^^^^^^^^^^
                case Str: {}
```

**passing a ref binding into a call is valid**

The callee runs and returns inside the arm, so a binding passed down cannot
outlive the variant it points at. Only storing it out is an escape.

```metall
{
    union U = Int | Str
    fun twice(n &Int) Int {
        n.* + n.*
    }
    fun read() Int {
        mut u U = 5
        match &u {
            case Int &i: twice(i)
            case Str: 0
        }
    }
}
```

```error
```

**storing a ref binding into arm-local storage is valid**

Storage declared inside the arm dies with the arm, so a binding stored into a
local of the arm or into a struct built there is gone before anything can
re-tag the union.

```metall
{
    union U = Int | Str
    struct Box { p &Int }
    fun read() Int {
        mut u U = 5
        match &u {
            case Int &i: {
                mut local = i
                let b = Box(i)
                local.* + b.p.*
            }
            case Str: 0
        }
    }
}
```

```error
```

**mutating in place through a ref binding is valid**

```metall
{
    struct A { v Int }
    struct B { v Int }
    union U = A | B
    fun bump(u &mut U) void {
        match u {
            case A &mut x: x.v = x.v + 1
            case B &mut y: y.v = y.v + 1
        }
    }
}
```

```error
```

**reassigning the scrutinee under a ref binding is reported**

A `case A &mut x` binding aliases the matched union's storage, so reassigning the
matched reference to another variant while the binding is live would reinterpret the new
variant's bytes through `x`'s type. A reassignment through any alias of the storage
is reported too, since the write reaches the same storage the binding aliases.

```metall
{
    struct A { v Int }
    struct B { v Int }
    union U = A | B
    fun confuse() Int {
        mut u = U(A(1))
        match &mut u {
            case A &mut x: {
                -- x aliases u's live A payload
                u = U(B(2))   -- evil: re-tag u to a B while x still aliases it
                x.v           -- x would now view B's payload as an A: type confusion
            }
            case B &mut y: y.v
        }
    }
}
```

```error
test.met:10:17: cannot reassign a union whose variant is borrowed by `x` in a by-reference match arm
                    -- x aliases u's live A payload
                    u = U(B(2))   -- evil: re-tag u to a B while x still aliases it
                    ^^^^^^^^^^^
                    x.v           -- x would now view B's payload as an A: type confusion
```

**reassigning the scrutinee through a call under a ref binding is reported**

A callee taking `&mut U` can re-tag the union just like a direct write, so
passing the matched union to a `&mut` parameter while a by-reference binding is
live is reported too.

```metall
{
    struct A { v Int }
    struct B { v Int }
    union U = A | B
    fun retag(u &mut U) void {
        u.* = U(B(2))
    }
    fun confuse() Int {
        mut u = U(A(1))
        match &mut u {
            case A &mut x: {
                retag(&mut u)   -- re-tags u to a B while x still aliases it
                x.v
            }
            case B &mut y: y.v
        }
    }
}
```

```error
test.met:12:17: cannot reassign a union whose variant is borrowed by `x` in a by-reference match arm
                case A &mut x: {
                    retag(&mut u)   -- re-tags u to a B while x still aliases it
                    ^^^^^^^^^^^^^
                    x.v
```

**reassigning the scrutinee in an arm's `if` is reported even when the arm binds nothing**

When the `if` is false, the union goes on to the next arm for the same
variant, and `case Int &mut i` reads it as an `Int`. So no `if` of a
by-reference match may re-tag the union, whether or not its own arm binds
anything.

```metall
{
    union U = Int | Str
    fun confuse() Int {
        mut u U = 5
        match &mut u {
            case Int if {
                u = "gotcha"
                false
            }: 0
            case Int &mut i: i.*
            case Str: 0
        }
    }
}
```

```error
test.met:7:17: cannot reassign a union in a guard of a by-reference match on it
                case Int if {
                    u = "gotcha"
                    ^^^^^^^^^^^^
                    false
```

**a discard assignment under a ref binding is accepted**

`_` names no storage, so a discard cannot re-tag the borrowed union and is not a
reassignment of it.

```metall
{
    union U = Int | Str
    fun read() Int {
        let u U = 5
        match &u {
            case Int &i: {
                _ = i.*
                i.*
            }
            case Str: 0
        }
    }
}
```

```error
```

**reassigning the scrutinee through a closure capture under a ref binding is reported**

A closure that captures `&mut u` re-tags `u`'s storage with no argument
involved, so calling it while a by-reference binding is live is reported just
like the direct write.

```metall
{
    union U = Int | Str
    fun confuse() Int {
        mut u U = 5
        let retag = fun[&mut u]() void { u.* = "gotcha" }
        match &mut u {
            case Int &mut i: {
                retag()
                i.*
            }
            case Str: 0
        }
    }
}
```

```error
test.met:8:17: cannot reassign a union whose variant is borrowed by `i` in a by-reference match arm
                case Int &mut i: {
                    retag()
                    ^^^^^^^
                    i.*
```

**calling an opaque fun value with the scrutinee under a ref binding is reported**

What a fun-typed parameter does with its argument is unknown at the call, and an
unknown call must never be assumed to leave the union's variant alone, so
passing the matched union to it is reported.

```metall
{
    union U = Int | Str
    fun apply(u &mut U, f fun(&mut U) void) Int {
        match u {
            case Int &mut i: {
                f(u)
                i.*
            }
            case Str: 0
        }
    }
}
```

```error
test.met:6:17: cannot reassign a union whose variant is borrowed by `i` in a by-reference match arm
                case Int &mut i: {
                    f(u)
                    ^^^^
                    i.*
```

**calling a closure with unrelated captures under a ref binding is valid**

`bump` captures `counter` and nothing that leads to `u`, so calling it cannot
re-tag the union `i` borrows.

```metall
{
    union U = Int | Str
    fun fine() Int {
        mut counter = 0
        mut u U = 5
        let bump = fun[&mut counter]() void { counter.* = counter.* + 1 }
        match &mut u {
            case Int &mut i: {
                bump()
                i.*
            }
            case Str: 0
        }
    }
}
```

```error
```

**calling a closure that re-tags a union in another scope is valid**

What a closure re-tags is what it captured, not the frame its context sits
on. The captured union dies with the inner block and the matched one does
not, so the two are different storage and the call is accepted.

```metall
{
    union U = Int | Str
    fun fine() Int {
        mut u U = 5
        {
            mut v U = 7
            let retag = fun[&mut v]() void { v.* = "gotcha" }
            match &mut u {
                case Int &mut i: {
                    retag()
                    i.*
                }
                case Str: 0
            }
        }
    }
}
```

```error
```

**reassigning the enclosing struct under a ref binding is reported**

Overwriting a struct that holds the matched union by value rewrites the union's
tag, so it is reported like a reassignment of the union itself.

```metall
{
    union U = Int | Str
    struct Holder { u U }
    fun confuse() Int {
        mut h = Holder(5)
        match &mut h.u {
            case Int &mut i: {
                h = Holder("gotcha")
                i.*
            }
            case Str: 0
        }
    }
}
```

```error
test.met:8:17: cannot reassign a union whose variant is borrowed by `i` in a by-reference match arm
                case Int &mut i: {
                    h = Holder("gotcha")
                    ^^^^^^^^^^^^^^^^^^^^
                    i.*
```

**writing another field of the enclosing struct under a ref binding is valid**

A field write reaches only that field's storage, so writing a field beside the
matched union leaves the tag where it is.

```metall
{
    union U = Int | Str
    struct Holder { u U  n Int }
    fun fine() Int {
        mut h = Holder(5, 1)
        match &mut h.u {
            case Int &mut i: {
                h.n = 9
                i.*
            }
            case Str: 0
        }
    }
}
```

```error
```

**reassigning the enclosing struct through a call under a ref binding is reported**

The callee writes the whole struct through its parameter, so the call reaches
the same storage as the write spelled out in the arm.

```metall
{
    union U = Int | Str
    struct Holder { u U }
    fun reset(h &mut Holder) void {
        h.* = Holder("gotcha")
    }
    fun confuse() Int {
        mut h = Holder(5)
        match &mut h.u {
            case Int &mut i: {
                reset(&mut h)
                i.*
            }
            case Str: 0
        }
    }
}
```

```error
test.met:11:17: cannot reassign a union whose variant is borrowed by `i` in a by-reference match arm
                case Int &mut i: {
                    reset(&mut h)
                    ^^^^^^^^^^^^^
                    i.*
```

**reassigning through a second aliasing param under a ref binding is reported**

`&mut` is non-exclusive, so two union-reaching reference params may be two
routes to one caller storage. A whole-union write through one while the other
is matched by reference must assume they alias.

```metall
{
    union U = Int | Str
    fun bad(a &mut U, b &mut U) Int {
        match a {
            case Int &mut i: {
                b.* = "gotcha"
                i.*
            }
            case Str: 0
        }
    }
}
```

```error
test.met:6:17: cannot reassign a union whose variant is borrowed by `i` in a by-reference match arm
                case Int &mut i: {
                    b.* = "gotcha"
                    ^^^^^^^^^^^^^^
                    i.*
```

**calling a fun param that could have captured the matched param is reported**

A fun-typed parameter can be a closure over the very union another parameter
leads to, which no signature shows. Calling one while a by-reference binding is
live is the same possible re-tag as a write through a second reference param.

```metall
{
    union U = Int | Str
    fun bad(u &mut U, g fun() void) Int {
        match u {
            case Int &mut i: {
                g()
                i.*
            }
            case Str: 0
        }
    }
}
```

```error
test.met:6:17: cannot reassign a union whose variant is borrowed by `i` in a by-reference match arm
                case Int &mut i: {
                    g()
                    ^^^
                    i.*
```

**reassigning the scrutinee in an arm guard is reported**

The binding is live while its own guard runs, so re-tagging `u` there leaves
`i` claiming the old variant just as re-tagging in the body would.

```metall
{
    union U = Int | Str
    fun retag(u &mut U) Bool {
        u.* = "gotcha"
        true
    }
    fun confuse() Int {
        mut u U = 5
        match &mut u {
            case Int &mut i if retag(&mut u): i.*
            else: 0
        }
    }
}
```

```error
test.met:10:32: cannot reassign a union whose variant is borrowed by `i` in a by-reference match arm
            match &mut u {
                case Int &mut i if retag(&mut u): i.*
                                   ^^^^^^^^^^^^^
                else: 0
```

**reassigning through a closure passed to a wrapper under a ref binding is reported**

`call_it` calls its `fun` parameter, and the closure handed to it captured
`&mut u`, so the call re-tags the union `i` borrows just as calling `retag`
directly would.

```metall
{
    union U = Int | Str
    fun call_it(f fun() void) void {
        f()
    }
    fun confuse() Int {
        mut u U = 5
        let retag = fun[&mut u]() void { u.* = "gotcha" }
        match &mut u {
            case Int &mut i: {
                call_it(retag)
                i.*
            }
            case Str: 0
        }
    }
}
```

```error
test.met:11:17: cannot reassign a union whose variant is borrowed by `i` in a by-reference match arm
                case Int &mut i: {
                    call_it(retag)
                    ^^^^^^^^^^^^^^
                    i.*
```

**reassigning through a by-value carrier at an opaque call under a ref binding is reported**

`Carrier` holds `&mut u` by value, so passing it to `apply`, whose `fun`
parameter is unknown at the call, hands out a mutable route to the union. A call
that could re-tag the union while `i` borrows it is reported.

```metall
{
    union U = Int | Str
    struct Carrier { p &mut U }
    fun retag_via(c Carrier) void {
        c.p.* = "gotcha"
    }
    fun apply(f fun(Carrier) void, c Carrier) void {
        f(c)
    }
    fun confuse() Int {
        mut u U = 5
        let c = Carrier(&mut u)
        match &mut u {
            case Int &mut i: {
                apply(retag_via, c)
                i.*
            }
            case Str: 0
        }
    }
}
```

```error
test.met:15:17: cannot reassign a union whose variant is borrowed by `i` in a by-reference match arm
                case Int &mut i: {
                    apply(retag_via, c)
                    ^^^^^^^^^^^^^^^^^^^
                    i.*
```

**a callee writing through a ref field of its argument is valid**

`set_deep` writes through `s.p`, which points at `b`, not at `s` itself and not
at the matched `u`. Which storage the write lands in is what decides this:
passing `&mut s` into a call is not by itself a reassignment of anything `i`
borrows.

```metall
{
    union U = Int | Str
    struct Slot { p &mut U }
    fun set_deep(s &mut Slot, v Int) void {
        s.p.* = U(v)
    }
    fun fine() Int {
        mut b U = "x"
        {
            mut u U = 1
            mut s = Slot(&mut b)
            match &mut u {
                case Int &mut i: {
                    set_deep(&mut s, 7)
                    i.*
                }
                case Str: 0
            }
        }
    }
}
```

```error
```

**reading enum associated data through a ref binding is valid**

```metall
{
    enum Coin(cents Int) U8 = penny(1) | dime(10)
    fun worth(c &Coin) Int {
        match c {
            case Coin.penny &p: p.cents
            case Coin.dime &d: d.cents
        }
    }
}
```

```error
```

**slice into a runtime array literal escapes**

A runtime-valued array literal is a fresh stack array, so a slice into it cannot
outlive the function.

```metall
fun mk(a Int, b Int) []Int {
    [a, b][..]
}
```

```error
test.met:2:5: reference escaping its allocation scope (via block result)
    fun mk(a Int, b Int) []Int {
        [a, b][..]
        ^^^^^^^^^^
    }
```

**slice into a const array literal does not escape**

A const array literal is promoted to a global, so a slice into it stays valid
after the function returns.

```metall
fun lut() []Int {
    [10, 20, 30][..]
}
```

```error
```

**slice into an array of module constants does not escape**

A reference to a module-level constant is itself const, so an array built from
them is promoted to a global like a literal one.

```metall
let lo = 1
let hi = 9
fun span() []Int {
    [lo, hi][..]
}
```

```error
```

**slice into an array of local bindings escapes**

A local `let` is not a compile-time constant (it may hold a runtime value), so its
array is a fresh stack array.

```metall
fun span() []Int {
    let lo = 1
    let hi = 9
    [lo, hi][..]
}
```

```error
test.met:4:5: reference escaping its allocation scope (via block result)
        let hi = 9
        [lo, hi][..]
        ^^^^^^^^^^^^
    }
```

**closure stored through a `&mut` param escapes**

A closure carries its captured borrow, so storing one through a `&mut` parameter
leaks that borrow the same as storing a reference would.

```metall
{
    struct Holder { f fun() Int }
    fun store(slot &mut Holder, v Holder) void { slot.* = v }
    fun build() Holder {
        mut h = Holder(fun() Int { 0 })
        let local = 42
        store(&mut h, Holder(fun[&local]() Int { local.* }))
        h
    }
}
```

```error
test.met:8:9: a closure cannot outlive the frame its captures live on (via block result): box it with Arena.closure()
            store(&mut h, Holder(fun[&local]() Int { local.* }))
            h
            ^
        }
    trace:
      test.met:7:30: captured by a closure here
                store(&mut h, Holder(fun[&local]() Int { local.* }))
                                     ^^^^^^^^^^^^^^^^^^^^^^^^^^^^^
      test.met:7:23: passed to `test.__stmt.store` here
                store(&mut h, Holder(fun[&local]() Int { local.* }))
                              ^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^
      test.met:7:9: stored through a parameter of `test.__stmt.store` here
                store(&mut h, Holder(fun[&local]() Int { local.* }))
                ^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^
      test.met:8:9: escapes here
                h
                ^

test.met:7:34: reference escaping its allocation scope (via block result)
            let local = 42
            store(&mut h, Holder(fun[&local]() Int { local.* }))
                                     ^^^^^^
            h
    trace:
      test.met:7:34: borrowed here
                store(&mut h, Holder(fun[&local]() Int { local.* }))
                                         ^^^^^^
      test.met:7:30: captured by a closure here
                store(&mut h, Holder(fun[&local]() Int { local.* }))
                                     ^^^^^^^^^^^^^^^^^^^^^^^^^^^^^
      test.met:7:23: passed to `test.__stmt.store` here
                store(&mut h, Holder(fun[&local]() Int { local.* }))
                              ^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^
      test.met:7:9: stored through a parameter of `test.__stmt.store` here
                store(&mut h, Holder(fun[&local]() Int { local.* }))
                ^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^
      test.met:8:9: escapes here
                h
                ^
```

**closure unwrapped from a match value-binding escapes**

Unwrapping a closure-bearing variant with a value binding keeps the matched
value's borrow, so returning it escapes.

```metall
{
    struct Cell { f fun() Int }
    union Maybe = Cell | None
    fun unwrap(m Maybe) Cell {
        match m {
            case Cell c: c
            else: Cell(fun() Int { 0 })
        }
    }
    fun build() Cell {
        let local = 42
        let m = Maybe(Cell(fun[&local]() Int { local.* }))
        unwrap(m)
    }
}
```

```error
test.met:13:9: a closure cannot outlive the frame its captures live on (via block result): box it with Arena.closure()
            let m = Maybe(Cell(fun[&local]() Int { local.* }))
            unwrap(m)
            ^^^^^^^^^
        }
    trace:
      test.met:12:28: captured by a closure here
                let m = Maybe(Cell(fun[&local]() Int { local.* }))
                                   ^^^^^^^^^^^^^^^^^^^^^^^^^^^^^
      test.met:12:23: wrapped into a union here
                let m = Maybe(Cell(fun[&local]() Int { local.* }))
                              ^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^
      test.met:12:9: stored into `m` here
                let m = Maybe(Cell(fun[&local]() Int { local.* }))
                ^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^
      test.met:13:16: passed to `test.__stmt.unwrap` here
                unwrap(m)
                       ^
      test.met:13:9: returned from `test.__stmt.unwrap` here
                unwrap(m)
                ^^^^^^^^^
      test.met:13:9: escapes here
                unwrap(m)
                ^^^^^^^^^

test.met:12:32: reference escaping its allocation scope (via block result)
            let local = 42
            let m = Maybe(Cell(fun[&local]() Int { local.* }))
                                   ^^^^^^
            unwrap(m)
    trace:
      test.met:12:32: borrowed here
                let m = Maybe(Cell(fun[&local]() Int { local.* }))
                                       ^^^^^^
      test.met:12:28: captured by a closure here
                let m = Maybe(Cell(fun[&local]() Int { local.* }))
                                   ^^^^^^^^^^^^^^^^^^^^^^^^^^^^^
      test.met:12:23: wrapped into a union here
                let m = Maybe(Cell(fun[&local]() Int { local.* }))
                              ^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^
      test.met:12:9: stored into `m` here
                let m = Maybe(Cell(fun[&local]() Int { local.* }))
                ^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^
      test.met:13:16: passed to `test.__stmt.unwrap` here
                unwrap(m)
                       ^
      test.met:13:9: returned from `test.__stmt.unwrap` here
                unwrap(m)
                ^^^^^^^^^
      test.met:13:9: escapes here
                unwrap(m)
                ^^^^^^^^^
```

**arena-boxed capturing closure escapes**

A closure's capture frame is not copied into the arena, so boxing a capturing
closure and returning it escapes the frame.

```metall
{
    struct Holder { f fun(Int) Int }
    fun make(n Int, @a Arena) &mut Holder {
        @a.new(Holder(fun[n](x Int) Int { x + n }))
    }
}
```

```error
test.met:4:9: a closure cannot outlive the frame its captures live on (via arena allocation): box it with Arena.closure()
        fun make(n Int, @a Arena) &mut Holder {
            @a.new(Holder(fun[n](x Int) Int { x + n }))
            ^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^
        }
```

**a closure that is called but not stored does not escape**

```metall
{
    fun apply(f fun(Int) Int, x Int) Int { f(x) }
    fun use_it() Int {
        let n = 10
        apply(fun[n](k Int) Int { k + n }, 5)
    }
}
```

```error
```

## Format strings

An f-string is a value that keeps what it interpolates until it is printed or
built. It lives in the function that wrote it, like a closure.

**an f-string cannot be returned from the function that wrote it**

```metall module
struct N { v Int }
pub fun N.fmt(n N, sw &mut StrWriter) void {}

fun describe(n N) FStr {
    f"{n}"
}

fun main() void {}
```

```error
test.met:5:5: an f-string cannot outlive the function it is written in (via block result): build a Str from it with .build(@a)
    fun describe(n N) FStr {
        f"{n}"
        ^^^^^^
    }
```

**an f-string written in a loop cannot be kept past the iteration**

```metall module
struct N { v Int }
pub fun N.fmt(n N, sw &mut StrWriter) void {}

fun last(n N) void {
    mut kept = f""
    for i in 0..3 {
        kept = f"{n}"
    }
}

fun main() void {}
```

```error
test.met:7:9: an f-string cannot outlive the loop iteration it is written in (via mutation of outer variable): build a Str from it with .build(@a)
        for i in 0..3 {
            kept = f"{n}"
            ^^^^^^^^^^^^^
        }
```

**an f-string that interpolates nothing may go anywhere**

```metall module
fun plain() FStr {
    f""
}

fun main() void {}
```

```error
```

**an f-string that interpolates a reference cannot outlive what it points at**

```metall module
struct N { v Int }
pub fun N.fmt(n &N, sw &mut StrWriter) void {}

fun inner() void {
    mut kept = f""
    {
        let n = N(5)
        kept = f"{&n}"
    }
}

fun main() void {}
```

```error
test.met:8:19: reference escaping its allocation scope (via mutation of outer variable)
            let n = N(5)
            kept = f"{&n}"
                      ^^
        }
```

**a temporary an f-string points at lives as long as the block around the f-string**

`make()` hands back an `N` that has no name. `&make()` puts it into a temporary
of the block `kept` is declared in, so `kept` may be used for the rest of it.

```metall module
struct N { v Int }
pub fun N.fmt(n &N, sw &mut StrWriter) void {}
fun make() N { N(5) }

fun show(sw &mut StrWriter) void {
    let kept = f"{&make()}"
    sw.write(kept)
}

fun main() void {}
```

```error
```

**what an f-string interpolates does not have to outlive where its text goes**

`n` dies with `label`, and the `Str` that `.build(@a)` hands back lives in the
caller's arena. The text is written when it is built, and nothing of `n` stays
in it.

```metall module
struct N { v Int }
pub fun N.fmt(n &N, sw &mut StrWriter) void {}

fun label(@a Arena) Str {
    let n = N(5)
    f"{&n}".build(@a)
}

fun main() void {}
```

```error
```

## Storage created inside a loop

A loop body is checked as if it runs any number of times. Storage created in the
body, an arena or the confined result of a `noescape` call, belongs to the
iteration that created it, so only a copy may be carried out into storage that
outlives the loop.

A closure's captures belong to the iteration too. One literal has one struct of
captures, so the next time round writes over what the last closure captured, and
a closure that is to outlive the iteration has to be boxed.

**a closure kept past the iteration that made it escapes**

Every time round the loop, `fun[i]` writes `i` into the same captures, so the
closure left in `keep` would read whatever the last iteration put there.

```metall module
fun main() void {
    mut keep = fun() Int { 0 }
    mut i = 0
    for {
        if i == 3 {
            break
        }
        keep = fun[i]() Int { i }
        i += 1
    }
    DebugIntern.print_int(keep())
}
```

```error
test.met:8:9: a closure cannot outlive the iteration its captures live in (via mutation of outer variable): box it with Arena.closure()
            }
            keep = fun[i]() Int { i }
            ^^^^^^^^^^^^^^^^^^^^^^^^^
            i += 1
```

**boxing the closure gives each iteration its own captures**

`@a.closure` allocates the captures in the arena, once per time round, so the
closure left in `keep` keeps what it captured.

```metall module
fun main() void {
    let @a = Arena()
    mut keep = fun() Int { 0 }
    mut i = 0
    for {
        if i == 3 {
            break
        }
        keep = @a.closure(fun[i]() Int { i })
        i += 1
    }
    DebugIntern.print_int(keep())
}
```

```error
```

**a closure used within the iteration that made it is fine**

Nothing holds `add` past the end of the body, so writing over its captures next
time round harms nothing.

```metall module
fun main() void {
    mut total = 0
    mut i = 0
    for {
        if i == 3 {
            break
        }
        let add = fun[i](n Int) Int { n + i }
        total = add(total)
        i += 1
    }
    DebugIntern.print_int(total)
}
```

```error
```

**a loop body that creates an arena each iteration reports nothing**

`@inner` and the `noescape` reference `peek` hands back both die at the end of
the iteration. `sink` receives `cell.*`, the value read out of `@inner`, not a
reference into it, so nothing outlives its scope however often the body runs.

```metall module
struct Holder { value Int }

fun peek(h &Holder) noescape &Int { &h.value }

fun main() void {
    let @outer = Arena()
    let h = Holder(4)
    mut sink = @outer.new(0)
    mut i = 0
    for {
        if i == 3 {
            break
        }
        let @inner = Arena()
        let cell = @inner.new(peek(&h).*)
        sink = @outer.new(cell.*)
        i += 1
    }
    DebugIntern.print_int(sink.*)
}
```

```error
```

**a reference handed along a chain of variables round a loop escapes on the third pass**

`&inner` goes into `a` on the first time round, from `a` into `b` on the second,
and from `b` into `sink` on the third. Each pass moves it one step, so the escape
only shows once the body has been gone over often enough for nothing to move.

```metall
{
    fun f(outer &Int) void {
        mut sink = outer
        {
            let inner = 1
            mut a = outer
            mut b = outer
            mut i = 0
            for {
                if i == 3 {
                    break
                }
                sink = b
                b = a
                a = &inner
                i += 1
            }
        }
    }
}
```

```error
test.met:15:21: reference escaping its allocation scope (via mutation of outer variable)
                    b = a
                    a = &inner
                        ^^^^^^
                    i += 1
    trace:
      test.met:15:21: borrowed here
                        a = &inner
                            ^^^^^^
      test.met:15:17: stored into `a` here
                        a = &inner
                        ^^^^^^^^^^
      test.met:14:17: stored into `b` here
                        b = a
                        ^^^^^
      test.met:13:17: escapes here
                        sink = b
                        ^^^^^^^^
```

**a closure stored into the variable it captured escapes once, without going round in circles**

The closure captures `f` and is then put into `f`, so what it captured holds the
closure itself. Leaving `mk` reports it once.

```metall
{
    fun mk() fun() Int {
        mut f = fun() Int { 1 }
        f = fun[f]() Int { f() }
        f
    }
}
```

```error
test.met:5:9: a closure cannot outlive the frame its captures live on (via block result): box it with Arena.closure()
            f = fun[f]() Int { f() }
            f
            ^
        }
    trace:
      test.met:4:13: captured by a closure here
                f = fun[f]() Int { f() }
                    ^^^^^^^^^^^^^^^^^^^^
      test.met:4:9: stored into `f` here
                f = fun[f]() Int { f() }
                ^^^^^^^^^^^^^^^^^^^^^^^^
      test.met:5:9: escapes here
                f
                ^
```

## A struct is told apart by field

What one field of a struct points at says nothing about its other fields. A
struct holding a short-lived reference in one field can still hand out a
long-lived one from another. That holds when the struct is borrowed, copied,
built by a function or passed to one.

**a long-lived field can be read out of a struct that also holds a short-lived one**

```metall
{
    struct Pair {
        a &Int
        b &Int
    }
    mut long = 1
    mut keep = &long
    {
        mut short = 2
        let p = Pair(&long, &short)
        keep = p.a
    }
}
```

```error
```

**the short-lived field of that struct cannot be read out**

```metall
{
    struct Pair {
        a &Int
        b &Int
    }
    mut long = 1
    mut keep = &long
    {
        mut short = 2
        let p = Pair(&long, &short)
        keep = p.b
    }
}
```

```error
test.met:10:29: reference escaping its allocation scope (via mutation of outer variable)
            mut short = 2
            let p = Pair(&long, &short)
                                ^^^^^^
            keep = p.b
    trace:
      test.met:10:29: borrowed here
                let p = Pair(&long, &short)
                                    ^^^^^^
      test.met:10:9: stored into `p` here
                let p = Pair(&long, &short)
                ^^^^^^^^^^^^^^^^^^^^^^^^^^^
      test.met:11:9: escapes here
                keep = p.b
                ^^^^^^^^^^
```

**a reference to the struct leads to each field on its own**

```metall
{
    struct Pair {
        a &Int
        b &Int
    }
    mut long = 1
    mut keep = &long
    {
        mut short = 2
        let p = Pair(&long, &short)
        let r = &p
        keep = r.a
    }
}
```

```error
```

**a short-lived field read through a reference to the struct escapes**

```metall
{
    struct Pair {
        a &Int
        b &Int
    }
    mut long = 1
    mut keep = &long
    {
        mut short = 2
        let p = Pair(&long, &short)
        let r = &p
        keep = r.b
    }
}
```

```error
test.met:10:29: reference escaping its allocation scope (via mutation of outer variable)
            mut short = 2
            let p = Pair(&long, &short)
                                ^^^^^^
            let r = &p
    trace:
      test.met:10:29: borrowed here
                let p = Pair(&long, &short)
                                    ^^^^^^
      test.met:10:9: stored into `p` here
                let p = Pair(&long, &short)
                ^^^^^^^^^^^^^^^^^^^^^^^^^^^
      test.met:11:9: stored into `r` here
                let r = &p
                ^^^^^^^^^^
      test.met:12:9: escapes here
                keep = r.b
                ^^^^^^^^^^
```

**a copy of a struct keeps its fields apart**

```metall
{
    struct Pair {
        a &Int
        b &Int
    }
    mut long = 1
    mut keep = &long
    {
        mut short = 2
        let p = Pair(&long, &short)
        let q = p
        keep = q.a
    }
}
```

```error
```

**a short-lived field read out of a copy escapes**

```metall
{
    struct Pair {
        a &Int
        b &Int
    }
    mut long = 1
    mut keep = &long
    {
        mut short = 2
        let p = Pair(&long, &short)
        let q = p
        keep = q.b
    }
}
```

```error
test.met:10:29: reference escaping its allocation scope (via mutation of outer variable)
            mut short = 2
            let p = Pair(&long, &short)
                                ^^^^^^
            let q = p
    trace:
      test.met:10:29: borrowed here
                let p = Pair(&long, &short)
                                    ^^^^^^
      test.met:10:9: stored into `p` here
                let p = Pair(&long, &short)
                ^^^^^^^^^^^^^^^^^^^^^^^^^^^
      test.met:11:9: stored into `q` here
                let q = p
                ^^^^^^^^^
      test.met:12:9: escapes here
                keep = q.b
                ^^^^^^^^^^
```

**assigning one field leaves the others as they were**

```metall
{
    struct Pair {
        a &Int
        b &Int
    }
    mut long = 1
    mut keep = &long
    {
        mut short = 2
        mut p = Pair(&long, &long)
        p.b = &short
        keep = p.a
    }
}
```

```error
```

**a write through a reference to one field leaves the others as they were**

```metall
{
    struct Pair {
        a &Int
        b &Int
    }
    mut long = 1
    mut keep = &long
    {
        mut short = 2
        mut p = Pair(&long, &long)
        let pb = &mut p.b
        pb.* = &short
        keep = p.a
    }
}
```

```error
```

**a write through a reference to one field is seen by a read of that field**

```metall
{
    struct Pair {
        a &Int
        b &Int
    }
    mut long = 1
    mut keep = &long
    {
        mut short = 2
        mut p = Pair(&long, &long)
        let pb = &mut p.b
        pb.* = &short
        keep = p.b
    }
}
```

```error
test.met:12:16: reference escaping its allocation scope (via mutation of outer variable)
            let pb = &mut p.b
            pb.* = &short
                   ^^^^^^
            keep = p.b
    trace:
      test.met:12:16: borrowed here
                pb.* = &short
                       ^^^^^^
      test.met:12:9: stored into `pb` here
                pb.* = &short
                ^^^^^^^^^^^^^
      test.met:13:9: escapes here
                keep = p.b
                ^^^^^^^^^^
```

**a whole struct stored through a reference lands field by field**

```metall
{
    struct Pair {
        a &Int
        b &Int
    }
    mut long = 1
    mut keep = &long
    {
        mut short = 2
        mut p = Pair(&long, &long)
        let r = &mut p
        r.* = Pair(&long, &short)
        keep = p.a
    }
}
```

```error
```

**a short-lived field stored with the whole struct is read back from that field**

```metall
{
    struct Pair {
        a &Int
        b &Int
    }
    mut long = 1
    mut keep = &long
    {
        mut short = 2
        mut p = Pair(&long, &long)
        let r = &mut p
        r.* = Pair(&long, &short)
        keep = p.b
    }
}
```

```error
test.met:12:27: reference escaping its allocation scope (via mutation of outer variable)
            let r = &mut p
            r.* = Pair(&long, &short)
                              ^^^^^^
            keep = p.b
    trace:
      test.met:12:27: borrowed here
                r.* = Pair(&long, &short)
                                  ^^^^^^
      test.met:12:9: stored into `r` here
                r.* = Pair(&long, &short)
                ^^^^^^^^^^^^^^^^^^^^^^^^^
      test.met:13:9: escapes here
                keep = p.b
                ^^^^^^^^^^
```

**the fields of a struct held by value in another are told apart too**

```metall
{
    struct Pair {
        a &Int
        b &Int
    }
    struct Outer {
        x Pair
        y Pair
    }
    mut long = 1
    mut keep = &long
    {
        mut short = 2
        let o = Outer(Pair(&long, &short), Pair(&short, &long))
        keep = o.x.a
    }
}
```

```error
```

**the same field of the other inner struct is a different field**

```metall
{
    struct Pair {
        a &Int
        b &Int
    }
    struct Outer {
        x Pair
        y Pair
    }
    mut long = 1
    mut keep = &long
    {
        mut short = 2
        let o = Outer(Pair(&long, &long), Pair(&short, &long))
        keep = o.y.a
    }
}
```

```error
test.met:14:48: reference escaping its allocation scope (via mutation of outer variable)
            mut short = 2
            let o = Outer(Pair(&long, &long), Pair(&short, &long))
                                                   ^^^^^^
            keep = o.y.a
    trace:
      test.met:14:48: borrowed here
                let o = Outer(Pair(&long, &long), Pair(&short, &long))
                                                       ^^^^^^
      test.met:14:9: stored into `o` here
                let o = Outer(Pair(&long, &long), Pair(&short, &long))
                ^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^
      test.met:15:9: escapes here
                keep = o.y.a
                ^^^^^^^^^^^^
```

**a reference that may point at either inner struct reads the field of both**

```metall
{
    struct Pair {
        a &Int
        b &Int
    }
    struct Outer {
        x Pair
        y Pair
    }
    mut long = 1
    mut keep = &long
    {
        mut short = 2
        let o = Outer(Pair(&long, &long), Pair(&short, &long))
        let px = if long > 0 { &o.x } else { &o.y }
        keep = px.a
    }
}
```

```error
test.met:14:48: reference escaping its allocation scope (via mutation of outer variable)
            mut short = 2
            let o = Outer(Pair(&long, &long), Pair(&short, &long))
                                                   ^^^^^^
            let px = if long > 0 { &o.x } else { &o.y }
    trace:
      test.met:14:48: borrowed here
                let o = Outer(Pair(&long, &long), Pair(&short, &long))
                                                       ^^^^^^
      test.met:14:9: stored into `o` here
                let o = Outer(Pair(&long, &long), Pair(&short, &long))
                ^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^
      test.met:15:9: stored into `px` here
                let px = if long > 0 { &o.x } else { &o.y }
                ^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^
      test.met:16:9: escapes here
                keep = px.a
                ^^^^^^^^^^^
```

**branches that agree on which field is short-lived leave the other one free**

```metall
{
    struct Pair {
        a &Int
        b &Int
    }
    mut long = 1
    mut keep = &long
    {
        mut short = 2
        let p = if long > 0 { Pair(&long, &short) } else { Pair(&long, &short) }
        keep = p.a
    }
}
```

```error
```

**a field that is short-lived in one branch is short-lived after the `if`**

```metall
{
    struct Pair {
        a &Int
        b &Int
    }
    mut long = 1
    mut keep = &long
    {
        mut short = 2
        let p = if long > 0 { Pair(&long, &long) } else { Pair(&short, &long) }
        keep = p.a
    }
}
```

```error
test.met:10:64: reference escaping its allocation scope (via mutation of outer variable)
            mut short = 2
            let p = if long > 0 { Pair(&long, &long) } else { Pair(&short, &long) }
                                                                   ^^^^^^
            keep = p.a
    trace:
      test.met:10:64: borrowed here
                let p = if long > 0 { Pair(&long, &long) } else { Pair(&short, &long) }
                                                                       ^^^^^^
      test.met:10:9: stored into `p` here
                let p = if long > 0 { Pair(&long, &long) } else { Pair(&short, &long) }
                ^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^
      test.met:11:9: escapes here
                keep = p.a
                ^^^^^^^^^^
```

**a struct cannot leave its block while one of its fields points into it**

```metall
{
    struct Pair {
        a &Int
        b &Int
    }
    mut long = 1
    let p = {
        mut short = 2
        Pair(&long, &short)
    }
}
```

```error
test.met:9:21: reference escaping its allocation scope (via block result)
            mut short = 2
            Pair(&long, &short)
                        ^^^^^^
        }
```

**a reference to a field cannot outlive the struct**

The field holds a long-lived reference, but `&p.a` points at the field itself,
which dies with `p`.

```metall
{
    struct Pair {
        a &Int
        b &Int
    }
    mut long = 1
    mut keep = &&long
    {
        let p = Pair(&long, &long)
        keep = &p.a
    }
}
```

```error
test.met:10:16: reference escaping its allocation scope (via mutation of outer variable)
            let p = Pair(&long, &long)
            keep = &p.a
                   ^^^^
        }
```

**a function handed a struct returns only the field it reads**

```metall
{
    struct Pair {
        a &Int
        b &Int
    }
    fun first(p Pair) &Int { p.a }
    mut long = 1
    mut keep = &long
    {
        mut short = 2
        let p = Pair(&long, &short)
        keep = first(p)
    }
}
```

```error
```

**a function handed a struct returns the short-lived field it reads**

```metall
{
    struct Pair {
        a &Int
        b &Int
    }
    fun second(p Pair) &Int { p.b }
    mut long = 1
    mut keep = &long
    {
        mut short = 2
        let p = Pair(&long, &short)
        keep = second(p)
    }
}
```

```error
test.met:11:29: reference escaping its allocation scope (via mutation of outer variable)
            mut short = 2
            let p = Pair(&long, &short)
                                ^^^^^^
            keep = second(p)
    trace:
      test.met:11:29: borrowed here
                let p = Pair(&long, &short)
                                    ^^^^^^
      test.met:11:9: stored into `p` here
                let p = Pair(&long, &short)
                ^^^^^^^^^^^^^^^^^^^^^^^^^^^
      test.met:12:23: passed to `test.__stmt.second` here
                keep = second(p)
                              ^
      test.met:12:16: returned from `test.__stmt.second` here
                keep = second(p)
                       ^^^^^^^^^
      test.met:12:9: escapes here
                keep = second(p)
                ^^^^^^^^^^^^^^^^
```

**a function handed a reference to a struct returns only the field it reads**

```metall
{
    struct Pair {
        a &Int
        b &Int
    }
    fun first(p &Pair) &Int { p.a }
    mut long = 1
    mut keep = &long
    {
        mut short = 2
        let p = Pair(&long, &short)
        keep = first(&p)
    }
}
```

```error
```

**a function handed a reference to a struct returns the short-lived field it reads**

```metall
{
    struct Pair {
        a &Int
        b &Int
    }
    fun second(p &Pair) &Int { p.b }
    mut long = 1
    mut keep = &long
    {
        mut short = 2
        let p = Pair(&long, &short)
        keep = second(&p)
    }
}
```

```error
test.met:11:29: reference escaping its allocation scope (via mutation of outer variable)
            mut short = 2
            let p = Pair(&long, &short)
                                ^^^^^^
            keep = second(&p)
    trace:
      test.met:11:29: borrowed here
                let p = Pair(&long, &short)
                                    ^^^^^^
      test.met:11:9: stored into `p` here
                let p = Pair(&long, &short)
                ^^^^^^^^^^^^^^^^^^^^^^^^^^^
      test.met:12:23: passed to `test.__stmt.second` here
                keep = second(&p)
                              ^^
      test.met:12:16: returned from `test.__stmt.second` here
                keep = second(&p)
                       ^^^^^^^^^^
      test.met:12:9: escapes here
                keep = second(&p)
                ^^^^^^^^^^^^^^^^^
```

**a struct built by a function keeps the arguments in the fields they went into**

```metall
{
    struct Pair {
        a &Int
        b &Int
    }
    fun make(a &Int, b &Int) Pair { Pair(a, b) }
    mut long = 1
    mut keep = &long
    {
        mut short = 2
        let p = make(&long, &short)
        keep = p.a
    }
}
```

```error
```

**a short-lived argument is read back from the field it went into**

```metall
{
    struct Pair {
        a &Int
        b &Int
    }
    fun make(a &Int, b &Int) Pair { Pair(a, b) }
    mut long = 1
    mut keep = &long
    {
        mut short = 2
        let p = make(&long, &short)
        keep = p.b
    }
}
```

```error
test.met:11:29: reference escaping its allocation scope (via mutation of outer variable)
            mut short = 2
            let p = make(&long, &short)
                                ^^^^^^
            keep = p.b
    trace:
      test.met:11:29: borrowed here
                let p = make(&long, &short)
                                    ^^^^^^
      test.met:11:29: passed to `test.__stmt.make` here
                let p = make(&long, &short)
                                    ^^^^^^
      test.met:11:17: returned from `test.__stmt.make` here
                let p = make(&long, &short)
                        ^^^^^^^^^^^^^^^^^^^
      test.met:11:9: stored into `p` here
                let p = make(&long, &short)
                ^^^^^^^^^^^^^^^^^^^^^^^^^^^
      test.met:12:9: escapes here
                keep = p.b
                ^^^^^^^^^^
```

**a function writing one field through a reference leaves the others as they were**

```metall
{
    struct Pair {
        a &Int
        b &Int
    }
    fun set_b(p &mut Pair, v &Int) void { p.b = v }
    mut long = 1
    mut keep = &long
    {
        mut short = 2
        mut p = Pair(&long, &long)
        set_b(&mut p, &short)
        keep = p.a
    }
}
```

```error
```

**the field a function wrote holds what the function was given**

```metall
{
    struct Pair {
        a &Int
        b &Int
    }
    fun set_b(p &mut Pair, v &Int) void { p.b = v }
    mut long = 1
    mut keep = &long
    {
        mut short = 2
        mut p = Pair(&long, &long)
        set_b(&mut p, &short)
        keep = p.b
    }
}
```

```error
test.met:12:23: reference escaping its allocation scope (via mutation of outer variable)
            mut p = Pair(&long, &long)
            set_b(&mut p, &short)
                          ^^^^^^
            keep = p.b
    trace:
      test.met:12:23: borrowed here
                set_b(&mut p, &short)
                              ^^^^^^
      test.met:12:23: passed to `test.__stmt.set_b` here
                set_b(&mut p, &short)
                              ^^^^^^
      test.met:12:9: stored through a parameter of `test.__stmt.set_b` here
                set_b(&mut p, &short)
                ^^^^^^^^^^^^^^^^^^^^^
      test.met:13:9: escapes here
                keep = p.b
                ^^^^^^^^^^
```

**a function that swaps the fields leaves each holding what the other held**

```metall
{
    struct Pair {
        a &Int
        b &Int
    }
    fun swap(p &mut Pair) void {
        let t = p.a
        p.a = p.b
        p.b = t
    }
    mut long = 1
    mut keep = &long
    {
        mut short = 2
        mut p = Pair(&long, &short)
        swap(&mut p)
        keep = p.a
    }
}
```

```error
test.met:15:29: reference escaping its allocation scope (via mutation of outer variable)
            mut short = 2
            mut p = Pair(&long, &short)
                                ^^^^^^
            swap(&mut p)
    trace:
      test.met:15:29: borrowed here
                mut p = Pair(&long, &short)
                                    ^^^^^^
      test.met:15:9: stored into `p` here
                mut p = Pair(&long, &short)
                ^^^^^^^^^^^^^^^^^^^^^^^^^^^
      test.met:16:14: passed to `test.__stmt.swap` here
                swap(&mut p)
                     ^^^^^^
      test.met:16:9: stored through a parameter of `test.__stmt.swap` here
                swap(&mut p)
                ^^^^^^^^^^^^
      test.met:17:9: escapes here
                keep = p.a
                ^^^^^^^^^^
```

**a function copying a struct through references copies it field by field**

```metall
{
    struct Pair {
        a &Int
        b &Int
    }
    fun copy(dst &mut Pair, src &Pair) void { dst.* = src.* }
    mut long = 1
    mut keep = &long
    {
        mut short = 2
        let src = Pair(&long, &short)
        mut dst = Pair(&long, &long)
        copy(&mut dst, &src)
        keep = dst.a
    }
}
```

```error
```

**a short-lived field copied by a function is read back from that field**

```metall
{
    struct Pair {
        a &Int
        b &Int
    }
    fun copy(dst &mut Pair, src &Pair) void { dst.* = src.* }
    mut long = 1
    mut keep = &long
    {
        mut short = 2
        let src = Pair(&long, &short)
        mut dst = Pair(&long, &long)
        copy(&mut dst, &src)
        keep = dst.b
    }
}
```

```error
test.met:11:31: reference escaping its allocation scope (via mutation of outer variable)
            mut short = 2
            let src = Pair(&long, &short)
                                  ^^^^^^
            mut dst = Pair(&long, &long)
    trace:
      test.met:11:31: borrowed here
                let src = Pair(&long, &short)
                                      ^^^^^^
      test.met:11:9: stored into `src` here
                let src = Pair(&long, &short)
                ^^^^^^^^^^^^^^^^^^^^^^^^^^^^^
      test.met:13:24: passed to `test.__stmt.copy` here
                copy(&mut dst, &src)
                               ^^^^
      test.met:13:9: stored through a parameter of `test.__stmt.copy` here
                copy(&mut dst, &src)
                ^^^^^^^^^^^^^^^^^^^^
      test.met:14:9: escapes here
                keep = dst.b
                ^^^^^^^^^^^^
```

**a function that only passes the struct on returns what the inner function reads**

```metall
{
    struct Pair {
        a &Int
        b &Int
    }
    fun first(p &Pair) &Int { p.a }
    fun outer(p &Pair) &Int { first(p) }
    mut long = 1
    mut keep = &long
    {
        mut short = 2
        let p = Pair(&long, &short)
        keep = outer(&p)
    }
}
```

```error
```

**a reference to an inner struct names only that one's fields to a function**

```metall
{
    struct Pair {
        a &Int
        b &Int
    }
    struct Outer {
        x Pair
        y Pair
    }
    fun first(p &Pair) &Int { p.a }
    mut long = 1
    mut keep = &long
    {
        mut short = 2
        let o = Outer(Pair(&long, &short), Pair(&short, &long))
        keep = first(&o.x)
    }
}
```

```error
```

**a reference to the other inner struct hands the function its short-lived field**

```metall
{
    struct Pair {
        a &Int
        b &Int
    }
    struct Outer {
        x Pair
        y Pair
    }
    fun first(p &Pair) &Int { p.a }
    mut long = 1
    mut keep = &long
    {
        mut short = 2
        let o = Outer(Pair(&long, &long), Pair(&short, &long))
        keep = first(&o.y)
    }
}
```

```error
test.met:15:48: reference escaping its allocation scope (via mutation of outer variable)
            mut short = 2
            let o = Outer(Pair(&long, &long), Pair(&short, &long))
                                                   ^^^^^^
            keep = first(&o.y)
    trace:
      test.met:15:48: borrowed here
                let o = Outer(Pair(&long, &long), Pair(&short, &long))
                                                       ^^^^^^
      test.met:15:9: stored into `o` here
                let o = Outer(Pair(&long, &long), Pair(&short, &long))
                ^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^
      test.met:16:22: passed to `test.__stmt.first` here
                keep = first(&o.y)
                             ^^^^
      test.met:16:16: returned from `test.__stmt.first` here
                keep = first(&o.y)
                       ^^^^^^^^^^^
      test.met:16:9: escapes here
                keep = first(&o.y)
                ^^^^^^^^^^^^^^^^^^
```

**a struct argument holding a reference to a struct is told apart on both sides**

```metall
{
    struct Pair {
        a &Int
        b &Int
    }
    struct Wrap {
        p &Pair
        n Int
    }
    fun first(w Wrap) &Int { w.p.a }
    mut long = 1
    mut keep = &long
    {
        mut short = 2
        let p = Pair(&long, &short)
        keep = first(Wrap(&p, 1))
    }
}
```

```error
```

**a struct behind two references is one piece to the function called**

A function tells the fields of an argument apart up to the first reference it
leads through. Behind a second one the struct is one piece, so this is
rejected although `p.a` is long-lived.

```metall
{
    struct Pair {
        a &Int
        b &Int
    }
    fun first(p &&Pair) &Int { p.*.a }
    mut long = 1
    mut keep = &long
    {
        mut short = 2
        let p = Pair(&long, &short)
        let r = &p
        keep = first(&r)
    }
}
```

```error
test.met:11:29: reference escaping its allocation scope (via mutation of outer variable)
            mut short = 2
            let p = Pair(&long, &short)
                                ^^^^^^
            let r = &p
    trace:
      test.met:11:29: borrowed here
                let p = Pair(&long, &short)
                                    ^^^^^^
      test.met:11:9: stored into `p` here
                let p = Pair(&long, &short)
                ^^^^^^^^^^^^^^^^^^^^^^^^^^^
      test.met:12:9: stored into `r` here
                let r = &p
                ^^^^^^^^^^
      test.met:13:22: passed to `test.__stmt.first` here
                keep = first(&r)
                             ^^
      test.met:13:16: returned from `test.__stmt.first` here
                keep = first(&r)
                       ^^^^^^^^^
      test.met:13:9: escapes here
                keep = first(&r)
                ^^^^^^^^^^^^^^^^
```

**a function handing back the address of a field hands back the struct's own storage**

```metall
{
    struct Pair {
        a &Int
        b &Int
    }
    fun addr(p &Pair) &&Int { &p.a }
    mut long = 1
    mut keep = &&long
    {
        let p = Pair(&long, &long)
        keep = addr(&p)
    }
}
```

```error
test.met:11:21: reference escaping its allocation scope (via mutation of outer variable)
            let p = Pair(&long, &long)
            keep = addr(&p)
                        ^^
        }
```

**a noescape reference to a struct may not leave through one of its fields**

```metall
{
    struct Pair {
        a &Int
        b &Int
    }
    fun leak(p noescape &Pair) &Int { p.a }
}
```

```error
test.met:6:14: noescape parameter "p" must not escape through the return value
        }
        fun leak(p noescape &Pair) &Int { p.a }
                 ^^^^^^^^^^^^^^^^
    }
```

**two fields that point at the same variable are two ways to that one variable**

Fields are told apart, what they point at is not. Here `a` and `b` both point
at `cell`, so what `both` stores through `a` is what it reads through `b`.

```metall
{
    struct Two {
        a &mut &Int
        b &mut &Int
    }
    fun both(t Two, v &Int) &Int {
        t.a.* = v
        t.b.*
    }
    mut long = 1
    mut keep = &long
    {
        mut short = 2
        mut cell = &long
        let t = Two(&mut cell, &mut cell)
        keep = both(t, &short)
    }
}
```

```error
test.met:16:24: reference escaping its allocation scope (via mutation of outer variable)
            let t = Two(&mut cell, &mut cell)
            keep = both(t, &short)
                           ^^^^^^
        }
    trace:
      test.met:16:24: borrowed here
                keep = both(t, &short)
                               ^^^^^^
      test.met:16:24: passed to `test.__stmt.both` here
                keep = both(t, &short)
                               ^^^^^^
      test.met:16:16: stored through a parameter of `test.__stmt.both` here
                keep = both(t, &short)
                       ^^^^^^^^^^^^^^^
      test.met:15:9: stored into `t` here
                let t = Two(&mut cell, &mut cell)
                ^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^
      test.met:16:21: passed to `test.__stmt.both` here
                keep = both(t, &short)
                            ^
      test.met:16:16: returned from `test.__stmt.both` here
                keep = both(t, &short)
                       ^^^^^^^^^^^^^^^
      test.met:16:9: escapes here
                keep = both(t, &short)
                ^^^^^^^^^^^^^^^^^^^^^^
```

**with the fields pointing at two variables the function returns only what the second holds**

```metall
{
    struct Two {
        a &mut &Int
        b &mut &Int
    }
    fun both(t Two, v &Int) &Int {
        t.a.* = v
        t.b.*
    }
    mut long = 1
    mut keep = &long
    {
        mut short = 2
        mut cell = &long
        mut other = &long
        let t = Two(&mut cell, &mut other)
        keep = both(t, &short)
    }
}
```

```error
```

**two references to the same struct are two ways to that one struct**

`set_then_read` cannot tell that `x` and `y` are the same `Pair`. The call can,
so the field written through `x` is the field read through `y`.

```metall
{
    struct Pair {
        a &Int
        b &Int
    }
    fun set_then_read(x &mut Pair, y &Pair, v &Int) &Int {
        x.a = v
        y.a
    }
    mut long = 1
    mut keep = &long
    {
        mut short = 2
        mut p = Pair(&long, &long)
        keep = set_then_read(&mut p, &p, &short)
    }
}
```

```error
test.met:15:42: reference escaping its allocation scope (via mutation of outer variable)
            mut p = Pair(&long, &long)
            keep = set_then_read(&mut p, &p, &short)
                                             ^^^^^^
        }
```

**the field beside the written one is untouched even then**

```metall
{
    struct Pair {
        a &Int
        b &Int
    }
    fun set_then_read(x &mut Pair, y &Pair, v &Int) &Int {
        x.a = v
        y.b
    }
    mut long = 1
    mut keep = &long
    {
        mut short = 2
        mut p = Pair(&long, &long)
        keep = set_then_read(&mut p, &p, &short)
    }
}
```

```error
```

**a closure writing one field of a captured struct leaves the others as they were**

```metall
{
    struct Pair {
        a &Int
        b &Int
    }
    mut long = 1
    mut keep = &long
    {
        mut short = 2
        mut p = Pair(&long, &long)
        let r = &short
        let f = fun[&mut p, r]() void { p.b = r }
        f()
        keep = p.a
    }
}
```

```error
```

**the field a closure wrote holds what the closure captured**

```metall
{
    struct Pair {
        a &Int
        b &Int
    }
    mut long = 1
    mut keep = &long
    {
        mut short = 2
        mut p = Pair(&long, &long)
        let r = &short
        let f = fun[&mut p, r]() void { p.b = r }
        f()
        keep = p.b
    }
}
```

```error
test.met:11:17: reference escaping its allocation scope (via mutation of outer variable)
            mut p = Pair(&long, &long)
            let r = &short
                    ^^^^^^
            let f = fun[&mut p, r]() void { p.b = r }
    trace:
      test.met:11:17: borrowed here
                let r = &short
                        ^^^^^^
      test.met:11:9: stored into `r` here
                let r = &short
                ^^^^^^^^^^^^^^
      test.met:12:17: captured by a closure here
                let f = fun[&mut p, r]() void { p.b = r }
                        ^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^
      test.met:12:17: written through a capture here
                let f = fun[&mut p, r]() void { p.b = r }
                        ^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^
      test.met:14:9: escapes here
                keep = p.b
                ^^^^^^^^^^
```

**a call through a fun value does not say which field it handed back**

The call knows only the type of `f`, so its result may be anything the closure
captured, the short-lived field included.

```metall
{
    struct Pair {
        a &Int
        b &Int
    }
    mut long = 1
    mut keep = &long
    {
        mut short = 2
        let p = Pair(&long, &short)
        let f = fun[p]() &Int { p.a }
        keep = f()
    }
}
```

```error
test.met:10:29: reference escaping its allocation scope (via mutation of outer variable)
            mut short = 2
            let p = Pair(&long, &short)
                                ^^^^^^
            let f = fun[p]() &Int { p.a }
    trace:
      test.met:10:29: borrowed here
                let p = Pair(&long, &short)
                                    ^^^^^^
      test.met:10:9: stored into `p` here
                let p = Pair(&long, &short)
                ^^^^^^^^^^^^^^^^^^^^^^^^^^^
      test.met:11:17: captured by a closure here
                let f = fun[p]() &Int { p.a }
                        ^^^^^^^^^^^^^^^^^^^^^
      test.met:11:9: stored into `f` here
                let f = fun[p]() &Int { p.a }
                ^^^^^^^^^^^^^^^^^^^^^^^^^^^^^
      test.met:12:16: returned by a called fun value here
                keep = f()
                       ^^^
      test.met:12:9: escapes here
                keep = f()
                ^^^^^^^^^^
```

**a struct inside a union is one piece**

```metall
{
    struct Pair {
        a &Int
        b &Int
    }
    union U = Pair | Int
    mut long = 1
    mut keep = &long
    {
        mut short = 2
        let u = U(Pair(&long, &short))
        match u {
            case Pair q: keep = q.a
            case Int: {}
        }
    }
}
```

```error
test.met:11:31: reference escaping its allocation scope (via mutation of outer variable)
            mut short = 2
            let u = U(Pair(&long, &short))
                                  ^^^^^^
            match u {
    trace:
      test.met:11:31: borrowed here
                let u = U(Pair(&long, &short))
                                      ^^^^^^
      test.met:11:19: wrapped into a union here
                let u = U(Pair(&long, &short))
                          ^^^^^^^^^^^^^^^^^^^
      test.met:11:9: stored into `u` here
                let u = U(Pair(&long, &short))
                ^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^
      test.met:13:26: bound to `q` here
                    case Pair q: keep = q.a
                                 ^^^^^^^^^^
      test.met:13:26: escapes here
                    case Pair q: keep = q.a
                                 ^^^^^^^^^^
```

**a struct inside an array is one piece**

```metall
{
    struct Pair {
        a &Int
        b &Int
    }
    mut long = 1
    mut keep = &long
    {
        mut short = 2
        let arr = [Pair(&long, &short)]
        keep = arr[0].a
    }
}
```

```error
test.met:10:32: reference escaping its allocation scope (via mutation of outer variable)
            mut short = 2
            let arr = [Pair(&long, &short)]
                                   ^^^^^^
            keep = arr[0].a
    trace:
      test.met:10:32: borrowed here
                let arr = [Pair(&long, &short)]
                                       ^^^^^^
      test.met:10:9: stored into `arr` here
                let arr = [Pair(&long, &short)]
                ^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^
      test.met:11:9: escapes here
                keep = arr[0].a
                ^^^^^^^^^^^^^^^
```

**a struct in an arena is told apart by field too**

```metall
{
    struct Pair {
        a &Int
        b &Int
    }
    mut long = 1
    mut keep = &long
    {
        mut short = 2
        let @a = Arena()
        let h = @a.new.<Pair>(Pair(&long, &short))
        keep = h.a
    }
}
```

```error
```

**the short-lived field of a struct in an arena cannot be read out**

```metall
{
    struct Pair {
        a &Int
        b &Int
    }
    mut long = 1
    mut keep = &long
    {
        mut short = 2
        let @a = Arena()
        let h = @a.new.<Pair>(Pair(&long, &short))
        keep = h.b
    }
}
```

```error
test.met:11:43: reference escaping its allocation scope (via mutation of outer variable)
            let @a = Arena()
            let h = @a.new.<Pair>(Pair(&long, &short))
                                              ^^^^^^
            keep = h.b
    trace:
      test.met:11:43: borrowed here
                let h = @a.new.<Pair>(Pair(&long, &short))
                                                  ^^^^^^
      test.met:11:17: stored into an arena allocation here
                let h = @a.new.<Pair>(Pair(&long, &short))
                        ^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^
      test.met:10:9: stored into `@a` here
                let @a = Arena()
                ^^^^^^^^^^^^^^^^
      test.met:11:9: stored into `h` here
                let h = @a.new.<Pair>(Pair(&long, &short))
                ^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^
      test.met:12:9: escapes here
                keep = h.b
                ^^^^^^^^^^
```

**rewriting another union field of a struct keeps a by-reference arm valid**

```metall
{
    union U = Int | Bool
    struct Two {
        u U
        v U
    }
    mut t = Two(U(1), U(2))
    match &mut t.u {
        case Int &mut i: {
            t.v = U(true)
            i.* = 3
        }
        case Bool: {}
    }
}
```

```error
```

**rewriting the matched union field of a struct does not**

```metall
{
    union U = Int | Bool
    struct Two {
        u U
        v U
    }
    mut t = Two(U(1), U(2))
    match &mut t.u {
        case Int &mut i: {
            t.u = U(true)
            i.* = 3
        }
        case Bool: {}
    }
}
```

```error
test.met:10:13: cannot reassign a union whose variant is borrowed by `i` in a by-reference match arm
            case Int &mut i: {
                t.u = U(true)
                ^^^^^^^^^^^^^
                i.* = 3
```

**a function rewriting another union field of a struct keeps the arm valid**

```metall
{
    union U = Int | Bool
    struct Two {
        u U
        v U
    }
    fun set_v(t &mut Two) void { t.v = U(true) }
    mut t = Two(U(1), U(2))
    match &mut t.u {
        case Int &mut i: {
            set_v(&mut t)
            i.* = 3
        }
        case Bool: {}
    }
}
```

```error
```

**a function rewriting the matched union field of a struct does not**

```metall
{
    union U = Int | Bool
    struct Two {
        u U
        v U
    }
    fun set_u(t &mut Two) void { t.u = U(true) }
    mut t = Two(U(1), U(2))
    match &mut t.u {
        case Int &mut i: {
            set_u(&mut t)
            i.* = 3
        }
        case Bool: {}
    }
}
```

```error
test.met:11:13: cannot reassign a union whose variant is borrowed by `i` in a by-reference match arm
            case Int &mut i: {
                set_u(&mut t)
                ^^^^^^^^^^^^^
                i.* = 3
```

**a raw pointer made from one field can be moved to the field beside it**

A raw pointer does not say which field it points at, so the struct it was made
into is one piece.

```metall module
use std.ffi

struct Pair {
    a &Int
    b &Int
}

fun leak(long &Int) &Int {
    let short = 2
    let p = Pair(long, &short)
    let raw = ffi.ref_ptr.<&Int>(&p.a)
    let beside = raw.offset(1)
    unsafe beside.read()
}

fun main() void {
    let long = 1
    _ = leak(&long)
}
```

```error
test.met:10:24: reference escaping its allocation scope (via block result)
        let short = 2
        let p = Pair(long, &short)
                           ^^^^^^
        let raw = ffi.ref_ptr.<&Int>(&p.a)
    trace:
      test.met:10:24: borrowed here
            let p = Pair(long, &short)
                               ^^^^^^
      test.met:10:5: stored into `p` here
            let p = Pair(long, &short)
            ^^^^^^^^^^^^^^^^^^^^^^^^^^
      test.met:11:5: stored into `raw` here
            let raw = ffi.ref_ptr.<&Int>(&p.a)
            ^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^
      test.met:12:5: stored into `beside` here
            let beside = raw.offset(1)
            ^^^^^^^^^^^^^^^^^^^^^^^^^^
      test.met:13:12: escapes here
            unsafe beside.read()
                   ^^^^^^^^^^^^^
```

**a raw pointer cast to another struct reads the fields by position**

```metall module
use std.ffi

struct Pair {
    a &Int
    b &Int
}

struct Riap {
    b &Int
    a &Int
}

fun leak(long &Int) &Int {
    let short = 2
    let p = Pair(long, &short)
    let raw = ffi.ref_ptr.<Pair>(&p)
    let other = unsafe raw.cast_ptr.<Riap>()
    let q = unsafe other.cast()
    q.b
}

fun main() void {
    let long = 1
    _ = leak(&long)
}
```

```error
test.met:15:24: reference escaping its allocation scope (via block result)
        let short = 2
        let p = Pair(long, &short)
                           ^^^^^^
        let raw = ffi.ref_ptr.<Pair>(&p)
    trace:
      test.met:15:24: borrowed here
            let p = Pair(long, &short)
                               ^^^^^^
      test.met:15:5: stored into `p` here
            let p = Pair(long, &short)
            ^^^^^^^^^^^^^^^^^^^^^^^^^^
      test.met:16:5: stored into `raw` here
            let raw = ffi.ref_ptr.<Pair>(&p)
            ^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^
      test.met:17:5: stored into `other` here
            let other = unsafe raw.cast_ptr.<Riap>()
            ^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^
      test.met:18:5: stored into `q` here
            let q = unsafe other.cast()
            ^^^^^^^^^^^^^^^^^^^^^^^^^^^
      test.met:19:5: escapes here
            q.b
            ^^^
```

**a function that moves a raw pointer over its parameter reaches every field**

```metall module
use std.ffi

struct Pair {
    a &Int
    b &Int
}

fun walk(p &Pair) &Int {
    let raw = ffi.ref_ptr.<Pair>(p)
    let first = unsafe raw.cast_ptr.<&Int>()
    let second = first.offset(1)
    unsafe second.read()
}

fun leak(long &Int) &Int {
    let short = 2
    let p = Pair(long, &short)
    walk(&p)
}

fun main() void {
    let long = 1
    _ = leak(&long)
}
```

```error
test.met:17:24: reference escaping its allocation scope (via block result)
        let short = 2
        let p = Pair(long, &short)
                           ^^^^^^
        walk(&p)
    trace:
      test.met:17:24: borrowed here
            let p = Pair(long, &short)
                               ^^^^^^
      test.met:17:5: stored into `p` here
            let p = Pair(long, &short)
            ^^^^^^^^^^^^^^^^^^^^^^^^^^
      test.met:18:10: passed to `main.walk` here
            walk(&p)
                 ^^
      test.met:18:5: returned from `main.walk` here
            walk(&p)
            ^^^^^^^^
      test.met:18:5: escapes here
            walk(&p)
            ^^^^^^^^
```

**a struct a raw pointer was made into is one piece for every later read**

Nothing reads through the raw pointer here. Making it is enough, because the
analysis does not follow the order of statements.

```metall module
use std.ffi

struct Pair {
    a &Int
    b &Int
}

fun leak(long &Int) &Int {
    let short = 2
    let p = Pair(long, &short)
    let raw = ffi.ref_ptr.<Pair>(&p)
    p.a
}

fun main() void {
    let long = 1
    _ = leak(&long)
}
```

```error
test.met:10:24: reference escaping its allocation scope (via block result)
        let short = 2
        let p = Pair(long, &short)
                           ^^^^^^
        let raw = ffi.ref_ptr.<Pair>(&p)
    trace:
      test.met:10:24: borrowed here
            let p = Pair(long, &short)
                               ^^^^^^
      test.met:10:5: stored into `p` here
            let p = Pair(long, &short)
            ^^^^^^^^^^^^^^^^^^^^^^^^^^
      test.met:12:5: escapes here
            p.a
            ^^^
```

**a function handed a reference to one field can move a raw pointer to the field beside it**

The call hands over `p.a` only, but `beside` makes a raw pointer of it, and
that can be moved anywhere in `p`. So `p` is one piece from the call on.

```metall module
use std.ffi

struct Pair {
    a &Int
    b &Int
}

fun beside(q &&Int) &Int {
    let raw = ffi.ref_ptr.<&Int>(q)
    let next = raw.offset(1)
    unsafe next.read()
}

fun leak(long &Int) &Int {
    let short = 2
    let p = Pair(long, &short)
    beside(&p.a)
}

fun main() void {
    let long = 1
    _ = leak(&long)
}
```

```error
test.met:16:24: reference escaping its allocation scope (via block result)
        let short = 2
        let p = Pair(long, &short)
                           ^^^^^^
        beside(&p.a)
    trace:
      test.met:16:24: borrowed here
            let p = Pair(long, &short)
                               ^^^^^^
      test.met:16:5: stored into `p` here
            let p = Pair(long, &short)
            ^^^^^^^^^^^^^^^^^^^^^^^^^^
      test.met:17:12: passed to `main.beside` here
            beside(&p.a)
                   ^^^^
      test.met:17:5: returned from `main.beside` here
            beside(&p.a)
            ^^^^^^^^^^^^
      test.met:17:5: escapes here
            beside(&p.a)
            ^^^^^^^^^^^^
```

**the same holds when the raw pointer is made two calls down**

```metall module
use std.ffi

struct Pair {
    a &Int
    b &Int
}

fun beside(q &&Int) &Int {
    let raw = ffi.ref_ptr.<&Int>(q)
    let next = raw.offset(1)
    unsafe next.read()
}

fun pass_on(q &&Int) &Int { beside(q) }

fun leak(long &Int) &Int {
    let short = 2
    let p = Pair(long, &short)
    pass_on(&p.a)
}

fun main() void {
    let long = 1
    _ = leak(&long)
}
```

```error
test.met:18:24: reference escaping its allocation scope (via block result)
        let short = 2
        let p = Pair(long, &short)
                           ^^^^^^
        pass_on(&p.a)
    trace:
      test.met:18:24: borrowed here
            let p = Pair(long, &short)
                               ^^^^^^
      test.met:18:5: stored into `p` here
            let p = Pair(long, &short)
            ^^^^^^^^^^^^^^^^^^^^^^^^^^
      test.met:19:13: passed to `main.pass_on` here
            pass_on(&p.a)
                    ^^^^
      test.met:19:5: returned from `main.pass_on` here
            pass_on(&p.a)
            ^^^^^^^^^^^^^
      test.met:19:5: escapes here
            pass_on(&p.a)
            ^^^^^^^^^^^^^
```

**a function handing back a reference cast to another struct makes the caller's struct one piece**

`q.p.a` reads where `o.x.b` lives, which only the layout of the two structs
says.

```metall module
use std.ffi

struct Pair {
    a &Int
    b &Int
}

struct Outer {
    x Pair
    y Pair
}

struct Other {
    n &Int
    p Pair
    m &Int
}

fun pun(o &Outer) &Other {
    let raw = ffi.ref_ptr.<Outer>(o)
    let other = unsafe raw.cast_ptr.<Other>()
    unsafe other.cast()
}

fun leak(long &Int) &Int {
    let short = 2
    let o = Outer(Pair(long, &short), Pair(long, long))
    let q = pun(&o)
    q.p.a
}

fun main() void {
    let long = 1
    _ = leak(&long)
}
```

```error
test.met:27:30: reference escaping its allocation scope (via block result)
        let short = 2
        let o = Outer(Pair(long, &short), Pair(long, long))
                                 ^^^^^^
        let q = pun(&o)
    trace:
      test.met:27:30: borrowed here
            let o = Outer(Pair(long, &short), Pair(long, long))
                                     ^^^^^^
      test.met:27:5: stored into `o` here
            let o = Outer(Pair(long, &short), Pair(long, long))
            ^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^
      test.met:28:17: passed to `main.pun` here
            let q = pun(&o)
                        ^^
      test.met:28:13: returned from `main.pun` here
            let q = pun(&o)
                    ^^^^^^^
      test.met:28:5: stored into `q` here
            let q = pun(&o)
            ^^^^^^^^^^^^^^^
      test.met:29:5: escapes here
            q.p.a
            ^^^^^
```

**a closure making a raw pointer into a captured struct makes it one piece where the closure is written**

```metall module
use std.ffi

struct Pair {
    a &Int
    b &Int
}

struct Outer {
    x Pair
    y Pair
}

struct Other {
    n &Int
    p Pair
    m &Int
}

fun leak(long &Int) &Int {
    let short = 2
    let o = Outer(Pair(long, &short), Pair(long, long))
    let pun = fun[&o]() &Other {
        let raw = ffi.ref_ptr.<Outer>(o)
        let other = unsafe raw.cast_ptr.<Other>()
        unsafe other.cast()
    }
    let q = pun()
    q.p.a
}

fun main() void {
    let long = 1
    _ = leak(&long)
}
```

```error
test.met:21:30: reference escaping its allocation scope (via block result)
        let short = 2
        let o = Outer(Pair(long, &short), Pair(long, long))
                                 ^^^^^^
        let pun = fun[&o]() &Other {
    trace:
      test.met:21:30: borrowed here
            let o = Outer(Pair(long, &short), Pair(long, long))
                                     ^^^^^^
      test.met:21:5: stored into `o` here
            let o = Outer(Pair(long, &short), Pair(long, long))
            ^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^
      test.met:22:15: captured by a closure here
            let pun = fun[&o]() &Other {
                      ^
                let raw = ffi.ref_ptr.<Outer>(o)
                let other = unsafe raw.cast_ptr.<Other>()
                unsafe other.cast()
            }
            ^
      test.met:22:5: stored into `pun` here
            let pun = fun[&o]() &Other {
            ^
                let raw = ffi.ref_ptr.<Outer>(o)
                let other = unsafe raw.cast_ptr.<Other>()
                unsafe other.cast()
            }
            ^
      test.met:27:13: returned by a called fun value here
            let q = pun()
                    ^^^^^
      test.met:27:5: stored into `q` here
            let q = pun()
            ^^^^^^^^^^^^^
      test.met:28:5: escapes here
            q.p.a
            ^^^^^
```

**a called fun value is assumed to make a raw pointer of every reference it is handed**

Nothing says what `f` does with the reference to `p.a`. It may be a function
that moves a raw pointer to `p.b`.

```metall
{
    struct Pair {
        a &Int
        b &Int
    }
    fun leak(long &Int, f fun(&&Int) &Int) &Int {
        let short = 2
        let p = Pair(long, &short)
        f(&p.a)
    }
}
```

```error
test.met:8:28: reference escaping its allocation scope (via block result)
            let short = 2
            let p = Pair(long, &short)
                               ^^^^^^
            f(&p.a)
    trace:
      test.met:8:28: borrowed here
                let p = Pair(long, &short)
                                   ^^^^^^
      test.met:8:9: stored into `p` here
                let p = Pair(long, &short)
                ^^^^^^^^^^^^^^^^^^^^^^^^^^
      test.met:9:9: returned by a called fun value here
                f(&p.a)
                ^^^^^^^
      test.met:9:9: escapes here
                f(&p.a)
                ^^^^^^^
```

**a foreign function is assumed to do the same**

`fill` is handed `p.a` to write into and may have written `p.b` just as well.

```metall module
extern fun fill(dst &mut &Int, src &Int) void

struct Pair {
    a &Int
    b &Int
}

fun leak(long &Int) &Int {
    let short = 2
    mut p = Pair(long, long)
    unsafe fill(&mut p.a, &short)
    p.b
}

fun main() void {
    let long = 1
    _ = leak(&long)
}
```

```error
test.met:11:27: reference escaping its allocation scope (via block result)
        mut p = Pair(long, long)
        unsafe fill(&mut p.a, &short)
                              ^^^^^^
        p.b
    trace:
      test.met:11:27: borrowed here
            unsafe fill(&mut p.a, &short)
                                  ^^^^^^
      test.met:11:27: passed to a called fun value here
            unsafe fill(&mut p.a, &short)
                                  ^^^^^^
      test.met:11:12: written through a called fun value here
            unsafe fill(&mut p.a, &short)
                   ^^^^^^^^^^^^^^^^^^^^^^
      test.met:12:5: escapes here
            p.b
            ^^^
```

**a raw pointer into what a field points at leaves the struct told apart**

`peek` makes its raw pointer of the `Int` that `p.a` points at, not of `p`.

```metall module
use std.ffi

struct Pair {
    a &Int
    b &Int
}

fun peek(p &Pair) Int {
    let raw = ffi.ref_ptr.<Int>(p.a)
    unsafe raw.read()
}

fun keep_long(long &Int) &Int {
    let short = 2
    let p = Pair(long, &short)
    if peek(&p) > 0 {
        return p.a
    }
    long
}

fun main() void {
    let long = 1
    _ = keep_long(&long)
}
```

```error
```

## A function handed a struct that lives in an arena

A function can move a pointer from one field of a struct to another. When the
struct lives in an arena, that writes the arena and nothing else.

**a list of `Str` on a local arena takes a `Str` parameter**

`push` may grow the list and copy `name` into new memory on `@local`. The bytes
of `name` are never written.

```metall module
struct Names {
    len Int
    data []mut Str
    @a Arena
}

fun Names.push(l &mut Names, name Str) void {
    if l.len == l.data.len {
        l.data = unsafe l.@a.grow_uninit.<Str>(l.data, l.len * 2)
    }
    l.data[l.len] = name
    l.len += 1
}

fun collect(name Str) void {
    let @local = Arena()
    let data = @local.slice.<Str>(4, "")
    let names = @local.new(Names(0, data, @local))
    names.push(name)
}

fun main() void {
    collect("ab")
}
```

```error
```

**a list of `&Str` on a local arena takes a `&Str` parameter**

The `Str` that `name` points at could hold a pointer, and `push` still never
writes it.

```metall module
struct Names {
    len Int
    data []mut &Str
    @a Arena
}

fun Names.push(l &mut Names, name &Str) void {
    if l.len == l.data.len {
        l.data = unsafe l.@a.grow_uninit.<&Str>(l.data, l.len * 2)
    }
    l.data[l.len] = name
    l.len += 1
}

fun collect(name &Str) void {
    let @local = Arena()
    let data = @local.slice.<&Str>(4, name)
    let names = @local.new(Names(0, data, @local))
    names.push(name)
}

fun main() void {
    let name = "ab"
    collect(&name)
}
```

```error
```

**a list of `Str` on the caller's arena takes a `Str` parameter**

`collect` writes only into `@a`. The bytes of `name` stay as they were in `run`.

```metall module
struct Names {
    len Int
    data []mut Str
    @a Arena
}

fun Names.push(l &mut Names, name Str) void {
    if l.len == l.data.len {
        l.data = unsafe l.@a.grow_uninit.<Str>(l.data, l.len * 2)
    }
    l.data[l.len] = name
    l.len += 1
}

fun collect(name Str, @a Arena) void {
    let data = @a.slice.<Str>(4, "")
    let names = @a.new(Names(0, data, @a))
    names.push(name)
}

fun run(name Str) void {
    let @local = Arena()
    collect(name, @local)
}

fun main() void {
    run("ab")
}
```

```error
```

**a function copying between two fields of a struct in an arena writes only that struct**

`keep_first` copies `s.items[0]` into `s.spare`. Both slices live in `@local`,
and the `Int` that `first` points at is never written.

```metall module
struct Shelf {
    items []mut &Int
    spare []mut &Int
}

fun keep_first(s &mut Shelf) void {
    s.spare[0] = s.items[0]
}

fun shelve(first &Int) void {
    let @local = Arena()
    let items = @local.slice.<&Int>(2, first)
    let spare = @local.slice.<&Int>(2, first)
    let shelf = @local.new(Shelf(items, spare))
    keep_first(shelf)
}

fun main() void {
    let n = 1
    shelve(&n)
}
```

```error
```

**an arena holding a reference to an outer `Int` can be handed to a function that fills a list in it**

`held` puts a pointer to `outer` into `@local`. `collect` writes only into
`@local`, so `outer` is never written.

```metall module
struct Names {
    len Int
    data []mut Str
    @a Arena
}

fun Names.push(l &mut Names, name Str) void {
    if l.len == l.data.len {
        l.data = unsafe l.@a.grow_uninit.<Str>(l.data, l.len * 2)
    }
    l.data[l.len] = name
    l.len += 1
}

fun collect(@a Arena) void {
    let data = @a.slice.<Str>(4, "")
    let names = @a.new(Names(0, data, @a))
    names.push("ab")
}

fun run(outer &Int) void {
    let @local = Arena()
    let held = @local.new(outer)
    collect(@local)
}

fun main() void {
    let n = 1
    run(&n)
}
```

```error
```

**the same holds for a list of values made in that arena**

`count` is made in `@a` and pushed into a list in `@a`. Every pointer `collect`
makes points into `@a`.

```metall module
struct Counts {
    len Int
    data []mut &Int
    @a Arena
}

fun Counts.push(l &mut Counts, count &Int) void {
    if l.len == l.data.len {
        l.data = unsafe l.@a.grow_uninit.<&Int>(l.data, l.len * 2)
    }
    l.data[l.len] = count
    l.len += 1
}

fun collect(@a Arena) void {
    let count = @a.new(1)
    let data = @a.slice.<&Int>(4, count)
    let counts = @a.new(Counts(0, data, @a))
    counts.push(count)
}

fun run(outer &Int) void {
    let @local = Arena()
    let held = @local.new(outer)
    collect(@local)
}

fun main() void {
    let n = 1
    run(&n)
}
```

```error
```

**a list a function made in the caller's arena takes a `Str` parameter**

`Names.new` allocates the list in `@local` and hands it back. `push` writes
only into `@local`.

```metall module
struct Names {
    len Int
    data []mut Str
    @a Arena
}

fun Names.new(@a Arena) &mut Names {
    let data = @a.slice.<Str>(4, "")
    @a.new(Names(0, data, @a))
}

fun Names.push(l &mut Names, name Str) void {
    if l.len == l.data.len {
        l.data = unsafe l.@a.grow_uninit.<Str>(l.data, l.len * 2)
    }
    l.data[l.len] = name
    l.len += 1
}

fun collect(name Str) void {
    let @local = Arena()
    let names = Names.new(@local)
    names.push(name)
}

fun main() void {
    collect("ab")
}
```

```error
```

**the same holds when a function hands on the list its callee made**

```metall module
struct Names {
    len Int
    data []mut Str
    @a Arena
}

fun Names.new(@a Arena) &mut Names {
    let data = @a.slice.<Str>(4, "")
    @a.new(Names(0, data, @a))
}

fun Names.push(l &mut Names, name Str) void {
    if l.len == l.data.len {
        l.data = unsafe l.@a.grow_uninit.<Str>(l.data, l.len * 2)
    }
    l.data[l.len] = name
    l.len += 1
}

fun make_names(@a Arena) &mut Names {
    Names.new(@a)
}

fun collect(name Str) void {
    let @local = Arena()
    let names = make_names(@local)
    names.push(name)
}

fun main() void {
    collect("ab")
}
```

```error
```

**two structs of one type in one arena are apart**

`theirs.spare` is `outer`, and `keep_first(mine)` writes only `mine.spare`, which
is in `@local`.

```metall module
struct Shelf {
    items []mut &Int
    spare []mut &Int
}

fun keep_first(s &mut Shelf) void {
    s.spare[0] = s.items[0]
}

fun shelve(outer []mut &Int) void {
    let @local = Arena()
    let one = @local.new(1)
    let items = @local.slice.<&Int>(2, one)
    let spare = @local.slice.<&Int>(2, one)
    let mine = @local.new(Shelf(items, spare))
    let theirs = @local.new(Shelf(items, outer))
    keep_first(mine)
}

fun main() void {
    let n = 1
    mut outer = [&n, &n]
    shelve(outer[..])
}
```

```error
```

**two structs one function made in one arena are apart**

Each call of `make_shelf` allocates a `Shelf` of its own.

```metall module
struct Shelf {
    items []mut &Int
    spare []mut &Int
}

fun make_shelf(items []mut &Int, spare []mut &Int, @a Arena) &mut Shelf {
    @a.new(Shelf(items, spare))
}

fun keep_first(s &mut Shelf) void {
    s.spare[0] = s.items[0]
}

fun shelve(outer []mut &Int) void {
    let @local = Arena()
    let one = @local.new(1)
    let items = @local.slice.<&Int>(2, one)
    let spare = @local.slice.<&Int>(2, one)
    let mine = make_shelf(items, spare, @local)
    let theirs = make_shelf(items, outer, @local)
    keep_first(mine)
}

fun main() void {
    let n = 1
    mut outer = [&n, &n]
    shelve(outer[..])
}
```

```error
```

**what a function allocates in the caller's arena holds what the function put there**

`make` puts `r` into a `Box` in `@a`, and `pass` hands it on. `b.r` is `&short`.

```metall module
struct Box {
    r &Int
}

fun make(@a Arena, r &Int) &mut Box {
    @a.new(Box(r))
}

fun pass(@a Arena, r &Int) &mut Box {
    make(@a, r)
}

fun main() void {
    let long = 1
    mut keep = &long
    {
        let short = 2
        let @a = Arena()
        let b = pass(@a, &short)
        keep = b.r
    }
}
```

```error
test.met:19:26: reference escaping its allocation scope (via mutation of outer variable)
            let @a = Arena()
            let b = pass(@a, &short)
                             ^^^^^^
            keep = b.r
    trace:
      test.met:19:26: borrowed here
                let b = pass(@a, &short)
                                 ^^^^^^
      test.met:19:26: passed to `main.pass` here
                let b = pass(@a, &short)
                                 ^^^^^^
      test.met:19:17: stored through a parameter of `main.pass` here
                let b = pass(@a, &short)
                        ^^^^^^^^^^^^^^^^
      test.met:18:9: stored into `@a` here
                let @a = Arena()
                ^^^^^^^^^^^^^^^^
      test.met:19:22: passed to `main.pass` here
                let b = pass(@a, &short)
                             ^^
      test.met:19:17: returned from `main.pass` here
                let b = pass(@a, &short)
                        ^^^^^^^^^^^^^^^^
      test.met:19:9: stored into `b` here
                let b = pass(@a, &short)
                ^^^^^^^^^^^^^^^^^^^^^^^^
      test.met:20:9: escapes here
                keep = b.r
                ^^^^^^^^^^
```

**growing a slice in place makes the new slice and the old one the same memory**

`grow` extends `s` where it lies when it is the last thing `@a` handed out, so
writing `t[0]` writes `s[0]`.

```metall module
fun swap_in(s []mut &Int, @a Arena, r &Int) &Int {
    let t = @a.grow(s, s.len + 1, r)
    t[0] = r
    s[0]
}

fun main() void {
    let long = 1
    mut keep = &long
    {
        let short = 2
        let @a = Arena()
        let s = @a.slice.<&Int>(1, &long)
        keep = swap_in(s, @a, &short)
    }
}
```

```error
test.met:14:31: reference escaping its allocation scope (via mutation of outer variable)
            let s = @a.slice.<&Int>(1, &long)
            keep = swap_in(s, @a, &short)
                                  ^^^^^^
        }
    trace:
      test.met:14:31: borrowed here
                keep = swap_in(s, @a, &short)
                                      ^^^^^^
      test.met:14:31: passed to `main.swap_in` here
                keep = swap_in(s, @a, &short)
                                      ^^^^^^
      test.met:14:16: stored through a parameter of `main.swap_in` here
                keep = swap_in(s, @a, &short)
                       ^^^^^^^^^^^^^^^^^^^^^^
      test.met:12:9: stored into `@a` here
                let @a = Arena()
                ^^^^^^^^^^^^^^^^
      test.met:13:9: stored into `s` here
                let s = @a.slice.<&Int>(1, &long)
                ^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^
      test.met:14:24: passed to `main.swap_in` here
                keep = swap_in(s, @a, &short)
                               ^
      test.met:14:16: returned from `main.swap_in` here
                keep = swap_in(s, @a, &short)
                       ^^^^^^^^^^^^^^^^^^^^^^
      test.met:14:9: escapes here
                keep = swap_in(s, @a, &short)
                ^^^^^^^^^^^^^^^^^^^^^^^^^^^^^
```

**a function moving a pointer from one field's target to another's is seen by the caller**

`f` makes what `p.a` points at hold what `p.b` points at. After the call `long`
holds `&x`.

```metall module
struct P {
    a &mut &Int
    b &&Int
}

fun f(p &mut P) void {
    p.a.* = p.b.*
}

fun main() void {
    let zero = 0
    mut long = &zero
    {
        let x = 5
        let rx = &x
        mut pr = P(&mut long, &rx)
        f(&mut pr)
    }
}
```

```error
test.met:15:18: reference escaping its allocation scope (via mutation of outer variable)
            let x = 5
            let rx = &x
                     ^^
            mut pr = P(&mut long, &rx)
    trace:
      test.met:15:18: borrowed here
                let rx = &x
                         ^^
      test.met:15:9: stored into `rx` here
                let rx = &x
                ^^^^^^^^^^^
      test.met:16:9: stored into `pr` here
                mut pr = P(&mut long, &rx)
                ^^^^^^^^^^^^^^^^^^^^^^^^^^
      test.met:17:11: passed to `main.f` here
                f(&mut pr)
                  ^^^^^^^
      test.met:17:9: escapes here
                f(&mut pr)
                ^^^^^^^^^^
```

**a fun value can hand back what its body allocated in a captured arena**

`mk` makes a `Box` in `@a` holding `&short`, and `b` is that `Box`.

```metall
{
    struct Box {
        r &Int
    }
    let long = 1
    mut keep = &long
    {
        let short = 2
        let @a = Arena()
        let mk = fun[@a, &short]() &mut Box { @a.new(Box(short)) }
        let b = mk()
        keep = b.r
    }
}
```

```error
test.met:10:26: reference escaping its allocation scope (via mutation of outer variable)
            let @a = Arena()
            let mk = fun[@a, &short]() &mut Box { @a.new(Box(short)) }
                             ^^^^^^
            let b = mk()
    trace:
      test.met:10:26: borrowed here
                let mk = fun[@a, &short]() &mut Box { @a.new(Box(short)) }
                                 ^^^^^^
      test.met:10:18: captured by a closure here
                let mk = fun[@a, &short]() &mut Box { @a.new(Box(short)) }
                         ^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^
      test.met:10:18: written through a capture here
                let mk = fun[@a, &short]() &mut Box { @a.new(Box(short)) }
                         ^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^
      test.met:10:9: stored into `mk` here
                let mk = fun[@a, &short]() &mut Box { @a.new(Box(short)) }
                ^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^
      test.met:11:17: returned by a called fun value here
                let b = mk()
                        ^^^^
      test.met:11:9: stored into `b` here
                let b = mk()
                ^^^^^^^^^^^^
      test.met:12:9: escapes here
                keep = b.r
                ^^^^^^^^^^
```

**what a function allocated is the same memory through the result and through an argument**

`make` hands its `Box` back and also puts it into `h.b`. Writing `b.r` writes
`h.b.r`, so `keep` holds `&short`.

```metall module
struct Box {
    r &Int
}

struct Holder {
    b &mut Box
}

fun make(h &mut Holder, @a Arena) &mut Box {
    let b = @a.new(Box(h.b.r))
    h.b = b
    b
}

fun main() void {
    let long = 1
    mut keep = &long
    {
        let short = 2
        let @a = Arena()
        mut first = Box(&long)
        mut h = Holder(&mut first)
        let b = make(&mut h, @a)
        b.r = &short
        keep = h.b.r
    }
}
```

```error
test.met:24:15: reference escaping its allocation scope (via mutation of outer variable)
            let b = make(&mut h, @a)
            b.r = &short
                  ^^^^^^
            keep = h.b.r
    trace:
      test.met:24:15: borrowed here
                b.r = &short
                      ^^^^^^
      test.met:24:9: stored into `b` here
                b.r = &short
                ^^^^^^^^^^^^
      test.met:20:9: stored into `@a` here
                let @a = Arena()
                ^^^^^^^^^^^^^^^^
      test.met:23:30: passed to `main.make` here
                let b = make(&mut h, @a)
                                     ^^
      test.met:23:17: stored through a parameter of `main.make` here
                let b = make(&mut h, @a)
                        ^^^^^^^^^^^^^^^^
      test.met:25:9: escapes here
                keep = h.b.r
                ^^^^^^^^^^^^
```

**a function calling itself hands back what the innermost call allocated**

```metall module
struct Box {
    r &Int
}

fun deep(n Int, r &Int, @a Arena) &mut Box {
    if n == 0 {
        return @a.new(Box(r))
    }
    deep(n - 1, r, @a)
}

fun main() void {
    let long = 1
    mut keep = &long
    {
        let short = 2
        let @a = Arena()
        let b = deep(3, &short, @a)
        keep = b.r
    }
}
```

```error
test.met:18:25: reference escaping its allocation scope (via mutation of outer variable)
            let @a = Arena()
            let b = deep(3, &short, @a)
                            ^^^^^^
            keep = b.r
    trace:
      test.met:18:25: borrowed here
                let b = deep(3, &short, @a)
                                ^^^^^^
      test.met:18:25: passed to `main.deep` here
                let b = deep(3, &short, @a)
                                ^^^^^^
      test.met:18:17: stored through a parameter of `main.deep` here
                let b = deep(3, &short, @a)
                        ^^^^^^^^^^^^^^^^^^^
      test.met:17:9: stored into `@a` here
                let @a = Arena()
                ^^^^^^^^^^^^^^^^
      test.met:18:33: passed to `main.deep` here
                let b = deep(3, &short, @a)
                                        ^^
      test.met:18:17: returned from `main.deep` here
                let b = deep(3, &short, @a)
                        ^^^^^^^^^^^^^^^^^^^
      test.met:18:9: stored into `b` here
                let b = deep(3, &short, @a)
                ^^^^^^^^^^^^^^^^^^^^^^^^^^^
      test.met:19:9: escapes here
                keep = b.r
                ^^^^^^^^^^
```
