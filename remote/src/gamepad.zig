//! The gamepad: which keys are down, where the fingers are, and how a person holds the
//! remote. tally makes the stick and the buttons from it. A message holds all of it, so a lost one costs
//! nothing once the next one arrives. The remote does not vibrate here: the motion sensor would feel it.
//! Take the message that is due after each call that changes something.
const std = @import("std");
const wire = @import("wire.zig");
const Finger = wire.Finger;
const Newest = @import("pad.zig").Newest;

/// A finger keeps its place here until it lifts.
pub const Fingers = [2]Finger;
pub const none: Fingers = .{ .{}, .{} };

pub const Gamepad = struct {
    out: Newest = .{},
    keys: u16 = 0,
    at: Fingers = none,
    tilt: [3]i32 = @splat(0), // right, up and out, filtered, in 1/16 of a unit of the sensor
    sent: [3]i32 = @splat(0), // the tilt of the last message
    rest: [3]i32 = @splat(0), // the tilt when the remote last moved
    read_at: ?i64 = null,
    settled_at: i64 = 0, // before this, the sensor is not read
    moved_at: i64 = 0, // the last movement, key or finger
    again_until: i64 = 0, // the touch sensor starts again: a finger that is away may come back
    moving: bool = false, // a finger moved after the last message

    /// The filter follows a step to 63% in this time. It is the delay that the filter adds.
    const filter_us = 15_000;
    /// The tap that opens the gamepad vibrates, and the sensor feels it. The first tilt is the centre of the stick.
    const settle_us = 300_000;
    const least_us = 20_000; // between two messages for a movement
    const step = 6; // the least movement for a message, in units of the sensor: about a third of a degree
    const still = 60; // a hand that holds the remote moves it more than this; a table does not

    pub fn open(p: *Gamepad, t: i64) void {
        p.out.shows = true;
        p.read_at = null;
        p.settled_at = t + settle_us;
        p.moved_at = t;
        p.out.changed();
    }
    /// The page is not there any more: no key stays down, and the stick goes to its centre.
    pub fn release(p: *Gamepad) void {
        p.out.shows = false;
        p.keys = 0;
        p.at = none;
        p.tilt = @splat(0);
        p.out.changed();
    }
    /// The state of a key. `bit` is its place between the keys that a gamepad has.
    pub fn key(p: *Gamepad, bit: u4, down: bool, t: i64) void {
        const mask = @as(u16, 1) << bit;
        const keys = if (down) p.keys | mask else p.keys & ~mask;
        if (keys == p.keys) return;
        p.keys = keys;
        p.moved_at = t;
        p.out.changed();
    }
    /// Where the fingers are now. Call it also when nothing changed.
    pub fn touch(p: *Gamepad, now: Fingers, t: i64) void {
        var new = now;
        var lands = false; // or lifts
        for (&new, p.at) |*to, was| {
            if (to.x == 0 and t < p.again_until) to.* = was;
            if ((to.x == 0) != (was.x == 0)) lands = true;
        }
        if (std.meta.eql(new, p.at)) return;
        p.at = new;
        p.moved_at = t;
        // A new finger and a lift go at once. A finger that moves has the pace of the tilt.
        if (lands or t - p.out.sent_at >= least_us) p.out.changed() else p.moving = true;
    }
    /// The touch sensor starts again, because a finger that rests gives no signal. It lets go of the finger
    /// and finds it again. This is no lift, unless the finger stays away.
    pub fn again(p: *Gamepad, t: i64) void {
        p.again_until = t + 300_000;
    }
    /// One reading of the sensor. All 0 is no reading.
    pub fn sensor(p: *Gamepad, v: [3]i32, t: i64) void {
        if (t < p.settled_at or std.mem.allEqual(i32, &v, 0)) return;
        const dt: i32 = @intCast(std.math.clamp(t - (p.read_at orelse t), 0, 1_000_000));
        const first = p.read_at == null;
        p.read_at = t;
        for (&p.tilt, v) |*to, new| {
            const n = std.math.clamp(new, -4096, 4096) * 16;
            to.* = if (first) n else to.* + @as(i32, @intCast(@divTrunc(@as(i64, n - to.*) * dt, dt + filter_us)));
        }
        if (far(p.tilt, p.rest, still)) {
            p.rest = p.tilt;
            p.moved_at = t;
        }
        if (far(p.tilt, p.sent, step) and t - p.out.sent_at >= least_us) p.out.changed();
    }
    fn far(a: [3]i32, b: [3]i32, least: i32) bool {
        for (a, b) |x, y| if (@abs(x - y) >= least * 16) return true;
        return false;
    }
    pub fn tick(p: *Gamepad, t: i64) void {
        if (p.moving and t - p.out.sent_at >= least_us) p.out.changed();
        p.out.step(t);
    }
    /// The message that must go out now.
    pub fn take(p: *Gamepad, t: i64) ?wire.Tilt {
        const seq = p.out.take(t) orelse return null;
        p.sent = p.tilt;
        p.moving = false;
        var v: [3]i10 = undefined;
        for (&v, p.tilt) |*to, x| to.* = @intCast(std.math.clamp(@divTrunc(x, 16 * 4), -512, 511));
        return .{ .seq = @truncate(seq), .keys = p.keys, .one = p.at[0], .two = p.at[1], .tilt = .{ .right = v[0], .up = v[1], .out = v[2] }, .millis = wire.millis(t) };
    }
};

