//! The trackpad: finger movements and button states for tally.
//! Each message holds totals, not steps, so a lost message costs nothing once the next one arrives.
//! Take the message that is due after each call that changes something.
const std = @import("std");
const sys = @import("sys.zig");
const wire = @import("wire.zig");
const Pointer = wire.Pointer;
const Edge = @import("player.zig").Edge;

/// When the newest state goes out: at once after a change, and then three times more. The last message can get
/// lost, and no other one follows it. While the page shows, it also goes each second: after a longer loss, no button
/// stays down. tally lets go of all if nothing comes for 3 s.
pub const Newest = struct {
    due: bool = false, // a message must go out
    seq: u16 = 0,
    left: u8 = 0,
    sent_at: i64 = 0,
    shows: bool = false, // the page

    /// The number of the message that must go out now.
    pub fn take(n: *Newest, t: i64) ?u16 {
        if (!n.due) return null;
        n.due = false;
        n.sent_at = t;
        n.seq +%= 1;
        return n.seq;
    }
    pub fn changed(n: *Newest) void {
        n.due = true;
        n.left = 3;
    }
    pub fn step(n: *Newest, t: i64) void {
        if (n.left == 0 and !n.shows) return;
        if (t - n.sent_at < if (n.left > 0) @as(i64, 30_000) else 1_000_000) return;
        n.due = true;
        n.left -|= 1;
    }
};

