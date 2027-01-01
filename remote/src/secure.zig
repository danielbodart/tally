//! Seals the frames between the remote and tally: nobody else can read, change or repeat them. It sits between
//! the link and the network, and the link knows nothing of it. internal/player/secure in Go is the other side,
//! and has the layout of the frames. Both read its testdata. docs/harmony-remote.md, "The secure link", has the
//! threats and the reasons. noise.zig makes the keys. No I/O: `net` takes the frames, `save` keeps the key.
const std = @import("std");
const builtin = @import("builtin");
const wire = @import("wire.zig");
const Net = @import("link.zig").Net;
const noise = @import("noise.zig");

pub const max_frame = 25; // of the radio
/// The key that the remote shares with tally.
pub const Key = [32]u8;
const SealKey = [16]u8;

const part_type = @intFromEnum(wire.Message.part);
const pointer_type = @intFromEnum(wire.Message.pointer);
const tilt_type = @intFromEnum(wire.Message.tilt);
const form_message = 0x80;
const form_part = 0xc0;
const head = 2;
const tag_size = 8;
const round = 1 << 14; // of the counter in a frame
const window = 64;

/// Without an answer for this time, the remote starts a handshake: tally can have started again. The link repeats
/// a message earlier than this.
const patience_us = 200_000;
const max_tries = 2; // until tally answers in a session
/// The Open goes again after this time without an answer. It is the same one.
const again_us = 80_000;
/// A session that is so old gets new keys.
const renew_us = 3600 * 1_000_000;
/// So many wrong answers to one Open: each one takes an X25519, and anybody can send one.
const max_wrong = 2;
/// A session without a frame for this time is at its end. tally keeps it for 3 s, and then takes nothing of it:
/// somebody can hold a frame back.
const silence_us = 2_500_000;

/// Ascon-AEAD128 of NIST SP 800-232 with no associated data, in place. std.crypto has it too, but it checks only
/// a whole tag of 16 bytes.
fn ascon(key: *const SealKey, nonce: *const [16]u8, text: []u8, comptime decrypt: bool) [16]u8 {
    const k = words(key);
    const n = words(nonce);
    var s: std.crypto.core.Ascon(.little) = .initFromWords(.{ 0x00001000808c0001, k[0], k[1], n[0], n[1] });
    const x = &s.st;
    s.permuteR(12);
    x[3] ^= k[0];
    x[4] ^= k[1] ^ 1 << 63; // the end of the associated data
    var rest = text;
    while (true) {
        const size = @min(rest.len, 16);
        var b: [16]u8 = @splat(0);
        var mask: [16]u8 = @splat(0);
        var pad: [16]u8 = @splat(0);
        @memcpy(b[0..size], rest[0..size]);
        @memset(mask[0..size], 0xff);
        if (size < 16) pad[size] = 1;
        const in = words(&b);
        const m = words(&mask);
        const p = words(&pad);
        for (0..2) |i| {
            const out = in[i] ^ (x[i] & m[i]);
            x[i] ^= (if (decrypt) out else in[i]) ^ p[i];
            std.mem.writeInt(u64, b[8 * i ..][0..8], out, .little);
        }
        @memcpy(rest[0..size], b[0..size]);
        if (size < 16) break;
        s.permuteR(8);
        rest = rest[16..];
    }
    x[2] ^= k[0];
    x[3] ^= k[1];
    s.permuteR(12);
    var tag: [16]u8 = undefined;
    std.mem.writeInt(u64, tag[0..8], x[3] ^ k[0], .little);
    std.mem.writeInt(u64, tag[8..16], x[4] ^ k[1], .little);
    return tag;
}
fn words(b: *const [16]u8) [2]u64 {
    return .{ std.mem.readInt(u64, b[0..8], .little), std.mem.readInt(u64, b[8..16], .little) };
}
/// Takes the same time wherever the bytes differ.
fn same(a: []const u8, b: []const u8) bool {
    var d: u8 = 0;
    for (a, b) |x, y| d |= x ^ y;
    std.mem.doNotOptimizeAway(&d);
    return d == 0;
}
fn nonceOf(form: u8, counter: u64) [16]u8 {
    var n: [16]u8 = @splat(0);
    n[0] = form;
    std.mem.writeInt(u64, n[8..16], counter, .little);
    return n;
}

