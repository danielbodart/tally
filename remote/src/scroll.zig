//! The scroll position of a list: drag, throw and tap. No I/O, so the tests run on the PC.
const std = @import("std");

pub const Scroll = struct {
    max: i32,
    pos: i32 = 0,
    down: bool = false,
    moved: bool = false,
    /// A person scrolled the list, so it does not move by itself.
    held: bool = false,
    start_y: i32 = 0,
    start_pos: i32 = 0,
    last_y: i32 = 0,
    last_t: i64 = 0,
    /// Pixels per second, positive when the list moves up.
    speed: i32 = 0,

    pub const slop = 10;

    pub fn press(s: *Scroll, y: i32, t: i64) void {
        s.* = .{ .max = s.max, .pos = s.pos, .held = s.held, .down = true, .start_y = y, .start_pos = s.pos, .last_y = y, .last_t = t };
    }
    pub fn move(s: *Scroll, y: i32, t: i64) void {
        if (!s.down) return;
        if (!s.moved and @abs(y - s.start_y) >= slop) {
            s.moved = true;
            s.held = true;
            s.start_y = y;
        }
        if (s.moved) s.pos = std.math.clamp(s.start_pos + s.start_y - y, 0, s.max);
        const dt = t - s.last_t;
        if (dt >= 8_000) {
            const v: i32 = @intCast(std.math.clamp(@divTrunc(@as(i64, s.last_y - y) * 1_000_000, dt), -3000, 3000));
            s.speed = @divTrunc(s.speed + v * 2, 3);
            s.last_y = y;
            s.last_t = t;
        }
    }
    /// The end of the touch. True when it was a tap.
    pub fn release(s: *Scroll, t: i64) bool {
        if (!s.down) return false;
        s.down = false;
        if (!s.moved or t - s.last_t > 80_000) s.speed = 0;
        return !s.moved;
    }
    pub fn moving(s: Scroll) bool {
        return !s.down and s.speed != 0;
    }
    /// One step of the throw, dt in microseconds.
    pub fn step(s: *Scroll, dt: i64) void {
        if (!s.moving()) return;
        const d: i32 = @intCast(@divTrunc(@as(i64, s.speed) * @min(dt, 50_000), 1_000_000));
        s.pos = std.math.clamp(s.pos + d, 0, s.max);
        s.speed -= @intCast(@divTrunc(@as(i64, s.speed) * @min(dt, 50_000), 300_000));
        if (@abs(s.speed) < 40 or s.pos == 0 or s.pos == s.max) s.speed = 0;
    }
};

test "a small move is a tap" {
    var s: Scroll = .{ .max = 160 };
    s.press(100, 0);
    s.move(104, 10_000);
    try std.testing.expect(s.release(20_000));
    try std.testing.expectEqual(0, s.pos);
}
test "a drag scrolls, stops at the ends, and is no tap" {
    var s: Scroll = .{ .max = 160 };
    s.press(300, 0);
    s.move(280, 10_000);
    s.move(230, 20_000);
    try std.testing.expectEqual(50, s.pos);
    s.move(0, 30_000);
    try std.testing.expectEqual(160, s.pos);
    s.move(319, 40_000);
    try std.testing.expectEqual(0, s.pos);
    try std.testing.expect(!s.release(41_000));
}
test "a throw goes on and then stops" {
    var s: Scroll = .{ .max = 160 };
    s.press(300, 0);
    s.move(285, 10_000);
    s.move(280, 20_000);
    _ = s.release(21_000);
    const at = s.pos;
    try std.testing.expect(s.moving());
    var n: usize = 0;
    while (s.moving() and n < 500) : (n += 1) s.step(16_000);
    try std.testing.expect(s.pos > at);
    try std.testing.expect(n < 500);
}
test "a finger that rests before it lifts does not throw" {
    var s: Scroll = .{ .max = 160 };
    s.press(300, 0);
    s.move(280, 10_000);
    s.move(260, 20_000);
    _ = s.release(300_000);
    try std.testing.expect(!s.moving());
}
