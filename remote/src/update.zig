//! Takes a new program from tally, over the sealed link. internal/player/wire/frozen in Go has the messages, and
//! says why they never change. docs/harmony-remote.md, "Updates over the link", has the rules.
//! The remote does the work: it says what it runs, tally says what it has, and the remote asks for each piece while
//! nobody uses it. All stays in RAM until the starter writes it. No input and output here.
const std = @import("std");
const builtin = @import("builtin");
const slots = @import("slots.zig");
const sys = @import("sys.zig");
const Net = @import("link.zig").Net;

const type_have = 0x41;
const type_need = 0x42;
const type_offer = 0xc1;
const type_chunk = 0xc2;

const chunk_size = 12;
const max_program = 1 << 20;
const max_chunks = 1 << 15;
const sum_size = 32; // the SHA-256 is the start of the file
/// The chunks for one question. A key press waits behind them, at most: 16 ms on the radio.
const burst = 4;
const patience_us = 100_000; // for the chunks of a question
const max_misses = 5; // questions with no answer, until it asks what tally has
const have_us = 1_000_000;
const max_wrong = 3; // files with a wrong checksum
const probe_us = 500_000;

/// The start of a SHA-256. It names a program.
pub const Name = [6]u8;
pub const State = enum(u8) { by_hand, ready, power, waits, failed, kept };

/// Nothing if the text is no SHA-256.
fn nameOf(sum: []const u8) Name {
    return if (sum.len == 64) nameOfDigits(sum[0..12]) else @splat(0);
}
fn nameOfDigits(digits: []const u8) Name {
    var n: Name = @splat(0);
    if (digits.len == 12) _ = std.fmt.hexToBytes(&n, digits) catch return @splat(0);
    return n;
}

const Offer = struct { size: u32, file: u32, name: Name };

pub const Now = struct {
    hello: bool, // a Hello went a moment ago. tally always answers that
    display: bool,
    linked: bool, // tally takes the other messages too
    quiet: bool, // nobody uses the remote
    power: bool, // on USB power, or the battery has enough
};

/// What a person or tally does with the remote.
pub const Use = struct {
    touching: bool = false,
    unused_for: i64, // microseconds since the last key or touch
    finding: bool = false, // "find me"
    waking: bool = false,
    moving: bool = false, // a page
    loading: bool = false, // pages
    events: bool = false, // on their way
    infrared: bool = false,
    keys: bool = false,
    pointer: bool = false,
    app: bool = false, // the trackpad, the keyboard or the gamepad shows
    dark_for: ?i64 = null, // since the display went off
};
/// tally closes an app 3 s after the last message of a remote with a dark display. The remote does not see that.
const app_us = 4_000_000;

pub fn quiet(u: Use) bool {
    if (u.touching or u.finding or u.waking or u.moving or u.loading or u.events or u.infrared or u.keys or u.pointer) return false;
    if (u.app and (u.dark_for orelse 0) < app_us) return false;
    return u.unused_for > 300_000;
}

var file: [max_chunks * chunk_size]u8 = @splat(0);
var program: [max_program]u8 = @splat(0);

