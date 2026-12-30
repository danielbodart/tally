//! Draws filled shapes with smooth edges, with integers only: the processor has no floating point unit.
//! Go writes the shapes (look/render/raster/vector.go gives the format). Each edge adds the area that it
//! covers to a line of cells, and a running sum over the cells then gives the cover of each pixel.
const std = @import("std");
const pixels = @import("pixels.zig");

pub const Target = struct { px: [*]u16, w: i32, h: i32, stride: usize };

const max_w = 240;
const max_h = 320;
/// One cell for each pixel, and one more for the edge at the right.
var cells: [max_h * (max_w + 2)]i32 = @splat(0);

const Point = struct { x: i32, y: i32 }; // 1/256 pixel

const Sink = struct {
    w: i32,
    h: i32,
    x0: i32 = max_w, // the pixels that an edge touched
    x1: i32 = 0,
    y0: i32 = max_h,
    y1: i32 = 0,

    fn cell(s: Sink, row: i32) [*]i32 {
        return cells[@intCast(row * (s.w + 2))..].ptr;
    }

    /// Edges left or right of the target count at its side, so the sum stays right.
    fn line(s: *Sink, a: Point, b: Point) void {
        const right = s.w * 256;
        if ((a.x < 0) != (b.x < 0) or (a.x > right) != (b.x > right)) return s.split(a, b);
        s.inside(.{ .x = std.math.clamp(a.x, 0, right), .y = a.y }, .{ .x = std.math.clamp(b.x, 0, right), .y = b.y });
    }
    fn split(s: *Sink, a: Point, b: Point) void {
        const side: i32 = if ((a.x < 0) != (b.x < 0)) 0 else s.w * 256;
        const m: Point = .{ .x = side, .y = a.y + @as(i32, @intCast(@divTrunc(@as(i64, b.y - a.y) * (side - a.x), b.x - a.x))) };
        if (m.x == a.x or m.x == b.x) { // an end is on the side: no part is left to cut
            const right = s.w * 256;
            return s.inside(.{ .x = std.math.clamp(a.x, 0, right), .y = a.y }, .{ .x = std.math.clamp(b.x, 0, right), .y = b.y });
        }
        s.line(a, m);
        s.line(m, b);
    }

    fn inside(s: *Sink, a: Point, b: Point) void {
        if (a.y == b.y) return;
        const sign: i32 = if (a.y < b.y) 1 else -1;
        const p = if (a.y < b.y) a else b;
        const q = if (a.y < b.y) b else a;
        const top = @max(p.y, 0);
        const bottom = @min(q.y, s.h * 256);
        if (top >= bottom) return;
        s.x0 = @min(s.x0, @min(p.x, q.x) >> 8);
        s.x1 = @max(s.x1, @min((@max(p.x, q.x) >> 8) + 2, s.w));
        s.y0 = @min(s.y0, top >> 8);
        s.y1 = @max(s.y1, (bottom + 255) >> 8);

        const dx = q.x - p.x;
        const dy = q.y - p.y;
        if (dx == 0) {
            var y: i32 = top;
            while (y < bottom) {
                const end = @min((y | 255) + 1, bottom);
                put(s.cell(y >> 8), p.x, p.x, (end - y) * sign);
                y = end;
            }
            return;
        }
        // The way across for one step down, and down for one step across, in 1/65536.
        const across: i32 = @intCast(std.math.clamp(@divTrunc(@as(i64, dx) << 16, dy), -(1 << 30), 1 << 30));
        const down: i32 = @intCast(@min(@divTrunc(@as(i64, dy) << 16, @as(i64, @abs(dx))), 1 << 30));
        var y: i32 = top;
        var x = p.x + mul(across, y - p.y);
        while (y < bottom) {
            const end = @min((y | 255) + 1, bottom);
            const nx = if (end == q.y) q.x else std.math.clamp(p.x + mul(across, end - p.y), @min(p.x, q.x), @max(p.x, q.x));
            const row = s.cell(y >> 8);
            if (x >> 8 == nx >> 8) {
                put(row, x, nx, (end - y) * sign);
            } else {
                // From left to right, one cell at a time. The last cell takes the rest of the height.
                var l = @min(x, nx);
                const r = @max(x, nx);
                var rest = end - y;
                while (rest > 0) {
                    const e = @min((l | 255) + 1, r);
                    const part = if (e == r) rest else @min(mul(down, e - l), rest);
                    put(row, l, e, part * sign);
                    rest -= part;
                    if (e == r) break;
                    l = e;
                }
            }
            x = nx;
            y = end;
        }
    }

    /// An edge in one cell, `height` down. A full pixel is 1 << 17.
    inline fn put(row: [*]i32, xa: i32, xb: i32, height: i32) void {
        const c: usize = @intCast(@min(xa, xb) >> 8);
        const base: i32 = @intCast(c << 8);
        const right = height * (xa + xb - 2 * base);
        row[c] += height * 512 - right;
        row[c + 1] += right;
    }

    fn quad(s: *Sink, a: Point, c: Point, b: Point) void {
        const bend = @max(@abs(a.x - 2 * c.x + b.x), @abs(a.y - 2 * c.y + b.y));
        const shift = steps(bend / 4);
        const n = @as(i32, 1) << shift;
        var from = a;
        var i: i32 = 1;
        while (i < n) : (i += 1) {
            const u = n - i;
            const to: Point = .{
                .x = (u * u * a.x + 2 * u * i * c.x + i * i * b.x) >> (2 * shift),
                .y = (u * u * a.y + 2 * u * i * c.y + i * i * b.y) >> (2 * shift),
            };
            s.line(from, to);
            from = to;
        }
        s.line(from, b);
    }

    fn cubic(s: *Sink, a: Point, c: Point, d: Point, b: Point) void {
        const bend = @max(@max(@abs(a.x - 2 * c.x + d.x), @abs(a.y - 2 * c.y + d.y)), @max(@abs(c.x - 2 * d.x + b.x), @abs(c.y - 2 * d.y + b.y)));
        const shift = steps(bend * 3 / 4);
        const n = @as(i32, 1) << shift;
        var from = a;
        var i: i32 = 1;
        while (i < n) : (i += 1) {
            const u = n - i;
            const k = [4]i32{ u * u * u, 3 * u * u * i, 3 * u * i * i, i * i * i };
            const to: Point = .{
                .x = (k[0] * a.x + k[1] * c.x + k[2] * d.x + k[3] * b.x) >> (3 * shift),
                .y = (k[0] * a.y + k[1] * c.y + k[2] * d.y + k[3] * b.y) >> (3 * shift),
            };
            s.line(from, to);
            from = to;
        }
        s.line(from, b);
    }
};

