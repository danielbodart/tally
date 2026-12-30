//! What the remote keeps of tally's pages: the blocks, by their ids, and the faces that it drew from them.
//! Both have a fixed size. No I/O.
const std = @import("std");
const wire = @import("wire.zig");
const vector = @import("vector.zig");
const pixels = @import("pixels.zig");
const Id = wire.Id;

/// The blocks lie one after the other. When the space is full, `clean` drops the ones that nothing uses, and
/// moves the rest together. So do not keep the bytes of a block after a `put` or a `clean`.
pub const Store = struct {
    bytes: [512 * 1024]u8 = @splat(0),
    used: usize = 0,
    entries: [1024]Entry = @splat(.{}), // in the order of their bytes
    count: usize = 0,
    table: [2048]u16 = @splat(0), // from an id to its entry, plus one

    const Entry = struct { id: Id = 0, at: u32 = 0, len: u16 = 0, keep: bool = false };

    /// The place of an id in the table, or the free place for it.
    fn place(s: *const Store, id: Id) usize {
        var i: usize = id % s.table.len;
        while (s.table[i] != 0 and s.entries[s.table[i] - 1].id != id) i = (i + 1) % s.table.len;
        return i;
    }
    pub fn has(s: *const Store, id: Id) bool {
        return s.table[s.place(id)] != 0;
    }
    pub fn get(s: *const Store, id: Id) ?[]const u8 {
        const n = s.table[s.place(id)];
        if (n == 0) return null;
        const e = s.entries[n - 1];
        return s.bytes[e.at..][0..e.len];
    }
    pub fn fits(s: *const Store, len: usize) bool {
        return s.count < s.entries.len and s.used + len <= s.bytes.len;
    }
    /// Keeps a block. False if there is no space, or if its bytes do not make its id.
    pub fn put(s: *Store, id: Id, block: []const u8) bool {
        if (block.len > wire.max_block or wire.idOf(block) != id) return false;
        const p = s.place(id);
        if (s.table[p] != 0) return true;
        if (!s.fits(block.len)) return false;
        @memcpy(s.bytes[s.used..][0..block.len], block);
        s.entries[s.count] = .{ .id = id, .at = @intCast(s.used), .len = @intCast(block.len) };
        s.used += block.len;
        s.count += 1;
        s.table[p] = @intCast(s.count);
        return true;
    }
    pub fn mark(s: *Store, id: Id) void {
        const n = s.table[s.place(id)];
        if (n != 0) s.entries[n - 1].keep = true;
    }
    /// Marks each block of a book.
    pub fn markBook(s: *Store, id: Id) void {
        const Marker = struct {
            store: *Store,
            pub fn visit(m: @This(), block: Id, _: bool) error{Stop}!void {
                m.store.mark(block);
            }
        };
        s.each(id, Marker{ .store = s }) catch {};
    }
    /// Drops the blocks without a mark, and clears the marks.
    pub fn clean(s: *Store) void {
        const all = s.count;
        s.used = 0;
        s.count = 0;
        s.table = @splat(0);
        for (0..all) |n| {
            var e = s.entries[n];
            if (!e.keep) continue;
            std.mem.copyForwards(u8, s.bytes[s.used..][0..e.len], s.bytes[e.at..][0..e.len]);
            e.at = @intCast(s.used);
            e.keep = false;
            s.used += e.len;
            s.entries[s.count] = e;
            s.count += 1;
            s.table[s.place(e.id)] = @intCast(s.count);
        }
    }

    /// Calls v.visit(id, must) for each block of a book, as far as the blocks are here: the book first, and
    /// each block before the ones that it names. `must` is false for the keys: a book shows without them.
    pub fn each(s: *const Store, id: Id, v: anytype) error{ Stop, Bad }!void {
        try v.visit(id, true);
        const book = wire.Book.parse(s.get(id) orelse return) orelse return error.Bad;
        if (book.keys != 0) try v.visit(book.keys, false);
        for (0..book.pages.len()) |n| try v.visit(book.pages.at(n).id, true);
        for (0..book.pages.len()) |n| {
            const page = wire.Page.parse(s.get(book.pages.at(n).id) orelse continue) orelse return error.Bad;
            if (page.title != 0) try s.eachOfFace(page.title, v);
            for (0..page.items.len()) |i| {
                const item = page.items.at(i);
                if (item.face != 0) try s.eachOfFace(item.face, v);
                if (item.alt != 0) try s.eachOfFace(item.alt, v);
                if (item.track != 0) try s.eachOfFace(item.track, v);
            }
        }
    }
    fn eachOfFace(s: *const Store, id: Id, v: anytype) error{ Stop, Bad }!void {
        try v.visit(id, true);
        const face = wire.Face.parse(s.get(id) orelse return) orelse return error.Bad;
        for (0..face.shapes.len()) |n| try v.visit(face.shapes.at(n).shape, true);
    }
};

