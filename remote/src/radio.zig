//! The way to tally: the USB cable while it is there, else the radio of the remote (/dev/rfspi).
//! `Net` sits below the encryption (secure.zig) and tells the way of each frame, because only the cable may give a
//! key. The radio stays closed until tally allows it. docs/harmony-remote.md ("The radio") has the facts and their sources.
//!
//! The device of the radio takes and gives one whole frame, and it blocks: a write can take a second, and `poll`
//! says always that it is ready. So two small processes sit between it and the program, which is one loop.
const std = @import("std");
const linux = std.os.linux;
const sys = @import("sys.zig");
const Secure = @import("secure.zig").Secure;

const ms = 1000;
const second = 1000 * ms;
const cable_us = 2500 * ms; // the cable is the first choice for this time after its last frame, also in internal/radio
const silence_us = 1500 * ms; // after it, the dongle looks for the remote on all channels
const again_us = 2 * second; // between two pulses while the link is lost
const answer_us = 40 * ms; // an answer that takes longer needs a question
const ask_us = 15 * ms; // between two questions
const ask_tries = 5; // for the pairing, one each second
const flash_us = 60 * second; // the least time between two writes to flash that the cable asks for: it has no check
const reopen_us = 60 * second; // after a device that is not there, or that does not answer
const pair_tries = 30; // one each second
const clear_tries = 3;

pub const max_frame = 27; // one byte of the 28 is the header

const Raw = [28]u8;
/// internal/radio/frame.go tells what the bytes are.
fn pack(frame: []const u8, tool: bool) ?Raw {
    if (frame.len > max_frame) return null;
    var out: Raw = @splat(0);
    out[0] = if (tool) 0x51 else 0x50;
    @memcpy(out[1..][0..frame.len], frame);
    if (frame.len < max_frame) {
        out[0] |= 8;
        out[27] = @intCast(frame.len);
    }
    return out;
}
const Unpacked = struct { frame: []const u8, tool: bool };
fn unpack(in: *const Raw) ?Unpacked {
    const tool = in[0] & 1 != 0;
    if (in[0] & 0xfe == 0x50) return .{ .frame = in[1..], .tool = tool };
    if (in[0] & 0xfe == 0x58 and in[27] < max_frame) return .{ .frame = in[1..][0..in[27]], .tool = tool };
    return null;
}

// The modes of the radio of the remote.
const normal = 0x20; // it gets a frame only in the answer to a frame that it sends
const transfer = 0x30; // it asks for the next frame by itself

pub const State = enum(u8) { none, unknown, unpaired, pairing, paired, failed };

