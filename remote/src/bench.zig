//! Measures how fast the remote draws the faces from shapes. The file is from tools/assets.
//! It writes the pictures to standard output, and the times to standard error.
const std = @import("std");
const sys = @import("sys.zig");
const vector = @import("vector.zig");
comptime { _ = @import("kuser.zig"); }
const blob = @embedFile("bench.vec");
var px: [120 * 120]u16 = undefined;
var off: [1000]usize = undefined;

fn u(at: usize) usize { return std.mem.readInt(u16, blob[at..][0..2], .little); }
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
pub fn main() void {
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
