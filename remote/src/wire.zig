//! The messages between tally and the remote, and the blocks that make the screen. internal/player/wire in Go
//! is the contract, and both sides read its examples in their tests. Numbers are little endian.
//! Nothing from the network is trusted: a wrong frame or block gives null.
const std = @import("std");

pub const version = 6;
pub const part_size = 12;
pub const max_frame = 4 + part_size; // a full part. secure.zig adds up to the 25 bytes of the radio
pub const window = 16; // parts that are asked for and are not here yet
pub const max_block = 256 * part_size;
pub const max_pages = 8;
pub const max_w = 240;
pub const max_h = 320;

/// The name of a block: a hash of its bytes. 0 is no block.
pub const Id = u32;
pub fn idOf(bytes: []const u8) Id {
    var h: u32 = 0x811c9dc5; // FNV-1a
    for (bytes) |b| h = (h ^ b) *% 0x01000193;
    return @max(h, 1);
}

pub const Caps = packed struct(u8) { touch: bool = false, hard_keys: bool = false, ir: bool = false, vibrate: bool = false, tilt: bool = false, _: u3 = 0 };
pub const Kind = enum(u8) { key_press = 1, key_hold, key_repeat, key_release, tap, hold, found, _ };
pub const Buzz = enum(u8) { fail = 2, find, stop, once, twice, _ };

// The fields are in the order of the bytes.
pub const Hello = struct { version: u8 = version, caps: Caps, width: u16 = max_w, height: u16 = max_h, battery: u8 = 255, on_power: bool = false, shown: u8 = 0, first: u8 = 1, millis: u16 = 0 };
/// `ref` is a number of the load, which the parts bring back. `first` is the index of a part.
pub const Want = struct { ref: u8, id: Id, first: u8, count: u8 };
pub const Event = struct { seq: u8, age: u8 = 0, kind: Kind, code: u16 = 0, page: Id = 0, touch: u8 = 0, millis: u16 = 0 };
pub const Pointer = struct { seq: u16 = 0, buttons: u8 = 0, taps: u8 = 0, holds: u8 = 0, x: u16 = 0, y: u16 = 0, wheel: u8 = 0, pan: u8 = 0, millis: u16 = 0 };
/// The column plus 1, or 0 for no finger, and the row divided by 2.
pub const Finger = packed struct(u16) { x: u8 = 0, y: u8 = 0 };
/// In 1/250 of the gravity. All 0 is not known.
pub const Gravity = packed struct(u32) { right: i10 = 0, up: i10 = 0, out: i10 = 0, _: u2 = 0 };
/// `keys` has a bit for each key with the flag `held`, in the order of the table of the keys.
/// So tally knows a message that was long on its way.
pub fn millis(t: i64) u16 {
    return @truncate(@as(u64, @bitCast(@divTrunc(t, 1000))));
}
pub const Tilt = struct { seq: u8 = 0, keys: u16 = 0, one: Finger = .{}, two: Finger = .{}, tilt: Gravity = .{}, millis: u16 = 0 };
pub const Root = struct { gen: u8, book: Id, next: u8 };
/// `last` is the index of the last part. No bytes: tally does not know the block.
pub const Part = struct { ref: u8, index: u8, last: u8, bytes: []const u8 };
pub const Ack = struct { next: u8 };
pub const Feedback = struct { seq: u8, buzz: Buzz };
/// What a gamepad shows: the stick of the tilt, the stick under the thumb, and the item that shows its second face.
pub const Sticks = struct { x: i8 = 0, y: i8 = 0, thumb_x: i8 = 0, thumb_y: i8 = 0, lit: u8 = 0 };

pub const Message = union(enum(u8)) {
    hello: Hello = 0x01,
    want: Want = 0x02,
    event: Event = 0x03,
    pointer: Pointer = 0x04,
    tilt: Tilt = 0x05,
    root: Root = 0x81,
    part: Part = 0x82,
    ack: Ack = 0x83,
    feedback: Feedback = 0x84,
    sticks: Sticks = 0x85,
};

