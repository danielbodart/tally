//! Text in the one font of the program, 14 x 28 pixels for each letter.
pub const W = 240;
pub const H = 320;
pub const GW = 14;
pub const GH = 28;
pub const Page = *[W * H]u16;
const font = @embedFile("assets/font.a8");

pub fn write(p: Page, left: usize, top: usize, s: []const u8, color: u16) void {
    if (top + GH > H) return;
    var x = left;
    for (s) |c| {
        if (x + GW > W) return;
        const g: usize = if (c < 32 or c > 126) 0 else c - 32;
        for (0..GH) |gy| for (0..GW) |gx| {
            if (font[(g * GH + gy) * GW + gx] >= 110) p[(top + gy) * W + x + gx] = color;
        };
        x += GW;
    }
}
pub fn fill(p: Page, x: usize, y: usize, w: usize, h: usize, color: u16) void {
    for (y..y + h) |row| @memset(p[row * W + x ..][0..w], color);
}
