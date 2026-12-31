//! The session with tally. It tells tally that the remote is there, gets the blocks of the newest book, and
//! brings each event to tally once. Frames can get lost, come twice or come late. No I/O: `net` takes the
//! frames, and the caller gives the time and the frames that come.
const std = @import("std");
const wire = @import("wire.zig");
const Store = @import("store.zig").Store;
const Id = wire.Id;

/// Takes the frames that go out.
pub const Net = struct {
    context: *anyopaque,
    send: *const fn (*anyopaque, []const u8) void,
};

/// `waiting` is the short time after a start or a wake in which tally can still answer.
pub const State = enum { waiting, ok, gone };

const second = 1_000_000;
const gone_us = 3 * second;
/// How long a key of a wake waits for tally. Then it goes as its infrared signal, and never to tally. Over the radio,
/// the two must find each other first. internal/player/link has the limits of tally: MaxAge and RadioMaxAge.
pub const cable_wait_us = 150_000;
pub const radio_wait_us = 1_000_000;
const progress_us = 40_000;
const resend_us = 50_000;
/// How long an event waits for its answer. Then tally is gone, and the next keys go as infrared. This is longer than
/// the time in which tally still takes the event: MaxAge, and for a radio RadioMaxAge and the second in which a session
/// must start (nextFor in internal/player/secure). So a press that somebody held back never acts after an infrared one.
pub const cable_event_us = 600_000;
pub const radio_event_us = 3 * second;
const first_parts = 4; // to ask for while the size of a block is not known

/// A block on its way.
const Slot = struct {
    id: Id = 0, // 0 is a free slot
    ref: u8 = 0, // the number of this load, so that a late part of another one does no harm
    must: bool = false,
    sized: bool = false, // `parts` is right, and not a guess
    parts: usize = 0,
    len: usize = 0, // of the block, when the last part is here
    got: Set = .initEmpty(),
    asked: Set = .initEmpty(), // and also the ones that are here
    bytes: [wire.max_block]u8 = @splat(0),

    const Set = std.StaticBitSet(@divExact(wire.max_block, wire.part_size));

    /// Not the bytes: they are many, and `got` tells which ones are right.
    fn reset(s: *Slot, id: Id, must: bool, ref: u8) void {
        s.id = id;
        s.ref = ref;
        s.must = must;
        s.sized = false;
        s.parts = first_parts;
        s.got = .initEmpty();
        s.asked = .initEmpty();
    }
};

const Waiting = struct { event: wire.Event, at: i64, queued: i64 };