/// The bytes of a struct, without a slice at its end.
fn sizeOf(comptime T: type) usize {
    comptime var n = 0;
    inline for (@typeInfo(T).@"struct".fields) |f| n += if (f.type == []const u8) 0 else @sizeOf(f.type);
    return n;
}
fn Bits(comptime T: type) type {
    return std.meta.Int(.unsigned, 8 * @sizeOf(T));
}
/// Reads a struct from bytes that are long enough.
fn get(comptime T: type, b: []const u8) T {
    var v: T = undefined;
    comptime var at = 0;
    inline for (@typeInfo(T).@"struct".fields) |f| {
        if (f.type == []const u8) {
            @field(v, f.name) = b[at..];
            continue;
        }
        const n = std.mem.readInt(Bits(f.type), b[at..][0..@sizeOf(f.type)], .little);
        @field(v, f.name) = switch (@typeInfo(f.type)) {
            .bool => n != 0,
            .@"enum" => @enumFromInt(n),
            .@"struct" => @bitCast(n),
            else => @bitCast(n),
        };
        at += @sizeOf(f.type);
    }
    return v;
}
/// Writes a struct, and gives its length.
fn put(v: anytype, b: []u8) usize {
    comptime var at = 0;
    inline for (@typeInfo(@TypeOf(v)).@"struct".fields) |f| {
        const x = @field(v, f.name);
        if (f.type == []const u8) {
            @memcpy(b[at..][0..x.len], x);
            return at + x.len;
        }
        std.mem.writeInt(Bits(f.type), b[at..][0..@sizeOf(f.type)], switch (@typeInfo(f.type)) {
            .bool => @intFromBool(x),
            .@"enum" => @intFromEnum(x),
            .@"struct" => @bitCast(x),
            else => @bitCast(x),
        }, .little);
        at += @sizeOf(f.type);
    }
    return at;
}

pub fn encode(session: u8, m: Message, buf: *[max_frame]u8) []const u8 {
    buf[0] = @intFromEnum(m);
    buf[1] = session;
    switch (m) {
        .part => |v| return buf[0 .. 1 + put(v, buf[1..])],
        inline else => |v| return buf[0 .. 2 + put(v, buf[2..])],
    }
}

/// A part has no session: it is 0.
pub const Frame = struct { session: u8 = 0, message: Message };

/// The bytes of a part stay in the frame.
pub fn decode(frame: []const u8) ?Frame {
    if (frame.len < 2 or frame.len > max_frame) return null;
    if (frame[0] == @intFromEnum(Message.part)) return if (frame.len < 4) null else .{ .message = .{ .part = get(Part, frame[1..]) } };
    const d = frame[2..];
    inline for (@typeInfo(Message).@"union".fields) |f| {
        if (frame[0] == @intFromEnum(@field(std.meta.Tag(Message), f.name))) {
            const size = comptime sizeOf(f.type);
            if (d.len != size) return null;
            return .{ .session = frame[1], .message = @unionInit(Message, f.name, get(f.type, d)) };
        }
    }
    return null;
}

/// The entries of a block, read one at a time.
pub fn List(comptime T: type) type {
    return struct {
        bytes: []const u8 = "",
        const size = sizeOf(T);
        pub fn len(l: @This()) usize {
            return l.bytes.len / size;
        }
        pub fn at(l: @This(), n: usize) T {
            return get(T, l.bytes[n * size ..][0..size]);
        }
    };
}
fn list(comptime T: type, b: []const u8, head: usize, count: usize) ?List(T) {
    if (b.len != head + count * sizeOf(T)) return null;
    return .{ .bytes = b[head..] };
}

const PageId = struct { id: Id };
/// `stay` keeps the display on: a press that began on this remote runs.
pub const BookFlags = packed struct(u8) { stay: bool = false, app: bool = false, _: u6 = 0 };
pub const Book = struct {
    turn: u8,
    open: u8,
    keys: Id,
    flags: BookFlags,
    pages: List(PageId),

    pub fn parse(b: []const u8) ?Book {
        const Head = struct { version: u8, turn: u8, open: u8, count: u8, keys: Id, flags: BookFlags };
        if (b.len < sizeOf(Head)) return null;
        const h = get(Head, b);
        if (h.version != version or h.count < 1 or h.count > max_pages or h.open >= h.count) return null;
        return .{ .turn = h.turn, .open = h.open, .keys = h.keys, .flags = h.flags, .pages = list(PageId, b, sizeOf(Head), h.count) orelse return null };
    }
};

