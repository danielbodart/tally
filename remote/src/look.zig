//! The letters and the panels of the remote's own screens: the info screen and "No connection".
//! tools/assets/main.go makes the shapes with the font and the colours of tally. tally sends all other pictures.
const std = @import("std");
const vector = @import("vector.zig");
const wire = @import("wire.zig");
const pixels = @import("pixels.zig");
const W = wire.max_w;
const H = wire.max_h;
const Screen = *[W * H]u16;

const data = @embedFile("assets/look.bin");
const letters = 95;
pub const Font = enum(u16) { huge, percent, value, title, soft };
pub const Shape = enum(u16) { info, panel, battery, page_dot, mark, bubble };

// The colours of the theme of tally: the end of the file, in the order of `palette` in tools/assets.
pub const white = paint(0);
pub const dim = paint(1);
pub const off_dot = paint(2);
pub const green = paint(3);
pub const battery_low = paint(4);
pub const battery_critical = paint(5);
const panel = paint(6);
fn paint(comptime n: usize) u16 {
    return comptime word(data.len - 2 * (7 - n));
}

fn word(at: usize) u16 {
    return std.mem.readInt(u16, data[at..][0..2], .little);
}
/// Draws an entry of the table at x, y in 1/8 pixel, and gives its width. A colour takes the place of its own.
fn entry(t: vector.Target, n: usize, x: i32, y: i32, color: ?u16) i32 {
    var at: usize = word(2 * n);
    if (at == 0) return 0;
    const wide = word(at);
    const shapes = data[at + 2];
    at += 3;
    for (0..shapes) |_| {
        const len = word(at + 7);
        _ = vector.fill(t, data[at + 9 ..][0..len], x + @as(i16, @bitCast(word(at))), y + @as(i16, @bitCast(word(at + 2))), color orelse word(at + 4), data[at + 6]);
        at += 9 + len;
    }
    return wide;
}
fn letter(font: Font, c: u8) usize {
    return @as(usize, @intFromEnum(font)) * letters + if (c >= ' ' and c <= '~') c - ' ' else '?' - ' ';
}
fn target(out: Screen) vector.Target {
    return .{ .px = out, .w = W, .h = H, .stride = W };
}
pub fn draw(out: Screen, shape: Shape, x: i32, y: i32, color: ?u16) void {
    drawCut(out, shape, x, y, W, color);
}
/// Only the part left of `right`.
pub fn drawCut(out: Screen, shape: Shape, x: i32, y: i32, right: i32, color: ?u16) void {
    var t = target(out);
    t.w = std.math.clamp(right, 1, W);
    _ = entry(t, @typeInfo(Font).@"enum".fields.len * letters + @intFromEnum(shape), x * 8, y * 8, color);
}
/// The width of a text, in 1/8 pixel.
pub fn width(font: Font, s: []const u8) i32 {
    var w: i32 = 0;
    for (s) |c| {
        const at = word(2 * letter(font, c));
        w += if (at == 0) 0 else word(at);
    }
    return w;
}
/// A text with its base line at y. Gives where it ends.
pub fn text(out: Screen, font: Font, x: i32, y: i32, s: []const u8, color: u16) i32 {
    var at = x * 8;
    for (s) |c| at += entry(target(out), letter(font, c), at, y * 8, color);
    return at >> 3;
}
pub fn textEnd(out: Screen, font: Font, right: i32, y: i32, s: []const u8, color: u16) void {
    _ = text(out, font, right - ((width(font, s) + 7) >> 3), y, s, color);
}
pub fn textMiddle(out: Screen, font: Font, x: i32, y: i32, s: []const u8, color: u16) void {
    _ = text(out, font, x - (width(font, s) >> 4), y, s, color);
}

/// The words for a tally that does not answer, also on the info screen.
pub const no_connection = "No connection";

/// The words of an update, on the info screen.
pub const no_updates = "Takes no updates";
pub const update_waits = "Update waits";
pub const update_runs = "Update {d}%";

/// The bar at the bottom while tally does not answer. The last book stays above it.
pub fn gone(out: Screen) void {
    const top = H - 26;
    pixels.fill(out[top * W ..], 0);
    draw(out, .mark, 8, top + 8, null);
    _ = text(out, .title, 23, top + 19, "NO CONNECTION", white);
}
/// The screen before the first book.
pub fn nothing(out: Screen, is_gone: bool, no_key: bool) void {
    pixels.fill(out, 0);
    draw(out, .panel, 0, 0, null);
    textMiddle(out, .value, W / 2, 143, if (no_key) "Cannot save the key" else if (is_gone) no_connection else "Waiting for tally", white);
    textMiddle(out, .soft, W / 2, 166, if (no_key) "The storage is full or broken" else if (is_gone) "tally does not answer" else "The pages come soon", dim);
    if (is_gone) gone(out);
}

var screen: [W * H]u16 = undefined;
test "a text has a width, and stays on the screen" {
    try std.testing.expect(width(.value, "Connected") > 60 * 8 and width(.value, "Connected") < 90 * 8);
    try std.testing.expectEqual(0, width(.percent, "x")); // not in this font
    nothing(&screen, true, true);
    try std.testing.expect(width(.value, "Cannot save the key") < W * 8 and width(.soft, "The storage is full or broken") < W * 8);
    try std.testing.expect(std.mem.indexOfScalar(u16, &screen, white) != null);
    try std.testing.expectEqual(panel, screen[120 * W + 20]);
    _ = text(&screen, .value, 200, 318, "Outside \xff", white);
    textEnd(&screen, .huge, 10, 5, "888", white);
    drawCut(&screen, .battery, 16, 70, 0, null);
}
