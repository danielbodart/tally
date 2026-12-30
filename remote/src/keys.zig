//! What the hard keys do, by the key table of tally. If tally answers, a key is an event. If tally is gone, a
//! key is its infrared code. It is never both. No I/O: `next` gives what to do.
const std = @import("std");
const wire = @import("wire.zig");
const State = @import("link.zig").State;

pub const info = 358;
const info_us = 500_000;
const first_repeat_us = 350_000;
const repeat_us = 100_000;

pub const Action = union(enum) {
    event: struct { kind: wire.Kind, code: u16, at: i64 },
    infrared: wire.Key,
    infrared_up,
    info, // the info screen
    refused, // the key does nothing now
};

pub const Keys = struct {
    held: ?Held = null, // one key at a time: another one ends it
    late: [4]Late = undefined, // short presses that wait for the state of tally
    lates: usize = 0,
    out: [16]Action = undefined,
    outs: usize = 0,

    const Way = enum { none, tally, infrared };
    const Held = struct { key: wire.Key, at: i64, pending: bool, way: Way = .none, repeat_at: i64 = 0 };
    const Late = struct { key: wire.Key, at: i64, up: bool };

    fn add(k: *Keys, a: Action) void {
        if (k.outs == k.out.len) return;
        k.out[k.outs] = a;
        k.outs += 1;
    }
    pub fn next(k: *Keys) ?Action {
        if (k.outs == 0) return null;
        const a = k.out[0];
        k.outs -= 1;
        std.mem.copyForwards(Action, k.out[0..k.outs], k.out[1..][0..k.outs]);
        return a;
    }
    /// `step` has something to do soon.
    pub fn busy(k: *const Keys) bool {
        return k.lates > 0 or if (k.held) |h| h.pending or (h.way == .tally and h.key.flags.repeats) else false;
    }

    pub fn down(k: *Keys, code: u16, entry: ?wire.Key, state: State, t: i64) void {
        if (k.held) |h| k.up(h.key.code, state, t);
        if (code == info and (entry == null or state == .gone)) return k.add(.info);
        const key = entry orelse return k.add(.refused);
        // A key with a hold waits for its end: the short press comes when it goes up.
        k.held = .{ .key = key, .at = t, .pending = key.flags.long or code == info };
        if (!k.held.?.pending) k.held.?.way = k.short(key, state, t, false);
    }
    pub fn up(k: *Keys, code: u16, state: State, t: i64) void {
        const h = k.held orelse return;
        if (h.key.code != code) return;
        k.held = null;
        const way = if (h.pending) k.short(h.key, state, h.at, true) else h.way;
        // A press that still waits gets its end after it.
        for (k.late[0..k.lates]) |*l| if (l.key.code == code) {
            l.up = true;
        };
        k.end(h.key, way, t);
    }
    fn end(k: *Keys, key: wire.Key, way: Way, t: i64) void {
        switch (way) {
            .none => {},
            .tally => if (key.flags.repeats) k.add(.{ .event = .{ .kind = .key_release, .code = key.code, .at = t } }),
            .infrared => k.add(.infrared_up),
        }
    }
    fn short(k: *Keys, key: wire.Key, state: State, at: i64, is_up: bool) Way {
        switch (state) {
            .waiting => if (k.lates < k.late.len) {
                k.late[k.lates] = .{ .key = key, .at = at, .up = is_up };
                k.lates += 1;
            },
            .ok => {
                if (key.flags.short) k.add(.{ .event = .{ .kind = .key_press, .code = key.code, .at = at } });
                return .tally;
            },
            .gone => {
                if (key.protocol != .none) {
                    k.add(.{ .infrared = key });
                    return .infrared;
                }
                k.add(.refused);
            },
        }
        return .none;
    }
    pub fn step(k: *Keys, state: State, t: i64) void {
        if (state != .waiting) {
            for (k.late[0..k.lates]) |l| {
                const way = k.short(l.key, state, l.at, false);
                if (l.up) {
                    k.end(l.key, way, t);
                } else if (k.held) |*h| if (h.key.code == l.key.code) {
                    h.way = way;
                };
            }
            k.lates = 0;
        }
        const h = if (k.held) |*h| h else return;
        const is_info = h.key.code == info;
        if (h.pending and t - h.at >= if (is_info) info_us else @as(i64, h.key.hold) * 20_000) {
            h.pending = false;
            if (is_info) return k.add(.info);
            if (state != .ok) return k.add(.refused);
            k.add(.{ .event = .{ .kind = .key_hold, .code = h.key.code, .at = t } });
            h.way = .tally;
        }
        if (h.way != .tally or !h.key.flags.repeats or is_info) return;
        if (h.repeat_at == 0) h.repeat_at = t + first_repeat_us;
        if (t < h.repeat_at) return;
        h.repeat_at = t + repeat_us;
        if (state == .ok) k.add(.{ .event = .{ .kind = .key_repeat, .code = h.key.code, .at = t } });
    }
};