pub const Update = struct {
    net: Net,
    /// The checksum of the program that runs, or "" without the starter: then it takes no update.
    runs: []const u8 = "",
    /// One that did not work here, or "".
    refused: []const u8 = "",

    /// A person loaded the version that runs: the first digits of what tally had then, or slots.Kept.not_seen. "" is not so.
    kept: []const u8 = "",
    kept_text: [12]u8 = undefined,

    offer: ?Offer = null,
    /// The way for the next update works: a piece of a program came. If tally has no program, its answer is enough.
    reached: bool = false,
    probe_at: i64 = -probe_us,
    /// Whether the file unpacks well. The decompressor of Zig can end the program at a wrong file, so main.zig asks a
    /// child.
    whole: *const fn (*const fn () bool) bool = here,
    answered: bool = false, // since the start of the session, the last change, or the last loss
    told: State = .by_hand,
    power: bool = false,
    have_at: i64 = -have_us,
    base: u32 = 0, // all chunks before this one are here
    got: u8 = 0, // bit i is the chunk base+i
    asked_at: ?i64 = null,
    misses: u8 = 0,
    wrong: u8 = 0,
    failed: bool = false, // the starter did not take it. A new try would only wear out the flash

    fn state(u: *const Update) State {
        if (u.runs.len == 0) return .by_hand;
        if (u.stays()) return .kept;
        if (u.failed) return .failed;
        if (!u.power) return .power;
        return if (u.complete()) .waits else .ready;
    }
    /// The version of a person stays until tally has another program than at the time of the load.
    fn stays(u: *const Update) bool {
        if (u.kept.len == 0) return false;
        if (std.mem.eql(u8, u.kept, slots.Kept.not_seen)) return true;
        const name = nameOfDigits(u.kept);
        return if (u.offer) |o| std.mem.eql(u8, &o.name, &name) else !std.mem.allEqual(u8, &name, 0);
    }
    /// The first look at what tally has, after a person loaded a version. The starter must keep it: `start keep`.
    pub fn seen(u: *Update) ?*const [12]u8 {
        if (!std.mem.eql(u8, u.kept, slots.Kept.not_seen)) return null;
        const o = u.offer orelse return null;
        if (o.size == 0) return null;
        // If it is the same program, the remote is as after an update.
        const name = if (std.mem.eql(u8, &o.name, &nameOf(u.runs))) @as(Name, @splat(0)) else o.name;
        u.kept_text = std.fmt.bytesToHex(name, .lower);
        u.kept = &u.kept_text;
        return &u.kept_text;
    }
    fn chunks(o: Offer) u32 {
        return (o.file + chunk_size - 1) / chunk_size;
    }
    /// An offer that this remote wants.
    fn wanted(u: *const Update) ?Offer {
        const o = u.offer orelse return null;
        if (u.runs.len == 0 or u.stays() or u.failed or u.wrong >= max_wrong) return null;
        if (o.size == 0 or o.size > max_program or o.file <= sum_size or o.file > file.len) return null;
        if (std.mem.eql(u8, &o.name, &nameOf(u.runs)) or std.mem.eql(u8, &o.name, &nameOf(u.refused))) return null;
        return o;
    }
    pub fn complete(u: *const Update) bool {
        return u.base >= chunks(u.wanted() orelse return false);
    }
    /// In percent, or null if there is nothing to do. 100 if it waits: for the display, or for power.
    pub fn progress(u: *const Update) ?u32 {
        const o = u.wanted() orelse return null;
        return if (u.power) u.base * 100 / chunks(o) else 100;
    }
    fn loading(u: *const Update) bool {
        return u.power and u.wanted() != null and !u.complete();
    }
    /// A step is due soon.
    pub fn busy(u: *const Update) bool {
        return u.loading() and u.answered;
    }

    /// An answer of tally is due soon. The radio must bring it, also while the display is off.
    pub fn waits(u: *const Update, t: i64) bool {
        const asked = u.asked_at orelse t - 200_000;
        return t - asked < 200_000 or (!u.answered and t - u.have_at < 200_000) or (!u.reached and t - u.probe_at < 200_000);
    }

    /// A new session: tally can be another one.
    pub fn opened(u: *Update) void {
        u.answered = false;
    }
    /// False if the frame is not for the update.
    pub fn receive(u: *Update, b: []const u8, t: i64) bool {
        if (b.len == 0 or b[0] & 0x70 != 0x40) return false;
        if (b.len == 15 and b[0] == type_offer) {
            const o: Offer = .{ .size = std.mem.readInt(u32, b[1..5], .little), .file = std.mem.readInt(u32, b[5..9], .little), .name = b[9..15].* };
            u.answered = true;
            if (o.file <= sum_size) u.reached = true;
            u.asked_at = null;
            u.misses = 0;
            if (u.offer) |old| if (std.meta.eql(old, o)) return true; // go on where it was
            u.offer = o;
            u.wrong = 0;
            u.failed = false;
            u.again();
        } else if (b.len > 3 and b.len <= 3 + chunk_size and b[0] == type_chunk) u.chunk(std.mem.readInt(u16, b[1..3], .little), b[3..], t);
        return true;
    }
    fn again(u: *Update) void {
        u.base = 0;
        u.got = 0;
        u.asked_at = null;
    }
    fn chunk(u: *Update, index: u32, bytes: []const u8, t: i64) void {
        if (u.offer) |o| if (index == 0 and u.answered and bytes.len == chunk_size and std.mem.startsWith(u8, bytes, &o.name)) {
            u.reached = true;
        };
        const o = u.wanted() orelse return;
        // Before an offer of this session, nobody knows of which file it is.
        if (!u.answered or index < u.base or index >= @min(u.base + burst, chunks(o))) return;
        const at = index * chunk_size;
        if (bytes.len != @min(chunk_size, o.file - at)) return;
        @memcpy(file[at..][0..bytes.len], bytes);
        u.got |= @as(u8, 1) << @intCast(index - u.base);
        u.misses = 0;
        if (u.asked_at != null) u.asked_at = t;
        const all = @min(burst, chunks(o) - u.base);
        if (@popCount(u.got) < all) {
            // They come in order. So after the last one, the others are lost, and nothing else will come.
            if (index + 1 == u.base + all) u.asked_at = null;
            return;
        }
        u.base += all;
        u.got = 0;
        u.asked_at = null;
    }

    pub fn step(u: *Update, now: Now, t: i64) void {
        u.power = now.power;
        if (u.state() != u.told) u.answered = false; // tally writes it in its log
        if ((!u.answered or !now.linked) and (now.hello or (!now.display and u.loading() and t - u.have_at >= have_us))) {
            u.have_at = t;
            u.told = u.state();
            const b = [_]u8{ type_have, @intFromEnum(u.told) } ++ nameOf(u.runs) ++ nameOf(u.refused);
            u.net.send(u.net.context, &b);
        }
        // One piece shows that this version can load the next one, also when it wants nothing now.
        if (u.runs.len > 0 and u.answered and !u.reached and !u.loading() and t - u.probe_at >= probe_us) {
            u.probe_at = t;
            u.need(0, 1);
        }
        if (!now.quiet or !u.loading() or !u.answered) return;
        if (u.asked_at) |at| {
            if (t - at < patience_us) return;
            u.misses += 1;
            if (u.misses >= max_misses) {
                u.misses = 0;
                u.answered = false;
                u.asked_at = null;
                return;
            }
        }
        // From the first one that is not here. One that comes twice does no harm.
        const first = u.base + @ctz(~u.got);
        const n = @min(u.base + burst, chunks(u.offer.?)) - first;
        u.need(first, n);
        u.asked_at = t;
    }
    fn need(u: *Update, first: u32, n: u32) void {
        const at = std.mem.toBytes(std.mem.nativeToLittle(u16, @intCast(first)));
        u.net.send(u.net.context, &.{ type_need, at[0], at[1], @intCast(n) });
    }

    /// The whole program, checked, for the starter. Null: the file was wrong, and comes again.
    pub fn take(u: *Update) ?struct { program: []const u8, sum: slots.Sum } {
        const o = u.wanted() orelse return null;
        if (!u.complete()) return null;
        taken = o;
        if (u.whole(unpacks)) if (unpack(file[0..o.file], o.size)) |bytes| {
            const sum = slots.sumOf(bytes);
            const want = std.fmt.bytesToHex(file[0..sum_size].*, .lower);
            if (std.mem.eql(u8, &sum, &want) and std.mem.eql(u8, &o.name, &nameOf(&sum))) return .{ .program = bytes, .sum = sum };
        };
        u.wrong += 1;
        u.again();
        return null;
    }
};

