//! The handshake of the secure link: Noise_NNpsk0_25519_ChaChaPoly_SHA256 of https://noiseprotocol.org/noise.html,
//! with no change. The names of the steps are those of its chapters 5 and 7. Go has a library for it, and the tests
//! compare both, and the public vectors. std.crypto has all the parts.
//!
//! It also cuts the messages into frames of the radio: internal/player/secure/noise.go has the layout.
const std = @import("std");
const wire = @import("wire.zig");
const X25519 = std.crypto.dh.X25519;
const Sha256 = std.crypto.hash.sha2.Sha256;
const Hmac = std.crypto.auth.hmac.sha2.HmacSha256;
const Cipher = std.crypto.aead.chacha_poly.ChaCha20Poly1305;

const name = "Noise_NNpsk0_25519_ChaChaPoly_SHA256";
const prologue = "tally-remote";
const tag_size = Cipher.tag_length;
const overhead = 32 + tag_size; // a public key and a tag

pub fn erase(x: anytype) void {
    std.crypto.secureZero(u8, std.mem.asBytes(x));
}

/// Clears the stack below the caller, where functions that ended left copies of keys.
pub noinline fn burn() void {
    var b: [8192]u8 = undefined;
    std.crypto.secureZero(u8, &b);
}

const Symmetric = struct {
    h: [32]u8,
    ck: [32]u8,
    /// Each key seals only one payload here, so its nonce is always 0.
    k: [32]u8 = undefined,

    fn init(pro: []const u8) Symmetric {
        var s: Symmetric = .{ .h = undefined, .ck = undefined };
        Sha256.hash(name, &s.h, .{}); // it has more than 32 bytes
        s.ck = s.h;
        s.mixHash(pro);
        return s;
    }
    fn mixHash(s: *Symmetric, data: []const u8) void {
        var h = Sha256.init(.{});
        h.update(&s.h);
        h.update(data);
        h.final(&s.h);
    }
    fn hkdf(s: *const Symmetric, input: []const u8, comptime n: usize) [n][32]u8 {
        var temp: [32]u8 = undefined;
        defer erase(&temp);
        Hmac.create(&temp, input, &s.ck);
        var out: [n][32]u8 = undefined;
        for (0..n) |i| {
            var m = Hmac.init(&temp);
            if (i > 0) m.update(&out[i - 1]);
            m.update(&.{@intCast(i + 1)});
            m.final(&out[i]);
        }
        return out;
    }
    fn mixKey(s: *Symmetric, input: []const u8) void {
        s.ck, s.k = s.hkdf(input, 2);
    }
    fn mixKeyAndHash(s: *Symmetric, input: []const u8) void {
        s.ck, const h, s.k = s.hkdf(input, 3);
        s.mixHash(&h);
    }
    /// The token e, with the change for a pattern that has a shared key.
    fn mixPublic(s: *Symmetric, key: *const [32]u8) void {
        s.mixHash(key);
        s.mixKey(key);
    }
    /// out has the size of text and a tag.
    fn encryptAndHash(s: *Symmetric, text: []const u8, out: []u8) void {
        Cipher.encrypt(out[0..text.len], out[text.len..][0..tag_size], text, &s.h, @splat(0), s.k);
        s.mixHash(out);
    }
    fn decryptAndHash(s: *Symmetric, b: []const u8, text: []u8) bool {
        Cipher.decrypt(text, b[0..text.len], b[text.len..][0..tag_size].*, &s.h, @splat(0), s.k) catch return false;
        s.mixHash(b);
        return true;
    }
};

/// The keys of a session, for the two directions.
pub const Keys = struct { to_tally: [32]u8, to_player: [32]u8 };

fn split(s: *const Symmetric) Keys {
    const k = s.hkdf("", 2);
    return .{ .to_tally = k[0], .to_player = k[1] };
}