const Sender = struct {
    key: SealKey,
    next: u64 = 0, // the counter: no two frames of a key have the same one

    fn seal(s: *Sender, frame: []const u8, buf: *[max_frame]u8) []const u8 {
        const part = frame[0] == part_type;
        const form: u8 = if (part) form_part else form_message;
        const text = if (part) frame[1..] else frame;
        const n = s.next;
        s.next += 1;
        std.mem.writeInt(u16, buf[0..head], @as(u16, form) << 8 | @as(u16, @intCast(n % round)), .big);
        @memcpy(buf[head..][0..text.len], text);
        const tag = ascon(&s.key, &nonceOf(form, n), buf[head..][0..text.len], false);
        @memcpy(buf[head + text.len ..][0..tag_size], tag[0..tag_size]);
        return buf[0 .. head + text.len + tag_size];
    }
};

const Receiver = struct {
    key: SealKey,
    top: u64 = 0, // the counter after the newest frame
    seen: u64 = 0, // bit i is the frame i+1 before it

    /// The frame, in buf.
    fn open(r: *Receiver, b: []const u8, buf: *[max_frame]u8) ?[]const u8 {
        if (b.len < head + tag_size or b.len > max_frame or b[0] & form_message == 0) return null;
        const form = b[0] & form_part;
        if (form == form_message and b.len == head + tag_size) return null; // no message is empty
        const n = nearest(r.top, std.mem.readInt(u16, b[0..head], .big) % round);
        if (n < r.top and (r.top - n > window or r.seen >> @intCast(r.top - n - 1) & 1 != 0)) return null;
        const size = b.len - head - tag_size;
        buf[0] = part_type;
        @memcpy(buf[1..][0..size], b[head..][0..size]);
        const tag = ascon(&r.key, &nonceOf(form, n), buf[1..][0..size], true);
        if (!same(b[head + size ..], tag[0..tag_size])) return null;
        if (n >= r.top) {
            r.seen = std.math.shl(u64, r.seen, n - r.top + 1) | 1;
            r.top = n + 1;
        } else r.seen |= @as(u64, 1) << @intCast(r.top - n - 1);
        return if (form == form_part) buf[0 .. 1 + size] else buf[1..][0..size];
    }
};

/// The counter with these last bits that is nearest to top.
fn nearest(top: u64, low: u64) u64 {
    const n = top - top % round + low;
    if (n + round / 2 <= top) return n + round;
    if (n > top + round / 2 and n >= round) return n - round;
    return n;
}

/// The bytes of the file with the key.
const magic = "TRK2";
pub const file_size = magic.len + 32;
fn parse(b: []const u8) ?Key {
    return if (b.len == file_size and std.mem.eql(u8, b[0..4], magic)) b[4..36].* else null;
}

/// `opened`: a new session. The link says Hello then, because its last one did not arrive.
pub const In = union(enum) { nothing, opened, frame: []const u8 };

