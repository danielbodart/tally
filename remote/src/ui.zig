//! The screen of the remote: pages side by side that a finger swipes, and that go round at the ends, as the
//! controls dial of the deck does. The first page has the sources. The next one has the controls of the live
//! source that no hard key has. Groups of controls share a page: a group starts a new page only when the page
//! before it is 80% full. A screen shows about 5 keys. No I/O, so the tests run on the PC.
//! This is a prototype: it plays the part of tally, and switches no real device.
const std = @import("std");
const text = @import("text.zig");
const Scroll = @import("scroll.zig").Scroll;
const W = text.W;
const H = text.H;
const K = 120;
pub const bar = 26; // the title of the page and its dots
const view_h = H - bar;
/// A swipe that starts this low changes the page, also on the trackpad.
const edge = 44;

const face_names = @embedFile("assets/faces.txt");
const title_names = @embedFile("assets/titles.txt");
const face_count = std.mem.count(u8, face_names, "\n");
var faces: [face_count][K * K]u16 = undefined;
var titles: [std.mem.count(u8, title_names, "\n")][W * bar]u16 = undefined;

fn unpack(out: []u16, runs: []const u8) void {
    var at: usize = 0;
    var i: usize = 0;
    while (i + 3 <= runs.len and at < out.len) : (i += 3) {
        const n = @min(@as(usize, runs[i]) + 1, out.len - at);
        @memset(out[at..][0..n], std.mem.readInt(u16, runs[i + 1 ..][0..2], .little));
        at += n;
    }
}
/// Before the first draw.
pub fn load() void {
    unpack(@as([*]u16, @ptrCast(&faces))[0 .. face_count * K * K], @embedFile("assets/faces.rle"));
    unpack(@as([*]u16, @ptrCast(&titles))[0 .. titles.len * W * bar], @embedFile("assets/titles.rle"));
}
fn face(comptime name: []const u8) u8 {
    return comptime blk: {
        @setEvalBranchQuota(20_000);
        var it = std.mem.tokenizeScalar(u8, face_names, '\n');
        var n: u8 = 0;
        while (it.next()) |s| : (n += 1) if (std.mem.eql(u8, s, name)) break :blk n;
        @compileError("no face " ++ name);
    };
}

pub const Page = enum(u8) { sources, trackpad, controls };
pub const names = [_][]const u8{ "Sky", "Google TV", "Blu-ray", "All off", "Switch", "PC", "PlayStation", "Lights" };
pub const sky = 0;
const bluray = 2;
const all_off = 3;
const pc = 5;
const State = enum(u8) { asleep, warming, live };

fn pagesOf(live: ?usize) []const Page {
    return switch (live orelse return &.{.sources}) {
        pc => &.{ .sources, .trackpad, .controls },
        else => &.{ .sources, .controls },
    };
}
/// The menus of the Blu-ray player, which come before the sound modes on its page.
fn menusOf(live: ?usize) usize {
    return if (live == bluray) 2 else 0;
}
const sounds = 5;
fn title(live: ?usize, p: Page) usize {
    return switch (p) {
        .sources => 0,
        .trackpad => 1,
        .controls => switch (live orelse 0) {
            0...2 => |k| 2 + k,
            4...6 => |k| 1 + k, // no title for All off
            else => 0,
        },
    };
}

const Pending = struct { key: usize, at: i64 };