pub const Radio = struct {
    fd: i32 = -1, // to the two processes. -1: no radio
    reader: i32 = 0, // the process that waits for the device
    state: State = .none,
    hub: [4]u8 = @splat(0), // the one that the radio is paired with
    own: [4]u8 = @splat(0),
    slot: u8 = 1,
    up: bool = false,
    mode: u8 = 0, // 0: not set since the start or the wake
    started: bool = false,
    sent_at: i64 = -silence_us,
    heard_at: i64 = -silence_us,
    pulse_at: i64 = -again_us,
    ask_at: i64 = 0, // the next question to the chip itself
    tries: u8 = 0,
    clears: u8 = 0,

    /// Starts the two processes. `path` is the device, or the number of an open socket for a test.
    pub fn open(path: [*:0]const u8) Radio {
        // The processes that end leave nothing behind.
        const ignore: linux.Sigaction = .{ .handler = .{ .handler = linux.SIG.IGN }, .mask = linux.sigemptyset(), .flags = 0 };
        _ = linux.sigaction(.CHLD, &ignore, null);
        const device = if (std.fmt.parseInt(usize, std.mem.span(path), 10)) |fd| @as(i32, @intCast(linux.syscall1(.dup, fd))) else |_| sys.open(path, 2 | 0o2000000) orelse return .{};
        var ends: [2]i32 = undefined;
        if (sys.failed(linux.syscall4(.socketpair, linux.AF.UNIX, linux.SOCK.SEQPACKET | linux.SOCK.CLOEXEC, 0, @intFromPtr(&ends)))) return .{};
        var reader: i32 = 0;
        for ([_]*const fn (i32, i32) void{ fromDevice, toDevice }) |run| {
            const rc = linux.fork();
            if (sys.failed(rc)) return .{};
            if (rc != 0) {
                if (reader == 0) reader = @intCast(rc);
                continue;
            }
            _ = linux.syscall5(.prctl, 1, 9, 0, 0, 0); // it ends with the program: PR_SET_PDEATHSIG, SIGKILL
            sys.close(ends[0]);
            run(device, ends[1]);
            linux.exit_group(0);
        }
        sys.close(ends[1]);
        sys.close(device);
        _ = linux.syscall3(.fcntl, @intCast(ends[0]), 4, 0o4000); // F_SETFL: does not wait
        // Room for few frames: a frame that would wait long is as good as a lost one.
        const room: i32 = 4608;
        _ = linux.syscall5(.setsockopt, @intCast(ends[0]), linux.SOL.SOCKET, linux.SO.SNDBUF, @intFromPtr(&room), 4);
        return .{ .fd = ends[0], .reader = reader, .state = .unknown };
    }
    /// Lets go of the device. The process that writes ends by itself, after the last frames.
    fn close(r: *Radio) void {
        if (r.fd < 0) return;
        _ = r.write(&.{ 0x20, normal, 0, 0, 0, 0, 0 });
        sys.close(r.fd);
        if (r.reader > 0) _ = linux.kill(r.reader, .KILL);
        r.* = .{};
    }
    fn fromDevice(device: i32, program: i32) void {
        var b: [64]u8 = undefined;
        while (true) {
            const n = sys.read(device, &b) orelse {
                pause(100);
                continue;
            };
            if (n == 0) return; // the end of a test
            _ = sys.writeError(program, b[0..n]);
        }
    }
    fn toDevice(device: i32, program: i32) void {
        var b: [64]u8 = undefined;
        while (true) {
            const n = sys.read(program, &b) orelse continue;
            if (n == 0) return;
            _ = sys.writeError(device, b[0..n]); // the driver gives 0 for a frame that it took
            if (n == 10) pause(5); // the radio needs this time after a pulse
            if (n > 3 and (b[2] == 0x82 or (b[2] == 0x80 and b[3] == 0xd0))) pause(50);
        }
    }
    fn pause(millis: i32) void {
        sys.poll(&.{}, millis);
    }
    fn write(r: *Radio, bytes: []const u8) bool {
        return r.fd >= 0 and sys.writeError(r.fd, bytes) == 0;
    }

    /// Sends a frame, or drops it. After a silence, the radios find each other first.
    pub fn send(r: *Radio, frame: []const u8, t: i64) bool {
        return r.sendRaw(pack(frame, false) orelse return false, t);
    }
    fn sendRaw(r: *Radio, raw: Raw, t: i64) bool {
        if (r.state != .paired) return false;
        if (t - @max(r.sent_at, r.heard_at) >= silence_us and t - r.pulse_at >= 100 * ms) r.pulse(t);
        r.sent_at = t;
        return r.write(&([4]u8{ 0x20, (if (r.mode == 0) normal else r.mode) | r.slot, 0x12, r.slot } ++ raw));
    }
    fn pulse(r: *Radio, t: i64) void {
        if (!r.started) {
            r.started = true;
            _ = r.write(&.{ 0x12, 0, 1, 0, 0, 0, 0, 0, 0, 0 });
            _ = r.write(&.{ 0x12, 1, 1, 0, 0, 0, 0, 0, 0, 0 });
        } else _ = r.write(&.{ 0x12, 1, 0, 0, 0, 0, 0, 0, 0, 0 });
        r.pulse_at = t;
    }
    /// The next frame of tally. An empty one for a message of the chip.
    fn receive(r: *Radio, buf: *[64]u8, t: i64) ?Unpacked {
        if (r.fd < 0) return null;
        const n = sys.read(r.fd, buf) orelse return null;
        if (n == 0) { // a process ended
            sys.close(r.fd);
            r.* = .{};
            return null;
        }
        return r.take(buf[0..n], t);
    }
    fn take(r: *Radio, b: []const u8, t: i64) Unpacked {
        const nothing: Unpacked = .{ .frame = b[0..0], .tool = false };
        if (b.len < 7) return nothing;
        // 0x13 is from the dongle, and 0x12 from a Hub.
        if (b[0] == 0x20 and (b[2] == 0x13 or b[2] == 0x12) and b.len == 32) {
            r.heard_at = t;
            r.up = true;
            return unpack(b[4..32]) orelse nothing;
        }
        if (b[0] == 0x20 and b[2] == 0x42) r.up = b[3] == 0;
        if (b[0] == 0x10 and b[2] == 0x41) r.up = b[4] & 0x40 == 0;
        if (b[0] == 0x10 and b[2] == 0x4a and b[4] == 0 and r.state == .pairing) {
            if (b[1] >= 1 and b[1] <= 15) r.slot = b[1];
            r.ask_at = t; // the address of the Hub comes next
        }
        if (b[0] == 0x11 and b[2] == 0x83 and b[3] == 0xb5 and b.len >= 16) {
            if (b[4] == 0x03) r.own = b[5..9].*;
            if (b[4] == 0x20) r.known(b[12..16].*);
        }
        // No such entry: the chip is paired with nothing. Only row 0x20 can be empty.
        if (b[0] == 0x10 and std.mem.eql(u8, b[2..6], &.{ 0x8f, 0x83, 0xb5, 3 })) r.known(@splat(0));
        return nothing;
    }
    /// What the chip has stored.
    fn known(r: *Radio, hub: [4]u8) void {
        const none = std.mem.eql(u8, &hub, &.{ 0, 0, 0, 0 });
        r.hub = hub;
        if (r.clears > 0) {
            r.clears = if (none) 0 else r.clears - 1;
            if (r.clears > 0) return r.erase();
        }
        if (!none) r.state = .paired else if (r.state != .pairing and r.state != .failed) r.state = .unpaired;
    }

    /// Looks for a Hub or a dongle that is open for a remote. A radio with an old pairing refuses it.
    pub fn pair(r: *Radio, t: i64) void {
        if (r.fd < 0 or r.state == .paired) return;
        r.state = .pairing;
        r.tries = 0;
        r.ask_at = t;
    }
    /// Forgets the pairing.
    pub fn clear(r: *Radio) void {
        if (r.fd < 0) return;
        r.clears = clear_tries;
        r.erase();
    }
    fn erase(r: *Radio) void {
        _ = r.write(&.{ 0x10, 0xff, 0x80, 0xd0, 1, 0, 0 });
        _ = r.write(&([5]u8{ 0x11, 0xff, 0x82, 0xb5, 0x20 } ++ [1]u8{0} ** 15));
        _ = r.write(&([5]u8{ 0x11, 0xff, 0x82, 0xb5, 0x30 } ++ [1]u8{0} ** 15));
        _ = r.write(&.{ 0x10, 0xff, 0x80, 0xd0, 0, 0, 0 });
        r.ask(0x20);
    }
    fn ask(r: *Radio, row: u8) void {
        _ = r.write(&.{ 0x10, 0xff, 0x83, 0xb5, row, 0, 0 });
    }

    /// `awake`: the radio must bring what tally sends. `waiting`: an answer is due.
    pub fn step(r: *Radio, t: i64, awake: bool, waiting: bool) void {
        if (r.fd < 0) return;
        switch (r.state) {
            .unknown => if (t >= r.ask_at) {
                r.ask_at = t + second;
                r.tries += 1;
                if (r.tries > ask_tries) return r.close();
                r.ask(0x03);
                r.ask(0x20);
            },
            .pairing => if (t >= r.ask_at) {
                r.ask_at = t + second;
                r.tries += 1;
                if (r.tries > pair_tries) {
                    r.state = .failed;
                    _ = r.write(&.{ 0x10, 0xff, 0x80, 0xb2, 2, 0, 0 });
                } else _ = r.write(&.{ 0x10, 0xff, 0x80, 0xb2, 1, 1, 0 });
                r.ask(0x20);
            },
            .paired => {
                const mode: u8 = if (awake) transfer else normal;
                if (r.mode != mode and r.write(&.{ 0x20, mode, 0, 0, 0, 0, 0 })) r.mode = mode;
                if (!awake) return;
                if (!r.up and t - r.pulse_at >= again_us and t - r.sent_at >= 100 * ms) r.pulse(t);
                // If the transfer mode does not work, each question still brings one frame.
                if (waiting and t - r.heard_at >= answer_us and t - r.sent_at >= ask_us) _ = r.send("", t);
            },
            else => {},
        }
    }
    /// Deep sleep takes the power from the chip. It keeps only the pairing.
    fn slept(r: *Radio) void {
        r.mode = 0;
        r.up = false;
        r.sent_at = -silence_us;
        r.heard_at = -silence_us;
        r.pulse_at = -again_us;
    }
};