var taken: Offer = undefined;
fn unpacks() bool {
    return unpack(file[0..taken.file], taken.size) != null;
}
fn here(f: *const fn () bool) bool {
    return f();
}
fn unpack(bytes: []const u8, size: u32) ?[]const u8 {
    var in: std.Io.Reader = .fixed(bytes[sum_size..]);
    var out: std.Io.Writer = .fixed(program[0..size]);
    var d: std.compress.flate.Decompress = .init(&in, .raw, &.{});
    const n = d.reader.streamRemaining(&out) catch return null;
    return if (n == size) program[0..size] else null;
}

const testing = std.testing;
const expect = testing.expect;

/// tally, with a net that loses some of the frames in both directions.
const Peer = struct {
    offer: Offer = .{ .size = 0, .file = 0, .name = @splat(0) },
    file: []const u8 = "",
    random: std.Random.DefaultPrng = .init(1),
    loss: u8 = 0, // percent
    on: bool = true,
    asked: usize = 0, // chunks
    haves: usize = 0,
    have: [14]u8 = @splat(0),
    out: [64][15]u8 = undefined, // to the remote
    lens: [64]usize = undefined,
    n: usize = 0,

    fn lost(p: *Peer) bool {
        return !p.on or p.random.random().uintLessThan(u8, 100) < p.loss;
    }
    fn say(p: *Peer, b: []const u8) void {
        if (p.lost() or p.n == p.out.len) return;
        @memcpy(p.out[p.n][0..b.len], b);
        p.lens[p.n] = b.len;
        p.n += 1;
    }
    fn send(context: *anyopaque, b: []const u8) void {
        const p: *Peer = @ptrCast(@alignCast(context));
        if (b[0] == type_need) p.asked += b[3];
        if (p.lost()) return;
        if (b[0] == type_have) {
            p.haves += 1;
            p.have = b[0..14].*;
            var o: [15]u8 = undefined;
            o[0] = type_offer;
            std.mem.writeInt(u32, o[1..5], p.offer.size, .little);
            std.mem.writeInt(u32, o[5..9], p.offer.file, .little);
            o[9..15].* = p.offer.name;
            p.say(&o);
        } else for (0..b[3]) |k| {
            const i = std.mem.readInt(u16, b[1..3], .little) + k;
            const at = i * chunk_size;
            if (at >= p.file.len) return;
            var c: [15]u8 = undefined;
            c[0] = type_chunk;
            std.mem.writeInt(u16, c[1..3], @intCast(i), .little);
            const size = @min(chunk_size, p.file.len - at);
            @memcpy(c[3..][0..size], p.file[at..][0..size]);
            p.say(c[0 .. 3 + size]);
        }
    }
    fn has(p: *Peer, bytes: []const u8, size: u32) void {
        p.file = bytes;
        p.offer = .{ .size = size, .file = @intCast(bytes.len), .name = bytes[0..6].* };
    }
};
const Rig = struct {
    p: Peer = .{},
    u: Update = undefined,
    t: i64 = 0,
    now: Now = .{ .hello = false, .display = true, .linked = true, .quiet = true, .power = true },

    fn init(r: *Rig) void {
        r.u = .{ .net = .{ .context = &r.p, .send = Peer.send }, .runs = "0a" ** 32 };
    }
    /// 5 ms for each step, and a Hello each second.
    fn run(r: *Rig, ms: i64) void {
        const end = r.t + ms * 1000;
        while (r.t < end) : (r.t += 5000) {
            r.now.hello = r.now.display and @mod(r.t, 1_000_000) == 0;
            r.u.step(r.now, r.t);
            const n = r.p.n;
            r.p.n = 0;
            for (r.p.out[0..n], r.p.lens[0..n]) |*b, len| _ = r.u.receive(b[0..len], r.t);
        }
    }
};
/// The file of a program, with no compression.
fn makeFile(buf: []u8, bytes: []const u8) []u8 {
    std.crypto.hash.sha2.Sha256.hash(bytes, buf[0..32], .{});
    buf[32] = 1; // the last block, as it is
    std.mem.writeInt(u16, buf[33..35], @intCast(bytes.len), .little);
    std.mem.writeInt(u16, buf[35..37], ~@as(u16, @intCast(bytes.len)), .little);
    @memcpy(buf[37..][0..bytes.len], bytes);
    return buf[0 .. 37 + bytes.len];
}
const some = "a new program for the remote. " ** 100;