/// The side that starts. Making one takes an X25519 (20 to 26 ms on the remote), and `finish` takes another one.
pub const Opening = struct {
    private: [32]u8,
    state: Symmetric,
    message: [open_cut.size]u8 = undefined,

    /// `private` must be random, and each one goes in one Opening only.
    pub fn init(key: *const [32]u8, private: *const [32]u8) ?Opening {
        var o: Opening = undefined;
        return if (o.write(prologue, key, private, &.{wire.version}, &o.message)) o else null;
    }
    fn write(o: *Opening, pro: []const u8, key: *const [32]u8, private: *const [32]u8, payload: []const u8, out: []u8) bool {
        o.private = private.*;
        o.state = .init(pro);
        o.state.mixKeyAndHash(key);
        out[0..32].* = X25519.recoverPublicKey(private.*) catch return false;
        o.state.mixPublic(out[0..32]);
        o.state.encryptAndHash(payload, out[32..]);
        return true;
    }
    /// The keys, if the answer is from somebody with the shared key. A wrong one changes nothing.
    pub fn finish(o: *const Opening, answer: *const [accept_cut.size]u8) ?Keys {
        return o.read(answer, &.{});
    }
    fn read(o: *const Opening, answer: []const u8, payload: []u8) ?Keys {
        var s = o.state;
        defer erase(&s);
        s.mixPublic(answer[0..32]);
        var shared = X25519.scalarmult(o.private, answer[0..32].*) catch return null;
        defer erase(&shared);
        s.mixKey(&shared);
        return if (s.decryptAndHash(answer[32..], payload)) split(&s) else null;
    }
};

/// How a message goes in frames: the kind and the number of the piece, then the bytes. In a marked one the first
/// byte of the message is between them, so that the pieces of two messages do not mix.
pub const Cut = struct {
    kind: u8,
    pieces: usize,
    bytes: usize,
    size: usize,
    marked: bool,

    fn head(comptime c: Cut) usize {
        return if (c.marked) 2 else 1;
    }
    pub fn frame(comptime c: Cut, m: *const [c.size]u8, i: usize, buf: *[c.head() + c.bytes]u8) []const u8 {
        buf[0] = c.kind + @as(u8, @intCast(i));
        if (c.marked) buf[1] = m[0];
        const part = m[i * c.bytes .. @min((i + 1) * c.bytes, c.size)];
        @memcpy(buf[c.head()..][0..part.len], part);
        return buf[0 .. c.head() + part.len];
    }
};
pub const open_cut: Cut = .{ .kind = 0x28, .pieces = 3, .bytes = 17, .size = overhead + 1, .marked = true };
pub const accept_cut: Cut = .{ .kind = 0x2b, .pieces = 2, .bytes = 24, .size = overhead, .marked = false };
pub const pair_cut: Cut = .{ .kind = 0x2d, .pieces = 2, .bytes = 16, .size = 32, .marked = true };

/// Collects the pieces of a message.
pub fn Whole(comptime c: Cut) type {
    return struct {
        m: [c.size]u8 = undefined,
        mark: u8 = 0,
        here: std.StaticBitSet(c.pieces) = .initEmpty(),

        /// The message, when b is the last piece of it that was not here.
        pub fn add(w: *@This(), b: []const u8) ?[c.size]u8 {
            if (b.len <= c.head() or b[0] < c.kind or b[0] - c.kind >= c.pieces) return null;
            const i = b[0] - c.kind;
            const part = b[c.head()..];
            if (part.len != @min(c.bytes, c.size - i * c.bytes)) return null;
            if (c.marked and b[1] != w.mark) {
                w.here = .initEmpty();
                w.mark = b[1];
            }
            @memcpy(w.m[i * c.bytes ..][0..part.len], part);
            w.here.set(i);
            if (w.here.count() < c.pieces) return null;
            defer w.* = .{};
            return w.m;
        }
    };
}

const testing = std.testing;

/// The side of tally, for the tests.
pub const Accepted = struct {
    keys: Keys,

    pub fn init(key: *const [32]u8, private: *const [32]u8, message: *const [open_cut.size]u8, out: *[accept_cut.size]u8) ?Accepted {
        var payload: [1]u8 = undefined;
        return answer(prologue, key, private, message, &payload, &.{}, out);
    }
    fn answer(pro: []const u8, key: *const [32]u8, private: *const [32]u8, message: []const u8, payload: []u8, ours: []const u8, out: []u8) ?Accepted {
        var s: Symmetric = .init(pro);
        s.mixKeyAndHash(key);
        s.mixPublic(message[0..32]);
        if (!s.decryptAndHash(message[32..], payload)) return null;
        out[0..32].* = X25519.recoverPublicKey(private.*) catch return null;
        s.mixPublic(out[0..32]);
        s.mixKey(&(X25519.scalarmult(private.*, message[0..32].*) catch return null));
        s.encryptAndHash(ours, out[32..]);
        return .{ .keys = split(&s) };
    }
};