pub const Ui = struct {
    states: [8]State = .{ .live, .asleep, .asleep, .asleep, .asleep, .asleep, .asleep, .asleep },
    live: ?usize = sky,
    pending: ?Pending = null,
    sound: usize = 0,
    at: usize = 0, // the page, in pagesOf(live)
    off: i32 = 0, // how far the page is from its place, in pixels
    scrolls: [3]Scroll = .{ .{ .max = 4 * K - view_h }, .{ .max = 0 }, .{ .max = 3 * K - view_h } },
    down: bool = false,
    axis: enum { none, x, y } = .none,
    from: [2]i32 = .{ 0, 0 },
    grab: i32 = 0, // `off` when the finger came down
    last_x: i32 = 0,
    last_t: i64 = 0,
    speed: i32 = 0, // of a swipe, pixels per second
    pressed: ?usize = null, // a cell of the page
    down_at: i64 = 0,

    const hold_us = 1_000_000;
    const switch_us = 3_000_000;
    pub const Event = enum { none, tap, all_off, live };

    pub fn page(u: *const Ui) Page {
        return pagesOf(u.live)[u.at];
    }
    fn scroll(u: *Ui) *Scroll {
        return &u.scrolls[@intFromEnum(u.page())];
    }
    fn cells(u: *const Ui, p: Page, buf: *[8]u8) []const u8 {
        switch (p) {
            .sources => {
                inline for (.{ "sky", "googletv", "bluray", "", "switch", "pc", "playstation" }, 0..) |name, k| {
                    if (k != all_off) buf[k] = switch (u.states[k]) {
                        .asleep => face(name ++ "-asleep"),
                        .warming => face(name ++ "-warming"),
                        .live => face(name ++ "-live"),
                    };
                }
                buf[all_off] = if (u.anyOn()) face("alloff-on") else face("alloff-off");
                buf[7] = face("lights-off");
                return buf;
            },
            .trackpad => return &.{},
            .controls => {
                const menus = menusOf(u.live);
                if (menus > 0) buf[0..2].* = .{ face("top"), face("popup") };
                const first = [_]u8{ face("movie"), face("music"), face("stereo"), face("game"), face("direct") };
                for (first, 0..) |f, n| buf[menus + n] = f + @intFromBool(n == u.sound);
                return buf[0 .. menus + sounds];
            },
        }
    }
    fn anyOn(u: *const Ui) bool {
        for (u.states) |s| if (s != .asleep) return true;
        return false;
    }
    /// The finger is down on All off, which needs a hold.
    fn holding(u: *const Ui) bool {
        return u.down and u.axis == .none and u.pressed == all_off and u.page() == .sources and u.anyOn();
    }
    /// True for a touch that the trackpad takes.
    pub fn forPad(u: *const Ui, y: i32) bool {
        return !u.down and u.off == 0 and u.page() == .trackpad and y < H - edge;
    }
    fn hit(u: *Ui, x: i32, y: i32) ?usize {
        if (y >= view_h or u.off != 0) return null;
        var buf: [8]u8 = undefined;
        const cell: usize = @intCast(@divTrunc(y + u.scroll().pos, K) * 2 + @divTrunc(x, K));
        return if (cell < u.cells(u.page(), &buf).len) cell else null;
    }
    pub fn touch(u: *Ui, contact: bool, x: i32, y: i32, t: i64) Event {
        if (contact and !u.down) {
            u.pressed = u.hit(x, y);
            u.down = true;
            u.down_at = t;
            u.axis = .none;
            u.from = .{ x, y };
            u.grab = u.off;
            u.last_x = x;
            u.last_t = t;
            u.speed = 0;
            u.scroll().press(y, t);
        } else if (contact) {
            const dx = x - u.from[0];
            const dy = y - u.from[1];
            if (u.axis == .none and @max(@abs(dx), @abs(dy)) >= Scroll.slop) {
                u.axis = if (@abs(dx) > @abs(dy)) .x else .y;
                u.pressed = null;
                if (u.axis == .x) {
                    u.from[0] = x;
                    u.scroll().down = false;
                    u.scroll().speed = 0;
                }
            }
            if (u.axis != .x) {
                u.scroll().move(y, t);
                return .none;
            }
            u.off = std.math.clamp(u.grab + x - u.from[0], -W + 1, W - 1);
            if (pagesOf(u.live).len == 1) u.off = @divTrunc(u.off, 4); // no other page: it only gives a little
            const dt = t - u.last_t;
            if (dt >= 8_000) {
                const v: i32 = @intCast(std.math.clamp(@divTrunc(@as(i64, x - u.last_x) * 1_000_000, dt), -3000, 3000));
                u.speed = @divTrunc(u.speed + v * 2, 3);
                u.last_x = x;
                u.last_t = t;
            }
        } else if (u.down) {
            u.down = false;
            if (u.axis == .x) {
                if (t - u.last_t > 80_000) u.speed = 0;
                if (pagesOf(u.live).len > 1 and (@abs(u.off) > 70 or (@abs(u.speed) > 250 and (u.speed < 0) == (u.off < 0))))
                    u.turn(if (u.off < 0) 1 else -1);
            } else if (u.scroll().release(t)) {
                const k = u.pressed orelse return .none;
                u.pressed = null;
                return u.tap(k, t);
            }
        }
        return .none;
    }
    /// The next page, or the one before. It slides in from where the last page is now.
    pub fn turn(u: *Ui, by: i32) void {
        const n: i32 = @intCast(pagesOf(u.live).len);
        u.at = @intCast(@mod(@as(i32, @intCast(u.at)) + by, n));
        u.off += by * W;
    }
    /// The sensor lost the finger.
    pub fn cancel(u: *Ui) void {
        u.down = false;
        u.pressed = null;
        u.scroll().down = false;
        u.scroll().speed = 0;
    }
    fn tap(u: *Ui, k: usize, t: i64) Event {
        switch (u.page()) {
            .sources => if (k != all_off and k != 7 and u.live != k) {
                if (u.pending) |p| u.states[p.key] = .asleep;
                u.pending = .{ .key = k, .at = t + switch_us };
                u.states[k] = .warming;
            },
            .controls => if (k >= menusOf(u.live)) {
                u.sound = k - menusOf(u.live);
            },
            .trackpad => {},
        }
        return .tap;
    }
    pub fn step(u: *Ui, t: i64, dt: i64) Event {
        if (!u.down and u.off != 0) {
            const d: i32 = @intCast(@divTrunc(@as(i64, u.off) * @min(dt, 50_000), 60_000));
            u.off -= if (d == 0) std.math.sign(u.off) else d;
        }
        u.scroll().step(dt);
        if (u.holding() and t - u.down_at >= hold_us) {
            u.pressed = null;
            u.states = @splat(.asleep);
            u.live = null;
            u.pending = null;
            return .all_off;
        }
        if (u.pending) |p| if (t >= p.at and !u.down) {
            u.pending = null;
            u.states = @splat(.asleep); // tally sends the other devices to standby
            u.states[p.key] = .live;
            const moved = u.page() != .sources; // the pages of the last source go
            u.live = p.key;
            const rows: i32 = @intCast((menusOf(u.live) + sounds + 1) / 2);
            u.scrolls[@intFromEnum(Page.controls)] = .{ .max = rows * K - view_h };
            u.at = 0;
            if (moved) u.off = 0;
            if (p.key == pc) u.turn(1); // a PC has no use for the hard keys: the trackpad is its control
            return .live;
        };
        return .none;
    }
    /// The picture changes by itself.
    pub fn moving(u: *Ui) bool {
        return (!u.down and u.off != 0) or u.scroll().moving() or u.holding() or u.pending != null;
    }
    pub fn busy(u: *Ui) bool {
        return u.down or u.moving() or u.pending != null;
    }
    /// The display went off: it starts again at the top of the sources, or on the trackpad.
    pub fn reset(u: *Ui) void {
        u.cancel();
        u.off = 0;
        if (u.page() != .trackpad) u.at = 0;
        for (&u.scrolls) |*s| s.pos = 0;
    }
    pub fn home(u: *Ui) void {
        if (u.at == 0) return;
        u.at = 0;
        u.off = -W;
    }

    /// `pad` is the picture of the trackpad.
    pub fn draw(u: *Ui, out: text.Page, pad: *const [W * H]u16, t: i64) void {
        const pages = pagesOf(u.live);
        const n: i32 = @intCast(pages.len);
        @memset(out, 0);
        u.drawPage(out, pages[u.at], u.off, pad, t);
        if (u.off != 0 and n > 1) {
            const side: i32 = if (u.off < 0) 1 else -1;
            u.drawPage(out, pages[@intCast(@mod(@as(i32, @intCast(u.at)) + side, n))], u.off + side * W, pad, t);
        }
        // The title and the dots change when the other page has more than half of the screen.
        const near: i32 = if (n > 1 and @abs(u.off) > W / 2) (if (u.off < 0) 1 else -1) else 0;
        const shown: usize = @intCast(@mod(@as(i32, @intCast(u.at)) + near, n));
        @memcpy(out[view_h * W ..], &titles[title(u.live, pages[shown])]);
        if (n > 1) for (0..pages.len) |i|
            text.fill(out, W - 10 - (pages.len - i) * 14, view_h + 10, 7, 7, if (i == shown) 0xffff else 0x4a69);
    }
    fn drawPage(u: *Ui, out: text.Page, p: Page, x: i32, pad: *const [W * H]u16, t: i64) void {
        if (p == .trackpad) return blit(out, pad, W, view_h, x, 0);
        var buf: [8]u8 = undefined;
        const list = u.cells(p, &buf);
        const pos = u.scrolls[@intFromEnum(p)].pos;
        for (list, 0..) |f, k| {
            const cx: i32 = x + @as(i32, @intCast(k % 2 * K));
            const cy: i32 = @as(i32, @intCast(k / 2 * K)) - pos;
            var image = f;
            const lap: i32 = if (p == .sources and u.states[k] == .warming)
                @intCast(@divTrunc(@mod(t - (u.pending.?.at - switch_us), lap_us) * around, lap_us))
            else
                0;
            const mine = u.pressed == k and p == u.page();
            if (mine and u.holding()) {
                const eighth = @divTrunc((t - u.down_at) * 9, hold_us);
                if (eighth > 0) image = face("alloff-hold1") + @as(u8, @intCast(@min(eighth, 8) - 1));
            }
            blit(out, &faces[image], K, K, cx, cy);
            if (lap > 0) reveal(out, &faces[image + 1], cx, cy, lap);
            if (mine and !u.holding()) ring(out, cx + 2, cy + 2, K - 4);
        }
    }
};

