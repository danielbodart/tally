//! Infrared codes for the remote's transmitter, /dev/ir. The driver shifts out a bit pattern:
//! each carrier period is a few bits, some of them 1 in a mark (light) and all 0 in a space.
const std = @import("std");
const sys = @import("sys.zig");
const wire = @import("wire.zig");

pub const Code = union(enum) {
    /// RC6 mode 6 with 28 bits: the Sky Stream puck.
    sky: u28,
    /// Sony SIRC with 12 bits: a 7-bit command for device 1, a television.
    sony: u7,

    /// The code in an entry of the key table. Null if this program does not know it.
    pub fn of(key: wire.Key) ?Code {
        return switch (key.protocol) {
            .sky => .{ .sky = std.math.cast(u28, key.signal) orelse return null },
            .sony => .{ .sony = std.math.cast(u7, key.signal) orelse return null },
            else => null,
        };
    }
};

/// Marks and spaces in microseconds: a mark first, then a space, and so on.
pub const Pulses = struct {
    us: [96]u16 = undefined,
    len: usize = 0,

    fn add(p: *Pulses, mark: bool, us: u16) void {
        if (p.len % 2 == @intFromBool(!mark)) {
            p.us[p.len] = us;
            p.len += 1;
        } else p.us[p.len - 1] += us;
    }
};

pub fn pulses(code: Code) Pulses {
    var p: Pulses = .{};
    switch (code) {
        .sky => |v| {
            const t = 444;
            p.add(true, 6 * t);
            p.add(false, 2 * t);
            // The start bit 1, the mode 6 (110), the toggle bit 0 at double width, then the code.
            for ([_]bool{ true, true, true, false }) |b| bit(&p, b, t);
            bit(&p, false, 2 * t);
            var i: u5 = 28;
            while (i > 0) {
                i -= 1;
                bit(&p, v >> i & 1 == 1, t);
            }
        },
        .sony => |v| {
            p.add(true, 2400);
            p.add(false, 600);
            const bits: u12 = @as(u12, 1) << 7 | v;
            for (0..12) |i| {
                p.add(true, if (bits >> @intCast(i) & 1 == 1) 1200 else 600);
                p.add(false, 600);
            }
        },
    }
    return p;
}
/// RC6: 1 is a mark and then a space, 0 is the reverse.
fn bit(p: *Pulses, one: bool, t: u16) void {
    p.add(one, t);
    p.add(!one, t);
}

/// How the driver makes a carrier: the value for its clock, and the bits in one carrier period.
/// The search is the one that Logitech's software uses (Harmony-NG, remote_ir_pulse_bits).
pub const Carrier = struct {
    hz: u32,
    clock: u32,
    bits: u32,

    pub fn of(hz: u32) Carrier {
        const period = 1_000_000_000 / hz;
        const want = 1_000_000_000 / period;
        var best: Carrier = .{ .hz = hz, .clock = 0, .bits = 0 };
        var best_err: u32 = std.math.maxInt(u32);
        var n: u32 = 2;
        while (n <= 72) : (n += 2) {
            const bit_ns = (period + n - 1) / n;
            const word_hz = 31_250_000 / bit_ns;
            const div = (149_999_999 + word_hz) / (32 * word_hz);
            if (div == 0 or div > 255 or 150_000_000 / div > 1_200_000) continue;
            const got = 150_000_000 / div / n;
            const err = @max(got, want) - @min(got, want);
            if (err < best_err) {
                best_err = err;
                best = .{ .hz = hz, .clock = word_hz, .bits = n };
            }
        }
        return best;
    }
};
const sky_carrier: Carrier = .of(36_000);
const sony_carrier: Carrier = .of(40_000);

pub fn carrier(code: Code) Carrier {
    return switch (code) {
        .sky => sky_carrier,
        .sony => sony_carrier,
    };
}
/// The time from the start of one frame to the next.
pub fn frameUs(code: Code) u32 {
    return switch (code) {
        .sky => 100_000,
        .sony => 45_000,
    };
}