pub const Link = struct {
    store: *Store,
    net: Net,
    me: wire.Hello,
    session: u8 = 0,
    display: bool = true,
    wait_us: i64 = cable_wait_us, // for the way that the frames take now
    event_us: i64 = cable_event_us, // if tally has a radio, the longer one, also on the cable
    woke: i64 = 0, // the start, or the last time that the display went on
    heard: ?i64 = null, // the last message since then
    hello_at: i64 = 0, // when the next one is due
    hello_last: i64 = 0,
    hello_sent: ?i64 = null, // it has no answer yet
    round_trip: ?i64 = null, // microseconds from a Hello to its Root

    peer: ?u8 = null, // the session of tally
    root: ?wire.Root = null, // the newest one
    root_at: i64 = 0,
    shown: Id = 0,
    keys: Id = 0, // the key table in use: the last one, until the one of the shown book is here
    loading: bool = false,
    look: bool = false, // blocks came, so other ones can be missing now
    slots: [8]Slot = @splat(.{}),
    loads: u8 = 0, // the ref of the last one
    progress_at: i64 = 0,

    events: [16]Waiting = @splat(.{ .event = .{ .seq = 0, .kind = .tap }, .at = 0, .queued = 0 }),
    waiting: usize = 0,
    seq: u8 = 1, // of the next event
    resend_at: i64 = 0,

    feedback: ?u8 = null, // the Seq of the last one
    buzz: ?wire.Buzz = null, // for the caller, which sets it to null

    /// A new session. `random` gives its number, which is never the one of the last session.
    pub fn start(l: *Link, random: u8, t: i64) void {
        l.session = if (random == l.session) random +% 1 else random;
        l.feedback = null;
        l.waiting = 0;
        l.me.first = l.seq;
        l.wake(t);
    }
    /// The display goes on: tally has a short time to answer.
    pub fn wake(l: *Link, t: i64) void {
        l.display = true;
        l.woke = t;
        l.heard = null;
        l.hello(t);
    }
    /// The display goes off: no Hello until it goes on again.
    pub fn rest(l: *Link) void {
        l.display = false;
    }
    pub fn state(l: *const Link, t: i64) State {
        // While an event waits, tally can still take it. `step` ends that.
        if (l.heard) |h| return if (t - h < gone_us or !l.display or l.waiting > 0) .ok else .gone;
        return if (t - l.woke < l.wait_us) .waiting else .gone;
    }
    /// Call it more often than usual.
    pub fn busy(l: *const Link, t: i64) bool {
        return l.waiting > 0 or (l.loading and l.near(t)) or (l.display and l.state(t) == .waiting);
    }
    /// tally said something a short time ago, also while the display is off.
    fn near(l: *const Link, t: i64) bool {
        return if (l.heard) |h| t - h < gone_us else false;
    }
    pub fn send(l: *Link, m: wire.Message) void {
        var b: [wire.max_frame]u8 = undefined;
        l.net.send(l.net.context, wire.encode(l.session, m, &b));
    }
    pub fn hello(l: *Link, t: i64) void {
        l.me.first = if (l.waiting > 0) l.events[0].event.seq else l.seq;
        l.me.millis = wire.millis(t);
        l.send(.{ .hello = l.me });
        l.hello_sent = t;
        l.hello_last = t;
        // Until the first answer, a lost Hello must not cost a second.
        l.hello_at = t + if (l.state(t) == .waiting) @as(i64, resend_us) else second;
    }
    /// The battery for the Hello.
    pub fn status(l: *Link, battery: u8, on_power: bool, t: i64) void {
        if (l.me.battery == battery and l.me.on_power == on_power) return;
        l.me.battery = battery;
        l.me.on_power = on_power;
        if (l.display) l.hello(t);
    }

    /// Sends an event until tally has it. `at` is when it was. False if tally is gone or the queue is full:
    /// then the event never comes later.
    pub fn event(l: *Link, e: struct { kind: wire.Kind, code: u16 = 0, page: Id = 0, touch: u8 = 0 }, at: i64, t: i64) bool {
        if (l.state(t) == .gone or l.waiting == l.events.len) return false;
        l.events[l.waiting] = .{ .event = .{ .seq = l.seq, .kind = e.kind, .code = e.code, .page = e.page, .touch = e.touch }, .at = at, .queued = t };
        l.seq = after(l.seq);
        l.waiting += 1;
        if (l.waiting == 1) l.resend_at = t + resend_us;
        l.sendEvent(l.waiting - 1, t);
        return true;
    }
    fn sendEvent(l: *Link, n: usize, t: i64) void {
        var e = l.events[n].event;
        e.age = @intCast(std.math.clamp(@divTrunc(t - l.events[n].at, 10_000), 0, 255));
        e.millis = wire.millis(t);
        l.send(.{ .event = e });
    }
    /// tally has each event before `next`. Another number is from another session or late.
    fn acknowledge(l: *Link, next: u8, t: i64) void {
        for (0..l.waiting) |n| if (after(l.events[n].event.seq) == next) {
            std.mem.copyForwards(Waiting, l.events[0 .. l.waiting - n - 1], l.events[n + 1 .. l.waiting]);
            l.waiting -= n + 1;
            l.resend_at = t + resend_us;
            return;
        };
    }

    pub fn receive(l: *Link, frame: []const u8, t: i64) void {
        const f = wire.decode(frame) orelse return;
        switch (f.message) {
            .root, .part, .ack, .feedback => {},
            else => return,
        }
        if (f.message != .part and l.peer != f.session) { // tally started again
            l.peer = f.session;
            l.root = null;
            l.feedback = null;
            l.drop(); // its Root starts the load again
        }
        l.heard = t;
        switch (f.message) {
            .root => |r| l.newRoot(r, t),
            .part => |p| l.newPart(p, t),
            .ack => |a| {
                if (l.root == null) l.answered(t); // without a book, tally answers a Hello with an Ack
                l.acknowledge(a.next, t);
            },
            .feedback => |b| {
                // The first one of a session can be an old one.
                if (l.feedback != null and l.feedback != b.seq) l.buzz = b.buzz;
                l.feedback = b.seq;
            },
            else => {},
        }
        l.load(t);
    }
    fn answered(l: *Link, t: i64) void {
        if (l.hello_sent) |s| l.round_trip = t - s;
        l.hello_sent = null;
    }
    fn newRoot(l: *Link, r: wire.Root, t: i64) void {
        l.answered(t);
        l.acknowledge(r.next, t);
        if (r.gen == 0 or r.book == 0) return;
        if (l.root) |old| {
            // A late one is older. When it comes for seconds, the numbers started again.
            if (r.gen != old.gen and !ahead(old.gen, r.gen) and t - l.root_at < 2 * second) return;
            if (r.book != old.book) for (&l.slots) |*s| {
                s.id = 0;
            };
        }
        l.root = r;
        l.root_at = t;
        if (!l.loading and (r.book != l.shown or r.gen != l.me.shown)) {
            l.loading = true;
            l.progress_at = t;
        }
        l.look = true;
    }
    fn newPart(l: *Link, p: wire.Part, t: i64) void {
        const s = for (&l.slots) |*s| {
            if (s.ref == p.ref and s.id != 0) break s;
        } else return;
        if (p.bytes.len == 0) { // tally does not know it: the next Root tells what is new
            if (s.must) return l.stop("tally does not know a block");
            s.id = 0;
            l.look = false;
            return;
        }
        const n: usize = p.index;
        const parts = @as(usize, p.last) + 1;
        if (n >= parts or p.bytes.len > wire.part_size or (n < p.last and p.bytes.len != wire.part_size)) return;
        if (s.sized and s.parts != parts) return;
        if (!s.sized) {
            s.sized = true;
            s.parts = parts;
            for (parts..@max(parts, first_parts)) |k| s.asked.unset(k);
        }
        if (s.got.isSet(n)) return;
        s.got.set(n);
        s.asked.set(n);
        @memcpy(s.bytes[n * wire.part_size ..][0..p.bytes.len], p.bytes);
        if (n == p.last) s.len = n * wire.part_size + p.bytes.len;
        l.progress_at = t;
        if (s.got.count() < s.parts) return;
        const block = s.bytes[0..s.len];
        if (wire.idOf(block) != s.id) { // wrong bytes: ask again, but not at once
            s.reset(s.id, s.must, l.newRef());
            for (0..first_parts) |k| s.asked.set(k);
            return;
        }
        if (!l.store.fits(block.len)) {
            l.store.markBook(l.shown);
            if (l.root) |r| l.store.markBook(r.book);
            l.store.mark(l.keys);
            l.store.clean();
        }
        if (!l.store.put(s.id, block)) return l.stop("the book is too large");
        s.id = 0;
        l.look = true;
    }
    fn newRef(l: *Link) u8 {
        l.loads +%= 1;
        return l.loads;
    }
    /// Ends the load. The last book stays, and the next Root starts again.
    fn stop(l: *Link, why: []const u8) void {
        if (!@import("builtin").is_test) @import("sys.zig").print("load: {s}\n", .{why});
        l.drop();
    }
    fn drop(l: *Link) void {
        for (&l.slots) |*s| s.id = 0;
        l.loading = false;
        l.look = false;
    }

    /// Finds blocks that are missing, and gives each one a slot.
    const Finder = struct {
        link: *Link,
        missing: *bool,
        pub fn visit(f: Finder, id: Id, must: bool) error{Stop}!void {
            if (f.link.store.has(id)) return;
            if (must) f.missing.* = true;
            var free: ?*Slot = null;
            for (&f.link.slots) |*s| {
                if (s.id == id) {
                    s.must = s.must or must;
                    return;
                }
                if (s.id == 0) free = s;
            }
            (free orelse return error.Stop).reset(id, must, f.link.newRef());
        }
    };
    /// The next step of a load.
    fn load(l: *Link, t: i64) void {
        if (!l.loading) return;
        const root = l.root orelse return;
        if (l.look) {
            l.look = false;
            var missing = false;
            l.store.each(root.book, Finder{ .link = l, .missing = &missing }) catch |e| switch (e) {
                error.Bad => return l.stop("a block is wrong"),
                error.Stop => missing = true,
            };
            if (!missing) l.complete(root, t);
        }
        var asked: usize = 0;
        var active = false;
        for (&l.slots) |*s| if (s.id != 0) {
            active = true;
            asked += s.asked.count() - s.got.count();
        };
        if (!active) {
            l.loading = l.shown != root.book;
            return;
        }
        if (!l.near(t)) return;
        if (t - l.progress_at >= progress_us) {
            l.progress_at = t;
            for (&l.slots) |*s| s.asked = s.got;
            asked = 0;
        }
        if (asked > wire.window / 2) return; // not one Want for each part
        for (&l.slots) |*s| if (s.id != 0) {
            var n: usize = 0;
            while (n < s.parts and asked < wire.window) {
                if (s.asked.isSet(n)) {
                    n += 1;
                    continue;
                }
                const from = n;
                while (n < s.parts and !s.asked.isSet(n) and asked < wire.window) : (n += 1) {
                    s.asked.set(n);
                    asked += 1;
                }
                l.send(.{ .want = .{ .ref = s.ref, .id = s.id, .first = @intCast(from), .count = @intCast(n - from) } });
            }
        };
    }
    fn complete(l: *Link, root: wire.Root, t: i64) void {
        const book = wire.Book.parse(l.store.get(root.book).?).?;
        if (book.keys == 0 or l.store.has(book.keys)) l.keys = book.keys;
        l.shown = root.book;
        if (l.me.shown == root.gen) return;
        l.me.shown = root.gen;
        if (l.display) l.hello(t);
    }
    /// What a hard key does.
    pub fn key(l: *const Link, code: u16) ?wire.Key {
        return (wire.Keys.parse(l.store.get(l.keys) orelse return null) orelse return null).find(code);
    }

    /// The bit of a hard key in the Tilt of a gamepad.
    pub fn heldBit(l: *const Link, code: u16) ?u4 {
        return (wire.Keys.parse(l.store.get(l.keys) orelse return null) orelse return null).heldBit(code);
    }

    /// Does what is due at this time.
    pub fn step(l: *Link, t: i64) void {
        if (l.waiting > 0) {
            if (t - l.events[0].queued >= l.event_us) {
                // The events never come later. The Hello tells tally which one is next.
                l.waiting = 0;
                l.heard = null;
                l.hello(t);
            } else if (t >= l.resend_at) {
                l.resend_at = t + resend_us;
                // A tally that started again, or that waits for a lost event, takes no event before a Hello.
                if (@min(t - l.events[0].queued, t - l.hello_last) >= 2 * resend_us) l.hello(t);
                for (0..l.waiting) |n| l.sendEvent(n, t);
            }
        }
        if (l.display and t >= l.hello_at) l.hello(t);
        l.load(t);
    }
};

