# E2E Unoptimized Tests

Tests compiled without optimization passes (only `verify`), to catch
codegen bugs that optimizers might mask (e.g. dead code elimination
hiding a double-free).

## Arena Cleanup

An arena is destroyed exactly once, however control leaves the scope that
declared it: falling off the end, `return`, `break` or `continue`. Destroying
one twice, or not at all, is what these cases shield against.

**`return` from a nested scope destroys that arena and every enclosing one**

`return x.*` leaves the `if` block and `foo` in one step, so both `@b` and `@a`
are destroyed on the way out. `x` points into `@b` and is read before that
happens, so the value returned is 42.

```metall
fun foo() Int {
    let @a = Arena()
    if true {
        let @b = Arena()
        let x = @b.new.<Int>(42)
        return x.*
    }
    let x = @a.new.<Int>(137)
    x.*
}

fun main() void {
    DebugIntern.print_int(foo())
}
```

```output
42
```

**`break` and `continue` destroy the arena the loop body declared**

Every iteration declares its own `@a`, and the iterations that `continue` at 5
or `break` at 8 leave the body without reaching its end. `sum` is
0+1+2+3+4+6+7, or 23, and each iteration's arena is destroyed once.

```metall
fun main() void {
    mut sum = 0
    for i in 0..10 {
        let @a = Arena()
        let x = @a.new.<Int>(i)
        if x.* == 5 {
            continue
        }
        if x.* == 8 {
            break
        }
        sum = sum + x.*
    }
    DebugIntern.print_int(sum)
}
```

```output
23
```

**`break` does not destroy the enclosing arena twice**

`@a` is declared in `test`'s scope, outside the loop. `break` destroys the
arenas of the loop body only, and `@a` is destroyed once, when `test` returns.

The 1MB allocation makes the arena outgrow its inline stack buffer and take a
heap page, which is what turns a second destroy into a double free the address
sanitizer can see.

```metall
fun test() void {
    let @a = Arena()
    _ = @a.slice.<U8>(1000000, U8(0))
    mut i = 0
    for i < 1 {
        i = i + 1
        if true {
            break
        }
    }
}

fun main() void {
    test()
    DebugIntern.print_str("ok")
}
```

```output
ok
```

**`continue` does not destroy the enclosing arena twice**

The same rule for `continue`, which leaves the loop body on each of the three
iterations.

```metall
fun test() void {
    let @a = Arena()
    _ = @a.slice.<U8>(1000000, U8(0))
    for i in 0..3 {
        if true {
            continue
        }
    }
}

fun main() void {
    test()
    DebugIntern.print_str("ok")
}
```

```output
ok
```

**a `defer` is not run by a `try` that returns before it**

`test(false)` prints `ok` and then its `defer` prints 42 as the function ends.
`test(true)` leaves at `try fallible(true)`, above the `defer` statement, so
neither the `defer` nor `ok` runs and only `done` follows. `@a` is destroyed
once on either path.

```metall
enum UnicodeErr Err = malformed_utf8

fun fallible(fail Bool) !Int {
    if fail { return UnicodeErr.malformed_utf8 }
    Result(42)
}

fun test(fail Bool) !void {
    let @a = Arena()
    let x = @a.new.<Int>(try fallible(fail))
    defer { DebugIntern.print_int(x.*) }
    DebugIntern.print_str("ok")
    Result(void)
}

fun main() void {
    _ = test(false)
    _ = test(true)
    DebugIntern.print_str("done")
}
```

```output
ok
42
done
```

## FFI

These extern (C) tests live in the unoptimized suite on purpose. The default
pass pipeline folds a call like `abs(-42)` to the literal `42` (LLVM knows the
`int abs(int)` libc prototype), so the call is never emitted and the FFI path
goes untested. Running with only `verify` keeps the real call. The wasm build
links `-nostdlib`, so the harness supplies `abs`. The narrow-int C-ABI tests
are `!wasm` because that sign/zero extension is a native ABI concern.

**an `extern fun` calls the C symbol of that name, and the call is `unsafe`**

`extern fun abs(n I32) I32` declares C's `abs` with Metall types. Every call to
it needs `unsafe`, because nothing in Metall can check what the C side does.

```metall
extern fun abs(n I32) I32

fun main() void {
    let x = unsafe abs(-42)
    DebugIntern.print_int(x.to_int())
}
```