inline fn mul(a: i32, b: i32) i32 {
    return @intCast((@as(i64, a) * b) >> 16);
}
/// The halvings that make a curve flat to about 1/10 pixel. Four times more pieces is 16 times flatter.
fn steps(bend: u32) u4 {
    var shift: u4 = 0;
    var e = bend;
    while (e > 26 and shift < 4) : (shift += 1) e /= 4;
    return shift;
}

/// Draws a shape at x, y (in 1/8 pixel). False if its bytes are wrong.
pub fn fill(t: Target, shape: []const u8, x: i32, y: i32, color: u16, alpha: u8) bool {
    std.debug.assert(t.w <= max_w and t.h <= max_h);
    var s: Sink = .{ .w = t.w, .h = t.h };
    const ok = outline(&s, shape, x, y);
    s.x0 = @max(s.x0, 0);
    var row = s.y0;
    while (row < s.y1) : (row += 1) paint(t, s, row, color, alpha);
    return ok;
}

fn outline(s: *Sink, shape: []const u8, x: i32, y: i32) bool {
    var i: usize = 0;
    var sx = x; // in steps
    var sy = y;
    var start: Point = .{ .x = 0, .y = 0 };
    var at = start;
    while (i < shape.len) {
        const head = shape[i];
        i += 1;
        const verb = head >> 6;
        const wide = head & 0x20 != 0;
        const points = @max(verb, 1);
        const size: usize = @as(usize, points) * (if (wide) @as(usize, 4) else 2);
        var n = @as(usize, head & 0x1f) + 1;
        if (i + n * size > shape.len) return false;
        while (n > 0) : (n -= 1) {
            var p: [3]Point = undefined;
            for (p[0..points]) |*q| {
                if (wide) {
                    sx += std.mem.readInt(i16, shape[i..][0..2], .little);
                    sy += std.mem.readInt(i16, shape[i + 2 ..][0..2], .little);
                    i += 4;
                } else {
                    sx += @as(i8, @bitCast(shape[i]));
                    sy += @as(i8, @bitCast(shape[i + 1]));
                    i += 2;
                }
                if (@abs(sx) > 4096 or @abs(sy) > 4096) { // 512 pixels: more would overflow in a curve
                    s.line(at, start);
                    return false;
                }
                q.* = .{ .x = sx * 32, .y = sy * 32 };
            }
            switch (verb) {
                0 => {
                    s.line(at, start);
                    start = p[0];
                },
                1 => s.line(at, p[0]),
                2 => s.quad(at, p[0], p[1]),
                else => s.cubic(at, p[0], p[1], p[2]),
            }
            at = p[points - 1];
        }
    }
    s.line(at, start);
    return true;
}

