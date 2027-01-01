//! ARMv5 has no atomic instructions. LLVM calls these functions for them, and Zig supplies none.
//! They use the kernel's cmpxchg helper at a fixed address, which returns 0 when it stored the value.
const cmpxchg: *const fn (u32, u32, *volatile u32) callconv(.c) u32 = @ptrFromInt(0xffff0fc0);

fn update(p: *volatile u32, d: u32, comptime op: fn (u32, u32) u32) u32 {
    while (true) {
        const v = p.*;
        if (cmpxchg(v, op(v, d), p) == 0) return v;
    }
}
fn add(a: u32, b: u32) u32 {
    return a +% b;
}
fn sub(a: u32, b: u32) u32 {
    return a -% b;
}
fn or_(a: u32, b: u32) u32 {
    return a | b;
}
fn and_(a: u32, b: u32) u32 {
    return a & b;
}
fn set(_: u32, b: u32) u32 {
    return b;
}

export fn __sync_fetch_and_add_4(p: *volatile u32, d: u32) callconv(.c) u32 {
    return update(p, d, add);
}
export fn __sync_fetch_and_sub_4(p: *volatile u32, d: u32) callconv(.c) u32 {
    return update(p, d, sub);
}
export fn __sync_fetch_and_or_4(p: *volatile u32, d: u32) callconv(.c) u32 {
    return update(p, d, or_);
}
export fn __sync_fetch_and_and_4(p: *volatile u32, d: u32) callconv(.c) u32 {
    return update(p, d, and_);
}
export fn __sync_lock_test_and_set_4(p: *volatile u32, d: u32) callconv(.c) u32 {
    return update(p, d, set);
}
export fn __sync_val_compare_and_swap_4(p: *volatile u32, old: u32, new: u32) callconv(.c) u32 {
    while (true) {
        const v = p.*;
        if (v != old) return v;
        if (cmpxchg(old, new, p) == 0) return old;
    }
}