pub const Secure = struct {
    net: Net,
    /// Keeps the bytes of the file over a loss of power. False if it cannot.
    save: *const fn ([]const u8) bool,
    clock: *const fn () i64, // microseconds
    /// Random bytes for a key. False if there are none yet: then there is no handshake.
    random: *const fn ([]u8) bool,
    paired: ?Key = null,

    session: ?struct { send: Sender, receive: Receiver, start: i64 } = null,
    sent_at: i64 = 0,
    heard_at: i64 = 0, // the last frame of the session, or its start
    asked: ?i64 = null, // the first frame with no answer yet
    /// The next handshake. `prepare` can make it before it is necessary.
    opening: ?noise.Opening = null,
    opened_at: ?i64 = null, // when its Open went
    wrong: u8 = 0,
    tries: u8 = 0,
    accepts: noise.Whole(noise.accept_cut) = .{},
    pairs: noise.Whole(noise.pair_cut) = .{},
    full: bool = false, // `save` failed, so there is no link: the screen tells it
    no_random: bool = false,
    buf: [max_frame]u8 = undefined,

    /// `file` is what `save` got the last time.
    pub fn start(s: *Secure, file: []const u8) void {
        s.paired = parse(file) orelse return say("no key yet");
    }
    fn say(comptime what: []const u8) void {
        if (!builtin.is_test) @import("sys.zig").print("secure: " ++ what ++ "\n", .{});
    }

    /// The Net of the link.
    pub fn send(context: *anyopaque, frame: []const u8) void {
        const s: *Secure = @ptrCast(@alignCast(context));
        const t = s.clock();
        if (frame[0] != pointer_type and frame[0] != tilt_type) { // tally answers all but these
            if (s.asked == null) s.asked = t;
        }
        s.endOld(t);
        s.sent_at = t;
        if (s.session) |*x| {
            var b: [max_frame]u8 = undefined;
            s.net.send(s.net.context, x.send.seal(frame, &b));
        } else if (s.opened_at == null or t - s.opened_at.? >= again_us) s.open();
    }
    /// A step is due soon.
    pub fn busy(s: *const Secure) bool {
        return s.session != null and s.asked != null and s.tries < max_tries;
    }
    pub fn step(s: *Secure, t: i64) void {
        s.endOld(t);
        const x = if (s.session) |*x| x else return;
        const silent = s.busy() and t - @max(s.asked.?, s.opened_at orelse s.asked.?) >= patience_us;
        if (silent) s.tries += 1;
        const old = t - x.start >= renew_us and s.opening != null and (s.opened_at == null or t - s.opened_at.? >= 1_000_000);
        if (silent or old) s.open();
    }
    fn endOld(s: *Secure, t: i64) void {
        if (t - @min(s.sent_at, s.heard_at) >= silence_us) s.end();
    }
    /// Ends the session and erases its keys, so that a person who gets the memory later cannot read a recording.
    pub fn end(s: *Secure) void {
        const x = if (s.session) |*x| x else return;
        s.session = null; // first, because this can write to the bytes too
        noise.erase(x);
        noise.burn();
    }

    /// Makes the next handshake, which takes about 25 ms. Call it when nobody uses the remote.
    pub fn prepare(s: *Secure) void {
        if (s.opening != null) return;
        s.make();
        noise.burn();
    }
    noinline fn make(s: *Secure) void {
        // tally does not know the key of zeros, and gives one if this is the cable.
        const key = s.paired orelse @as(Key, @splat(0));
        var private: [32]u8 = undefined;
        defer noise.erase(&private);
        if (!s.random(&private)) {
            if (!s.no_random) say("no random numbers yet, so there is no link");
            s.no_random = true;
            return;
        }
        s.no_random = false;
        s.opening = .init(&key, &private);
        s.opened_at = null;
    }
    fn forget(s: *Secure) void {
        s.opened_at = null;
        const o = if (s.opening) |*o| o else return;
        s.opening = null;
        noise.erase(o);
    }
    fn open(s: *Secure) void {
        s.prepare();
        s.opened_at = s.clock();
        s.wrong = 0;
        const o = if (s.opening) |*o| o else return;
        for (0..noise.open_cut.pieces) |i| {
            var b: [19]u8 = undefined;
            s.net.send(s.net.context, noise.open_cut.frame(&o.message, i, &b));
        }
    }

    /// A frame that came. `cable` tells the way: tally gives a key only over the cable, and never over a radio.
    /// The bytes of the result are good until the next call.
    pub fn receive(s: *Secure, b: []const u8, cable: bool, t: i64) In {
        if (s.session) |*x| if (x.receive.open(b, &s.buf)) |frame| {
            s.asked = null;
            s.tries = 0;
            s.heard_at = t;
            return .{ .frame = frame };
        };
        if (s.opened_at == null) return .nothing; // no handshake is on its way
        if (cable) if (s.pairs.add(b)) |key| s.pair(key);
        if (s.accepts.add(b)) |m| {
            defer noise.burn();
            return s.accept(&m, t);
        }
        return .nothing;
    }
    fn pair(s: *Secure, key: Key) void {
        if (s.paired) |p| if (same(&p, &key)) return;
        if (!s.save(&(magic.* ++ key))) {
            if (!s.full) say("cannot write the file with the key, so there is no link");
            s.full = true;
            return;
        }
        s.full = false;
        s.paired = key;
        s.forget();
        say("paired over the cable");
        s.open();
    }
    noinline fn accept(s: *Secure, m: *const [noise.accept_cut.size]u8, t: i64) In {
        if (s.paired == null or s.opening == null or s.wrong >= max_wrong) return .nothing;
        var keys = s.opening.?.finish(m) orelse {
            s.wrong += 1;
            return .nothing;
        };
        defer noise.erase(&keys);
        s.end();
        s.forget();
        s.session = .{ .send = .{ .key = keys.to_tally[0..16].* }, .receive = .{ .key = keys.to_player[0..16].* }, .start = t };
        s.asked = t;
        s.sent_at = t;
        s.heard_at = t;
        return .opened;
    }
};

