//! The trackpad: finger movements and button states go to a computer over the USB network.
//! Each message holds totals, not steps, so a lost message costs nothing once the next one arrives. The radio
//! can use the same form later. The computer speaks first: its hello tells where to send.
const std = @import("std");
const sys = @import("sys.zig");
const text = @import("text.zig");
const linux = std.os.linux;

pub const Pad = struct {
    fd: i32 = -1,
    peer: [16]u8 = @splat(0),
    heard: ?i64 = null, // the last hello
    session: u16 = 0,
    seq: u16 = 0,
    buttons: u8 = 0, // bit 0 left, bit 1 right
    taps: u8 = 0,
    holds: u8 = 0, // a finger held still: a right click
    spent: bool = false, // this touch did its click
    lost_at: i64 = -1_000_000,
    mode: u8 = 0, // the radio that the computer imitates
    x: u16 = 0,
    y: u16 = 0,
    wheel: u16 = 0,
    down: bool = false,
    moved: bool = false,
    far: u32 = 0, // how far the finger went before it counted as a slide
    down_at: i64 = 0,
    two: bool = false, // a second finger came: no pointer movement until both lift
    scrolled: bool = false,
    last: [2]i32 = .{ 0, 0 }, // sensor units, about 21 for each millimetre
    wheel_dir: i32 = 0, // an arrow key is held
    wheel_at: i64 = 0,
    again: u8 = 0,
    sent_at: i64 = 0,
    reports: u32 = 0,
    traced: u32 = 0,

    // A finger that moves less than this, about 2 mm, is still. It rolls while it lands, rests and lifts.
    const slop = 42;
    const notch = 50; // sensor units for one step of the wheel
    const tap_us = 250_000;
    const hold_us = 500_000;

    pub fn open(p: *Pad, port: u16) void {
        const rc = linux.syscall3(.socket, 2, 2 | 0o4000, 0); // UDP, does not wait
        if (sys.failed(rc)) return;
        const fd: i32 = @intCast(rc);
        var a: [16]u8 = @splat(0);
        std.mem.writeInt(u16, a[0..2], 2, .little);
        std.mem.writeInt(u16, a[2..4], port, .big);
        if (sys.failed(linux.syscall3(.bind, @intCast(fd), @intFromPtr(&a), 16))) return sys.close(fd);
        p.fd = fd;
        p.session = @truncate(@as(u64, @bitCast(sys.now())) >> 4);
    }
    pub fn connected(p: *const Pad, t: i64) bool {
        return if (p.heard) |h| t - h < 3_000_000 else false;
    }
    /// Reads the hellos and answers each one at once, which also measures the delay of the cable.
    pub fn receive(p: *Pad, t: i64) void {
        for (0..8) |_| {
            var b: [32]u8 = undefined;
            var from: [16]u8 = @splat(0);
            var len: u32 = 16;
            const rc = linux.syscall6(.recvfrom, @intCast(p.fd), @intFromPtr(&b), b.len, 0, @intFromPtr(&from), @intFromPtr(&len));
            if (sys.failed(rc)) return;
            if (rc != 8 or !std.mem.eql(u8, b[0..4], "TPH1")) continue;
            p.peer = from;
            p.heard = t;
            b[2] = 'R';
            p.toPeer(b[0..8]);
            p.send(t); // the state of now is where the computer starts to count
        }
    }
    fn toPeer(p: *Pad, b: []const u8) void {
        _ = linux.syscall6(.sendto, @intCast(p.fd), @intFromPtr(b.ptr), b.len, 0, @intFromPtr(&p.peer), 16);
    }
    fn send(p: *Pad, t: i64) void {
        p.sent_at = t;
        if (p.heard == null) return;
        p.seq +%= 1;
        var b: [22]u8 = @splat(0);
        b[0..4].* = "TPS1".*;
        std.mem.writeInt(u16, b[4..6], p.session, .little);
        std.mem.writeInt(u16, b[6..8], p.seq, .little);
        b[8] = p.buttons;
        b[9] = p.taps;
        b[10] = p.mode;
        b[11] = p.holds;
        std.mem.writeInt(u16, b[12..14], p.x, .little);
        std.mem.writeInt(u16, b[14..16], p.y, .little);
        std.mem.writeInt(u16, b[16..18], p.wheel, .little);
        std.mem.writeInt(u32, b[18..22], @truncate(@as(u64, @bitCast(t))), .little);
        p.toPeer(&b);
    }
    fn changed(p: *Pad, t: i64) void {
        p.send(t);
        p.again = 3; // the last message can get lost, and no other one follows it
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
            p.wheel +%= @bitCast(@as(i16, @intCast(steps))); // the page follows the fingers
            p.changed(t);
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
                p.changed(t);
            }
            p.last = .{ x, y };
        } else if (p.down) {
            p.down = false;
            if (!@import("builtin").is_test)
                sys.print("pad: {s} {s} after {d} ms, {d} units\n", .{ if (p.two) "two fingers" else "one finger", if (p.moved or p.scrolled) "slide" else if (p.spent) "hold" else "still", @divTrunc(t - p.down_at, 1000), p.far });
            if (p.two and !p.moved and !p.scrolled and !p.spent and t - p.down_at < 400_000) {
                p.holds +%= 1;
                p.changed(t);
                return true;
            }
            if (!p.two and !p.moved and !p.spent and t - p.down_at < tap_us) {
                p.taps +%= 1;
                p.changed(t);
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
            352, 28 => 1,
            139, 127 => 2,
            103, 108 => {
                p.wheel_dir = if (value == 0) 0 else if (code == 103) 1 else -1;
                if (value == 1) p.turn(t, 350_000);
                return;
            },
            399 => return if (value == 1) p.setMode(0, t),
            400 => return if (value == 1) p.setMode(1, t),
            398 => return if (value == 1) p.setMode(2, t),
            else => return,
        };
        if (value == 1) p.buttons |= bit else if (value == 0) p.buttons &= ~bit;
        p.changed(t);
    }
    fn setMode(p: *Pad, mode: u8, t: i64) void {
        p.mode = mode;
        p.changed(t);
    }
    fn turn(p: *Pad, t: i64, next: i64) void {
        p.wheel +%= @bitCast(@as(i16, @intCast(p.wheel_dir)));
        p.wheel_at = t + next;
        p.changed(t);
    }
    /// True when a finger that is held still makes a right click.
    pub fn step(p: *Pad, t: i64) bool {
        const hold = p.waits() and t - p.down_at >= hold_us;
        if (hold) {
            p.spent = true;
            p.holds +%= 1;
            p.changed(t);
        }
        if (p.wheel_dir != 0 and t >= p.wheel_at) p.turn(t, 60_000);
        if (p.again > 0 and t - p.sent_at >= 30_000) {
            p.send(t);
            p.again -= 1;
        }
        return hold;
    }
    fn waits(p: *const Pad) bool {
        return p.down and !p.two and !p.moved and !p.spent;
    }
    pub fn busy(p: *const Pad) bool {
        return p.again > 0 or p.wheel_dir != 0 or p.waits();
    }
    /// The trackpad closes: no button stays down.
    pub fn release(p: *Pad, t: i64) void {
        p.down = false;
        p.wheel_dir = 0;
        p.buttons = 0;
        p.changed(t);
    }
    /// Reads both fingers from the touch chip: a status byte, then five bytes for each finger. The kernel driver
    /// reports the first one only. Keeps a record in `trace`.
    pub fn second(p: *Pad, bus: ?i32, trace: ?i32, t: i64) bool {
        const Msg = extern struct { addr: u16 = 0x20, flags: u16 = 0, len: u16, buf: [*]u8 };
        var reg = [1]u8{0x15};
        var d: [11]u8 = @splat(0);
        var m = [2]Msg{ .{ .len = 1, .buf = &reg }, .{ .flags = 1, .len = d.len, .buf = &d } };
        var a: extern struct { msgs: [*]Msg, n: u32 } = .{ .msgs = &m, .n = 2 };
        if (!sys.ioctl(bus orelse return false, 0x0707, @intFromPtr(&a))) return false;
        if (trace) |fd| if (p.traced < 20_000) {
            p.traced += 1;
            var b: [64]u8 = undefined;
            sys.write(fd, std.fmt.bufPrint(&b, "{d} {x}\n", .{ @divTrunc(t, 1000), &d }) catch return false);
        };
        return d[0] >> 2 & 3 != 0;
    }
    pub fn draw(p: *const Pad, page: text.Page, t: i64) void {
        const grey = 0xad55;
        @memset(page, 0x10a2);
        const on = p.connected(t);
        text.fill(page, 0, 0, text.W, 40, if (on) 0x2ecd else 0xfd80);
        text.write(page, 8, 6, if (on) "Trackpad" else "No computer", 0);
        const lines = [_][]const u8{ "Tap    left", "Hold   right", "2 taps right", "2 fing scroll" };
        for (lines, 0..) |s, n| text.write(page, 26, 74 + n * 32, s, grey);
        const names = [_][]const u8{ "No delay", "10 ms", "50 ms, losses" };
        const colors = [_]u16{ 0x2ecd, 0xffe0, 0xf9a6 };
        text.fill(page, 0, 250, text.W, 40, colors[p.mode]);
        text.write(page, 8, 256, names[p.mode], 0);
    }
};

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
    try std.testing.expectEqual(-1, @as(i16, @bitCast(p.wheel)));
    _ = p.step(400_000);
    _ = p.step(470_000);
    try std.testing.expectEqual(-3, @as(i16, @bitCast(p.wheel)));
    p.release(500_000);
    _ = p.step(900_000);
    try std.testing.expectEqual(0, p.buttons);
    try std.testing.expectEqual(-3, @as(i16, @bitCast(p.wheel)));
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