/// The number after n: 1 to 255, then 1 again.
fn after(n: u8) u8 {
    return n % 255 + 1;
}
/// b comes after a, at most half a round away.
fn ahead(a: u8, b: u8) bool {
    const d = (@as(u32, b) + 255 - a) % 255;
    return d > 0 and d < 128;
}

const testing = std.testing;

/// tally and a cable or radio with faults, for the tests.
const Peer = struct {
    random: std.Random.DefaultPrng = .init(1),
    loss: u8 = 0, // of 100 frames
    delay: i64 = 500,
    jitter: i64 = 0,
    blocks: *Store,
    book: Id = 0,
    gen: u8 = 1,
    session: u8 = 77,
    known: ?u8 = null, // the session of the remote
    next: u8 = 1,
    muted: bool = false,
    acks: bool = true,
    events: std.ArrayList(wire.Event) = .empty,
    air: std.ArrayList(Air) = .empty,
    asked: usize = 0, // parts
    hellos: usize = 0,
    in_flight: usize = 0,
    now: i64 = 0,

    const Air = struct { at: i64, to_tally: bool, len: usize, bytes: [wire.max_frame]u8 };

    fn post(p: *Peer, to_tally: bool, frame: []const u8) void {
        const r = p.random.random();
        if (r.uintLessThan(u8, 100) < p.loss) return;
        var a: Air = .{ .at = p.now + p.delay + (if (p.jitter > 0) r.uintLessThan(u32, @intCast(p.jitter)) else 0), .to_tally = to_tally, .len = frame.len, .bytes = undefined };
        @memcpy(a.bytes[0..frame.len], frame);
        for (0..if (p.loss > 0 and r.uintLessThan(u8, 20) == 0) @as(usize, 2) else 1) |_| p.air.append(testing.allocator, a) catch unreachable;
    }
    fn fromRemote(context: *anyopaque, frame: []const u8) void {
        const p: *Peer = @ptrCast(@alignCast(context));
        p.post(true, frame);
    }
    fn net(p: *Peer) Net {
        return .{ .context = p, .send = fromRemote };
    }
    fn say(p: *Peer, m: wire.Message) void {
        var b: [wire.max_frame]u8 = undefined;
        p.post(false, wire.encode(p.session, m, &b));
    }
    fn sayRoot(p: *Peer) void {
        if (p.book != 0) p.say(.{ .root = .{ .gen = p.gen, .book = p.book, .next = p.next } });
    }
    fn take(p: *Peer, frame: []const u8) void {
        if (p.muted) return;
        const f = wire.decode(frame).?;
        if (f.message == .hello) {
            p.hellos += 1;
            if (p.known != f.session) {
                p.known = f.session;
                p.next = f.message.hello.first;
            } else if (ahead(p.next, f.message.hello.first)) p.next = f.message.hello.first;
            p.sayRoot();
        }
        if (p.known != f.session) return;
        switch (f.message) {
            .want => |w| {
                testing.expect(w.count >= 1 and w.count <= wire.window) catch unreachable;
                p.asked += w.count;
                const b = p.blocks.get(w.id) orelse return p.say(.{ .part = .{ .ref = w.ref, .index = w.first, .last = 0, .bytes = "" } });
                const last = (b.len - 1) / wire.part_size;
                for (w.first..@as(usize, w.first) + w.count) |n| {
                    if (n > last) break;
                    const at = n * wire.part_size;
                    p.say(.{ .part = .{ .ref = w.ref, .index = @intCast(n), .last = @intCast(last), .bytes = b[at..@min(b.len, at + wire.part_size)] } });
                }
            },
            .event => |e| if (p.acks) {
                if (e.seq == p.next) {
                    p.next = after(e.seq);
                    p.events.append(testing.allocator, e) catch unreachable;
                }
                p.say(.{ .ack = .{ .next = p.next } });
            },
            else => {},
        }
    }
    /// Runs both sides for some time, in steps of 1 ms.
    fn run(p: *Peer, l: *Link, us: i64) void {
        const end = p.now + us;
        while (p.now < end) {
            p.now += 1000;
            var n: usize = 0;
            while (n < p.air.items.len) {
                if (p.air.items[n].at > p.now) {
                    n += 1;
                    continue;
                }
                const a = p.air.orderedRemove(n);
                if (a.to_tally) p.take(a.bytes[0..a.len]) else l.receive(a.bytes[0..a.len], p.now);
            }
            if (@mod(p.now, second) == 0 and !p.muted and p.known != null) p.sayRoot();
            l.step(p.now);
        }
    }
};