test "the examples of Go" {
    var r: Rig = .{};
    r.init();
    var examples: [6][100]u8 = undefined;
    var e: [6][]u8 = undefined;
    var lines = std.mem.tokenizeScalar(u8, @embedFile("frozen.txt"), '\n');
    _ = lines.next();
    for (&examples, &e) |*b, *x| {
        const line = lines.next().?;
        x.* = try std.fmt.hexToBytes(b, line[std.mem.indexOfScalar(u8, line, ' ').? + 1 ..]);
    }
    const have, const offer, const need, const chunk, const packed_file, const bytes = e;
    // The battery is low, so it says State.power.
    r.u.runs = "010203040506" ++ "00" ** 26;
    r.u.refused = "111213141516" ++ "00" ** 26;
    r.now.power = false;
    r.run(5);
    try testing.expectEqualSlices(u8, have, &r.p.have);
    try expect(r.u.receive(offer, 0));
    try testing.expectEqual(Offer{ .size = 236_224, .file = 104_582, .name = .{ 1, 2, 3, 4, 5, 6 } }, r.u.offer.?);
    try testing.expectEqualSlices(u8, &.{ type_need, 0x34, 0x12, burst }, need);
    r.u.runs = "00" ** 32;
    r.u.base = 0x1234;
    r.u.answered = true;
    try expect(r.u.receive(chunk, 0));
    try testing.expectEqualStrings("0123456789ab", file[0x1234 * 12 ..][0..12]);
    try testing.expectEqual(1, r.u.got);
    @memcpy(file[0..packed_file.len], packed_file);
    try testing.expectEqualStrings(bytes, unpack(file[0..packed_file.len], @intCast(bytes.len)).?);
}
test "a program comes over a bad net, once" {
    var b: [4000]u8 = undefined;
    for ([_]u8{ 0, 10, 40 }) |loss| {
        var r: Rig = .{};
        r.init();
        r.p.loss = loss;
        r.p.has(makeFile(&b, some), some.len);
        r.run(120_000);
        try expect(r.u.complete() and r.u.reached);
        if (loss == 0) try testing.expectEqual(Update.chunks(r.p.offer), r.p.asked);
        const x = r.u.take().?;
        try testing.expectEqualStrings(some, x.program);
        try testing.expectEqualSlices(u8, &slots.sumOf(some), &x.sum);
        try testing.expectEqual(@intFromEnum(State.waits), r.p.have[1]);
        // It is quiet when all is said.
        r.p.loss = 0;
        r.run(3000);
        const haves = r.p.haves;
        r.run(10_000);
        try testing.expectEqual(haves, r.p.haves);
    }
}
test "it goes on after a cut, and stops while a person uses the remote" {
    var b: [4000]u8 = undefined;
    var r: Rig = .{};
    r.init();
    r.p.has(makeFile(&b, some), some.len);
    r.run(200);
    const at = r.u.base;
    try expect(at > 20 and !r.u.complete());
    r.now.quiet = false;
    r.run(1000);
    try expect(r.u.base <= at + burst);
    r.now.quiet = true;
    r.p.on = false;
    r.now.display = false; // it asks by itself, with no Hello
    r.run(20_000);
    r.p.on = true;
    r.u.opened();
    r.run(10_000);
    try expect(r.u.complete());
    try expect(r.p.asked < Update.chunks(r.p.offer) + 40 * burst);
}
test "nobody uses the remote" {
    try expect(quiet(.{ .unused_for = 400_000 }));
    try expect(!quiet(.{ .unused_for = 200_000 }));
    inline for (.{ "touching", "finding", "waking", "moving", "loading", "events", "infrared", "keys", "pointer", "app" }) |name| {
        var u: Use = .{ .unused_for = 100_000_000 };
        @field(u, name) = true;
        try expect(!quiet(u));
        u.dark_for = app_us - 1;
        try expect(!quiet(u));
        u.dark_for = app_us;
        try expect(quiet(u) == std.mem.eql(u8, name, "app"));
    }
}
test "the version of a person stays until tally has another program" {
    var b: [4000]u8 = undefined;
    var c: [4000]u8 = undefined;
    for ([_]bool{ false, true }) |same| {
        var r: Rig = .{};
        r.init();
        r.u.kept = slots.Kept.not_seen;
        r.p.has(makeFile(&b, some), some.len);
        const name = std.fmt.bytesToHex(b[0..32].*, .lower);
        if (same) r.u.runs = &name;
        r.run(3000);
        try testing.expectEqual(1, r.p.asked); // the one that shows the way
        try testing.expectEqual(@intFromEnum(State.kept), r.p.have[1]);
        const text = r.u.seen().?.*;
        try testing.expectEqualStrings(if (same) "000000000000" else name[0..12], &text);
        try expect(r.u.seen() == null);
        // The remote starts again.
        r.u = .{ .net = r.u.net, .runs = r.u.runs, .kept = &text };
        r.run(3000);
        try testing.expectEqual(2, r.p.asked);
        r.p.has(makeFile(&c, some[1..]), some.len - 1);
        r.u.opened();
        r.run(5000);
        try expect(r.u.complete());
    }
}
test "the way for the next update: one piece of a program" {
    var b: [4000]u8 = undefined;
    const bytes = makeFile(&b, some);
    const name = std.fmt.bytesToHex(bytes[0..32].*, .lower);
    var r: Rig = .{};
    r.init();
    r.u.runs = &name; // after the update
    r.p.has(bytes, some.len);
    r.now.quiet = false; // a person looks at it
    r.run(5000);
    try expect(r.u.reached);
    try testing.expectEqual(1, r.p.asked);
    // Pieces that do not come, or that are not of this program.
    for (0..2) |case| {
        r = .{};
        r.init();
        r.u.runs = &name;
        r.p.file = if (case == 0) "" else bytes[1..];
        r.p.offer = .{ .size = some.len, .file = @intCast(bytes.len), .name = bytes[0..6].* };
        r.run(5000);
        try expect(!r.u.reached and r.p.asked >= 5 and r.p.asked <= 10);
    }
    // This tally has no program.
    r = .{};
    r.init();
    r.run(3000);
    try expect(r.u.reached and r.p.asked == 0);
}
test "a file that is cut ends the decompressor of Zig, but only in a child" {
    // The squares of 0 to 39 with a space between them. With Zig 0.16, 27 of the cuts are an integer overflow.
    const good = "158dd115002108c356e90896ab28fb2f76f1ab0f1ac292158ddcaaadaf955147d7f25a7291092dc480c0d426efe8abc0730d979037da35daa7d5704d1ee6c3fed20fdcf4f372e885c146e5e77421f7f7bee4bddbe51f";
    const n = sum_size + good.len / 2;
    _ = try std.fmt.hexToBytes(file[sum_size..n], good);
    for (sum_size + 1..n) |cut| {
        taken = .{ .size = 153, .file = @intCast(cut), .name = undefined };
        try expect(!sys.inChild(unpacks));
    }
    taken.file = n;
    try expect(sys.inChild(unpacks));
    try testing.expectEqualStrings("0 1 4 9 16", unpack(file[0..n], 153).?[0..10]);
}
test "what it does not take" {
    var b: [4000]u8 = undefined;
    const name = std.fmt.bytesToHex(makeFile(&b, some)[0..32].*, .lower);
    for (0..7) |case| {
        var r: Rig = .{};
        r.init();
        r.p.has(b[0 .. 37 + some.len], some.len);
        switch (case) {
            0 => r.u.runs = "",
            1 => r.u.runs = &name,
            2 => r.u.refused = &name,
            3 => r.now.power = false,
            4 => r.p.offer.size = max_program + 1,
            5 => r.p.offer.file = file.len + 1,
            else => r.p.offer = .{ .size = 0, .file = 0, .name = @splat(0) },
        }
        r.run(5000);
        try expect(r.p.asked <= 1); // the one that shows the way
        try expect(r.p.haves >= 1 and r.p.haves <= 2 and !r.u.complete() and !r.u.busy() and r.u.take() == null);
    }
}
test "a wrong file comes again, but not without an end" {
    var b: [4000]u8 = undefined;
    var r: Rig = .{};
    r.init();
    r.p.has(makeFile(&b, some), some.len);
    b[100] ^= 1;
    for (0..max_wrong) |_| {
        r.run(5000);
        try expect(r.u.complete() and r.u.take() == null and !r.u.complete());
    }
    r.run(5000);
    try expect(!r.u.complete() and r.u.progress() == null);
    // Another program, also when it comes in the middle of this one.
    var c: [4000]u8 = undefined;
    r.p.has(makeFile(&c, some[1..]), some.len - 1);
    r.u.opened();
    r.run(100);
    b[100] ^= 1;
    r.p.has(b[0 .. 37 + some.len], some.len);
    r.u.opened();
    r.run(5000);
    try testing.expectEqualStrings(some, r.u.take().?.program);
}
test "wrong bytes never end the program" {
    var random: std.Random.DefaultPrng = .init(5);
    const x = random.random();
    var lines = std.mem.splitSequence(u8, @embedFile("frozen.txt"), "\nfile ");
    _ = lines.next();
    const text = lines.next().?;
    var b: [100]u8 = undefined;
    const good = try std.fmt.hexToBytes(&b, text[0..std.mem.indexOfScalar(u8, text, '\n').?]);
    for (0..20_000) |_| {
        @memcpy(file[0..good.len], good);
        for (0..x.uintLessThan(usize, 4) + 1) |_| file[sum_size + x.uintLessThan(usize, good.len - sum_size)] = x.int(u8);
        _ = unpack(file[0 .. sum_size + x.uintLessThan(usize, good.len - sum_size + 1)], x.uintLessThan(u32, 100) + 1);
    }
    for (0..20_000) |_| {
        x.bytes(file[0..200]);
        file[sum_size] = file[sum_size] & 0xf8 | 5; // the last block, with its own table
        _ = unpack(file[0..200], 5000);
    }
    var r: Rig = .{};
    r.init();
    for (0..50_000) |n| {
        var f: [25]u8 = undefined;
        x.bytes(&f);
        f[0] = ([_]u8{ type_offer, type_chunk, type_chunk, 0x4f, 0x01 })[x.uintLessThan(usize, 5)];
        if (x.boolean()) @memset(f[3..9], 0);
        _ = r.u.receive(f[0..x.uintLessThan(usize, 26)], @intCast(n * 1000));
        r.u.step(r.now, @intCast(n * 1000));
        if (r.u.complete()) _ = r.u.take();
    }
}