pub const Pad = struct {
    out: Newest = .{},
    buttons: u8 = 0, // bit 0 left, bit 1 right
    taps: u8 = 0,
    holds: u8 = 0, // a finger held still: a right click
    spent: bool = false, // this touch did its click
    lost_at: i64 = -1_000_000,
    x: u16 = 0,
    y: u16 = 0,
    wheel: u8 = 0,
    pan: u8 = 0,
    edge: Edge = .none, // the strip where the finger came down: it scrolls
    down: bool = false,
    moved: bool = false,
    far: u32 = 0, // how far the finger went before it counted as a slide
    down_at: i64 = 0,
    two: bool = false, // a second finger came: no pointer movement until both lift
    scrolled: bool = false,
    last: [2]i32 = .{ 0, 0 }, // sensor units, about 21 for each millimetre
    wheel_dir: i32 = 0, // an arrow key is held
    wheel_at: i64 = 0,
    reports: u32 = 0,

    // A finger that moves less than this, about 2 mm, is still. It rolls while it lands, rests and lifts.
    const slop = 42;
    const notch = 50; // sensor units for one step of the wheel
    const tap_us = 250_000;
    const hold_us = 500_000;

    /// The message that must go out now.
    pub fn take(p: *Pad, t: i64) ?Pointer {
        const seq = p.out.take(t) orelse return null;
        return .{ .seq = seq, .buttons = p.buttons, .taps = p.taps, .holds = p.holds, .x = p.x, .y = p.y, .wheel = p.wheel, .pan = p.pan, .millis = wire.millis(t) };
    }
    /// The trackpad opens, or tally is new: the state of now is where tally starts to count.
    pub fn open(p: *Pad) void {
        p.out.shows = true;
        p.changed();
    }
    fn changed(p: *Pad) void {
        p.out.changed();
    }
    /// One report of the sensor, in its own units. True for a tap. A tap of two fingers is a right click,
    /// and a slide of two fingers scrolls.
    pub fn touch(p: *Pad, contact: bool, two: bool, x: i32, y: i32, t: i64) bool {
        if (contact and !p.down) {
            p.down = true;
            p.moved = false;
            p.two = false;
            p.scrolled = false;
            p.far = 0;
            p.spent = t - p.lost_at < 300_000; // the same finger, found again
            p.down_at = t;
            p.last = .{ x, y };
        }
        if (contact and two and !p.two) {
            p.two = true;
            p.last = .{ x, y };
        } else if (contact and p.two) {
            // One finger that is left can be the other one, so its place means nothing.
            if (!two) return false;
            const steps = @divTrunc(y - p.last[1], notch);
            if (steps == 0 or @abs(steps) > 6) {
                if (steps != 0) p.last[1] = y;
                return false;
            }
            p.last[1] += steps * notch;
            p.scrolled = true;
            p.wheel +%= @bitCast(@as(i8, @intCast(steps))); // the page follows the fingers
            p.changed();
        } else if (contact and p.edge != .none) {
            const along: usize = if (p.edge == .right) 1 else 0;
            const d = (if (along == 1) y else x) - p.last[along];
            p.far = @max(p.far, @abs(d));
            if (!p.scrolled and @abs(d) < slop) return false;
            const steps = std.math.clamp(@divTrunc(d, notch), -100, 100);
            if (!p.scrolled) p.scrolled = true; // from here it is no tap and no hold
            if (steps == 0) return false;
            p.last[along] += steps * notch;
            // The page follows the finger, as for two fingers: right shows what is at the left.
            if (along == 1) p.wheel +%= @bitCast(@as(i8, @intCast(steps))) else p.pan +%= @bitCast(@as(i8, @intCast(-steps)));
            p.changed();
        } else if (contact) {
            const dx = x - p.last[0];
            const dy = y - p.last[1];
            if (!p.moved) {
                p.far = @max(p.far, @abs(dx) + @abs(dy));
                if (@abs(dx) + @abs(dy) < slop) return false;
                p.moved = true; // from here, so the pointer does not jump
            } else {
                if (dx == 0 and dy == 0) return false;
                p.x +%= @bitCast(@as(i16, @truncate(dx)));
                p.y +%= @bitCast(@as(i16, @truncate(dy)));
                p.reports += 1;
                p.changed();
            }
            p.last = .{ x, y };
        } else if (p.down) {
            p.down = false;
            if (!@import("builtin").is_test)
                sys.print("pad: {s} {s} after {d} ms, {d} units\n", .{ if (p.two) "two fingers" else "one finger", if (p.moved or p.scrolled) "slide" else if (p.spent) "hold" else "still", @divTrunc(t - p.down_at, 1000), p.far });
            if (p.two and !p.moved and !p.scrolled and !p.spent and t - p.down_at < 400_000) {
                p.holds +%= 1;
                p.changed();
                return true;
            }
            if (!p.two and !p.moved and !p.scrolled and !p.spent and t - p.down_at < tap_us) {
                p.taps +%= 1;
                p.changed();
                return true;
            }
        }
        return false;
    }
    /// The sensor lost the finger: no tap.
    pub fn cancel(p: *Pad, t: i64) void {
        p.lost_at = t;
        p.down = false;
    }
    /// A key while the trackpad is open. `value`: 1 down, 0 up.
    pub fn key(p: *Pad, code: u16, value: i32, t: i64) void {
        const bit: u8 = switch (code) {
            352 => 1,
            139 => 2,
            103, 108 => {
                p.wheel_dir = if (value == 0) 0 else if (code == 103) 1 else -1;
                if (value == 1) p.turn(t, 350_000);
                return;
            },
            else => return,
        };
        if (value == 1) p.buttons |= bit else if (value == 0) p.buttons &= ~bit;
        p.changed();
    }
    fn turn(p: *Pad, t: i64, next: i64) void {
        p.wheel +%= @bitCast(@as(i8, @intCast(p.wheel_dir)));
        p.wheel_at = t + next;
        p.changed();
    }
    /// True when a finger that is held still makes a right click.
    pub fn step(p: *Pad, t: i64) bool {
        const hold = p.waits() and t - p.down_at >= hold_us;
        if (hold) {
            p.spent = true;
            p.holds +%= 1;
            p.changed();
        }
        if (p.wheel_dir != 0 and t >= p.wheel_at) p.turn(t, 60_000);
        p.out.step(t);
        return hold;
    }
    fn waits(p: *const Pad) bool {
        return p.down and !p.two and !p.moved and !p.scrolled and !p.spent;
    }
    pub fn busy(p: *const Pad) bool {
        return p.out.left > 0 or p.wheel_dir != 0 or p.waits();
    }
    /// The trackpad closes: no button stays down.
    pub fn release(p: *Pad) void {
        p.out.shows = false;
        p.down = false;
        p.wheel_dir = 0;
        p.buttons = 0;
        p.changed();
    }
    /// The keys that the trackpad takes.
    pub fn takes(code: u16) bool {
        return switch (code) {
            352, 139, 103, 108 => true,
            else => false,
        };
    }
    /// Reads from the touch chip if a second finger is there: a status byte, then five bytes for each finger.
    /// The kernel driver reports the first one only.
    pub fn second(bus: ?i32) bool {
        const d = report(bus) orelse return false;
        return d[0] >> 2 & 3 != 0;
    }
    /// What the chip has for one finger: 12 bits for each number, as the kernel driver reads them. `y` counts from
    /// the lower edge of the screen. Above the screen, it goes on over Star and Home.
    pub fn place(d: [11]u8, n: usize) ?[2]i32 {
        if (d[0] >> @intCast(2 * n) & 3 == 0) return null;
        const f = d[1 + 5 * n ..][0..3];
        return .{ @as(i32, f[0]) << 4 | (f[2] & 15), @as(i32, f[1]) << 4 | (f[2] >> 4) };
    }
    /// Null if the chip does not answer.
    pub fn report(bus: ?i32) ?[11]u8 {
        var reg = [1]u8{0x15};
        var d: [11]u8 = @splat(0);
        var m = [2]sys.I2c{ .{ .addr = 0x20, .len = 1, .buf = &reg }, .{ .addr = 0x20, .flags = 1, .len = d.len, .buf = &d } };
        return if (sys.i2c(bus orelse return null, &m)) d else null;
    }
};