test "the vibration of the tap does not become the centre" {
    var p: Gamepad = .{};
    p.open(0);
    p.sensor(.{ -500, 0, 800 }, 50_000);
    try std.testing.expectEqual(wire.Tilt{ .seq = 1, .millis = 50 }, p.take(50_000).?); // all 0 is not known
    p.sensor(.{ -1000, 0, 0 }, 300_000);
    try std.testing.expectEqual(-250, p.take(300_000).?.tilt.right);
}
test "a key and a finger go out at once, and all goes up at the end" {
    var p: Gamepad = .{};
    p.open(-Gamepad.settle_us);
    p.key(3, true, 0);
    p.key(0, true, 0);
    p.touch(.{ .{}, .{ .x = 2, .y = 9 } }, 0);
    var m = p.take(0).?;
    try std.testing.expectEqual(0b1001, m.keys);
    try std.testing.expectEqual(Finger{ .x = 2, .y = 9 }, m.two);
    try std.testing.expectEqual(null, p.take(0));
    p.key(3, true, 1000); // it was down
    try std.testing.expectEqual(null, p.take(1000));
    p.key(3, false, 1000);
    p.sensor(.{ -1000, 0, 0 }, 1000);
    m = p.take(1000).?;
    try std.testing.expectEqual(1, m.keys);
    try std.testing.expectEqual(-250, m.tilt.right);
    p.release();
    m = p.take(2000).?;
    try std.testing.expectEqual(wire.Tilt{ .seq = 3, .millis = 2 }, m);
}
test "the filter is quick, and the messages have their pace" {
    var p: Gamepad = .{};
    p.open(-Gamepad.settle_us);
    p.sensor(.{ -1000, 0, 0 }, 0);
    _ = p.take(0);
    var t: i64 = 0;
    var n: usize = 0;
    var half_at: i64 = 0;
    while (t < 300_000) {
        t += 10_000;
        p.sensor(.{ 0, -1000, 0 }, t);
        if (half_at == 0 and p.tilt[1] < -500 * 16) half_at = t;
        p.tick(t);
        if (p.take(t) != null) n += 1;
    }
    try std.testing.expect(half_at <= 20_000);
    try std.testing.expect(p.tilt[1] < -990 * 16 and p.tilt[0] > -10 * 16);
    try std.testing.expect(n >= 5 and n <= 15);
}
test "a remote on a table does not move, and one in a hand does" {
    var p: Gamepad = .{};
    p.open(-Gamepad.settle_us);
    var t: i64 = 0;
    while (t < 1_000_000) : (t += 10_000) p.sensor(.{ @intCast(@mod(@divTrunc(t, 10_000), 2) * 16), 0, 1000 }, t);
    try std.testing.expectEqual(0, p.moved_at);
    while (t < 2_000_000) : (t += 10_000) p.sensor(.{ 0, @intCast(@divTrunc(t, 10_000)), 1000 }, t);
    try std.testing.expect(p.moved_at > 1_500_000);
    try std.testing.expectEqual(null, blk: {
        _ = p.take(t);
        p.sensor(@splat(0), t); // the sensor does not answer: the last tilt stays
        break :blk p.take(t);
    });
}
test "a finger that rests stays, also when the touch sensor starts again" {
    var p: Gamepad = .{};
    const two: Fingers = .{ .{ .x = 4 }, .{ .x = 9 } };
    p.touch(two, 0);
    p.again(2_000_000);
    p.touch(none, 2_010_000);
    try std.testing.expectEqual(two, p.at);
    p.touch(two, 2_050_000);
    p.touch(two, 3_000_000);
    try std.testing.expectEqual(two, p.at);
    p.again(4_000_000);
    p.touch(.{ two[0], .{} }, 4_299_000);
    try std.testing.expectEqual(two, p.at);
    p.touch(.{ two[0], .{} }, 4_300_000); // the other one stayed away
    try std.testing.expectEqual(Fingers{ two[0], .{} }, p.at);
    p.touch(none, 5_010_000);
    try std.testing.expectEqual(none, p.at);
}
test "a finger that moves has the pace of the tilt, and its last place goes out" {
    var p: Gamepad = .{};
    p.open(-Gamepad.settle_us);
    var n: usize = 0;
    var last: Finger = .{};
    var t: i64 = 100_000;
    for (1..51) |x| {
        p.touch(.{ .{ .x = @intCast(x) }, .{} }, t);
        p.tick(t);
        if (p.take(t)) |m| {
            n += 1;
            last = m.one;
        }
        t += 5_000;
    }
    while (t < 400_000) : (t += 5_000) {
        p.tick(t);
        if (p.take(t)) |m| last = m.one;
    }
    try std.testing.expect(n >= 10 and n <= 15);
    try std.testing.expectEqual(Finger{ .x = 50 }, last);
}