```output
42
```

**extern U8 argument above 127 keeps its value**

```metall !wasm
extern("abs") fun abs_u8(n U8) I32

fun main() void {
    -- abs leaves a positive value unchanged, so the printed result is whatever
    -- value `abs` actually received. A U8 widened as signed turns 200 into -56.
    let lo = unsafe abs_u8(100)
    let hi = unsafe abs_u8(200)
    DebugIntern.print_int(lo.to_int())
    DebugIntern.print_int(hi.to_int())
}
```

```output
100
200
```

**a function value keeps the extern C ABI when chosen at runtime**

```metall !wasm
extern("abs") fun abs_u8(n U8) I32

-- unsync + unsafe so its type matches the extern's (externs are unsafe and not
-- sync), letting both flow through the same runtime-selected function value.
unsync unsafe fun plus_one(n U8) I32 {
    n.to_i32() + 1
}

-- `f` is the extern or a regular function, decided by a runtime bool, so the
-- C-ABI handling has to ride along with the chosen function value. abs(200) is
-- 200 and plus_one(200) is 201; a sign-extended U8 reaching abs would print 56.
fun run(use_extern Bool, n U8) I32 {
    let f = if use_extern { abs_u8 } else { plus_one }
    unsafe f(n)
}

fun main() void {
    DebugIntern.print_int(run(true, 200).to_int())
    DebugIntern.print_int(run(false, 200).to_int())
}
```

```output
200
201
```

**`ffi.slice_ptr` hands a slice's bytes to C as a pointer**

`strlen` counts bytes up to a zero, and the array here ends in one the author
wrote, so it returns 3. A Metall slice carries its length and is not terminated
by itself, so a C function that expects a terminator needs that byte in the data.

```metall !wasm
use std.ffi

extern fun strlen(s ffi.Ptr<U8>) Int

fun main() void {
    let text = [U8(65), 65, 65, 0][..]
    let ptr = ffi.slice_ptr.<U8>(text)
    let len = unsafe strlen(ptr)
    DebugIntern.print_int(len)
}
```

```output
3
```

**a variadic extern passes the parameters after `...` the way C reads them**

`printf` reads each argument after the format by the conversion that names it:
`%d` an int, `%ld` a long, `%f` a double, `%s` a pointer. Some platforms pass
these in a different place than the parameters before `...`. Apple's arm64
passes them on the stack. So each value comes out right only if the call
passes it as C's `...` does, directly and through a function value.

```metall !wasm
use std.ffi

extern fun printf(format ffi.Ptr<U8>, ... a I32, b Int, c Float, d ffi.Ptr<U8>) I32

fun main() void {
    let format = ffi.slice_ptr(b"%d %ld %.2f %s\n\0")
    let name = ffi.slice_ptr(b"net\0")
    let direct = unsafe printf(format, -7, 1234567890123, 2.5, name)
    let through_value = printf
    let value = unsafe through_value(format, 3, -42, 1.5, name)
}
```

```output
-7 1234567890123 2.50 net
3 -42 1.50 net
```

**the same C function may be declared `extern` in two modules at once**

`e2e_ffi` declares `abs` and this file declares it again. Each declaration is
reached through the module that writes it, `e2e_ffi.abs` and plain `abs`, and
both calls land on the one C function.

```metall
use local.e2e_ffi

extern fun abs(n I32) I32

fun main() void {
    let x = unsafe e2e_ffi.abs(I32(-7))
    DebugIntern.print_int(x.to_int())
    let y = unsafe abs(I32(-42))
    DebugIntern.print_int(y.to_int())
}
```

```output
7
42
```

**two declarations of one C function each pass arguments the way they say**

Two libraries may declare the same C function in different ways, and a program
that uses both still works. `e2e_ffi` declares `abs` taking an `I32`, and this
file declares it again taking a `U8`. Each call and each function value passes
its argument as its own declaration says, so 200 arrives as 200 and -7 as -7.
In the same way, `snprintf` is declared once with nothing after its `...` and
once with an `I32` there, and each call passes what its declaration names.