/// Makes a book with some pages, and gives its id. Each number gives other bytes.
fn makeBook(s: *Store, number: u32, pages: usize, items: usize) Id {
    var b: [wire.max_block]u8 = undefined;
    const put = struct {
        fn f(store: *Store, block: []const u8) Id {
            if (!store.fits(block.len)) store.clean();
            testing.expect(store.put(wire.idOf(block), block)) catch unreachable;
            return wire.idOf(block);
        }
    }.f;
    var random = std.Random.DefaultPrng.init(number);
    var ids: [wire.max_pages]Id = undefined;
    for (ids[0..pages], 0..) |*id, n| {
        var list: [40]wire.Item = undefined;
        for (list[0..items], 0..) |*item, i| {
            var shapes: [3]wire.Placed = undefined;
            for (&shapes) |*shape| {
                const len = random.random().intRangeAtMost(usize, 1, if (i == 0) 900 else 120);
                random.random().bytes(b[0..len]);
                shape.* = .{ .shape = put(s, b[0..len]), .x = 0, .y = 0, .color = @truncate(number), .alpha = 255 };
            }
            item.* = .{ .face = put(s, wire.make.face(&b, 50, 50, &shapes)), .x = 0, .y = @intCast(i * 50), .touch = 1 };
        }
        id.* = put(s, wire.make.page(&b, .{ .name = @intCast(n) }, list[0..items]));
    }
    const keys = put(s, wire.make.keys(&b, &.{.{ .code = 103, .flags = .{ .short = true }, .signal = number }}));
    return put(s, wire.make.book(&b, 0, 0, keys, .{}, ids[0..pages]));
}