pub const max_frame = 16 * 1024;
pub const max_frames = 5; // in one press

/// The bit pattern of one frame with the silence after it, in whole 32-bit words.
pub fn pattern(code: Code, buf: *[max_frame]u8) []const u8 {
    const c = carrier(code);
    const p = pulses(code);
    const on = (c.bits * 33 + 99) / 100;
    const cycles = @as(u64, frameUs(code)) * c.hz / 1_000_000;
    const len: usize = @intCast((cycles * c.bits + 31) / 32 * 4);
    @memset(buf[0..len], 0);
    var us: u64 = 0;
    for (p.us[0..p.len], 0..) |d, i| {
        const from = (us * c.hz + 500_000) / 1_000_000;
        us += d;
        const to = (us * c.hz + 500_000) / 1_000_000;
        if (i % 2 == 0) for (@intCast(from)..@intCast(to)) |cycle| {
            for (cycle * c.bits..cycle * c.bits + on) |b| buf[b >> 3] |= @as(u8, 0x80) >> @intCast(b & 7);
        };
    }
    return buf[0..len];
}

var frame: [max_frame]u8 = @splat(0);
var out: [max_frame * max_frames]u8 = @splat(0);

/// Sends codes one transfer at a time. The driver of Linux 6.18 can stop between two chained transfers
/// (Harmony-NG issue 786), so nothing is written while it sends: later presses wait in a queue.
pub const Sender = struct {
    fd: i32,
    clock: u32 = 0,
    code: Code = .{ .sky = 0 }, // the last one started
    held: bool = false, // the last press repeats until the release
    repeats: u32 = 0,
    queue: [4]Job = @splat(.{ .code = .{ .sky = 0 }, .frames = 0 }),
    queued: usize = 0,
    /// When the driver has sent all that it has.
    idle_at: i64 = 0,

    const Job = struct { code: Code, frames: u8 };
    pub const Result = enum { sent, queued, busy, failed };

    pub fn press(s: *Sender, code: Code, frames: u8, repeat: bool, t: i64) Result {
        if (s.queued == s.queue.len) return .busy;
        std.debug.assert(frames <= max_frames);
        s.held = repeat;
        s.repeats = 0;
        if (s.queued == 0 and t >= s.idle_at) return if (s.start(.{ .code = code, .frames = frames }, false)) .sent else .failed;
        s.queue[s.queued] = .{ .code = code, .frames = frames };
        s.queued += 1;
        return .queued;
    }
    pub fn release(s: *Sender) void {
        if (s.held and s.repeats > 0) sys.print("infrared: held, {d} more frames\n", .{s.repeats});
        s.held = false;
    }
    /// Something waits to be sent. Then call `step` often.
    pub fn active(s: *const Sender) bool {
        return s.held or s.queued > 0;
    }
    pub fn step(s: *Sender, t: i64) void {
        if (!s.active() or t < s.idle_at) return;
        const ok = if (s.queued > 0) next: {
            const job = s.queue[0];
            s.queued -= 1;
            std.mem.copyForwards(Job, s.queue[0..s.queued], s.queue[1..][0..s.queued]);
            break :next s.start(job, false);
        } else more: {
            s.repeats += 1;
            break :more s.start(.{ .code = s.code, .frames = 1 }, true);
        };
        if (!ok) {
            sys.print("infrared: a later part failed\n", .{});
            s.held = false;
            s.queued = 0;
        }
    }
    fn start(s: *Sender, job: Job, again: bool) bool {
        _ = sys.ioctl(s.fd, 0x40044e22, 0); // wait until the driver is idle
        s.code = job.code;
        var ok = true;
        const clock = carrier(job.code).clock;
        if (clock != s.clock) {
            ok = sys.control(s.fd, 0x40044e20, clock);
            s.clock = clock;
        }
        const one = pattern(job.code, &frame);
        // The start takes about 20 ms. A repeat leaves out that part of the silence at its end.
        const len = if (again and job.code == .sky) one.len * 4 / 5 / 4 * 4 else one.len;
        for (0..job.frames) |i| @memcpy(out[i * len ..][0..len], one[0..len]);
        const t = sys.now();
        ok = sys.writeAll(s.fd, out[0 .. len * job.frames]) and ok;
        ok = sys.control(s.fd, 0x40044e21, 0) and ok;
        // Linux 6.18 comes back 25 ms after the light starts, Logitech's kernel before it.
        s.idle_at = @max(t + 15_000, sys.now() - 25_000) + @as(i64, frameUs(job.code)) * job.frames;
        if (len < one.len) s.idle_at -= 20_000;
        return ok;
    }
    pub fn finish(s: *Sender) void {
        s.held = false;
        _ = sys.ioctl(s.fd, 0x40044e22, 0);
    }
};