/// Copies an image of w x h, cut to the part of the screen above the title.
fn blit(out: text.Page, img: []const u16, w: i32, h: i32, x: i32, y: i32) void {
    const x0 = @max(x, 0);
    const x1 = @min(x + w, W);
    if (x0 >= x1) return;
    var row = @max(y, 0);
    const n: usize = @intCast(x1 - x0);
    while (row < @min(y + h, view_h)) : (row += 1) {
        const from: usize = @intCast((row - y) * w + x0 - x);
        @memcpy(out[@intCast(row * W + x0)..][0..n], img[from..][0..n]);
    }
}
/// The ring of a key that waits: it grows from the top centre, clockwise, once a second. The remote
/// has the face with the whole ring, and copies the part of its edge that the ring reached.
const around = 4 * K;
const lap_us = 1_000_000;
const band = 14; // the ring, with its round corners
fn reveal(out: text.Page, full: *const [K * K]u16, x: i32, y: i32, to: i32) void {
    var row: i32 = 0;
    while (row < K) : (row += 1) {
        const oy = y + row;
        if (oy < 0 or oy >= view_h) continue;
        var col: i32 = 0;
        while (col < K) : (col += 1) {
            if (col == band and row >= band and row < K - band) col = K - band;
            if (x + col < 0 or x + col >= W or place(col, row) >= to) continue;
            out[@intCast(oy * W + x + col)] = full[@intCast(row * K + col)];
        }
    }
}
/// How far a point is round the key, from the top centre and clockwise: 0 to `around`.
fn place(col: i32, row: i32) i32 {
    const l = col;
    const r = K - 1 - col;
    const up = row;
    const dn = K - 1 - row;
    const least = @min(@min(l, r), @min(up, dn));
    if (least == up) return @mod(col - K / 2, around);
    if (least == r) return K / 2 + row;
    if (least == dn) return K / 2 + K + r;
    return K / 2 + 2 * K + dn;
}