const testing = std.testing;

fn hex(buf: []u8, s: []const u8) []u8 {
    return if (s[0] == '-') buf[0..0] else std.fmt.hexToBytes(buf, s) catch unreachable;
}
test "the vectors of Ascon-AEAD128" {
    var lines = std.mem.tokenizeScalar(u8, @embedFile("ascon.txt"), '\n');
    var count: usize = 0;
    while (lines.next()) |line| if (line[0] != '#') {
        count += 1;
        var it = std.mem.tokenizeScalar(u8, line, ' ');
        var b: [4][64]u8 = undefined;
        const key = hex(&b[0], it.next().?)[0..16];
        const nonce = hex(&b[1], it.next().?)[0..16];
        const plain = hex(&b[2], it.next().?);
        const sealed = hex(&b[3], it.next().?);
        var text: [64]u8 = undefined;
        @memcpy(text[0..plain.len], plain);
        const tag = ascon(key, nonce, text[0..plain.len], false);
        try testing.expectEqualSlices(u8, sealed[0..plain.len], text[0..plain.len]);
        try testing.expectEqualSlices(u8, sealed[plain.len..], &tag);
        try testing.expectEqual(tag, ascon(key, nonce, text[0..plain.len], true));
        try testing.expectEqualSlices(u8, plain, text[0..plain.len]);
    };
    try testing.expectEqual(33, count);
}

test "the same as std.crypto, for random messages" {
    var random = std.Random.DefaultPrng.init(1);
    for (0..2000) |i| {
        var key: SealKey = undefined;
        var nonce: [16]u8 = undefined;
        var plain: [64]u8 = undefined;
        for ([_][]u8{ &key, &nonce, &plain }) |b| random.random().bytes(b);
        const size = i % (plain.len + 1);
        var want: [64]u8 = undefined;
        var want_tag: [16]u8 = undefined;
        std.crypto.aead.ascon.AsconAead128.encrypt(want[0..size], &want_tag, plain[0..size], "", nonce, key);
        var text = plain;
        try testing.expectEqual(want_tag, ascon(&key, &nonce, text[0..size], false));
        try testing.expectEqualSlices(u8, want[0..size], text[0..size]);
        try testing.expectEqual(want_tag, ascon(&key, &nonce, text[0..size], true));
        try testing.expectEqualSlices(u8, plain[0..size], text[0..size]);
    }
}

/// A net that keeps the frames, and a flash.
const Bench = struct {
    var sent: [64][max_frame]u8 = undefined;
    var lens: [64]usize = undefined;
    var count: usize = 0;
    var flash: [file_size]u8 = undefined;
    var kept: usize = 0; // bytes in the flash
    var writes: usize = 0;
    var full: bool = false;
    var time: i64 = 0;

    fn clock() i64 {
        return time;
    }

    fn send(_: *anyopaque, f: []const u8) void {
        @memcpy(sent[count][0..f.len], f);
        lens[count] = f.len;
        count += 1;
    }
    fn save(b: []const u8) bool {
        if (full) return false;
        @memcpy(&flash, b);
        kept = b.len;
        writes += 1;
        return true;
    }
    fn reset() void {
        count = 0;
        kept = 0;
        writes = 0;
        full = false;
        time = 0;
        dice = .init(1);
    }
    /// The next frame that the remote sent.
    fn take(at: *usize) ?[]const u8 {
        if (at.* == count) return null;
        at.* += 1;
        return sent[at.* - 1][0..lens[at.* - 1]];
    }
    var dice: ?std.Random.DefaultPrng = null; // null: there are no random numbers
    fn random(b: []u8) bool {
        if (dice) |*d| d.random().bytes(b);
        return dice != null;
    }
    /// The program starts.
    fn start() Secure {
        var s: Secure = .{ .net = .{ .context = @ptrCast(&count), .send = Bench.send }, .save = save, .clock = clock, .random = random };
        s.start(flash[0..kept]);
        return s;
    }
    fn pairWith(key: Key) void {
        _ = save(&(magic.* ++ key));
        writes = 0;
    }
};