fn expectCapture(comptime file: []const u8, code: u28) !void {
    const p = pulses(.{ .sky = code });
    var it = std.mem.tokenizeAny(u8, @embedFile("testdata/" ++ file), " \n");
    var n: usize = 0;
    while (it.next()) |w| : (n += 1) {
        if (n >= p.len) break;
        const got = try std.fmt.parseInt(i32, w, 10);
        try std.testing.expectEqual(n % 2 == 0, got > 0);
        // A receiver stretches the marks. Half a time unit is 222 us, so 150 us still tells the codes apart.
        try std.testing.expect(@abs(@as(i32, @intCast(@abs(got))) - p.us[n]) <= 150);
    }
    // The last space has no end in a capture.
    try std.testing.expect(n == p.len or n + 1 == p.len);
}
test "the pulses match the captures of the real Sky remote" {
    try expectCapture("power.txt", 0x0081A0C);
    try expectCapture("play-pause.txt", 0x008163E);
    try expectCapture("up.txt", 0x0081658);
    try expectCapture("ok.txt", 0x008165C);
    try expectCapture("back.txt", 0x0081683);
    try expectCapture("1.txt", 0x0081601);
}
test "a wrong code does not match a capture" {
    try std.testing.expect(std.meta.isError(expectCapture("up.txt", 0x0081659)));
}
test "the codes of the key table" {
    try std.testing.expectEqual(Code{ .sky = 0x81683 }, Code.of(.{ .code = 1, .protocol = .sky, .signal = 0x81683 }).?);
    try std.testing.expectEqual(Code{ .sony = 0x12 }, Code.of(.{ .code = 1, .protocol = .sony, .signal = 0x12 }).?);
    try std.testing.expectEqual(null, Code.of(.{ .code = 1, .protocol = .sony, .signal = 128 }));
    try std.testing.expectEqual(null, Code.of(.{ .code = 1, .protocol = @enumFromInt(9), .signal = 1 }));
}
test "Sony volume up" {
    const p = pulses(.{ .sony = 0x12 });
    try std.testing.expectEqualSlices(u16, &.{ 2400, 600, 600, 600, 1200, 600, 600, 600, 600, 600, 1200 }, p.us[0..11]);
    try std.testing.expectEqual(26, p.len);
}
test "the carriers are within 1 percent" {
    for ([_]Carrier{ sky_carrier, sony_carrier }) |c| {
        const div = (149_999_999 + c.clock) / (32 * c.clock);
        const hz = 150_000_000 / div / c.bits;
        try std.testing.expect(@abs(@as(i32, @intCast(hz)) - @as(i32, @intCast(c.hz))) * 100 <= c.hz);
    }
}
test "a repeat keeps the whole code" {
    var buf: [max_frame]u8 = undefined;
    const b = pattern(.{ .sky = 0x0081659 }, &buf);
    try std.testing.expect(std.mem.allEqual(u8, b[b.len * 7 / 10 ..], 0));
}
test "a frame ends in silence" {
    var buf: [max_frame]u8 = undefined;
    for ([_]Code{ .{ .sky = 0x0081A0C }, .{ .sony = 0x14 } }) |c| {
        const b = pattern(c, &buf);
        try std.testing.expectEqual(0, b.len % 4);
        try std.testing.expect(std.mem.allEqual(u8, b[b.len - 512 ..], 0));
    }
}
