//! The fingers on the screen, for all that use them: none, one or two, and each keeps its place in `fingers` until it lifts.
//! The kernel driver tells only the first finger, so its events are the bell: after them, and then every 14 ms while
//! a finger is down, this reads both from the chip. If the chip does not answer, the first finger still works.
const std = @import("std");
const sys = @import("sys.zig");

/// In units of the sensor, about 21 for each millimetre, from the top left.
pub const Place = struct { x: i32, y: i32 };
pub const Fingers = [2]?Place;
pub const none: Fingers = .{ null, null };
/// A report of the chip: a status byte, then five bytes for each finger.
pub const Report = [11]u8;

pub const star = 364;
pub const home = 102;

pub const Touch = struct {
    max: [2]i32, // of the screen
    bus: ?i32 = null,
    file: ?i32 = null, // of a test, in place of the chip

    at: Fingers = none, // on the screen
    there: [2]bool = .{ false, false }, // on the sensor, as the chip told last
    beside: [2]bool = .{ false, false }, // it came down on Star or Home, or between them: it is no touch of the screen
    ignored: [2]bool = .{ false, false }, // until it lifts
    key: ?u16 = null, // Star or Home under the second finger. The driver tells the one under the first.
    contact: bool = false, // as the driver tells
    raw: [2]i32 = .{ 0, 0 },
    fails: u8 = 0,
    read_at: i64 = 0,
    lost_at: i64 = -1_000_000,
    lost_from: Place = .{ .x = 0, .y = 0 },

    /// The chip makes a report each 12.6 ms. A finger that moves rings the bell, so this is only for one that does not.
    const read_us = 14_000;
    const most_fails = 3;
    const silent_us = 1_000_000; // then it is asked less: each question can take long
    const fuzz = 3; // as the driver has it: a finger that rests does not move

    /// The fingers that count.
    pub fn fingers(s: *const Touch) Fingers {
        var now = s.at;
        for (&now, s.ignored) |*f, ignored| if (ignored) {
            f.* = null;
        };
        return now;
    }
    /// A finger is on the sensor, also one that is ignored.
    pub fn down(s: *const Touch) bool {
        return s.at[0] != null or s.at[1] != null or s.seen();
    }
    /// The chip itself tells that a finger is there.
    pub fn seen(s: *const Touch) bool {
        return s.there[0] or s.there[1];
    }
    /// The fingers that are down do nothing until they lift.
    pub fn ignore(s: *Touch) void {
        for (&s.ignored, s.at, s.there) |*i, at, there| if (at != null or there) {
            i.* = true;
        };
    }
    /// The chip is silent, and so is the driver, which lost the lift or only has a finger that rests. The driver
    /// starts again and can find the same finger.
    pub fn lost(s: *Touch, t: i64) void {
        s.ignore();
        s.lost_at = t;
        s.lost_from = .{ .x = s.raw[0], .y = s.raw[1] };
    }
    /// The second finger goes, and this is not its lift: `chip` gave false.
    pub fn forget(s: *Touch) void {
        s.lift(1);
    }
    /// The time until the next reading, in microseconds.
    pub fn wait(s: *const Touch, t: i64) i64 {
        return @max(s.read_at + @as(i64, if (s.fails < most_fails) read_us else silent_us) - t, 0);
    }
    /// The chip must be read now.
    pub fn due(s: *const Touch, bell: bool, t: i64) bool {
        return (bell and s.fails < most_fails) or (s.down() and s.wait(t) == 0);
    }

    /// The end of one report of the driver.
    pub fn driver(s: *Touch, t: i64) void {
        if (!s.contact) return s.lift(0);
        const near = @abs(s.raw[0] - s.lost_from.x) + @abs(s.raw[1] - s.lost_from.y) < 84; // 4 mm
        if (s.at[0] == null and near and t - s.lost_at < 300_000) s.ignored[0] = true;
        s.beside[0] = false;
        s.at[0] = .{ .x = s.raw[0], .y = s.raw[1] };
    }
    /// One reading of the chip. `bell`: the driver gave events just now. They can have more than the chip: a tap that is
    /// over. So they win for the first finger. False if the chip
    /// does not answer any more, and had the second finger: call `forget`.
    pub fn chip(s: *Touch, report: ?Report, bell: bool, t: i64) bool {
        s.read_at = t;
        const d = report orelse {
            s.fails +|= 1;
            if (s.fails < most_fails) return true;
            s.there = .{ false, false };
            s.key = null;
            return s.at[1] == null;
        };
        s.fails = 0;
        for (0..2) |n| s.one(n, place(d, n), bell and n == 0);
        return true;
    }
    fn one(s: *Touch, n: usize, sensor: ?[2]i32, bell: bool) void {
        const p = sensor orelse {
            s.there[n] = false;
            s.beside[n] = false;
            if (!bell or s.at[n] == null) s.lift(n);
            return;
        };
        const lands = !s.there[n];
        s.there[n] = true;
        const y = s.max[1] - p[1]; // the chip counts from the lower edge, and goes on over Star and Home
        if (lands and s.at[n] == null and y < -10) {
            s.beside[n] = true;
            if (n == 1 and (p[0] < 360 or p[0] > 380)) s.key = if (p[0] < 360) star else home;
        }
        if (bell or s.beside[n]) return;
        const was = s.at[n];
        if (y < -10 or (y < 0 and was == null)) return s.gone(n);
        const new: Place = .{ .x = p[0], .y = @max(y, 0) };
        if (was) |w| if (@abs(w.x - new.x) <= fuzz and @abs(w.y - new.y) <= fuzz) return;
        s.at[n] = new;
    }
    /// The finger left the screen, but it can still be on the sensor.
    fn gone(s: *Touch, n: usize) void {
        s.at[n] = null;
        s.beside[n] = true;
    }
    fn lift(s: *Touch, n: usize) void {
        s.at[n] = null;
        s.ignored[n] = false;
        if (n == 1) s.key = null;
    }
    /// What the chip has for one finger: 12 bits for each number, as the kernel driver reads them.
    fn place(d: Report, n: usize) ?[2]i32 {
        if (d[0] >> @intCast(2 * n) & 3 == 0) return null;
        const f = d[1 + 5 * n ..][0..3];
        return .{ @as(i32, f[0]) << 4 | (f[2] & 15), @as(i32, f[1]) << 4 | (f[2] >> 4) };
    }
    /// Null if the chip does not answer.
    pub fn read(s: *const Touch) ?Report {
        const fd = s.file orelse return ask(s.bus);
        var d: Report = undefined;
        return if (sys.readStart(fd, &d) == d.len) d else null;
    }
};