const Rig = struct {
    peer: *Peer,
    link: *Link,
    fn init(p: Peer) !Rig {
        const a = testing.allocator;
        const r: Rig = .{ .peer = try a.create(Peer), .link = try a.create(Link) };
        r.peer.* = p;
        r.peer.blocks = try a.create(Store);
        r.peer.blocks.* = .{};
        const mine = try a.create(Store);
        mine.* = .{};
        r.link.* = .{ .store = mine, .net = r.peer.net(), .me = .{ .caps = .{} } };
        return r;
    }
    fn deinit(r: Rig) void {
        const a = testing.allocator;
        r.peer.events.deinit(a);
        r.peer.air.deinit(a);
        a.destroy(r.peer.blocks);
        a.destroy(r.link.store);
        a.destroy(r.peer);
        a.destroy(r.link);
    }
    /// The remote has each block of the book.
    fn expectShown(r: Rig, book: Id) !void {
        try testing.expectEqual(book, r.link.shown);
        const All = struct {
            store: *Store,
            pub fn visit(a: @This(), id: Id, _: bool) error{Stop}!void {
                if (!a.store.has(id)) return error.Stop;
            }
        };
        try r.link.store.each(book, All{ .store = r.link.store });
        try testing.expect(r.link.key(103) != null);
    }
};

