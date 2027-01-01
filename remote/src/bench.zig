//! Measures how fast the remote draws the faces from shapes, and the frames of a book. The files are from
//! tools/assets. It writes the pictures to standard output, and the times to standard error.
//! `bench still|scroll|swipe|ring N` draws only N frames of one sort, to count instructions in qemu.
const std = @import("std");
const sys = @import("sys.zig");
const vector = @import("vector.zig");
const wire = @import("wire.zig");
const pixels = @import("pixels.zig");
const store_ = @import("store.zig");
const Player = @import("player.zig").Player;
comptime {
    _ = @import("kuser.zig");
}
const blob = @embedFile("bench.vec");
var px: [120 * 120]u16 = undefined;
var off: [1000]usize = undefined;

fn u(at: usize) usize {
    return std.mem.readInt(u16, blob[at..][0..2], .little);
}
fn note(comptime f: []const u8, a: anytype) void {
    var b: [200]u8 = undefined;
    sys.write(2, std.fmt.bufPrint(&b, f, a) catch return);
}
pub const panic = std.debug.FullPanic(crash);
pub const std_options: std.Options = .{ .enable_segfault_handler = false };
fn crash(msg: []const u8, _: ?usize) noreturn {
    sys.write(2, msg);
    std.os.linux.exit_group(1);
}

var store: store_.Store = .{};
var faces_: store_.Faces = .{};
var player: Player = .{ .store = &store, .faces = &faces_ };
var frame: [wire.max_w * wire.max_h]u16 = @splat(0);

fn put(block: []const u8) wire.Id {
    _ = store.put(wire.idOf(block), block);
    return wire.idOf(block);
}
/// A book like the first one of tally: eight sources, and one of them warms up.
fn showBook() void {
    const wanted = [_][]const u8{ "sky-live", "googletv-warming", "bluray-standby", "alloff-on", "switch-standby", "pc-standby", "playstation-standby", "lights-off", "googletv-ring", "title-sources" };
    var ids: [wanted.len]wire.Id = @splat(0);
    var b: [wire.max_block]u8 = undefined;
    var lines = std.mem.tokenizeAny(u8, @embedFile("faces.txt"), "\n");
    while (lines.next()) |line| {
        const space = std.mem.indexOfScalar(u8, line, ' ') orelse continue;
        const id = put(std.fmt.hexToBytes(&b, line[space + 1 ..]) catch continue);
        for (wanted, &ids) |name, *slot| if (std.mem.eql(u8, name, line[0..space])) {
            slot.* = id;
        };
    }
    var items: [8]wire.Item = undefined;
    for (&items, 0..) |*i, n| i.* = .{ .face = ids[n], .x = @intCast(n % 2 * 120 + 2), .y = @intCast(n / 2 * 120 + 2), .touch = 1 };
    const second = put(wire.make.page(&b, .{ .name = 2, .height = 480, .title = ids[9] }, &items));
    items[1].alt = ids[8];
    items[1].motion = .{ .lap = true };
    const first = put(wire.make.page(&b, .{ .name = 1, .height = 480, .title = ids[9] }, &items));
    player.show(put(wire.make.book(&b, 0, 0, 0, .{}, &.{ first, second })), 0);
    while (player.prepare()) {}
}
const Sort = enum { still, scroll, swipe, ring };
fn drawFrame(sort: Sort, n: usize) void {
    player.live = sort == .ring;
    player.off = if (sort == .swipe) -@as(i32, @intCast(n * 7 % 239)) - 1 else 0;
    for (&player.scrolls) |*s| s.pos = if (sort == .scroll) @intCast(n * 7 % 186) else 0;
    player.draw(&frame, @intCast(n * 14_000 % 1_000_000));
}

pub fn main(init: std.process.Init.Minimal) void {
    if (!pixels.check()) note("pixels.zig is wrong on this processor\n", .{});
    showBook();
    var args = init.args.iterate();
    _ = args.skip();
    if (args.next()) |name| {
        const sort = std.meta.stringToEnum(Sort, name) orelse return note("no such sort\n", .{});
        for (0..std.fmt.parseInt(usize, args.next() orelse "1", 10) catch 1) |n| drawFrame(sort, n + 1);
        return;
    }
    for (std.enums.values(Sort)) |sort| {
        const rounds = 200;
        const t = sys.now();
        for (0..rounds) |n| drawFrame(sort, n);
        note("a frame, {s}: {d} us\n", .{ @tagName(sort), @divTrunc(sys.now() - t, rounds) });
    }
    const shapes = u(0);
    const faces = u(2);
    var places: usize = 0;
    for (0..faces) |i| places += u(4 + 2 * shapes + 2 * i);
    const list = 4 + 2 * shapes + 2 * faces;
    off[0] = list + 10 * places;
    for (0..shapes) |i| off[i + 1] = off[i] + u(4 + 2 * i);
    var at = list;
    var total: i64 = 0;
    var worst: i64 = 0;
    for (0..faces) |f| {
        const n = u(4 + 2 * shapes + 2 * f);
        const rounds = 20;
        const t0 = sys.now();
        for (0..rounds) |_| {
            @memset(&px, 0);
            for (0..n) |k| {
                const p = at + 10 * k;
                const id = u(p);
                _ = vector.fill(.{ .px = &px, .w = 120, .h = 120, .stride = 120 }, blob[off[id]..off[id + 1]], @as(i16, @bitCast(@as(u16, @truncate(u(p + 2))))), @as(i16, @bitCast(@as(u16, @truncate(u(p + 4))))), @truncate(u(p + 6)), blob[p + 8]);
            }
        }
        const d = @divTrunc(sys.now() - t0, rounds);
        total += d;
        worst = @max(worst, d);
        note("{d} ", .{d});
        sys.write(1, std.mem.asBytes(&px));
        at += 10 * n;
    }
    note("\n{d} faces: middle {d} us, worst {d} us\n", .{ faces, @divTrunc(total, @as(i64, @intCast(faces))), worst });
}