/// The line round a key under the finger, with cut corners.
fn ring(out: text.Page, x: i32, y: i32, size: i32) void {
    var row: i32 = 0;
    while (row < size) : (row += 1) {
        const oy = y + row;
        if (oy < 0 or oy >= view_h) continue;
        const end = @min(row, size - 1 - row);
        const cut: i32 = @max(10 - end, 0);
        var col: i32 = cut;
        while (col < size - cut) : (col += 1) {
            if (end >= 3 and col - cut >= 3 and size - 1 - cut - col >= 3 and end + @min(col, size - 1 - col) >= 13) {
                col = size - cut - 4; // to the right side
                if (end + @min(col, size - 1 - col) >= 13) continue;
            }
            if (x + col >= 0 and x + col < W) out[@intCast(oy * W + x + col)] = 0xad55;
        }
    }
}

fn swipe(u: *Ui, from: i32, to: i32, t: i64) void {
    _ = u.touch(true, from, 100, t);
    var i: i32 = 1;
    while (i <= 5) : (i += 1) _ = u.touch(true, from + @divTrunc((to - from) * i, 5), 102, t + i * 12_000);
    _ = u.touch(false, to, 102, t + 65_000);
    var n: i64 = 0;
    while (u.moving() and n < 200) : (n += 1) _ = u.step(t + 65_000 + n * 14_000, 14_000);
}
test "a swipe turns the pages, and they go round both ways" {
    var u: Ui = .{ .live = pc };
    for ([_]Page{ .trackpad, .controls, .sources }) |p| {
        swipe(&u, 200, 60, 0);
        try std.testing.expectEqual(p, u.page());
        try std.testing.expectEqual(0, u.off);
    }
    swipe(&u, 60, 200, 0);
    try std.testing.expectEqual(.controls, u.page());
}
test "a short slow swipe goes back, and with no source there is one page" {
    var u: Ui = .{};
    _ = u.touch(true, 100, 100, 0);
    _ = u.touch(true, 80, 100, 500_000);
    _ = u.touch(true, 60, 100, 1_000_000);
    _ = u.touch(false, 60, 100, 2_000_000);
    try std.testing.expectEqual(.sources, u.page());
    u = .{ .live = null };
    swipe(&u, 200, 20, 0);
    try std.testing.expectEqual(.sources, u.page());
    try std.testing.expectEqual(0, u.off);
}
test "the ring starts at the top and goes round clockwise" {
    try std.testing.expectEqual(0, place(60, 0));
    try std.testing.expectEqual(120, place(119, 60));
    try std.testing.expectEqual(239, place(60, 119));
    try std.testing.expectEqual(359, place(0, 60));
    try std.testing.expectEqual(479, place(59, 0));
}
test "a tap switches the source, and a PC opens the trackpad" {
    var u: Ui = .{};
    _ = u.touch(true, 180, 280, 0); // row 3, right
    try std.testing.expectEqual(.tap, u.touch(false, 180, 280, 50_000));
    try std.testing.expectEqual(.warming, u.states[pc]);
    try std.testing.expectEqual(sky, u.live.?);
    try std.testing.expectEqual(.live, u.step(3_100_000, 14_000));
    try std.testing.expectEqual(.trackpad, u.page());
    try std.testing.expectEqual(.asleep, u.states[sky]);
    while (u.moving()) _ = u.step(4_000_000, 14_000);
    try std.testing.expect(u.forPad(100));
    try std.testing.expect(!u.forPad(300)); // a swipe along the bottom leaves the trackpad
}
test "All off needs a hold" {
    var u: Ui = .{};
    _ = u.touch(true, 180, 180, 0);
    try std.testing.expectEqual(.tap, u.touch(false, 180, 180, 100_000));
    try std.testing.expectEqual(sky, u.live.?);
    _ = u.touch(true, 180, 180, 200_000);
    try std.testing.expectEqual(.none, u.step(1_000_000, 14_000));
    try std.testing.expectEqual(.all_off, u.step(1_200_000, 14_000));
    try std.testing.expectEqual(null, u.live);
}
test "a slide up scrolls and does not turn the page" {
    var u: Ui = .{};
    _ = u.touch(true, 100, 250, 0);
    _ = u.touch(true, 105, 200, 20_000);
    _ = u.touch(true, 150, 100, 40_000);
    try std.testing.expectEqual(.none, u.touch(false, 150, 100, 60_000));
    try std.testing.expect(u.scroll().pos > 50);
    try std.testing.expectEqual(0, u.off);
}
test "the menus and the sound modes share the page of the Blu-ray player" {
    var u: Ui = .{};
    _ = u.touch(true, 60, 180, 0);
    _ = u.touch(false, 60, 180, 50_000);
    _ = u.step(3_100_000, 14_000);
    try std.testing.expectEqual(bluray, u.live.?);
    swipe(&u, 200, 60, 3_200_000);
    try std.testing.expectEqual(.controls, u.page());
    var buf: [8]u8 = undefined;
    try std.testing.expectEqual(7, u.cells(.controls, &buf).len);
    _ = u.touch(true, 60, 180, 5_000_000); // the third key: Movie is on, so take the fourth
    _ = u.touch(false, 60, 180, 5_050_000);
    try std.testing.expectEqual(0, u.sound);
    _ = u.touch(true, 180, 180, 5_100_000);
    _ = u.touch(false, 180, 180, 5_150_000);
    try std.testing.expectEqual(1, u.sound);
    _ = u.touch(true, 60, 60, 5_200_000); // Top menu
    _ = u.touch(false, 60, 60, 5_250_000);
    try std.testing.expectEqual(1, u.sound);
}