// The messages of `tally radio` (internal/radio/tool.go): an operation and a number. They are not for the session.
// On the cable they are a whole radio frame, and on the radio they are encrypted, after this byte.
pub const test_type = 0x70;
const Op = enum(u8) { status = 1, pair, clear, ping, burst, flood, count, silence, _ };

pub const Frame = struct { bytes: []const u8, cable: bool };

pub const Net = struct {
    secure: *Secure,
    /// Keeps over a restart if the radio can be on.
    allow: *const fn (bool) void,
    device: [*:0]const u8 = "",
    on: bool = false, // tally has a radio for this remote, or `tally radio` runs
    kept: bool = false, // what `allow` got
    kept_at: i64 = -flash_us,
    cleared_at: i64 = -flash_us,
    open_at: i64 = 0,

    cable: sys.Udp = .{},
    radio: Radio = .{},
    cable_at: ?i64 = null, // the last frame of the cable
    by_radio: bool = false, // and the last one of tally came over the radio
    only_radio: bool = false, // for a frame of a test
    went: bool = false, // the radio took the last frame
    // For `tally radio`.
    test_until: i64 = 0,
    burst: u16 = 0,
    burst_next: u16 = 0,
    burst_id: u8 = 0,
    flood: u16 = 0,
    quiet_until: i64 = 0, // the radio is silent until then, 0: it is not
    calls_from: ?i64 = null, // the end of that silence: the radio looks for the dongle since then
    call_at: i64 = 0,
    found_ms: u16 = 0, // how long the last look took

    /// The cable brings frames, and tally does not leave a question open. Someone can pull it out at any time.
    fn onCable(n: *const Net, t: i64) bool {
        if (n.by_radio or t - (n.cable_at orelse return false) >= cable_us) return false;
        return if (n.secure.asked) |at| t - at < answer_us else true;
    }
    /// Only the radio can bring an answer now, so it can take some time.
    pub fn onAir(n: *const Net, t: i64) bool {
        return n.radio.state == .paired and !n.onCable(t);
    }
    /// While it is not sure that the cable works, a frame goes both ways. The receiver takes it only once.
    pub fn send(context: *anyopaque, frame: []const u8) void {
        const n: *Net = @ptrCast(@alignCast(context));
        const t = sys.now();
        if (!n.only_radio) sys.Udp.send(&n.cable, frame);
        if ((n.only_radio or !n.onCable(t)) and n.quiet_until == 0) n.went = n.radio.send(frame, t);
    }
    /// The next frame that is here. It can be an empty one.
    pub fn receive(n: *Net, buf: *[64]u8) ?Frame {
        const t = sys.now();
        if (n.cable.receive(buf)) |f| {
            const nothing: Frame = .{ .bytes = f[0..0], .cable = true };
            if (f.len == 0) return nothing;
            n.cable_at = t;
            if (f.len == 1) { // tally calls, and tells if it has a radio for this remote
                n.on = f[0] == 1;
                if (n.kept != n.on and t - n.kept_at >= flash_us) {
                    n.allow(n.on);
                    n.kept = n.on;
                    n.kept_at = t;
                }
                return nothing;
            }
            if (f.len == 28) { // no frame of the session has the size of a whole radio frame
                if (unpack(f[0..28])) |u| if (u.tool) n.control(u.frame, true, t);
                return nothing;
            }
            n.by_radio = false;
            return .{ .bytes = f, .cable = true };
        }
        const u = n.radio.receive(buf, t) orelse return null;
        if (u.frame.len > 0) n.by_radio = true;
        return .{ .bytes = u.frame, .cable = false };
    }
    /// Call it often. `awake`: the display is on.
    pub fn step(n: *Net, t: i64, awake: bool, waiting: bool) void {
        const testing_now = t < n.test_until;
        // Without a key, no frame can go over the radio.
        if (!(n.on and n.secure.paired != null) and !testing_now) return n.radio.close();
        n.open(t);
        if (n.quiet_until != 0) {
            if (t < n.quiet_until) return n.radio.step(t, false, false);
            n.quiet_until = 0;
            n.calls_from = t;
        }
        if (n.calls_from != null and t >= n.call_at) {
            n.call_at = t + 20 * ms;
            _ = n.tell(&.{ @intFromEnum(Op.silence), 0, 0 });
        }
        const need = !n.onCable(t);
        n.radio.step(t, testing_now or (awake and need), waiting and need);
        while (n.burst > 0) : (n.burst -= 1) {
            const asked = n.secure.asked;
            defer n.secure.asked = asked; // nothing answers these
            if (!n.tell(&.{ @intFromEnum(Op.burst), @truncate(n.burst_next), @intCast(n.burst_next >> 8) })) break;
            n.burst_next += 1;
        }
    }
    fn open(n: *Net, t: i64) void {
        if (n.radio.fd >= 0 or t < n.open_at) return;
        n.open_at = t + reopen_us;
        n.radio = .open(n.device);
        sys.print("radio: {s}\n", .{if (n.radio.fd >= 0) "on" else "not there"});
    }
    pub fn busy(n: *const Net, t: i64) bool {
        return n.burst > 0 or t < n.test_until or n.radio.state == .pairing;
    }
    /// What came before deep sleep is no sign that tally is there now.
    pub fn slept(n: *Net) void {
        var b: [64]u8 = undefined;
        while (n.receive(&b) != null) {}
        n.cable_at = null;
        n.radio.slept();
    }

    /// Sends an encrypted message of `tally radio` over the radio. False if the radio has no room.
    fn tell(n: *Net, message: []const u8) bool {
        var b: [8]u8 = undefined;
        b[0] = test_type;
        @memcpy(b[1..][0..message.len], message);
        n.only_radio = true;
        defer n.only_radio = false;
        n.went = false;
        Secure.send(n.secure, b[0 .. 1 + message.len]);
        return n.went;
    }
    /// An encrypted message of `tally radio`.
    pub fn tested(n: *Net, f: []const u8, t: i64) void {
        n.control(f, false, t);
    }
    /// Does a message of `tally radio`. Only the cable can change the pairing.
    fn control(n: *Net, f: []const u8, cable: bool, t: i64) void {
        if (f.len < 3) return;
        const op: Op = @enumFromInt(f[0]);
        const number = std.mem.readInt(u16, f[1..3], .little);
        const r = &n.radio;
        n.test_until = t + 3 * second;
        if (cable) {
            n.on = true; // until tally tells something else, or the program starts again
            if (r.fd < 0) n.open_at = @min(n.open_at, t + second); // it can be there now
            n.open(t);
        }
        switch (op) {
            .pair => if (cable) r.pair(t),
            .clear => if (cable and t - n.cleared_at >= flash_us) {
                n.cleared_at = t;
                r.clear();
            },
            .burst => { // the last byte names the request, which comes more than once
                if (f.len > 3 and f[3] != n.burst_id) {
                    n.burst_id = f[3];
                    n.burst = number;
                    n.burst_next = 0;
                }
                return;
            },
            .flood => {
                n.flood +%= 1;
                return;
            },
            .silence => if (number > 0) { // be silent for that many ms, then call
                n.quiet_until = t + @as(i64, number) * ms;
                n.test_until = n.quiet_until + 3 * second;
                n.calls_from = null;
                return;
            } else if (n.calls_from) |from| { // the answer to a call
                n.found_ms = @intCast(@min(@divTrunc(t - from, ms), 0xffff));
                n.calls_from = null;
            },
            .status, .ping, .count => {},
            _ => return,
        }
        const count = if (op == .silence) n.found_ms else n.flood;
        const low: u8 = @truncate(count);
        const high: u8 = @intCast(count >> 8);
        if (!cable) {
            _ = n.tell(&.{ f[0], f[1], f[2], low, high });
            return;
        }
        const answer = pack(&([_]u8{ f[0], f[1], f[2], @intFromEnum(r.state), r.slot, @intFromBool(r.up) } ++ r.hub ++ r.own ++ .{ low, high }), true).?;
        sys.Udp.send(&n.cable, &answer);
    }
};