```metall !wasm
use std.ffi
use local.e2e_ffi

extern("abs") fun abs_u8(n U8) I32

extern("snprintf") fun snprintf_plain(buf ffi.PtrMut<U8>, size Int, format ffi.Ptr<U8>, ...) I32

extern("snprintf") fun snprintf_int(buf ffi.PtrMut<U8>, size Int, format ffi.Ptr<U8>, ... n I32) I32

fun main() void {
    let narrow = unsafe abs_u8(200)
    let wide = unsafe e2e_ffi.abs(I32(-7))
    DebugIntern.print_int(narrow.to_int())
    DebugIntern.print_int(wide.to_int())
    let narrow_fun = abs_u8
    let wide_fun = e2e_ffi.abs
    let narrow_value = unsafe narrow_fun(201)
    let wide_value = unsafe wide_fun(I32(-9))
    DebugIntern.print_int(narrow_value.to_int())
    DebugIntern.print_int(wide_value.to_int())
    let @local = Arena()
    let buf = @local.slice.<U8>(64, 0)
    let plain = ffi.slice_ptr(b"plain\0")
    let p = unsafe snprintf_plain(ffi.slice_ptr_mut(buf), buf.len, plain)
    let sw = StrWriter.new(p.to_int(), @local)
    unsafe sw.write_utf8_unchecked(buf[0..p.to_int()])
    DebugIntern.print_str(sw.as_str())
    let format = ffi.slice_ptr(b"%d\0")
    let n = unsafe snprintf_int(ffi.slice_ptr_mut(buf), buf.len, format, 42)
    let sw2 = StrWriter.new(n.to_int(), @local)
    unsafe sw2.write_utf8_unchecked(buf[0..n.to_int()])
    DebugIntern.print_str(sw2.as_str())
}
```

```output
200
7
201
9
plain
42
```

**a generic extern named with its type arguments is a function value**

`strlen_of.<U8>` is the C function `strlen`, taking an `ffi.Ptr<U8>`. Every
type argument names that one C function, so the value calls it like a direct
call does, and the array's two bytes before the zero count 2.

```metall !wasm
use std.ffi

extern("strlen") fun strlen_of<T>(s ffi.Ptr<T>) Int

fun main() void {
    let len = strlen_of.<U8>
    let text = ffi.slice_ptr.<U8>([U8(65), 65, 0][..])
    let n = unsafe len(text)
    DebugIntern.print_int(n)
}
```

```output
2
```

**an `extern` in another module does not claim that name here**

`e2e_ffi` declares C's `abs`, and this file declares its own `abs` taking an
`Int`. The unqualified call reaches the Metall one, so importing a module that
declares an extern does not put that name in scope.

```metall
use local.e2e_ffi

fun abs(n Int) Int {
    if n < 0 { n * -1 } else { n }
}

fun main() void {
    let x = unsafe e2e_ffi.abs(I32(-7))
    DebugIntern.print_int(x.to_int())
    let y = abs(-42)
    DebugIntern.print_int(y)
}
```

```output
7
42
```

**a pointer returned from C may be null, and `is_null` reports it**

`strchr` returns null when the byte is absent from the string, so `is_null()` is
true for `'z'` and false for `'h'`. An `ffi.Ptr` carries no promise that it
points at anything, and checking it is the caller's job.

```metall !wasm
use std.ffi

extern fun strchr(s ffi.Ptr<U8>, c I32) ffi.Ptr<U8>

fun main() void {
    let haystack = ffi.slice_ptr.<U8>([U8('h'), 'i', 0][..])
    let not_found = unsafe strchr(haystack, U8('z').to_i32())
    DebugIntern.print_bool(not_found.is_null())
    let found = unsafe strchr(haystack, U8('h').to_i32())
    DebugIntern.print_bool(found.is_null())
}
```

```output
true
false
```

**`extern("abs")` binds the C symbol under a different Metall name**

The C symbol is `abs` and the Metall name is `my_abs`, which leaves `abs` free
for a Metall function that wraps it. Both end up in C, but `abs(-137)` needs no
`unsafe` at the call site, because the wrapper holds it.

```metall
extern("abs") fun my_abs(n I32) I32

-- We can use abs as a name because the extern `abs` is aliased to `my_abs`.
fun abs(n I32) I32 {
    unsafe my_abs(n)
}

fun main() void {
    let x = unsafe my_abs(I32(-42))
    DebugIntern.print_int(x.to_int())
    let y = abs(-137)
    DebugIntern.print_int(y.to_int())
}
```

```output
42
137
```