/// A picture of a face.
pub const Picture = struct { px: [*]const u16, w: i32, h: i32 };

/// The drawn faces, of any size, in one space of pixels. A new one takes the first gap that is large enough,
/// and the ones that were not in use for the longest time go. The ones of the current round stay.
pub const Faces = struct {
    px: [2_200_000]u16 = @splat(0), // 4.4 MB: 150 faces of 120 x 120
    slots: [512]Slot = @splat(.{}), // in the order of their pixels
    count: usize = 0,
    round: u32 = 0, // all zero at the start, so that the program file does not hold the pixels
    draws: u32 = 0,
    clock: ?*const fn () i64 = null, // measures the time that the drawing took, in microseconds
    draw_us: i64 = 0,

    const Slot = struct { id: Id = 0, at: u32 = 0, w: u16 = 0, h: u16 = 0, round: u32 = 0 };

    /// A new round, for a frame or for a look at the pages near.
    pub fn next(f: *Faces) void {
        f.round +%= 1;
    }
    /// The picture of a face if it is drawn. It then stays for this round.
    pub fn find(f: *Faces, id: Id) ?Picture {
        for (f.slots[0..f.count]) |*s| if (s.id == id) {
            s.round = f.round;
            return .{ .px = f.px[s.at..].ptr, .w = s.w, .h = s.h };
        };
        return null;
    }
    /// The picture of a face, which is drawn if necessary. Null if the store does not have the face, or if
    /// there is no space.
    pub fn get(f: *Faces, store: *const Store, id: Id) ?Picture {
        if (id == 0) return null;
        if (f.find(id)) |p| return p;
        const face = wire.Face.parse(store.get(id) orelse return null) orelse return null;
        const size = @as(u32, face.w) * face.h;
        const n = f.gap(size) orelse return null;
        const at = f.endOf(n);
        std.mem.copyBackwards(Slot, f.slots[n + 1 .. f.count + 1], f.slots[n..f.count]);
        f.slots[n] = .{ .id = id, .at = at, .w = face.w, .h = face.h, .round = f.round };
        f.count += 1;
        f.draws += 1;
        const start = if (f.clock) |now| now() else 0;
        const px = f.px[at..][0..size];
        pixels.fill(px, 0);
        for (0..face.shapes.len()) |i| {
            const s = face.shapes.at(i);
            _ = vector.fill(.{ .px = px.ptr, .w = face.w, .h = face.h, .stride = face.w }, store.get(s.shape) orelse continue, s.x, s.y, s.color, s.alpha);
        }
        if (f.clock) |now| f.draw_us += now() - start;
        return .{ .px = px.ptr, .w = face.w, .h = face.h };
    }
    /// Where the slot before n ends.
    fn endOf(f: *const Faces, n: usize) u32 {
        if (n == 0) return 0;
        const s = f.slots[n - 1];
        return s.at + @as(u32, s.w) * s.h;
    }
    /// The number for a new slot with space for `size` pixels.
    fn gap(f: *Faces, size: u32) ?usize {
        while (true) {
            if (f.count < f.slots.len) for (0..f.count + 1) |n| {
                const end: u32 = if (n < f.count) f.slots[n].at else f.px.len;
                if (end - f.endOf(n) >= size) return n;
            };
            var oldest: ?usize = null;
            for (f.slots[0..f.count], 0..) |s, n| {
                if (s.round != f.round and (oldest == null or f.round -% s.round > f.round -% f.slots[oldest.?].round)) oldest = n;
            }
            const o = oldest orelse return null;
            std.mem.copyForwards(Slot, f.slots[o .. f.count - 1], f.slots[o + 1 .. f.count]);
            f.count -= 1;
        }
    }
};