const testing = std.testing;

test "the frames are the ones of internal/radio" {
    var lines = std.mem.tokenizeScalar(u8, @embedFile("radio.txt"), '\n');
    var n: usize = 0;
    while (lines.next()) |line| if (line[0] != '#') {
        var parts = std.mem.splitScalar(u8, line, ' ');
        var a: [28]u8 = undefined;
        var b: [28]u8 = undefined;
        const frame = try std.fmt.hexToBytes(&a, parts.next().?);
        const raw = try std.fmt.hexToBytes(&b, parts.next().?);
        try testing.expectEqualSlices(u8, raw, &pack(frame, false).?);
        try testing.expectEqualSlices(u8, frame, unpack(raw[0..28]).?.frame);
        n += 1;
    };
    try testing.expectEqual(3, n);
    try testing.expect(pack(&@as(Raw, @splat(1)), false) == null);
    try testing.expect(unpack(&(.{0x58} ++ .{1} ** 26 ++ .{27})) == null); // a wrong length
    try testing.expect(unpack(&(.{0x53} ++ .{0} ** 27)) == null); // a message of Logitech
}

/// A radio with this test in place of the two processes.
const Chip = struct {
    radio: Radio,
    fd: i32,
    buf: [64]u8 = undefined,

    fn open() Chip {
        var pair: [2]i32 = undefined;
        _ = linux.socketpair(linux.AF.UNIX, linux.SOCK.SEQPACKET | linux.SOCK.NONBLOCK, 0, &pair);
        return .{ .fd = pair[1], .radio = .{ .fd = pair[0], .state = .unknown } };
    }
    fn expect(c: *Chip, want: []const u8) !void {
        const n = sys.read(c.fd, &c.buf) orelse return error.Nothing;
        try testing.expectEqualSlices(u8, want, c.buf[0..@min(n, want.len)]);
    }
    fn silent(c: *Chip) !void {
        try testing.expect(sys.read(c.fd, &c.buf) == null);
    }
    fn say(c: *Chip, bytes: []const u8, t: i64) []const u8 {
        sys.write(c.fd, bytes);
        var b: [64]u8 = undefined;
        const f = c.radio.receive(&b, t).?.frame;
        @memcpy(c.buf[0..f.len], f);
        return c.buf[0..f.len];
    }
    /// The answer to the question for the pairing.
    fn hub(c: *Chip, last: u8, t: i64) void {
        _ = c.say(&([5]u8{ 0x11, 0xff, 0x83, 0xb5, 0x20 } ++ [1]u8{0} ** 10 ++ [1]u8{last} ++ [1]u8{0} ** 4), t);
    }
};

