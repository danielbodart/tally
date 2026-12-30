//! Fills and copies pixels, 32 bytes at a time. Zig's own memset and memcpy write single bytes on this
//! processor: they took nine tenths of the instructions of a frame.
const std = @import("std");
const arm = @import("builtin").cpu.arch == .arm;
const block = 16; // pixels

pub fn fill(to: []u16, color: u16) void {
    var d = to.ptr;
    var n = to.len;
    if (n > 0 and @intFromPtr(d) & 2 != 0) {
        d[0] = color;
        d += 1;
        n -= 1;
    }
    if (n >= block) {
        d = fillBlocks(d, n / block, @as(u32, color) << 16 | color);
        n %= block;
    }
    for (d[0..n]) |*p| p.* = color;
}
pub fn copy(noalias to: []u16, noalias from: []const u16) void {
    std.debug.assert(to.len == from.len);
    var d = to.ptr;
    var s = from.ptr;
    var n = to.len;
    if (n > 0 and @intFromPtr(d) & 2 != 0) {
        d[0] = s[0];
        d += 1;
        s += 1;
        n -= 1;
    }
    if (n >= block) {
        const blocks = n / block;
        if (@intFromPtr(s) & 2 == 0) copyBlocks(d, s, blocks) else copyShifted(d, s, blocks);
        d += blocks * block;
        s += blocks * block;
        n %= block;
    }
    for (d[0..n], s[0..n]) |*p, v| p.* = v;
}

fn fillBlocks(to: [*]u16, blocks: usize, two: u32) [*]u16 {
    if (arm) {
        var d = to;
        var n = blocks;
        asm volatile (
            \\ mov r3, %[two]
            \\ mov r4, %[two]
            \\ mov r5, %[two]
            \\ mov r6, %[two]
            \\ mov r7, %[two]
            \\ mov r8, %[two]
            \\ mov r9, %[two]
            \\ mov r10, %[two]
            \\1: stmia %[d]!, {r3-r10}
            \\ subs %[n], %[n], #1
            \\ bne 1b
            : [d] "+r" (d),
              [n] "+r" (n),
            : [two] "r" (two),
            : .{ .r3 = true, .r4 = true, .r5 = true, .r6 = true, .r7 = true, .r8 = true, .r9 = true, .r10 = true, .cpsr = true, .memory = true });
        return d;
    }
    const d: [*]u32 = @ptrCast(@alignCast(to));
    for (d[0 .. blocks * block / 2]) |*p| p.* = two;
    return to + blocks * block;
}
/// Both start at a whole word.
fn copyBlocks(to: [*]u16, from: [*]const u16, blocks: usize) void {
    if (arm) {
        var d = to;
        var s = from;
        var n = blocks;
        asm volatile (
            \\1: ldmia %[s]!, {r3-r10}
            \\ stmia %[d]!, {r3-r10}
            \\ subs %[n], %[n], #1
            \\ bne 1b
            : [d] "+r" (d),
              [s] "+r" (s),
              [n] "+r" (n),
            :
            : .{ .r3 = true, .r4 = true, .r5 = true, .r6 = true, .r7 = true, .r8 = true, .r9 = true, .r10 = true, .cpsr = true, .memory = true });
        return;
    }
    @memcpy(to[0 .. blocks * block], from[0 .. blocks * block]);
}
/// `from` starts in the middle of a word. It reads whole words, and each one gives halves of two.
fn copyShifted(to: [*]u16, from: [*]const u16, blocks: usize) void {
    const d: [*]u32 = @ptrCast(@alignCast(to));
    // Not the pixel before the first one and not the one after the last one: they can be outside.
    const s: [*]const u32 = @ptrCast(@alignCast(from + 1));
    const words = blocks * block / 2;
    var half: u32 = from[0];
    for (d[0 .. words - 1], s[0 .. words - 1]) |*p, v| {
        p.* = half | v << 16;
        half = v >> 16;
    }
    d[words - 1] = half | @as(u32, from[words * 2 - 1]) << 16;
}

/// Compares with the simple way, for each start and many lengths. The bench does it on the processor of the remote.
pub fn check() bool {
    var a: [160]u16 = undefined;
    for (&a, 0..) |*p, n| p.* = @truncate(n * 40503 + 1);
    for (0..4) |i| for (0..4) |k| for (0..150) |len| {
        var b: [160]u16 = @splat(7);
        copy(b[i..][0..len], a[k..][0..len]);
        for (b, 0..) |p, n| if (p != if (n >= i and n < i + len) a[n - i + k] else 7) return false;
        fill(b[k..][0..len], 0x1234);
        for (b[k..][0..len]) |p| if (p != 0x1234) return false;
        if (k > 0 and b[k - 1] != if (k - 1 >= i and k - 1 < i + len) a[k - 1 - i + k] else 7) return false;
        if (b[159] != 7) return false;
    };
    return true;
}
test "fills and copies like the simple way" {
    try std.testing.expect(check());
}