/// tally, for the tests: as little as the remote needs.
const Tally = struct {
    key: Key,
    number: u8 = 0,
    opens: noise.Whole(noise.open_cut) = .{},
    session: ?struct { send: Sender, receive: Receiver } = null,

    const Answer = union(enum) { none, stranger, accept: [noise.accept_cut.size]u8 };
    fn take(y: *Tally, frame: []const u8) Answer {
        const m = y.opens.add(frame) orelse return .none;
        y.number += 1;
        var out: [noise.accept_cut.size]u8 = undefined;
        const a = noise.Accepted.init(&y.key, &@splat(y.number), &m, &out) orelse return .stranger;
        y.session = .{ .send = .{ .key = a.keys.to_player[0..16].* }, .receive = .{ .key = a.keys.to_tally[0..16].* } };
        return .{ .accept = out };
    }
};
/// Gives the frames of an Accept to the remote.
fn give(s: *Secure, m: *const [noise.accept_cut.size]u8, t: i64) In {
    var b: [max_frame]u8 = undefined;
    const first = s.receive(noise.accept_cut.frame(m, 0, &b), false, t);
    testing.expectEqual(.nothing, first) catch unreachable;
    return s.receive(noise.accept_cut.frame(m, 1, &b), false, t);
}
fn givePair(s: *Secure, key: *const Key, cable: bool, t: i64) void {
    for (0..2) |i| {
        var b: [18]u8 = undefined;
        testing.expectEqual(.nothing, s.receive(noise.pair_cut.frame(key, i, &b), cable, t)) catch unreachable;
    }
}

test "the examples of Go: the handshake and the sealed frames" {
    var lines = std.mem.tokenizeScalar(u8, @embedFile("frames.txt"), '\n');
    Bench.reset();
    var at: usize = 0;
    var s = Bench.start();
    var seen: usize = 0;
    var player: Key = undefined;
    var opened = false;
    while (lines.next()) |line| if (line[0] != '#') {
        seen += 1;
        var it = std.mem.tokenizeScalar(u8, line, ' ');
        const name = it.next().?;
        const is = struct {
            fn is(a: []const u8, b: []const u8) bool {
                return std.mem.eql(u8, a, b);
            }
        }.is;
        var b: [64]u8 = undefined;
        if (is(name, "up") or is(name, "down")) {
            const n = try std.fmt.parseInt(u64, it.next().?, 10);
            const frame = hex(&b, it.next().?);
            var c: [64]u8 = undefined;
            const sealed = hex(&c, it.next().?);
            const key = if (is(name, "up")) s.session.?.send.key else s.session.?.receive.key;
            var from: Sender = .{ .key = key, .next = n };
            var out: [max_frame]u8 = undefined;
            try testing.expectEqualSlices(u8, sealed, from.seal(frame, &out));
            var to: Receiver = .{ .key = key, .top = n };
            try testing.expectEqualSlices(u8, frame, to.open(sealed, &out).?);
            try testing.expectEqual(null, to.open(sealed, &out));
            continue;
        }
        const v = hex(&b, it.next().?);
        if (is(name, "player")) {
            player = v[0..32].*;
            Secure.send(&s, &.{ 0x01, 1 });
        }
        if (is(name, "pair")) {
            try testing.expectEqual(.nothing, s.receive(v, true, 0));
            at = Bench.count;
        }
        if (is(name, "open")) {
            if (Bench.take(&at) == null or v[0] == noise.open_cut.kind) { // the Open with the key of the example
                s.opening = .init(&s.paired.?, &player);
                at = Bench.count;
                s.open();
            } else at -= 1;
            try testing.expectEqualSlices(u8, v, Bench.take(&at).?);
        }
        if (is(name, "accept")) opened = s.receive(v, false, 0) == .opened;
    };
    try testing.expect(opened);
    try testing.expectEqual(25, seen);
}