test "the radio finds tally again after a silence, and asks by itself only while the display is on" {
    var c = Chip.open();
    const r = &c.radio;
    try testing.expect(!r.send("ab", 0)); // not known yet if it is paired
    r.step(0, true, false);
    try c.expect(&.{ 0x10, 0xff, 0x83, 0xb5, 0x03 });
    try c.expect(&.{ 0x10, 0xff, 0x83, 0xb5, 0x20 });
    c.hub(9, 0);
    try testing.expectEqual(.paired, r.state);
    var t: i64 = 10 * second;
    try testing.expect(r.send("ab", t));
    try c.expect(&.{ 0x12, 0, 1 });
    try c.expect(&.{ 0x12, 1, 1 });
    try c.expect(&.{ 0x20, 0x21, 0x12, 1, 0x58, 'a', 'b', 0 });
    r.step(t, true, true);
    try c.expect(&.{ 0x20, 0x30, 0 });
    try testing.expectEqualSlices(u8, "xyz", c.say(&([4]u8{ 0x20, 1, 0x13, 0x48 } ++ pack("xyz", false).?), t));
    r.step(t + answer_us - 1, true, true);
    try c.silent();
    r.step(t + answer_us, true, true); // no answer: a question
    try c.expect(&.{ 0x20, 0x31, 0x12, 1, 0x58, 0 });
    r.step(t + answer_us + 1, true, true);
    try c.silent();
    r.step(t + second, false, false);
    try c.expect(&.{ 0x20, 0x20, 0 });
    r.step(t + 9 * second, false, false);
    try c.silent();
    t += 10 * second;
    _ = r.send("c", t);
    try c.expect(&.{ 0x12, 1, 0 });
    try c.expect(&.{ 0x20, 0x21, 0x12 });
    try c.silent();
}
test "a chip that was never paired" {
    var c = Chip.open();
    const r = &c.radio;
    r.state = .unknown;
    r.step(0, false, false);
    try c.expect(&.{ 0x10, 0xff, 0x83, 0xb5, 0x03 });
    try c.expect(&.{ 0x10, 0xff, 0x83, 0xb5, 0x20 });
    // The answers of the chip of a Harmony Ultimate One.
    _ = c.say(&([9]u8{ 0x11, 0xff, 0x83, 0xb5, 0x03, 0x29, 0x31, 0xf1, 0x89 } ++ [1]u8{0} ** 11), 0);
    try testing.expectEqual(State.unknown, r.state);
    _ = c.say(&.{ 0x10, 0xff, 0x8f, 0x83, 0xb5, 3, 0 }, 0);
    try testing.expectEqual(State.unpaired, r.state);
    try testing.expectEqual([4]u8{ 0x29, 0x31, 0xf1, 0x89 }, r.own);
}