test "gets a book, and tells tally which one shows" {
    const r = try Rig.init(.{ .blocks = undefined });
    defer r.deinit();
    r.peer.book = makeBook(r.peer.blocks, 1, 2, 8);
    r.link.start(9, 0);
    try testing.expectEqual(.waiting, r.link.state(0));
    r.peer.run(r.link, 400_000);
    try r.expectShown(r.peer.book);
    try testing.expectEqual(1, r.link.me.shown);
    try testing.expect(!r.link.loading);
    try testing.expect(r.link.round_trip.? <= 3000);
    // Nothing is asked for twice, but the first guess for a small block is too high.
    try testing.expect(r.peer.asked * wire.part_size < r.peer.blocks.used * 2);
    // The next book has most blocks already.
    const before = r.peer.asked;
    r.peer.gen = 2;
    var b: [100]u8 = undefined;
    const old = wire.Book.parse(r.peer.blocks.get(r.peer.book).?).?;
    const next = wire.make.book(&b, 1, 1, old.keys, .{}, &.{ old.pages.at(0).id, old.pages.at(1).id });
    _ = r.peer.blocks.put(wire.idOf(next), next);
    r.peer.book = wire.idOf(next);
    r.peer.sayRoot();
    r.peer.run(r.link, 50_000);
    try r.expectShown(r.peer.book);
    try testing.expectEqual(first_parts, r.peer.asked - before);
}
test "a net with faults: each book comes, and each event once and in order" {
    for (0..40) |seed| {
        const r = try Rig.init(.{ .blocks = undefined, .random = .init(seed), .loss = 25, .delay = 4000, .jitter = 9000 });
        defer r.deinit();
        r.link.start(@truncate(seed), 0);
        r.peer.book = makeBook(r.peer.blocks, @intCast(seed), 1, 5);
        for (0..60) |n| {
            if (n % 20 == 10) {
                r.peer.gen = after(r.peer.gen);
                r.peer.book = makeBook(r.peer.blocks, @intCast(1000 + 100 * seed + n), 2, 3);
                r.peer.sayRoot();
            }
            _ = r.link.event(.{ .kind = .key_press, .code = @intCast(n) }, r.peer.now, r.peer.now);
            r.peer.run(r.link, 70_000);
        }
        r.peer.run(r.link, 6_000_000);
        try r.expectShown(r.peer.book);
        try testing.expectEqual(r.peer.gen, r.link.me.shown);
        try testing.expectEqual(0, r.link.waiting);
        var last: ?u16 = null;
        for (r.peer.events.items) |e| {
            if (last) |x| try testing.expect(e.code > x);
            last = e.code;
        }
        try testing.expect(r.peer.events.items.len > 50);
    }
}
test "a newer book replaces a load, and the last book stays until then" {
    const r = try Rig.init(.{ .blocks = undefined });
    defer r.deinit();
    const a = makeBook(r.peer.blocks, 1, 1, 4);
    r.peer.book = a;
    r.link.start(9, 0);
    r.peer.run(r.link, 300_000);
    r.peer.gen = 2;
    r.peer.book = makeBook(r.peer.blocks, 2, 4, 20);
    r.peer.sayRoot();
    r.peer.run(r.link, 20_000);
    try testing.expect(r.link.loading);
    try r.expectShown(a);
    const c = makeBook(r.peer.blocks, 3, 1, 2);
    r.peer.gen = 3;
    r.peer.book = c;
    r.peer.sayRoot();
    r.peer.run(r.link, 60_000);
    try r.expectShown(c);
    // A late Root changes nothing.
    r.peer.say(.{ .root = .{ .gen = 2, .book = a, .next = 1 } });
    r.peer.run(r.link, 60_000);
    try testing.expectEqual(c, r.link.shown);
}
test "many books fill the store, and the shown one stays whole" {
    const r = try Rig.init(.{ .blocks = undefined, .delay = 0 });
    defer r.deinit();
    r.link.start(9, 0);
    var cleaned = false;
    for (0..40) |n| {
        r.peer.gen = after(r.peer.gen);
        r.peer.blocks.* = .{};
        r.peer.book = makeBook(r.peer.blocks, @intCast(n), 2, 20);
        r.peer.sayRoot();
        const before = r.link.store.count;
        r.peer.run(r.link, 1_500_000);
        try r.expectShown(r.peer.book);
        cleaned = cleaned or r.link.store.count < before;
    }
    try testing.expect(cleaned);
}
test "an event that tally does not acknowledge goes after its time, and tally is gone" {
    const r = try Rig.init(.{ .blocks = undefined, .acks = false });
    defer r.deinit();
    r.peer.book = makeBook(r.peer.blocks, 1, 1, 1);
    r.link.start(9, 0);
    r.peer.run(r.link, 200_000);
    try testing.expect(r.link.event(.{ .kind = .key_press, .code = 1 }, r.peer.now, r.peer.now));
    r.peer.run(r.link, 590_000);
    try testing.expectEqual(1, r.link.waiting);
    r.peer.muted = true;
    r.peer.run(r.link, 20_000);
    try testing.expectEqual(0, r.link.waiting);
    try testing.expectEqual(.gone, r.link.state(r.peer.now));
    try testing.expect(!r.link.event(.{ .kind = .key_press, .code = 2 }, r.peer.now, r.peer.now));
    // tally comes back, does not wait for the lost event, and takes the next one.
    r.peer.muted = false;
    r.peer.acks = true;
    r.peer.run(r.link, 1_100_000);
    try testing.expectEqual(.ok, r.link.state(r.peer.now));
    try testing.expect(r.link.event(.{ .kind = .key_press, .code = 3 }, r.peer.now - 30_000, r.peer.now));
    r.peer.run(r.link, 100_000);
    try testing.expectEqual(1, r.peer.events.items.len);
    try testing.expectEqual(3, r.peer.events.items[0].code);
    try testing.expectEqual(3, r.peer.events.items[0].age);
}
test "with a radio, an event waits longer than tally can take it, and tally is not gone before" {
    const tally_takes = 1_500_000 + second; // RadioMaxAge and nextFor in Go
    try testing.expect(radio_event_us > tally_takes and cable_event_us > 500_000);
    const r = try Rig.init(.{ .blocks = undefined });
    defer r.deinit();
    r.peer.book = makeBook(r.peer.blocks, 1, 1, 1);
    r.link.event_us = radio_event_us;
    r.link.start(9, 0);
    r.peer.run(r.link, 900_000);
    r.peer.muted = true;
    r.peer.run(r.link, 1_900_000);
    try testing.expect(r.link.event(.{ .kind = .key_press, .code = 1 }, r.peer.now, r.peer.now));
    r.peer.run(r.link, tally_takes);
    try testing.expectEqual(.ok, r.link.state(r.peer.now)); // so the next key is no infrared
    r.peer.run(r.link, radio_event_us - tally_takes);
    try testing.expectEqual(.gone, r.link.state(r.peer.now));
}
test "tally is gone after 3 s, but not while the display is off" {
    const r = try Rig.init(.{ .blocks = undefined });
    defer r.deinit();
    r.peer.book = makeBook(r.peer.blocks, 1, 1, 1);
    r.link.start(9, 0);
    r.peer.run(r.link, 200_000);
    r.peer.muted = true;
    r.peer.run(r.link, 2_700_000);
    try testing.expectEqual(.ok, r.link.state(r.peer.now));
    r.peer.run(r.link, 200_000);
    try testing.expectEqual(.gone, r.link.state(r.peer.now));
    r.link.rest();
    const hellos = r.peer.hellos;
    r.peer.muted = false;
    r.peer.run(r.link, 3_000_000);
    try testing.expectEqual(hellos, r.peer.hellos);
    r.link.wake(r.peer.now);
    try testing.expectEqual(.waiting, r.link.state(r.peer.now));
    r.peer.run(r.link, 5_000);
    try testing.expectEqual(.ok, r.link.state(r.peer.now));
}
test "a tally that started again: its book shows, and it takes the events" {
    const r = try Rig.init(.{ .blocks = undefined });
    defer r.deinit();
    r.peer.gen = 200;
    r.peer.book = makeBook(r.peer.blocks, 1, 1, 1);
    r.link.start(9, 0);
    r.peer.run(r.link, 1_200_000);
    r.peer.session = 78;
    r.peer.gen = 1;
    r.peer.known = null;
    r.peer.next = 1;
    r.peer.book = makeBook(r.peer.blocks, 2, 1, 1);
    try testing.expect(r.link.event(.{ .kind = .tap, .touch = 5 }, r.peer.now, r.peer.now));
    r.peer.run(r.link, 250_000);
    try testing.expectEqual(1, r.peer.events.items.len);
    try r.expectShown(r.peer.book);
}
test "tally starts again during a load, and the store is full" {
    const r = try Rig.init(.{ .blocks = undefined });
    defer r.deinit();
    const shown = makeBook(r.peer.blocks, 1, 1, 1);
    r.peer.book = shown;
    r.link.start(9, 0);
    r.peer.run(r.link, 300_000);
    var n: u32 = 0;
    while (r.link.store.fits(4)) : (n += 1) _ = r.link.store.put(wire.idOf(std.mem.asBytes(&n)), std.mem.asBytes(&n));
    r.peer.gen = 2;
    r.peer.book = makeBook(r.peer.blocks, 2, 1, 1);
    var b: [wire.max_frame]u8 = undefined;
    r.link.receive(wire.encode(77, .{ .root = .{ .gen = 2, .book = r.peer.book, .next = 1 } }, &b), r.peer.now);
    try testing.expect(r.link.loading);
    // An Ack comes from the new session, before its Root.
    r.link.receive(wire.encode(78, .{ .ack = .{ .next = 1 } }, &b), r.peer.now);
    try testing.expect(!r.link.loading);
    try r.expectShown(shown);
    r.peer.session = 78;
    r.peer.gen = 1;
    r.peer.sayRoot();
    r.peer.run(r.link, 200_000);
    try r.expectShown(r.peer.book);
}
test "a block that tally does not know ends the load until the next Root" {
    const r = try Rig.init(.{ .blocks = undefined });
    defer r.deinit();
    r.peer.book = 12345;
    r.link.start(9, 0);
    r.peer.run(r.link, 900_000);
    const asked = r.peer.asked;
    try testing.expect(asked <= 2 * first_parts);
    r.peer.book = makeBook(r.peer.blocks, 2, 1, 1);
    r.peer.run(r.link, 1_200_000);
    try r.expectShown(r.peer.book);
}
test "feedback buzzes once for each number, and not for the first one of a session" {
    const r = try Rig.init(.{ .blocks = undefined });
    defer r.deinit();
    r.link.start(9, 0);
    for ([_]u8{ 4, 5, 5 }, [_]?wire.Buzz{ null, .find, null }) |seq, want| {
        r.peer.say(.{ .feedback = .{ .seq = seq, .buzz = .find } });
        r.peer.run(r.link, 3_000);
        try testing.expectEqual(want, r.link.buzz);
        r.link.buzz = null;
    }
}
test "wrong frames change nothing outside" {
    const r = try Rig.init(.{ .blocks = undefined, .random = .init(5) });
    defer r.deinit();
    r.link.start(9, 0);
    const random = r.peer.random.random();
    var t: i64 = 0;
    for (0..200_000) |_| {
        t += random.uintLessThan(u32, 20_000);
        var b: [40]u8 = undefined;
        random.bytes(&b);
        b[0] = 0x81 + random.uintLessThan(u8, 4);
        b[1] = random.uintLessThan(u8, 2);
        const len: usize = switch (b[0]) {
            0x81 => 8,
            0x82 => random.intRangeAtMost(usize, 3, 21),
            0x83 => 3,
            else => 4,
        };
        // Mostly parts of a block that is on its way, with small numbers.
        if (b[0] == 0x82) {
            b[1] = r.link.slots[random.uintLessThan(usize, 8)].ref;
            if (random.boolean()) b[2] &= 7;
            if (random.boolean()) b[3] &= 7;
        }
        r.link.receive(b[0..len], t);
        if (random.uintLessThan(u8, 8) == 0) _ = r.link.event(.{ .kind = .tap }, t, t);
        r.link.step(t);
        r.peer.air.clearRetainingCapacity();
    }
}