/// Asks the chip on this bus. Null if it does not answer.
pub fn ask(bus: ?i32) ?Report {
    var reg = [1]u8{0x15};
    var d: Report = @splat(0);
    var m = [2]sys.I2c{ .{ .addr = 0x20, .len = 1, .buf = &reg }, .{ .addr = 0x20, .flags = 1, .len = d.len, .buf = &d } };
    return if (sys.i2c(bus orelse return null, &m)) d else null;
}

const testing = std.testing;

/// A report with the fingers at these places, from the top left.
fn reportOf(places: Fingers) Report {
    var d: Report = @splat(0);
    for (places, 0..) |p, n| if (p) |f| {
        const y: u32 = @intCast(1009 - f.y);
        const x: u32 = @intCast(f.x);
        d[0] |= @as(u8, 1) << @intCast(2 * n);
        d[1 + 5 * n ..][0..3].* = .{ @intCast(x >> 4), @intCast(y >> 4), @intCast((y << 4 & 0xf0) | (x & 15)) };
    };
    return d;
}
const Rig = struct {
    s: Touch = .{ .max = .{ 782, 1009 } },
    /// The driver tells the first finger, and the chip has both.
    fn bell(r: *Rig, places: Fingers, t: i64) !void {
        r.s.contact = places[0] != null;
        if (places[0]) |p| r.s.raw = .{ p.x, p.y };
        r.s.driver(t);
        try testing.expect(r.s.chip(reportOf(places), true, t));
    }
    fn has(r: *const Rig, want: Fingers) !void {
        try testing.expect(std.meta.eql(want, r.s.fingers()));
    }
    fn look(r: *Rig, places: Fingers, t: i64) !void {
        try testing.expect(r.s.chip(reportOf(places), false, t));
    }
};
const a: Place = .{ .x = 300, .y = 200 };
const b: Place = .{ .x = 600, .y = 900 };