test "pairing: an old one must go first" {
    var c = Chip.open();
    const r = &c.radio;
    c.hub(9, 0);
    r.pair(0);
    try testing.expectEqual(.paired, r.state);
    r.clear();
    for ([_]u8{ 0x10, 0x11, 0x11, 0x10, 0x10 }) |id| try c.expect(&.{ id, 0xff });
    c.hub(9, 0); // it did not work: once more
    for ([_]u8{ 0x10, 0x11, 0x11, 0x10, 0x10 }) |id| try c.expect(&.{ id, 0xff });
    c.hub(0, 0);
    try testing.expectEqual(State.unpaired, r.state);
    r.pair(0);
    r.step(0, false, false);
    try c.expect(&.{ 0x10, 0xff, 0x80, 0xb2, 1, 1, 0 });
    try c.expect(&.{ 0x10, 0xff, 0x83, 0xb5, 0x20 });
    c.hub(0, 0);
    try testing.expectEqual(State.pairing, r.state);
    _ = c.say(&.{ 0x10, 2, 0x4a, 0, 0, 0, 0 }, second / 2);
    c.hub(7, second / 2);
    try testing.expectEqual(State.paired, r.state);
    try testing.expectEqual(2, r.slot);
    c.hub(0, 0);
    r.state = .unpaired;
    r.pair(0);
    for (0..40) |n| r.step(@as(i64, @intCast(n)) * second, false, false);
    try testing.expectEqual(State.failed, r.state);
}