fn paint(t: Target, s: Sink, row: i32, color: u16, alpha: u8) void {
    const c = s.cell(row);
    const out = t.px + @as(usize, @intCast(row)) * t.stride;
    const x1: usize = @intCast(s.x1);
    const strength = @as(u32, alpha) + (alpha >> 7); // 0 to 256
    var x: usize = @intCast(s.x0);
    var sum: i32 = 0;
    while (x < x1) {
        sum += c[x];
        c[x] = 0;
        const cover = (@min(@abs(sum), 1 << 17) * strength) >> 20; // 0 to 32
        // Inside a shape and outside it, the cells are empty for many pixels.
        var end = x + 1;
        while (end < x1 and c[end] == 0) end += 1;
        if (cover == 32) {
            pixels.fill(out[x..end], color);
        } else if (cover != 0) {
            for (out[x..end]) |*p| p.* = mix(p.*, color, cover);
        }
        x = end;
    }
    c[x1] = 0;
    c[x1 + 1] = 0;
}

/// a + (b - a) * k / 32, for the three colours in one step.
inline fn mix(a: u16, b: u16, k: u32) u16 {
    const spread = 0x07e0f81f;
    const x = (a | @as(u32, a) << 16) & spread;
    const y = (b | @as(u32, b) << 16) & spread;
    const m = ((x * (32 - k) + y * k) >> 5) & spread;
    return @truncate(m | m >> 16);
}

test "a square covers its pixels, and half a pixel at its edge" {
    var px: [100]u16 = @splat(0);
    const t: Target = .{ .px = &px, .w = 10, .h = 10, .stride = 10 };
    // 2 px to 6 px down, and 2 px to 5.5 px across
    const square = [_]u8{ 0x00, 0, 0, 0x42, 28, 0, 0, 32, 228, 0 };
    try std.testing.expect(fill(t, &square, 16, 16, 0xffff, 255));
    try std.testing.expectEqual(0, px[1 * 10 + 3]);
    try std.testing.expectEqual(0xffff, px[2 * 10 + 2]);
    try std.testing.expectEqual(0xffff, px[5 * 10 + 4]);
    try std.testing.expectEqual(16, mix(0, 0x1f, 16) + 1);
    try std.testing.expect(px[3 * 10 + 5] != 0 and px[3 * 10 + 5] != 0xffff);
    try std.testing.expectEqual(0, px[3 * 10 + 6]);
    for (cells[0..200]) |c| try std.testing.expectEqual(0, c);
}
test "a shape that hangs over each side is cut, and leaves no cells" {
    var px: [102]u16 = @splat(0);
    const t: Target = .{ .px = px[1..], .w = 10, .h = 10, .stride = 10 };
    const big = [_]u8{ 0x20, 0, 0, 0, 0, 0x62, 0, 2, 0, 0, 0, 0, 0, 2, 0, 0xfe, 0, 0 };
    try std.testing.expect(fill(t, &big, -100, -100, 0x1234, 255));
    for (px[1..101]) |p| try std.testing.expectEqual(0x1234, p);
    try std.testing.expectEqual(0, px[0]);
    try std.testing.expectEqual(0, px[101]);
    for (cells) |c| try std.testing.expectEqual(0, c);
}
test "wrong bytes never write outside the target" {
    var random = std.Random.DefaultPrng.init(1);
    var px: [1202]u16 = @splat(7);
    const t: Target = .{ .px = px[1..], .w = 40, .h = 30, .stride = 40 };
    for (0..20000) |_| {
        var b: [40]u8 = undefined;
        random.random().bytes(&b);
        _ = fill(t, b[0..random.random().uintLessThan(usize, 40)], random.random().intRangeAtMost(i32, -400, 400), 0, 1, 200);
    }
    try std.testing.expectEqual(7, px[0]);
    try std.testing.expectEqual(7, px[1201]);
    for (cells) |c| try std.testing.expectEqual(0, c);
}