test "the two fingers of a report" {
    const d = Report{ 0b0100, 0xff, 0xff, 0xff, 0, 0, 0x12, 0x34, 0x65, 0x11, 0x40 };
    try testing.expectEqual(null, Touch.place(d, 0));
    try testing.expectEqual([2]i32{ 0x125, 0x346 }, Touch.place(d, 1).?);
}
test "each finger keeps its place in the list until it lifts" {
    var r: Rig = .{};
    try r.bell(.{ a, null }, 0);
    try r.look(.{ a, b }, 14_000);
    try r.has(Fingers{ a, b });
    try r.bell(.{ null, b }, 28_000);
    try r.has(Fingers{ null, b });
    try testing.expect(r.s.down());
    try r.look(.{ null, .{ .x = 602, .y = 898 } }, 42_000); // it rests
    try r.has(Fingers{ null, b });
    try r.look(none, 56_000);
    try testing.expect(!r.s.down());
}
test "a tap that is over before the chip is read is still a tap" {
    var r: Rig = .{};
    r.s.contact = true;
    r.s.raw = .{ a.x, a.y };
    r.s.driver(0);
    try testing.expect(r.s.chip(reportOf(none), true, 0));
    try r.has(Fingers{ a, null });
    r.s.contact = false;
    r.s.driver(0);
    try r.has(none);
}
test "the chip tells a lift that the driver missed" {
    var r: Rig = .{};
    try r.bell(.{ a, null }, 0);
    try r.look(none, 14_000);
    try r.has(none);
    try testing.expect(!r.s.down());
}
test "an ignored finger stays so until it lifts, and the other one works" {
    var r: Rig = .{};
    try r.bell(.{ a, null }, 0);
    r.s.ignore();
    try r.has(none);
    try r.look(.{ a, b }, 14_000);
    try r.has(Fingers{ null, b });
    try r.bell(.{ null, b }, 28_000);
    try r.bell(.{ a, b }, 42_000);
    try r.has(Fingers{ a, b });
}
test "Star and Home are keys, and a finger that slides from them is no touch" {
    var r: Rig = .{};
    const on_home: Place = .{ .x = 700, .y = -80 };
    const on_star: Place = .{ .x = 100, .y = -80 };
    try r.bell(.{ a, null }, 0);
    try r.look(.{ a, on_home }, 14_000);
    try testing.expectEqual(home, r.s.key);
    try r.look(.{ a, b }, 28_000);
    try r.has(Fingers{ a, null });
    try testing.expectEqual(home, r.s.key);
    try r.look(.{ a, null }, 42_000);
    try testing.expectEqual(null, r.s.key);
    try r.look(.{ a, on_star }, 56_000);
    try testing.expectEqual(star, r.s.key);
    try r.look(.{ null, null }, 70_000);
    try r.look(.{ null, b }, 84_000);
    try r.look(.{ null, on_home }, 98_000); // it slides off the screen: no key
    try testing.expectEqual(null, r.s.key);
    try r.has(none);
    // The first finger on Star: the driver gives the key.
    try r.look(none, 112_000);
    try testing.expect(r.s.chip(reportOf(.{ on_star, null }), true, 126_000));
    try r.look(.{ a, null }, 140_000);
    try r.has(none);
    try testing.expectEqual(null, r.s.key);
}
test "without the chip, the first finger works, and the second one is lost" {
    var r: Rig = .{};
    try r.bell(.{ a, null }, 0);
    try r.look(.{ a, b }, 14_000);
    try testing.expect(r.s.chip(null, false, 28_000)); // one bad reading changes nothing
    try testing.expect(r.s.chip(null, false, 42_000));
    try r.has(Fingers{ a, b });
    try testing.expect(!r.s.chip(null, false, 56_000));
    r.s.forget();
    try r.has(Fingers{ a, null });
    r.s.raw = .{ b.x, b.y };
    r.s.driver(60_000);
    try testing.expect(r.s.chip(null, true, 60_000));
    try r.has(Fingers{ b, null });
    try testing.expect(!r.s.due(true, 61_000) and !r.s.due(false, 200_000) and r.s.due(false, 1_100_000));
    // The driver starts again and finds the same finger.
    r.s.lost(2_000_000);
    r.s.contact = false;
    r.s.driver(2_010_000);
    r.s.contact = true;
    r.s.driver(2_050_000);
    try r.has(none);
}