/// A Net with a key, a session, and tests in place of the cable and of the chip.
const Rig = struct {
    chip: Chip,
    secure: Secure,
    net: Net,
    cable: sys.Udp, // the side of tally

    var allowed: ?bool = null;
    fn allow(on: bool) void {
        allowed = on;
    }
    fn save(_: []const u8) bool {
        return true;
    }
    fn init(r: *Rig, key: bool, port: u16) void {
        allowed = null;
        const home: [4]u8 = .{ 127, 0, 0, 1 };
        r.* = .{ .chip = .open(), .secure = .{ .net = .{ .context = &r.net, .send = Net.send }, .save = save, .clock = sys.now, .random = sys.secret }, .net = undefined, .cable = .open(port + 1, home, port) };
        if (key) r.secure.paired = @splat(3);
        r.chip.hub(9, 0);
        r.net = .{ .secure = &r.secure, .allow = allow, .on = true, .cable = .open(port, home, port + 1), .radio = r.chip.radio };
    }
    fn deinit(r: *Rig) void {
        sys.close(r.net.cable.fd);
        sys.close(r.cable.fd);
        r.net.radio.close();
        sys.close(r.chip.fd);
    }
    /// How many frames went over the cable, and over the radio.
    fn sent(r: *Rig) [2]usize {
        var n: [2]usize = .{ 0, 0 };
        var b: [64]u8 = undefined;
        while (r.cable.receive(&b)) |_| n[0] += 1;
        while (sys.read(r.chip.fd, &b)) |size| {
            if (size == 32) n[1] += 1;
        }
        return n;
    }
};