const testing = std.testing;
const up_key: wire.Key = .{ .code = 103, .flags = .{ .short = true, .repeats = true }, .protocol = .sky, .frames = 3, .signal = 1 };
const skip_key: wire.Key = .{ .code = 159, .flags = .{ .short = true, .long = true }, .hold = 25 };

/// What the keys did, as short words.
fn expect(k: *Keys, want: []const u8) !void {
    var b: [300]u8 = undefined;
    var n: usize = 0;
    while (k.next()) |a| {
        const s = switch (a) {
            .event => |e| try std.fmt.bufPrint(b[n..], "{s} {d}, ", .{ @tagName(e.kind), e.code }),
            .infrared => |key| try std.fmt.bufPrint(b[n..], "infrared {d}, ", .{key.code}),
            else => try std.fmt.bufPrint(b[n..], "{s}, ", .{@tagName(a)}),
        };
        n += s.len;
    }
    try testing.expectEqualStrings(want, b[0..n -| 2]);
}
fn hold(k: *Keys, state: State, from: i64, to: i64) void {
    var t = from;
    while (t < to) : (t += 10_000) k.step(state, t);
}
test "tally answers: a press, its repeats and its end" {
    var k: Keys = .{};
    k.down(103, up_key, .ok, 0);
    try expect(&k, "key_press 103");
    hold(&k, .ok, 0, 560_000);
    k.up(103, .ok, 560_000);
    try expect(&k, "key_repeat 103, key_repeat 103, key_repeat 103, key_release 103");
}
test "tally is gone: the infrared code only, and nothing for a key without one" {
    var k: Keys = .{};
    k.down(103, up_key, .gone, 0);
    hold(&k, .gone, 0, 500_000);
    hold(&k, .ok, 500_000, 1_000_000); // tally comes back during the press
    k.up(103, .ok, 1_000_000);
    try expect(&k, "infrared 103, infrared_up");
    k.down(159, skip_key, .gone, 0);
    k.up(159, .gone, 100_000);
    k.down(1, null, .ok, 0);
    try expect(&k, "refused, refused");
}
test "tally goes during a press: no infrared" {
    var k: Keys = .{};
    k.down(103, up_key, .ok, 0);
    hold(&k, .gone, 0, 900_000);
    k.up(103, .gone, 900_000);
    try expect(&k, "key_press 103, key_release 103");
}
test "a short press comes at its end, and a hold after its time" {
    var k: Keys = .{};
    k.down(159, skip_key, .ok, 0);
    hold(&k, .ok, 0, 200_000);
    try expect(&k, "");
    k.up(159, .ok, 200_000);
    try expect(&k, "key_press 159");
    k.down(159, skip_key, .ok, 0);
    hold(&k, .ok, 0, 800_000);
    k.up(159, .ok, 800_000);
    try expect(&k, "key_hold 159");
}
test "after a wake a press waits for tally, also when it already ended" {
    for ([_]State{ .ok, .gone }, [_][]const u8{ "key_press 103, key_release 103", "infrared 103, infrared_up" }) |state, want| {
        for ([_]bool{ false, true }) |ends_first| {
            var k: Keys = .{};
            k.down(103, up_key, .waiting, 0);
            hold(&k, .waiting, 0, 80_000);
            try expect(&k, "");
            if (ends_first) k.up(103, .waiting, 80_000);
            hold(&k, state, 80_000, 100_000);
            if (!ends_first) k.up(103, state, 120_000);
            try expect(&k, want);
        }
    }
}
test "Info opens the info screen at once, or with a hold if tally uses the key" {
    var k: Keys = .{};
    k.down(info, null, .ok, 0);
    k.up(info, .ok, 100_000);
    try expect(&k, "info");
    const entry: wire.Key = .{ .code = info, .flags = .{ .short = true } };
    k.down(info, entry, .gone, 0);
    k.up(info, .gone, 100_000);
    try expect(&k, "info");
    k.down(info, entry, .ok, 0);
    hold(&k, .ok, 0, 400_000);
    k.up(info, .ok, 400_000);
    try expect(&k, "key_press 358");
    k.down(info, entry, .ok, 0);
    hold(&k, .ok, 0, 700_000);
    k.up(info, .ok, 700_000);
    try expect(&k, "info");
}
test "a second key ends the first one" {
    var k: Keys = .{};
    k.down(103, up_key, .ok, 0);
    k.down(159, skip_key, .ok, 50_000);
    k.up(103, .ok, 60_000);
    k.up(159, .ok, 90_000);
    try expect(&k, "key_press 103, key_release 103, key_press 159");
}