test "the public vectors" {
    var lines = std.mem.tokenizeScalar(u8, @embedFile("noise.txt"), '\n');
    var seen: usize = 0;
    while (lines.next()) |line| if (line[0] != '#') {
        seen += 1;
        var b: [10][64]u8 = undefined;
        var v: [10][]const u8 = undefined;
        var it = std.mem.tokenizeScalar(u8, line, ' ');
        for (&v, &b) |*x, *buf| {
            const s = it.next().?;
            x.* = if (s[0] == '-') "" else try std.fmt.hexToBytes(buf, s);
        }
        const key = v[3][0..32];
        var o: Opening = undefined;
        var out: [64]u8 = undefined;
        var payload: [64]u8 = undefined;
        try testing.expect(o.write(v[2], key, v[0][0..32], v[4], out[0..v[5].len]));
        try testing.expectEqualSlices(u8, v[5], out[0..v[5].len]);
        const a = Accepted.answer(v[2], key, v[1][0..32], v[5], payload[0..v[4].len], v[6], out[0..v[7].len]).?;
        try testing.expectEqualSlices(u8, v[4], payload[0..v[4].len]);
        try testing.expectEqualSlices(u8, v[7], out[0..v[7].len]);
        const k = o.read(v[7], payload[0..v[6].len]).?;
        try testing.expectEqualSlices(u8, v[6], payload[0..v[6].len]);
        try testing.expectEqual(a.keys, k);
        // The third message of the vector is the first one with a key of the session.
        var s: Symmetric = .init("");
        s.k = k.to_tally;
        Cipher.encrypt(out[0..v[8].len], out[v[8].len..][0..tag_size], v[8], "", @splat(0), s.k);
        try testing.expectEqualSlices(u8, v[9], out[0..v[9].len]);
    };
    try testing.expectEqual(4, seen);
}
test "a changed answer, another key and a bad public key give no session" {
    const key: [32]u8 = @splat(5);
    const o = Opening.init(&key, &@splat(1)).?;
    var out: [accept_cut.size]u8 = undefined;
    const a = Accepted.init(&key, &@splat(2), &o.message, &out).?;
    try testing.expectEqual(null, Accepted.init(&@splat(6), &@splat(2), &o.message, &out));
    for (0..out.len) |i| { // one bit of each byte: each try takes an X25519
        out[i] ^= 1;
        try testing.expectEqual(null, o.finish(&out));
        out[i] ^= 1;
    }
    try testing.expectEqual(null, o.finish(&@splat(0)));
    try testing.expectEqual(a.keys, o.finish(&out).?);
    try testing.expect(!std.mem.eql(u8, &a.keys.to_tally, &a.keys.to_player));
}
test "pieces that are lost, repeated, mixed or wrong" {
    var w: Whole(open_cut) = .{};
    var m: [2][open_cut.size]u8 = .{ @splat(1), @splat(2) };
    for (&m) |*x| for (x[1..], 0..) |*y, i| {
        y.* = @intCast(i);
    };
    var b: [19]u8 = undefined;
    const Step = struct { usize, usize };
    for ([_]Step{ .{ 0, 2 }, .{ 0, 0 }, .{ 0, 0 }, .{ 1, 1 }, .{ 1, 0 } }) |s| try testing.expectEqual(null, w.add(open_cut.frame(&m[s[0]], s[1], &b)));
    try testing.expectEqual(m[1], w.add(open_cut.frame(&m[1], 2, &b)).?);
    for ([_]Step{ .{ 0, 2 }, .{ 0, 1 } }) |s| try testing.expectEqual(null, w.add(open_cut.frame(&m[s[0]], s[1], &b)));
    const last = open_cut.frame(&m[0], 0, &b);
    for (0..last.len) |n| try testing.expectEqual(null, w.add(last[0..n]));
    try testing.expectEqual(m[0], w.add(last).?);
}