pub const Motion = packed struct(u16) { blink: bool = false, lap: bool = false, holdable: bool = false, pad: bool = false, held: bool = false, in_view: bool = false, level_x: bool = false, level_y: bool = false, thumb: bool = false, _: u7 = 0 };
pub const Item = struct { face: Id, alt: Id = 0, track: Id = 0, x: u16, y: u16, touch: u8 = 0, motion: Motion = .{}, ring: u8 = 0 };
pub const Page = struct {
    name: u8,
    hold: u8, // the times are in 20 ms
    hold_from: u8,
    blink_on: u8,
    blink_off: u8,
    lap: u8,
    bar: u8,
    height: u16,
    top: u16,
    title: Id,
    items: List(Item),

    pub fn parse(b: []const u8) ?Page {
        const Head = struct { name: u8, hold: u8, hold_from: u8, blink_on: u8, blink_off: u8, lap: u8, bar: u8, count: u8, height: u16, top: u16, title: Id };
        if (b.len < sizeOf(Head)) return null;
        const h = get(Head, b);
        return .{ .name = h.name, .hold = h.hold, .hold_from = h.hold_from, .blink_on = h.blink_on, .blink_off = h.blink_off, .lap = h.lap, .bar = h.bar, .height = h.height, .top = h.top, .title = h.title, .items = list(Item, b, sizeOf(Head), h.count) orelse return null };
    }
};

pub const Placed = struct { shape: Id, x: i16, y: i16, color: u16, alpha: u8 };
pub const Face = struct {
    w: u16,
    h: u16,
    shapes: List(Placed),

    pub fn parse(b: []const u8) ?Face {
        const Head = struct { w: u16, h: u16, count: u8 };
        if (b.len < sizeOf(Head)) return null;
        const h = get(Head, b);
        if (h.w == 0 or h.w > max_w or h.h == 0 or h.h > max_h) return null;
        return .{ .w = h.w, .h = h.h, .shapes = list(Placed, b, sizeOf(Head), h.count) orelse return null };
    }
};

pub const Flags = packed struct(u8) { short: bool = false, long: bool = false, repeats: bool = false, held: bool = false, _: u4 = 0 };
pub const Protocol = enum(u8) { none, sky, sony, _ };
pub const Key = struct { code: u16, flags: Flags = .{}, hold: u8 = 0, protocol: Protocol = .none, frames: u8 = 0, signal: u32 = 0 };
pub const Keys = struct {
    list: List(Key) = .{},

    pub fn parse(b: []const u8) ?Keys {
        if (b.len < 1) return null;
        return .{ .list = list(Key, b, 1, b[0]) orelse return null };
    }
    pub fn find(k: Keys, code: u16) ?Key {
        for (0..k.list.len()) |n| {
            const key = k.list.at(n);
            if (key.code == code) return key;
        }
        return null;
    }
    /// The bit of a key in a Tilt. Null if the key is not one of a gamepad.
    pub fn heldBit(k: Keys, code: u16) ?u4 {
        var bit: u4 = 0;
        for (0..k.list.len()) |n| {
            const key = k.list.at(n);
            if (!key.flags.held) continue;
            if (key.code == code) return bit;
            bit = std.math.add(u4, bit, 1) catch return null;
        }
        return null;
    }
};

/// Makes blocks, for the tests of the other files.
pub const make = struct {
    fn all(buf: []u8, head: anytype, items: anytype) []const u8 {
        var at = put(head, buf);
        for (items) |i| at += put(i, buf[at..]);
        return buf[0..at];
    }
    pub fn book(buf: []u8, turn: u8, open: u8, keys_id: Id, flags: BookFlags, ids: []const Id) []const u8 {
        var at = put(@as(struct { v: u8, turn: u8, open: u8, count: u8, keys: Id, flags: BookFlags }, .{ .v = version, .turn = turn, .open = open, .count = @intCast(ids.len), .keys = keys_id, .flags = flags }), buf);
        for (ids) |i| at += put(PageId{ .id = i }, buf[at..]);
        return buf[0..at];
    }
    pub const PageHead = struct { name: u8 = 0, hold: u8 = 50, hold_from: u8 = 10, blink_on: u8 = 0, blink_off: u8 = 0, lap: u8 = 50, bar: u8 = 26, count: u8 = 0, height: u16 = 294, top: u16 = 0, title: Id = 0 };
    pub fn page(buf: []u8, head: PageHead, items: []const Item) []const u8 {
        var h = head;
        h.count = @intCast(items.len);
        return all(buf, h, items);
    }
    pub fn face(buf: []u8, w: u16, h: u16, shapes: []const Placed) []const u8 {
        return all(buf, @as(struct { w: u16, h: u16, count: u8 }, .{ .w = w, .h = h, .count = @intCast(shapes.len) }), shapes);
    }
    pub fn keys(buf: []u8, entries: []const Key) []const u8 {
        return all(buf, @as(struct { count: u8 }, .{ .count = @intCast(entries.len) }), entries);
    }
};