test "the cable is the first choice, and while it is not sure a frame goes both ways" {
    var r: Rig = undefined;
    r.init(true, 25578);
    defer r.deinit();
    const n = &r.net;
    n.cable_at = sys.now();
    Net.send(n, "ab");
    try testing.expectEqual([2]usize{ 1, 0 }, r.sent());
    try testing.expect(!n.onAir(sys.now()));
    n.step(sys.now(), true, true); // the radio does not ask by itself
    try r.chip.expect(&.{ 0x20, 0x20, 0 });
    // tally leaves a question open: somebody pulled the cable out.
    r.secure.asked = sys.now() - answer_us;
    Net.send(n, "ab");
    try testing.expectEqual([2]usize{ 1, 1 }, r.sent());
    try testing.expect(n.onAir(sys.now()));
    n.step(sys.now(), true, false);
    try r.chip.expect(&.{ 0x20, 0x30, 0 });
    // The answer came over the radio, so the cable is not sure.
    r.secure.asked = null;
    sys.write(r.chip.fd, &([4]u8{ 0x20, 1, 0x13, 0x48 } ++ pack("xyz", false).?));
    var b: [64]u8 = undefined;
    const in = n.receive(&b).?;
    try testing.expect(!in.cable);
    try testing.expectEqualSlices(u8, "xyz", in.bytes);
    Net.send(n, "ab");
    try testing.expectEqual([2]usize{ 1, 1 }, r.sent());
    // A call of tally only tells that the cable is in. A frame tells that it works.
    for ([_][]const u8{ "\x01", "xyz" }, [_]usize{ 1, 0 }) |f, radio| {
        sys.Udp.send(&r.cable, f);
        try testing.expect(n.receive(&b).?.cable);
        Net.send(n, "ab");
        try testing.expectEqual([2]usize{ 1, radio }, r.sent());
    }
    n.cable_at = sys.now() - cable_us;
    Net.send(n, "ab");
    try testing.expectEqual([2]usize{ 1, 1 }, r.sent());
}
test "a key comes only over the cable, also while the radio is there" {
    var r: Rig = undefined;
    r.init(false, 25580);
    defer r.deinit();
    const noise = @import("noise.zig");
    var b: [64]u8 = undefined;
    for ([_]bool{ false, true }) |cable| {
        Secure.send(&r.secure, "\x01hello"); // the start of a handshake
        for (0..noise.pair_cut.pieces) |i| {
            var c: [18]u8 = undefined;
            const key = noise.pair_cut.frame(&@splat(5), i, &c);
            if (cable) sys.Udp.send(&r.cable, key) else sys.write(r.chip.fd, &([4]u8{ 0x20, 1, 0x13, 0x48 } ++ pack(key, false).?));
            const in = n: while (true) if (r.net.receive(&b)) |f| if (f.bytes.len > 0) break :n f;
            _ = r.secure.receive(in.bytes, in.cable, sys.now());
        }
        try testing.expectEqual(cable, r.secure.paired != null);
    }
}
test "the radio is off until tally allows it, and without a key" {
    var r: Rig = undefined;
    r.init(true, 25582);
    defer r.deinit();
    const n = &r.net;
    var b: [64]u8 = undefined;
    n.step(0, false, false);
    try testing.expect(n.radio.fd >= 0);
    // tally has no radio for this remote.
    sys.Udp.send(&r.cable, "\x01");
    _ = n.receive(&b);
    try testing.expectEqual(true, Rig.allowed);
    sys.Udp.send(&r.cable, "\x00");
    _ = n.receive(&b);
    try testing.expect(!n.on and Rig.allowed.?); // the next write to flash comes after a minute
    n.kept_at -= flash_us;
    sys.Udp.send(&r.cable, "\x00");
    _ = n.receive(&b);
    try testing.expectEqual(false, Rig.allowed);
    n.step(0, false, false);
    try testing.expectEqual(-1, n.radio.fd);
    // A chip that does not answer stays alone.
    n.radio = .{ .fd = sys.open("/dev/null", 1).?, .state = .unknown };
    n.on = true;
    n.open_at = second * 1000;
    for (0..ask_tries + 1) |i| n.step(@intCast(i * second), false, false);
    try testing.expectEqual(-1, n.radio.fd);
    n.open_at = 0;
    r.secure.paired = null;
    n.step(0, true, false);
    try testing.expectEqual(-1, n.radio.fd);
}
test "only the cable can change the pairing of the radio" {
    var r: Rig = undefined;
    r.init(true, 25584);
    defer r.deinit();
    const clear = [_]u8{ @intFromEnum(Op.clear), 0, 0 };
    r.net.tested(&clear, sys.now());
    try testing.expectEqual(0, r.net.radio.clears);
    r.net.control(&clear, true, sys.now());
    try testing.expectEqual(clear_tries, r.net.radio.clears);
    r.net.radio.clears = 0;
    r.net.control(&clear, true, sys.now()); // once a minute: each one is a write to the flash of the chip
    try testing.expectEqual(0, r.net.radio.clears);
}