fn number(n: u32) [4]u8 {
    return @bitCast(n);
}
fn testStore() !*Store {
    const s = try std.testing.allocator.create(Store);
    s.* = .{};
    return s;
}
test "keeps blocks by their ids, and only right ones" {
    const s = try testStore();
    defer std.testing.allocator.destroy(s);
    try std.testing.expect(s.put(0xe40c292c, "a"));
    try std.testing.expect(s.put(0xe40c292c, "a"));
    try std.testing.expect(!s.put(1, "a"));
    try std.testing.expectEqual(1, s.count);
    try std.testing.expectEqualStrings("a", s.get(0xe40c292c).?);
    try std.testing.expectEqual(null, s.get(0));
}
test "a full store drops what has no mark" {
    const s = try testStore();
    defer std.testing.allocator.destroy(s);
    var n: u32 = 0;
    while (true) : (n += 1) {
        var b: [700]u8 = @splat(7);
        b[0..4].* = number(n);
        if (!s.put(wire.idOf(&b), &b)) break;
    }
    try std.testing.expectEqual(512 * 1024 / 700, n);
    for (0..n) |k| if (k % 3 == 1) {
        var b: [700]u8 = @splat(7);
        b[0..4].* = number(@intCast(k));
        s.mark(wire.idOf(&b));
    };
    s.clean();
    for (0..n) |k| {
        var b: [700]u8 = @splat(7);
        b[0..4].* = number(@intCast(k));
        const got = s.get(wire.idOf(&b));
        if (k % 3 == 1) try std.testing.expectEqualSlices(u8, &b, got.?) else try std.testing.expectEqual(null, got);
    }
    // The index fills up too.
    while (s.count < s.entries.len) : (n += 1) try std.testing.expect(s.put(wire.idOf(&number(n)), &number(n)));
    try std.testing.expect(!s.fits(1));
    try std.testing.expect(!s.has(12345));
}
const dot = [_]u8{ 0x00, 0, 0, 0x42, 32, 0, 0, 32, 224, 0 }; // a square of 4 pixels
fn putFace(s: *Store, w: u16, h: u16, color: u16) Id {
    var b: [64]u8 = undefined;
    _ = s.put(wire.idOf(&dot), &dot);
    const face = wire.make.face(&b, w, h, &.{.{ .shape = wire.idOf(&dot), .x = 0, .y = 0, .color = color, .alpha = 255 }});
    std.debug.assert(s.put(wire.idOf(face), face));
    return wire.idOf(face);
}
test "draws a face once, and keeps many small ones and large ones" {
    const s = try testStore();
    defer std.testing.allocator.destroy(s);
    const f = try std.testing.allocator.create(Faces);
    defer std.testing.allocator.destroy(f);
    f.* = .{};
    const p = f.get(s, putFace(s, 60, 50, 0x1234)).?;
    try std.testing.expectEqual(0x1234, p.px[3 * 60 + 3]);
    try std.testing.expectEqual(0, p.px[4 * 60 + 4]);
    _ = f.get(s, putFace(s, 60, 50, 0x1234));
    try std.testing.expectEqual(1, f.draws);
    // 60 keys, 200 small keys and 4 large faces of one round have space together.
    f.next();
    for (0..264) |n| {
        const size: u16 = if (n < 60) 120 else if (n < 260) 44 else 240;
        try std.testing.expect(f.get(s, putFace(s, size, size, @intCast(n))) != null);
    }
    // A round with more than the space stops, and the next round drops the old ones.
    var n: u16 = 300;
    while (f.get(s, putFace(s, 240, 320, n)) != null) n += 1;
    try std.testing.expect(n > 305 and n < 330);
    f.next();
    for (n..n + 20) |k| try std.testing.expect(f.get(s, putFace(s, 240, 320, @intCast(k))) != null);
    var end: u32 = 0;
    for (f.slots[0..f.count]) |x| {
        try std.testing.expect(x.at >= end);
        end = x.at + @as(u32, x.w) * x.h;
    }
    try std.testing.expect(end <= f.px.len);
}
test "wrong blocks never write outside" {
    var random = std.Random.DefaultPrng.init(3);
    const r = random.random();
    const s = try testStore();
    defer std.testing.allocator.destroy(s);
    const f = try std.testing.allocator.create(Faces);
    defer std.testing.allocator.destroy(f);
    f.* = .{};
    for (0..3000) |_| {
        if (!s.fits(wire.max_block)) s.clean();
        var shape: [60]u8 = undefined;
        r.bytes(&shape);
        const len = r.uintAtMost(usize, shape.len);
        const id = wire.idOf(shape[0..len]);
        _ = s.put(id, shape[0..len]);
        var places: [3]wire.Placed = undefined;
        for (&places) |*p| p.* = .{ .shape = if (r.uintLessThan(u8, 8) == 0) r.int(u32) else id, .x = r.int(i16) >> r.int(u4), .y = r.int(i16) >> r.int(u4), .color = r.int(u16), .alpha = r.int(u8) };
        var b: [64]u8 = undefined;
        const face = wire.make.face(&b, r.intRangeAtMost(u16, 1, 240), r.intRangeAtMost(u16, 1, 320), &places);
        _ = s.put(wire.idOf(face), face);
        f.next();
        _ = f.get(s, wire.idOf(face));
    }
}