const examples = @embedFile("messages.txt");
fn expectMessage(got: Message, want: Message) !void {
    if (got == .part) {
        try std.testing.expectEqualSlices(u8, want.part.bytes, got.part.bytes);
        try std.testing.expectEqual(want.part.ref, got.part.ref);
        try std.testing.expectEqual(want.part.index, got.part.index);
        return std.testing.expectEqual(want.part.last, got.part.last);
    }
    try std.testing.expectEqual(want, got);
}
test "the examples of Go: each message and block, both ways" {
    var seen: usize = 0;
    var lines = std.mem.tokenizeScalar(u8, examples, '\n');
    while (lines.next()) |line| {
        if (line[0] == '#') continue;
        var words = std.mem.tokenizeScalar(u8, line, ' ');
        const name = words.next().?;
        var raw: [256]u8 = undefined;
        const b = try std.fmt.hexToBytes(&raw, words.next().?);
        var out: [256]u8 = undefined;
        seen += 1;
        if (words.next()) |id| try std.testing.expectEqual(try std.fmt.parseInt(u32, id, 16), idOf(b));
        if (std.mem.eql(u8, name, "book")) {
            const v = Book.parse(b).?;
            try std.testing.expectEqual(3, v.turn);
            try std.testing.expectEqual(1, v.open);
            try std.testing.expectEqual(0x01020304, v.keys);
            try std.testing.expect(v.flags.stay);
            try std.testing.expectEqualSlices(u8, b, make.book(&out, 3, 1, 0x01020304, .{ .stay = true }, &.{ 0x11121314, 0x21222324 }));
        } else if (std.mem.eql(u8, name, "page")) {
            const v = Page.parse(b).?;
            try std.testing.expectEqual(480, v.height);
            try std.testing.expectEqual(0x31323334, v.title);
            try std.testing.expectEqualSlices(u8, b, make.page(&out, .{ .name = 2, .hold = 50, .hold_from = 10, .blink_on = 30, .blink_off = 20, .lap = 40, .bar = 26, .height = 480, .top = 160, .title = 0x31323334 }, &.{
                .{ .face = 0x41424344, .x = 2, .y = 122, .touch = 1 },
                .{ .face = 0x51525354, .alt = 0x61626364, .track = 0x65666768, .x = 122, .y = 362, .touch = 2, .motion = .{ .lap = true, .holdable = true, .thumb = true }, .ring = 5 },
            }));
            try std.testing.expect(v.items.at(1).motion.holdable and !v.items.at(1).motion.blink);
        } else if (std.mem.eql(u8, name, "face")) {
            const v = Face.parse(b).?;
            try std.testing.expectEqual(116, v.w);
            try std.testing.expectEqual(114, v.h);
            try std.testing.expectEqual(Placed{ .shape = 0x71727374, .x = -8, .y = 900, .color = 0xf79e, .alpha = 200 }, v.shapes.at(0));
            try std.testing.expectEqualSlices(u8, b, make.face(&out, 116, 114, &.{v.shapes.at(0)}));
        } else if (std.mem.eql(u8, name, "keys")) {
            const v = Keys.parse(b).?;
            const back: Key = .{ .code = 412, .flags = .{ .short = true, .repeats = true }, .hold = 25, .protocol = .sky, .frames = 3, .signal = 0x0081683 };
            try std.testing.expectEqual(back, v.find(412).?);
            try std.testing.expectEqual(null, v.find(1));
            try std.testing.expectEqualSlices(u8, b, make.keys(&out, &.{ .{ .code = 116, .flags = .{ .long = true }, .hold = 50 }, back }));
        } else {
            const want: Message = switch (std.meta.stringToEnum(std.meta.Tag(Message), name).?) {
                .hello => .{ .hello = .{ .caps = .{ .touch = true, .hard_keys = true, .ir = true, .vibrate = true }, .battery = 87, .on_power = true, .shown = 5, .first = 9, .millis = 0x0b0a } },
                .want => .{ .want = .{ .ref = 21, .id = 0x11223344, .first = 20, .count = 16 } },
                .event => .{ .event = .{ .seq = 7, .age = 3, .kind = .tap, .code = 0x0162, .page = 0xa1b2c3d4, .touch = 12, .millis = 0x0f0e } },
                .pointer => .{ .pointer = .{ .seq = 0x0201, .buttons = 1, .taps = 4, .holds = 5, .x = 0x0706, .y = 0x0908, .wheel = 0xff, .pan = 0xfe, .millis = 0x0d0c } },
                .tilt => .{ .tilt = .{ .seq = 2, .keys = 0x0403, .one = .{ .x = 5, .y = 8 }, .two = .{ .x = 6, .y = 9 }, .tilt = .{ .right = 0x106, .up = -2, .out = -512 }, .millis = 0x0d0c } },
                .root => .{ .root = .{ .gen = 6, .book = 0x55667788, .next = 10 } },
                .part => .{ .part = .{ .ref = 21, .index = 2, .last = 5, .bytes = &.{ 1, 2, 3, 4 } } },
                .ack => .{ .ack = .{ .next = 11 } },
                .feedback => .{ .feedback = .{ .seq = 2, .buzz = .fail } },
                .sticks => .{ .sticks = .{ .x = 3, .y = -4, .thumb_x = -5, .thumb_y = 6, .lit = 7 } },
            };
            const got = decode(b).?;
            try std.testing.expectEqual(@as(u8, if (want == .part) 0 else 0x5a), got.session);
            try expectMessage(got.message, want);
            try std.testing.expectEqualSlices(u8, b, encode(0x5a, want, out[0..max_frame]));
            // A frame that is too short or too long is wrong. Only a part has no fixed size.
            if (want != .part) {
                try std.testing.expectEqual(null, decode(b[0 .. b.len - 1]));
                raw[b.len] = 0;
                try std.testing.expectEqual(null, decode(raw[0 .. b.len + 1]));
            }
        }
    }
    try std.testing.expectEqual(14, seen);
}
test "wrong bytes give null and never read outside" {
    var random = std.Random.DefaultPrng.init(1);
    const r = random.random();
    var lines: [16][]const u8 = undefined;
    var n: usize = 0;
    var it = std.mem.tokenizeScalar(u8, examples, '\n');
    while (it.next()) |line| if (line[0] != '#') {
        var words = std.mem.tokenizeScalar(u8, line, ' ');
        _ = words.next();
        lines[n] = words.next().?;
        n += 1;
    };
    for (0..200_000) |round| {
        var b: [300]u8 = undefined;
        var len = r.uintLessThan(usize, b.len);
        r.bytes(b[0..len]);
        if (round % 4 != 0) { // a right one with some wrong bytes
            const right = try std.fmt.hexToBytes(&b, lines[r.uintLessThan(usize, n)]);
            len = right.len;
            for (0..r.uintLessThan(usize, 3)) |_| b[r.uintLessThan(usize, len)] = r.int(u8);
            if (r.boolean()) len = r.uintAtMost(usize, len);
        }
        if (decode(b[0..len])) |f| if (f.message == .part) try std.testing.expect(f.message.part.bytes.len <= part_size);
        if (Book.parse(b[0..len])) |v| for (0..v.pages.len()) |i| std.mem.doNotOptimizeAway(v.pages.at(i));
        if (Page.parse(b[0..len])) |v| for (0..v.items.len()) |i| std.mem.doNotOptimizeAway(v.items.at(i));
        if (Face.parse(b[0..len])) |v| for (0..v.shapes.len()) |i| std.mem.doNotOptimizeAway(v.shapes.at(i));
        if (Keys.parse(b[0..len])) |v| std.mem.doNotOptimizeAway(v.find(1));
    }
}
