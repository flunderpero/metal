declare i32 @llvm.wasm.memory.size.i32(i32 immarg)
declare i32 @llvm.wasm.memory.grow.i32(i32 immarg, i32)

define internal i64 @__wasm_memory_size_pages() alwaysinline {
    %r = call i32 @llvm.wasm.memory.size.i32(i32 0)
    %z = zext i32 %r to i64
    ret i64 %z
}

define internal i64 @__wasm_memory_grow_pages(i64 %delta) alwaysinline {
    %d32 = trunc i64 %delta to i32
    %r = call i32 @llvm.wasm.memory.grow.i32(i32 0, i32 %d32)
    %z = zext i32 %r to i64
    ret i64 %z
}

; A 128-bit export returns its value through a caller-provided pointer, and a
; JavaScript caller has nowhere to put one: the bump allocator owns everything
; above __heap_base, and the shadow stack below the stack pointer is
; overwritten by the callee's own frame. This static buffer is outside both,
; and the generated TypeScript bindings ask for its address. Each wasm instance
; runs on a single thread (its memory is not shared), so one buffer is enough.
@__metall_ret128 = internal global [16 x i8] zeroinitializer, align 16

define i32 @__metall_ret128_addr() {
    ret i32 ptrtoint (ptr @__metall_ret128 to i32)
}