const hello = [_]u8{ 0x01, 1, 2, 3 };
/// Sends a Hello and carries the frames both ways. False if tally does not get it.
fn talk(s: *Secure, y: *Tally, at: *usize, cable: bool, t: i64) bool {
    Bench.time = t;
    s.step(t);
    Secure.send(s, &hello);
    while (Bench.take(at)) |f| {
        if (y.session) |*x| {
            var buf: [max_frame]u8 = undefined;
            if (x.receive.open(f, &buf)) |g| {
                testing.expectEqualSlices(u8, &hello, g) catch unreachable;
                const root = s.receive(x.send.seal(&.{ 0x81, 9 }, &buf), cable, t);
                testing.expectEqualSlices(u8, &.{ 0x81, 9 }, root.frame) catch unreachable;
                return true;
            }
        }
        switch (y.take(f)) {
            .none => {},
            .accept => |a| if (give(s, &a, t) == .opened) Secure.send(s, &hello),
            .stranger => givePair(s, &y.key, cable, t),
        }
    }
    return false;
}

test "pairs over the cable, and only that writes the flash" {
    Bench.reset();
    var at: usize = 0;
    var y: Tally = .{ .key = @splat(5) };
    var s = Bench.start();
    try testing.expect(talk(&s, &y, &at, true, 0));
    // Open, Open with the key, Hello
    try testing.expectEqual(3 + 3 + 1, Bench.count);
    s = Bench.start();
    try testing.expect(talk(&s, &y, &at, true, 0));
    try testing.expectEqual(7 + 4, Bench.count);
    // The session goes on, but not after a silence.
    try testing.expect(talk(&s, &y, &at, true, 1_000_000));
    try testing.expectEqual(11 + 1, Bench.count);
    try testing.expect(talk(&s, &y, &at, true, 3_600_000_000));
    try testing.expectEqual(12 + 4, Bench.count);
    try testing.expectEqual(1, Bench.writes);
}
test "a radio gives no key, and a wrong key has no session" {
    Bench.reset();
    var at: usize = 0;
    var y: Tally = .{ .key = @splat(5) };
    var s = Bench.start();
    try testing.expect(!talk(&s, &y, &at, false, 0));
    givePair(&s, &y.key, false, 0);
    try testing.expectEqual(null, s.paired);
    Bench.pairWith(@splat(6));
    s = Bench.start();
    try testing.expect(!talk(&s, &y, &at, false, 0));
    try testing.expectEqual(null, s.session);
}
test "without random numbers, or a place for the key, there is no link" {
    Bench.reset();
    var at: usize = 0;
    var y: Tally = .{ .key = @splat(5) };
    Bench.full = true;
    var s = Bench.start();
    try testing.expect(!talk(&s, &y, &at, true, 0));
    try testing.expect(s.full and s.paired == null and s.session == null);
    Bench.full = false;
    try testing.expect(talk(&s, &y, &at, true, again_us));
    try testing.expect(!s.full);
    Bench.dice = null;
    s = Bench.start();
    at = Bench.count;
    try testing.expect(!talk(&s, &y, &at, true, 0));
    try testing.expectEqual(at, Bench.count); // nothing went
    Bench.dice = .init(2);
    try testing.expect(talk(&s, &y, &at, true, again_us));
}
test "tally starts again: a handshake after 200 ms, and the last session lives until then" {
    Bench.reset();
    var at: usize = 0;
    var y: Tally = .{ .key = @splat(5) };
    Bench.pairWith(y.key);
    var s = Bench.start();
    try testing.expect(talk(&s, &y, &at, true, 0));
    var old = y;
    y.session = null;
    const t = 1_000_000;
    try testing.expect(!talk(&s, &y, &at, true, t));
    try testing.expect(s.busy());
    s.step(t + patience_us - 1);
    try testing.expectEqual(null, Bench.take(&at));
    Bench.time = t + patience_us;
    s.step(Bench.time);
    var open: [3][19]u8 = undefined;
    var a: [noise.accept_cut.size]u8 = undefined;
    for (&open) |*o| {
        const f = Bench.take(&at).?;
        @memcpy(o[0..f.len], f);
        switch (y.take(f)) {
            .accept => |x| a = x,
            else => {},
        }
    }
    // A frame of the last session still comes.
    var b: [max_frame]u8 = undefined;
    try testing.expect(s.receive(old.session.?.send.seal(&.{ 0x83, 9, 1 }, &b), false, Bench.time) == .frame);
    // Only so many tries for one frame, and each one is the same.
    Secure.send(&s, &hello);
    at = Bench.count;
    for (0..100) |_| {
        Bench.time += 10_000;
        s.step(Bench.time);
    }
    for (0..max_tries) |_| for (&open) |*o| {
        const f = Bench.take(&at).?;
        try testing.expectEqualSlices(u8, o[0..f.len], f);
    };
    try testing.expectEqual(null, Bench.take(&at));
    // Wrong answers cost only so much time, and the next Open takes the right one.
    var bad = a;
    bad[40] ^= 1;
    for (0..max_wrong) |_| try testing.expectEqual(.nothing, give(&s, &bad, Bench.time));
    try testing.expectEqual(.nothing, give(&s, &a, Bench.time));
    s.open();
    try testing.expectEqual(.opened, give(&s, &a, Bench.time));
    try testing.expectEqual(.nothing, give(&s, &a, Bench.time));
}
test "a long session gets new keys, and nothing stays of an old one" {
    Bench.reset();
    var at: usize = 0;
    var y: Tally = .{ .key = @splat(5) };
    Bench.pairWith(y.key);
    var s = Bench.start();
    try testing.expect(talk(&s, &y, &at, true, 0));
    const first = s.session.?.send.key;
    var t: i64 = 0;
    while (t < renew_us - 1_000_000) {
        t += 1_000_000;
        try testing.expect(talk(&s, &y, &at, true, t));
        Bench.count = 0;
        at = 0;
    }
    try testing.expectEqual(first, s.session.?.send.key);
    for (0..2) |_| { // it does not start before somebody has the time for `prepare`
        t += 1_000_000;
        try testing.expect(talk(&s, &y, &at, true, t));
    }
    try testing.expectEqual(first, s.session.?.send.key);
    s.prepare();
    const private = &s.opening.?.private;
    t += 1_000_000;
    try testing.expect(talk(&s, &y, &at, true, t));
    try testing.expect(!std.mem.eql(u8, &first, &s.session.?.send.key));
    try testing.expectEqual(null, s.opening);
    try testing.expectEqual([1]u8{0} ** 32, private.*);
    const key = &s.session.?.send.key;
    s.step(t + silence_us);
    try testing.expectEqual(null, s.session);
    try testing.expectEqual([1]u8{0} ** 16, key.*);
}
/// How many copies of a secret are on the stack that ended functions used. `hidden` is not the secret itself. A
/// local array does not work for this: Zig fills it first.
noinline fn copies(hidden: []const u8) usize {
    const top = @frameAddress();
    var n: usize = 0;
    for (hidden.len..50_000) |below| {
        const p: [*]const volatile u8 = @ptrFromInt(top - below);
        for (hidden, 0..) |h, i| {
            if (h ^ 0x5a != p[i]) break;
        } else n += 1;
    }
    return n;
}
test "no copy of a key stays on the stack" {
    Bench.reset();
    Bench.pairWith(@splat(5));
    var s = Bench.start();
    s.prepare();
    var private: [32]u8 = undefined;
    for (&private, &s.opening.?.private) |*h, x| h.* = x ^ 0x5a;
    try testing.expectEqual(0, copies(&private));
    Secure.send(&s, &hello);
    var out: [noise.accept_cut.size]u8 = undefined;
    _ = noise.Accepted.init(&@splat(5), &@splat(7), &s.opening.?.message, &out).?;
    noise.burn();
    try testing.expectEqual(.opened, give(&s, &out, 0));
    var key: [16]u8 = undefined;
    for (&key, &s.session.?.send.key) |*h, x| h.* = x ^ 0x5a;
    try testing.expectEqual(0, copies(&private));
    var b: [max_frame]u8 = undefined;
    _ = s.session.?.send.seal(&hello, &b);
    s.end();
    try testing.expectEqual(0, copies(&key));
}
test "an empty message from somebody with the key" {
    var b: [head + tag_size]u8 = .{ form_message, 0 } ++ [1]u8{0} ** tag_size;
    const tag = ascon(&@splat(3), &nonceOf(form_message, 0), b[head..head], false);
    b[head..].* = tag[0..tag_size].*;
    var to: Receiver = .{ .key = @splat(3) };
    var out: [max_frame]u8 = undefined;
    try testing.expectEqual(null, to.open(&b, &out));
}
test "a message that is not sealed does nothing, and an update is one" {
    Bench.reset();
    var at: usize = 0;
    var y: Tally = .{ .key = @splat(5) };
    Bench.pairWith(y.key);
    var s = Bench.start();
    for (0..2) |i| {
        for ([_]u8{ 0x81, 0x82, 0x83, 0x84, 0xc1, 0xc2 }) |kind| for (1..max_frame + 1) |size| for ([_]bool{ false, true }) |cable| {
            try testing.expectEqual(.nothing, s.receive((&([1]u8{kind} ** max_frame))[0..size], cable, 0));
        };
        if (i == 0) try testing.expect(talk(&s, &y, &at, true, 0));
    }
}
test "frames that are changed, repeated, late or cut" {
    var from: Sender = .{ .key = @splat(3) };
    var to: Receiver = .{ .key = @splat(3) };
    var out: [max_frame]u8 = undefined;
    for ([_][]const u8{ &hello, &(.{ part_type, 1, 2, 3 } ++ [1]u8{9} ** 12) }) |frame| {
        var b: [max_frame]u8 = undefined;
        const f = b[0..from.seal(frame, &b).len];
        for (0..f.len * 8) |bit| {
            f[bit / 8] ^= @as(u8, 1) << @intCast(bit % 8);
            try testing.expectEqual(null, to.open(f, &out));
            f[bit / 8] ^= @as(u8, 1) << @intCast(bit % 8);
        }
        for (0..f.len) |n| {
            try testing.expectEqual(null, to.open(f[0..n], &out));
        }
        try testing.expectEqualSlices(u8, frame, to.open(f, &out).?);
        try testing.expectEqual(null, to.open(f, &out));
    }
    var b: [100][max_frame]u8 = undefined;
    for (&b) |*x| _ = from.seal(&hello, x);
    const size = head + hello.len + tag_size;
    for ([_]usize{ 0, 3, 2, 1, 70, 7, 6, 70, 99, 7, 98, 98 }, [_]bool{ true, true, true, true, true, true, false, false, true, false, true, false }) |n, ok|
        try testing.expectEqual(ok, to.open(b[n][0..size], &out) != null);
}
test "a tally that accepts and never answers gets few handshakes" {
    Bench.reset();
    var at: usize = 0;
    var y: Tally = .{ .key = @splat(5) };
    Bench.pairWith(y.key);
    var s = Bench.start();
    var opens: usize = 0;
    while (Bench.time < 60_000_000) : (Bench.time += 10_000) {
        s.step(Bench.time);
        if (@mod(Bench.time, 1_000_000) == 0) Secure.send(&s, &hello); // as the link
        while (Bench.take(&at)) |f| switch (y.take(f)) {
            .accept => |a| {
                opens += 1;
                if (give(&s, &a, Bench.time) == .opened) Secure.send(&s, &hello);
            },
            else => {},
        };
        Bench.count = 0;
        at = 0;
    }
    try testing.expect(opens > 10 and opens < 30);
    try testing.expect(!s.busy());
}
test "wrong bytes never panic, and open nothing" {
    Bench.reset();
    var at: usize = 0;
    var y: Tally = .{ .key = @splat(5) };
    Bench.pairWith(y.key);
    var s = Bench.start();
    try testing.expect(talk(&s, &y, &at, true, 0));
    var random = std.Random.DefaultPrng.init(1);
    const r = random.random();
    for (0..200_000) |n| {
        var b: [40]u8 = undefined;
        r.bytes(&b);
        if (r.boolean()) b[0] = ([_]u8{ 0x28, 0x2a, 0x2b, 0x2c, 0x2d, 0x2e, form_message, form_part })[r.uintLessThan(usize, 8)];
        if (n % 20_000 == 0) s.open();
        const size = if (r.boolean()) max_frame else r.uintAtMost(usize, b.len);
        try testing.expectEqual(.nothing, s.receive(b[0..size], false, 1000));
        _ = parse(b[0..r.uintAtMost(usize, b.len)]);
    }
}