test "the two fingers of a report" {
    const d = [11]u8{ 0b0100, 0xff, 0xff, 0xff, 0, 0, 0x12, 0x34, 0x65, 0x11, 0x40 };
    try std.testing.expectEqual(null, Pad.place(d, 0));
    try std.testing.expectEqual([2]i32{ 0x125, 0x346 }, Pad.place(d, 1).?);
}
test "a slide counts from where it starts to move" {
    var p: Pad = .{};
    _ = p.touch(true, false, 300, 300, 0);
    _ = p.touch(true, false, 305, 300, 10_000);
    try std.testing.expectEqual(0, p.x);
    _ = p.touch(true, false, 320, 300, 20_000);
    _ = p.touch(true, false, 345, 300, 160_000);
    try std.testing.expectEqual(0, p.x);
    _ = p.touch(true, false, 355, 290, 170_000);
    try std.testing.expectEqual(10, @as(i16, @bitCast(p.x)));
    try std.testing.expectEqual(-10, @as(i16, @bitCast(p.y)));
    try std.testing.expect(!p.touch(false, false, 355, 290, 180_000));
    // The next touch starts somewhere else and moves nothing.
    _ = p.touch(true, false, 700, 900, 190_000);
    try std.testing.expectEqual(10, @as(i16, @bitCast(p.x)));
}
test "a short still touch is a tap, a long one is not" {
    var p: Pad = .{};
    _ = p.touch(true, false, 300, 300, 0);
    _ = p.touch(true, false, 315, 310, 90_000); // the finger rolls
    try std.testing.expect(p.touch(false, false, 315, 310, 100_000));
    try std.testing.expectEqual(0, p.x);
    _ = p.touch(true, false, 300, 300, 200_000);
    try std.testing.expect(!p.touch(false, false, 300, 300, 900_000));
    try std.testing.expectEqual(1, p.taps);
}
test "keys: buttons, held scroll and close" {
    var p: Pad = .{};
    p.key(352, 1, 0);
    p.key(139, 1, 0);
    try std.testing.expectEqual(3, p.buttons);
    p.key(352, 0, 0);
    try std.testing.expectEqual(2, p.buttons);
    p.key(108, 1, 0);
    _ = p.step(100_000);
    try std.testing.expectEqual(-1, @as(i8, @bitCast(p.wheel)));
    _ = p.step(400_000);
    _ = p.step(470_000);
    try std.testing.expectEqual(-3, @as(i8, @bitCast(p.wheel)));
    p.release();
    _ = p.step(900_000);
    try std.testing.expectEqual(0, p.buttons);
    try std.testing.expectEqual(-3, @as(i8, @bitCast(p.wheel)));
}
test "a finger held still is one right click and no tap" {
    var p: Pad = .{};
    _ = p.touch(true, false, 300, 300, 0);
    try std.testing.expect(!p.step(400_000));
    try std.testing.expect(p.step(500_000));
    try std.testing.expect(!p.step(1_500_000));
    // The sensor starts again after 2 seconds and finds the same finger.
    p.cancel(2_000_000);
    _ = p.touch(true, false, 300, 300, 2_050_000);
    try std.testing.expect(!p.step(3_000_000));
    try std.testing.expect(!p.touch(false, false, 300, 300, 3_000_000));
    try std.testing.expectEqual(1, p.holds);
    try std.testing.expectEqual(0, p.taps);
    // A finger that moved and then rests does not click.
    _ = p.touch(true, false, 300, 300, 4_000_000);
    _ = p.touch(true, false, 360, 300, 4_050_000);
    try std.testing.expect(!p.step(5_000_000));
}
test "two fingers: a tap is a right click, a slide scrolls, the pointer stays" {
    var p: Pad = .{};
    _ = p.touch(true, false, 300, 300, 0);
    _ = p.touch(true, true, 310, 300, 20_000);
    _ = p.touch(true, false, 600, 500, 80_000); // one finger lifts first
    try std.testing.expect(p.touch(false, false, 600, 500, 100_000));
    try std.testing.expectEqual(1, p.holds);
    _ = p.touch(true, true, 300, 300, 200_000);
    _ = p.touch(true, true, 300, 420, 250_000);
    try std.testing.expect(!p.touch(false, false, 300, 420, 300_000));
    try std.testing.expectEqual(2, p.wheel);
    try std.testing.expectEqual(1, p.holds);
    try std.testing.expectEqual(0, p.taps);
    try std.testing.expectEqual(0, p.x);
}
test "each change gives a message, and three more after it" {
    var p: Pad = .{};
    p.key(352, 1, 0);
    try std.testing.expectEqual(1, p.take(0).?.buttons);
    try std.testing.expectEqual(null, p.take(0));
    var n: usize = 0;
    var t: i64 = 0;
    while (t < 500_000) : (t += 5_000) {
        _ = p.step(t);
        if (p.take(t)) |m| {
            n += 1;
            try std.testing.expectEqual(n + 1, m.seq);
            try std.testing.expectEqual(@as(i64, @intCast(n)) * 30, m.millis);
        }
    }
    try std.testing.expectEqual(3, n);
    try std.testing.expect(!p.busy());
}
test "the state goes each second while the page shows" {
    var p: Pad = .{};
    p.open();
    p.key(352, 1, 0);
    var n: usize = 0;
    var t: i64 = 0;
    while (t <= 5_100_000) : (t += 10_000) {
        _ = p.step(t);
        if (p.take(t)) |m| {
            try std.testing.expectEqual(1, m.buttons);
            n += 1;
        }
    }
    try std.testing.expectEqual(4 + 5, n);
    p.release();
    while (t <= 10_000_000) : (t += 10_000) {
        _ = p.step(t);
        if (p.take(t)) |m| {
            try std.testing.expectEqual(0, m.buttons);
            n += 1;
        }
    }
    try std.testing.expectEqual(4 + 5 + 4, n);
}
test "a slide on a strip scrolls, and the pointer stays" {
    var p: Pad = .{ .edge = .right };
    _ = p.touch(true, false, 760, 300, 0);
    _ = p.touch(true, false, 750, 330, 20_000); // the finger rolls
    try std.testing.expectEqual(0, p.wheel);
    _ = p.touch(true, false, 700, 410, 40_000);
    _ = p.touch(true, false, 600, 460, 60_000); // it leaves the strip, and scrolls on
    try std.testing.expectEqual(3, @as(i8, @bitCast(p.wheel)));
    try std.testing.expect(!p.step(900_000)); // no right click
    try std.testing.expect(!p.touch(false, false, 600, 460, 950_000));
    p.edge = .bottom;
    _ = p.touch(true, false, 300, 760, 1_000_000);
    _ = p.touch(true, false, 410, 760, 1_050_000);
    try std.testing.expectEqual(-2, @as(i8, @bitCast(p.pan)));
    try std.testing.expect(!p.touch(false, false, 410, 760, 1_100_000));
    _ = p.touch(true, false, 300, 760, 2_000_000);
    try std.testing.expect(p.touch(false, false, 300, 760, 2_050_000)); // a tap is a click there too
    try std.testing.expect(p.x == 0 and p.y == 0 and p.wheel == 3);
}
