//! Shows a book of tally: pages side by side that a finger swipes, and that go round at the ends, as the
//! controls dial of the deck does. A page that is too tall scrolls. It knows no source and no design: the book
//! says what is where, and what moves. No I/O, so the tests run on the PC.
const std = @import("std");
const wire = @import("wire.zig");
const store_ = @import("store.zig");
const Store = store_.Store;
const Faces = store_.Faces;
const Picture = store_.Picture;
const Scroll = @import("scroll.zig").Scroll;
const look = @import("look.zig");
const pixels = @import("pixels.zig");
const Id = wire.Id;
pub const W = wire.max_w;
pub const H = wire.max_h;
pub const Screen = *[W * H]u16;

/// A swipe that starts this low changes the page, also on a trackpad.
const edge = 44;
/// After this time without use, the remote starts again at the page Open.
const forget_us = 180 * 1_000_000;

/// Who gets the touches and the keys of the page that shows.
pub const Owner = enum { page, trackpad, gamepad };
pub const Edge = enum { none, right, bottom };
/// Where a finger was: the page as it was then, and the number of the item.
pub const Spot = struct { page: Id, touch: u8 };
/// The fingers that are down, in pixels. Each one keeps its place in the list until it lifts.
pub const Fingers = [2]?[2]i32;

const Pressed = struct { spot: Spot, name: u8, holdable: bool, x: i32, y: i32 };
/// One finger, from when it comes down until it lifts.
const Finger = struct {
    key: ?Pressed, // the item that it can still press
    from: [2]i32,
    at: i64,
    spent: bool = false, // it does nothing more
    rests: bool = false, // it is down for so long that it presses nothing, but it can still scroll

    fn holding(f: Finger) bool {
        return if (f.key) |k| k.holdable else false;
    }
};
/// A still finger after this time holds the remote, and presses no key.
const rest_us = 2_000_000;

pub const Player = struct {
    store: *const Store,
    faces: *Faces,
    book: Id = 0,
    at: usize = 0, // the page
    off: i32 = 0, // how far the page is from its place, in pixels
    scrolls: [256]Scroll = @splat(.{ .max = 0 }), // for each Name of a page
    beside_due: bool = false, // `showBeside` has work
    fingers: [2]?Finger = .{ null, null },
    lead: ?usize = null, // the finger that scrolls and swipes
    axis: enum { none, x, y } = .none,
    grab: i32 = 0, // `off` when the finger came down
    last_x: i32 = 0,
    last_t: i64 = 0,
    speed: i32 = 0, // of a swipe, pixels per second
    taps: [2]?Spot = .{ null, null }, // for `tapped`, in their order
    sticks: wire.Sticks = .{}, // of a gamepad
    live: bool = true, // tally answers: without it, nothing moves by itself
    laps: [256]?i64 = @splat(null), // the start of each Ring of this book
    blink_off: bool = false, // the phase that shows
    dirty: bool = true,
    ready: bool = false, // the faces of the pages near are drawn

    fn bookOf(p: *const Player) ?wire.Book {
        return wire.Book.parse(p.store.get(p.book) orelse return null);
    }
    pub fn count(p: *const Player) usize {
        return if (p.bookOf()) |b| b.pages.len() else 0;
    }
    /// The book keeps the display on.
    pub fn stays(p: *const Player) bool {
        return if (p.bookOf()) |b| b.flags.stay else false;
    }
    /// The book is an app, such as the trackpad.
    pub fn isApp(p: *const Player) bool {
        return if (p.bookOf()) |b| b.flags.app else false;
    }
    /// The page that shows, or 0.
    pub fn showing(p: *const Player) Id {
        return if (p.count() == 0) 0 else p.pageId(p.at);
    }
    fn pageId(p: *const Player, n: usize) Id {
        return p.bookOf().?.pages.at(n).id;
    }
    fn pageAt(p: *const Player, n: usize) ?wire.Page {
        const b = p.bookOf() orelse return null;
        return wire.Page.parse(p.store.get(b.pages.at(n).id) orelse return null);
    }
    /// The page `by` places to the right, and round at the ends.
    fn beside(p: *const Player, by: i32) usize {
        return @intCast(@mod(@as(i32, @intCast(p.at)) + by, @as(i32, @intCast(p.count()))));
    }
    fn scroll(p: *Player) *Scroll {
        return &p.scrolls[if (p.pageAt(p.at)) |g| g.name else 0];
    }
    /// Forgets the scroll of the person: the page goes where the book says.
    fn toTopOf(p: *Player, n: usize) void {
        const g = p.pageAt(n) orelse return;
        const s = &p.scrolls[g.name];
        s.held = false;
        s.pos = @min(g.top, s.max);
        p.inView(n);
    }
    /// Scrolls a page, if it must, so that its item with `in_view` shows in full. Not for a page that a person sees.
    fn inView(p: *Player, n: usize) void {
        const g = p.pageAt(n) orelse return;
        const s = &p.scrolls[g.name];
        for (0..g.items.len()) |k| {
            const i = g.items.at(k);
            if (!i.motion.in_view) continue;
            // The faces can come later than the page, so the next row gives the end of this one.
            var start: i32 = 0; // the first row has the space above it too
            var end: i32 = g.height;
            for (0..g.items.len()) |o| {
                const y: i32 = g.items.at(o).y;
                if (y > i.y) end = @min(end, y);
                if (y < i.y) start = i.y;
            }
            const pos = std.math.clamp(@max(s.pos, end - viewHeight(g)), 0, @min(start, s.max));
            if (pos == s.pos) return;
            s.pos = pos;
            s.held = true; // the next book keeps it
            p.ready = false;
            return;
        }
    }
    /// `inView` for the pages that are not on the screen now.
    fn showBeside(p: *Player) void {
        if (!p.beside_due or p.off != 0) return;
        p.beside_due = false;
        for (0..p.count()) |n| if (n != p.at) p.inView(n);
    }
    fn viewHeight(g: wire.Page) i32 {
        return H - @min(@as(i32, g.bar), H);
    }

    /// Shows a book that the store has.
    pub fn show(p: *Player, id: Id, t: i64) void {
        const old = p.bookOf();
        const page = p.pageAt(p.at);
        p.book = id;
        p.dirty = true;
        p.ready = false;
        const new = p.bookOf() orelse return;
        var same: ?usize = null;
        var laps: [256]?i64 = @splat(null);
        var there: [256]bool = @splat(false);
        for (0..new.pages.len()) |n| {
            const g = p.pageAt(n) orelse continue;
            there[g.name] = true;
            const s = &p.scrolls[g.name];
            s.max = @max(g.height - viewHeight(g), 0);
            s.pos = @min(if (s.held or s.down) s.pos else g.top, s.max);
            // Two pages can have one Name by mistake: the same place wins.
            if (page != null and g.name == page.?.name and (same == null or n == p.at)) same = n;
            for (0..g.items.len()) |i| {
                const item = g.items.at(i);
                if (item.motion.lap) laps[item.ring] = p.laps[item.ring] orelse t;
            }
        }
        // An app covers the pages only for a time: they keep their scroll.
        for (&p.scrolls, there) |*s, here| if (!here and !new.flags.app) {
            s.* = .{ .max = 0 };
        };
        p.laps = laps;
        const turned = old != null and old.?.turn != new.turn;
        if (turned or same == null) {
            const near = if (same) |s| @as(i32, new.open) - @as(i32, @intCast(s)) else 0;
            p.cancel();
            p.at = new.open;
            p.toTopOf(p.at);
            // The next page, or the one before, slides in.
            p.off = if (@abs(near) == 1) near * W else 0;
        } else {
            p.at = same.?;
            for (&p.fingers) |*finger| if (finger.*) |*f| if (f.key) |k| if (!p.stillThere(k)) {
                f.key = null;
            };
        }
        p.beside_due = true;
        p.showBeside();
    }
    /// The item under a finger is also in the new book.
    fn stillThere(p: *Player, k: Pressed) bool {
        const g = p.pageAt(p.at) orelse return false;
        if (g.name != k.name) return false;
        for (0..g.items.len()) |n| {
            const i = g.items.at(n);
            if (i.touch == k.spot.touch and i.x == k.x and i.y == k.y and i.motion.holdable == k.holdable) return true;
        }
        return false;
    }
    /// The display was off for this time.
    pub fn wake(p: *Player, off_us: i64) void {
        p.dirty = true;
        const b = p.bookOf() orelse return;
        if (off_us <= forget_us) {
            for (0..p.count()) |n| p.inView(n);
            return;
        }
        p.cancel();
        p.off = 0;
        p.at = b.open;
        p.ready = false;
        for (0..p.count()) |n| p.toTopOf(n);
    }

    fn faceSize(p: *const Player, id: Id) ?[2]i32 {
        const f = wire.Face.parse(p.store.get(id) orelse return null) orelse return null;
        return .{ f.w, f.h };
    }
    pub fn owner(p: *const Player) Owner {
        if (p.off != 0) return .page;
        if (p.pad() != null) return .trackpad;
        const g = p.pageAt(p.at) orelse return .page;
        for (0..g.items.len()) |n| if (g.items.at(n).motion.held) return .gamepad;
        return .page;
    }
    pub fn showSticks(p: *Player, s: wire.Sticks) void {
        if (std.meta.eql(p.sticks, s)) return;
        p.sticks = s;
        p.dirty = true;
    }
    fn pad(p: *const Player) ?wire.Item {
        const g = p.pageAt(p.at) orelse return null;
        for (0..g.items.len()) |n| if (g.items.at(n).motion.pad) return g.items.at(n);
        return null;
    }
    /// True for a touch that the trackpad takes.
    pub fn forPad(p: *Player, x: i32, y: i32) bool {
        if (p.fingers[0] != null or p.fingers[1] != null or p.off != 0) return false;
        const i = p.pad() orelse return false;
        const size = p.faceSize(i.face) orelse return false;
        const top = i.y - p.scroll().pos;
        const free: i32 = if (p.count() > 1) H - edge else H;
        return x >= i.x and x < i.x + size[0] and y >= top and y < @min(top + size[1], free);
    }
    /// The strip of the trackpad that a touch is on. Ask only for a touch that the trackpad takes.
    pub fn padEdge(p: *Player, x: i32, y: i32) Edge {
        const i = p.pad() orelse return .none;
        const size = p.faceSize(i.face) orelse return .none;
        if (x >= i.x + size[0] - i.ring) return .right;
        return if (y >= i.y - p.scroll().pos + size[1] - i.ring) .bottom else .none;
    }
    fn hit(p: *Player, x: i32, y: i32) ?Pressed {
        const g = p.pageAt(p.at) orelse return null;
        if (y >= viewHeight(g) or p.off != 0) return null;
        const py = y + p.scroll().pos;
        var n = g.items.len();
        while (n > 0) { // the last one is in front
            n -= 1;
            const i = g.items.at(n);
            if (i.touch == 0 or i.motion.pad) continue;
            const size = p.faceSize(i.face) orelse continue;
            if (x < i.x or x >= i.x + size[0] or py < i.y or py >= i.y + size[1]) continue;
            return .{ .spot = .{ .page = p.pageId(p.at), .touch = i.touch }, .name = g.name, .holdable = i.motion.holdable, .x = i.x, .y = i.y };
        }
        return null;
    }
    /// Where the fingers are now. Then take what they did from `tapped`.
    pub fn touch(p: *Player, now: Fingers, t: i64) void {
        if (p.count() == 0) return;
        for (now, 0..) |place_now, n| if (place_now) |at| {
            if (p.fingers[n] == null) p.land(n, at, t) else p.move(n, at, t);
        } else if (p.fingers[n] != null) p.lift(n, t);
    }
    /// The next item that a finger pressed.
    pub fn tapped(p: *Player) ?Spot {
        const s = p.taps[0];
        p.taps = .{ p.taps[1], null };
        return s;
    }
    fn land(p: *Player, n: usize, at: [2]i32, t: i64) void {
        // While one finger scrolls, another one does nothing.
        p.fingers[n] = .{ .key = if (p.axis == .none) p.hit(at[0], at[1]) else null, .from = at, .at = t, .spent = p.axis != .none };
        p.dirty = true;
        if (p.lead == null) p.follow(n, at, t);
    }
    /// The page can go with this finger.
    fn follow(p: *Player, n: usize, at: [2]i32, t: i64) void {
        p.lead = n;
        p.grab = p.off;
        p.last_x = at[0];
        p.last_t = t;
        p.speed = 0;
        p.scroll().press(at[1], t);
    }
    fn move(p: *Player, n: usize, at: [2]i32, t: i64) void {
        const f = &p.fingers[n].?;
        if (f.spent) return;
        p.dirty = true;
        const dx = at[0] - f.from[0];
        const dy = at[1] - f.from[1];
        if (p.axis == .none and @max(@abs(dx), @abs(dy)) >= Scroll.slop) {
            if (p.lead != n) p.follow(n, f.from, t);
            p.axis = if (@abs(dx) > @abs(dy)) .x else .y;
            // No finger presses an item any more, and only this one goes on.
            for (&p.fingers, 0..) |*finger, k| if (finger.*) |*o| {
                o.key = null;
                o.rests = false;
                o.spent = k != n;
            };
            if (p.axis == .x) {
                f.from[0] = at[0];
                p.grab = p.off;
                p.scroll().down = false;
                p.scroll().speed = 0;
            }
        }
        if (p.lead != n) return;
        if (p.axis != .x) return p.scroll().move(at[1], t);
        p.off = std.math.clamp(p.grab + at[0] - f.from[0], -W + 1, W - 1);
        if (p.count() == 1) p.off = @divTrunc(p.off, 4); // no other page: it only gives a little
        const dt = t - p.last_t;
        if (dt >= 8_000) {
            const v: i32 = @intCast(std.math.clamp(@divTrunc(@as(i64, at[0] - p.last_x) * 1_000_000, dt), -3000, 3000));
            p.speed = @divTrunc(p.speed + v * 2, 3);
            p.last_x = at[0];
            p.last_t = t;
        }
    }
    fn lift(p: *Player, n: usize, t: i64) void {
        const f = p.fingers[n].?;
        const other = p.fingers[1 - n];
        p.fingers[n] = null;
        p.dirty = true;
        if (f.key) |k| {
            // Two thumbs that type overlap: the item that was pressed first goes first. An item with a hold waits
            // for its own lift.
            if (other) |o| if (o.key) |first| if (!first.holdable and (o.at < f.at or (o.at == f.at and n == 1))) {
                p.fingers[1 - n].?.key = null;
                p.tap(first.spot);
            };
            p.tap(k.spot);
        }
        if (p.lead != n) return;
        p.lead = null;
        if (p.axis == .x) {
            if (t - p.last_t > 80_000) p.speed = 0;
            if (p.count() > 1 and (@abs(p.off) > 70 or (@abs(p.speed) > 250 and (p.speed < 0) == (p.off < 0))))
                p.turn(if (p.off < 0) 1 else -1);
        } else _ = p.scroll().release(t);
        p.axis = .none;
        // The finger that is left can scroll now.
        if (other) |o| if (!o.spent) p.follow(1 - n, o.from, t);
    }
    fn tap(p: *Player, spot: Spot) void {
        p.taps[if (p.taps[0] == null) 0 else 1] = spot;
    }
    /// The next page, or the one before. It slides in from where the last page is now.
    fn turn(p: *Player, by: i32) void {
        p.at = p.beside(by);
        p.off += by * W;
        p.ready = false;
        p.beside_due = true;
    }
    /// The fingers that are down do nothing more.
    pub fn cancel(p: *Player) void {
        for (&p.fingers) |*finger| if (finger.*) |*f| {
            f.key = null;
            f.spent = true;
        };
        p.lead = null;
        p.axis = .none;
        p.dirty = true;
        for (&p.scrolls) |*s| {
            s.down = false;
            s.speed = 0;
        }
    }
    /// The same, and `touch` never tells them again.
    pub fn forget(p: *Player) void {
        p.cancel();
        p.fingers = .{ null, null };
    }
    fn holdUs(p: *const Player) i64 {
        const g = p.pageAt(p.at) orelse return 1;
        return @as(i64, @max(g.hold, 1)) * 20_000;
    }
    /// How much of the ring of the hold shows, in parts of 65536. Null before its start.
    fn holdPart(p: *const Player, f: Finger, t: i64) ?i64 {
        const g = p.pageAt(p.at) orelse return null;
        const from = @as(i64, g.hold_from) * 20_000;
        const held = t - f.at - from;
        return if (!f.holding() or held < 0) null else @divTrunc(held << 16, @max(p.holdUs() - from, 1));
    }
    /// A finger is down on an item that needs a hold.
    fn holding(p: *const Player) bool {
        for (p.fingers) |finger| if (finger) |f| if (f.holding()) return true;
        return false;
    }
    /// A finger is down that does something, or can.
    pub fn touched(p: *const Player) bool {
        for (p.fingers) |finger| if (finger) |f| if (!f.spent and !f.rests) return true;
        return false;
    }
    /// The item that a finger held for its time.
    pub fn step(p: *Player, t: i64, dt: i64) ?Spot {
        if (p.count() == 0) return null;
        if (p.axis != .x and p.off != 0) {
            const d: i32 = @intCast(@divTrunc(@as(i64, p.off) * @min(dt, 50_000), 60_000));
            p.off -= if (d == 0) std.math.sign(p.off) else d;
            p.dirty = true;
        }
        p.showBeside();
        p.scroll().step(dt);
        const off = p.blinkOff(t);
        if (off != p.blink_off) p.dirty = true;
        p.blink_off = off;
        if (p.moving()) p.dirty = true;
        for (&p.fingers, 0..) |*finger, n| if (finger.*) |*f| {
            if (f.holding()) {
                if (t - f.at < p.holdUs()) continue;
                const spot = f.key.?.spot;
                f.key = null;
                p.dirty = true;
                return spot;
            }
            if (f.rests or f.spent or t - f.at < rest_us or (p.axis != .none and p.lead == n)) continue;
            f.rests = true;
            f.key = null;
            p.dirty = true;
        };
        return null;
    }
    fn blinkOff(p: *const Player, t: i64) bool {
        const g = p.pageAt(p.at) orelse return false;
        const on = @as(i64, g.blink_on) * 20_000;
        const all = on + @as(i64, g.blink_off) * 20_000;
        return p.live and all > 0 and @mod(t, all) >= on;
    }
    /// The picture changes all the time.
    pub fn moving(p: *Player) bool {
        return p.sliding() or p.holding() or (p.live and p.hasLap());
    }
    fn sliding(p: *Player) bool {
        return (p.axis != .x and p.off != 0) or p.scroll().moving();
    }
    fn hasLap(p: *const Player) bool {
        const g = p.pageAt(p.at) orelse return false;
        for (0..g.items.len()) |n| if (g.items.at(n).motion.lap) return true;
        return p.off != 0;
    }
    /// The picture changes from time to time.
    pub fn blinks(p: *const Player) bool {
        const g = p.pageAt(p.at) orelse return false;
        return p.live and g.blink_on > 0 and g.blink_off > 0;
    }
    /// A person uses it. A blink or a lap is no use.
    pub fn busy(p: *Player) bool {
        return p.touched() or p.sliding();
    }

    /// Draws one face that a swipe or a scroll can need soon. True if there can be more.
    pub fn prepare(p: *Player) bool {
        if (p.ready or p.busy() or p.count() == 0) return false;
        p.faces.next();
        // First keep the ones that are here, so that they do not make space for each other.
        for ([_]bool{ false, true }) |draw_one| {
            for ([_]i32{ 0, 1, -1 }) |by| {
                const g = p.pageAt(p.beside(by)) orelse continue;
                for (0..g.items.len() + 1) |n| {
                    const ids: [3]Id = if (n == 0) .{ g.title, 0, 0 } else .{ g.items.at(n - 1).face, g.items.at(n - 1).alt, g.items.at(n - 1).track };
                    for (ids) |id| {
                        if (id == 0 or p.faces.find(id) != null or !draw_one) continue;
                        if (p.faces.get(p.store, id) != null) return true;
                        p.ready = true; // no space for more
                        return false;
                    }
                }
            }
        }
        p.ready = true;
        return false;
    }

    pub fn draw(p: *Player, out: Screen, t: i64) void {
        p.dirty = false;
        pixels.fill(out, 0);
        const n = p.count();
        if (n == 0) return;
        p.faces.next();
        p.drawPage(out, p.at, p.off, t);
        const side: i32 = if (p.off < 0) 1 else -1;
        if (p.off != 0 and n > 1) p.drawPage(out, p.beside(side), p.off + side * W, t);
        // The title and the dots change when the other page has more than half of the screen.
        const shown = if (n > 1 and @abs(p.off) > W / 2) p.beside(side) else p.at;
        const g = p.pageAt(shown) orelse return;
        const top = viewHeight(g);
        pixels.fill(out[@intCast(top * W)..], 0);
        if (p.faces.get(p.store, g.title)) |title| blit(out, title, 0, top, H);
        if (n > 1 and g.bar >= 7) for (0..n) |i|
            look.draw(out, .page_dot, W - 10 - @as(i32, @intCast(n - i)) * 14, top + @divTrunc(@as(i32, g.bar) - 6, 2), if (i == shown) look.white else look.off_dot);
    }
    fn fingerOn(p: *const Player, i: wire.Item) ?Finger {
        for (p.fingers) |finger| if (finger) |f| if (f.key) |k| if (i.touch == k.spot.touch and i.x == k.x and i.y == k.y) return f;
        return null;
    }
    fn drawPage(p: *Player, out: Screen, number: usize, x: i32, t: i64) void {
        const g = p.pageAt(number) orelse return;
        const view = viewHeight(g);
        const pos = p.scrolls[g.name].pos;
        for (0..g.items.len()) |n| {
            const i = g.items.at(n);
            const size = p.faceSize(i.face) orelse continue;
            const cx = x + i.x;
            const cy = @as(i32, i.y) - pos;
            if (i.motion.level_x or i.motion.level_y or i.motion.thumb) {
                const s: [2]i32 = if (i.motion.thumb) .{ p.sticks.thumb_x, p.sticks.thumb_y } else if (i.motion.level_x) .{ p.sticks.x, 0 } else .{ 0, p.sticks.y };
                const knob = p.faces.get(p.store, i.face) orelse continue;
                blitOver(out, knob, cx + @divTrunc(s[0] * i.ring, 127), cy + @divTrunc(s[1] * i.ring, 127), view);
                continue;
            }
            if (cx >= W or cx + size[0] <= 0 or cy >= view or cy + size[1] <= 0) continue;
            const mine = if (number == p.at) p.fingerOn(i) else null;
            const blink = i.alt != 0 and if (i.motion.held) i.touch == p.sticks.lit else p.live and i.motion.blink and p.blink_off;
            // The ring of a hold comes before the one that goes round.
            const hold = if (mine) |f| p.holdPart(f, t) else null;
            const lap_us = @as(i64, @max(g.lap, 1)) * 20_000;
            const part = hold orelse if (p.live and i.motion.lap) @divTrunc(@mod(t - (p.laps[i.ring] orelse t), lap_us) << 16, lap_us) else null;
            const picture = p.faces.get(p.store, if (blink) i.alt else if (part != null and i.track != 0) i.track else i.face) orelse continue;
            blit(out, picture, cx, cy, view);
            if (part) |to| if (p.faces.get(p.store, i.alt)) |alt| reveal(out, alt, cx, cy, view, to);
            if (mine != null and hold == null) ring(out, cx, cy, picture.w, picture.h, view);
        }
    }
};

/// Copies a picture, cut to the part of the screen above `bottom`.
fn blit(out: Screen, img: Picture, x: i32, y: i32, bottom: i32) void {
    const x0 = @max(x, 0);
    const x1 = @min(x + img.w, W);
    if (x0 >= x1) return;
    var row = @max(y, 0);
    const n: usize = @intCast(x1 - x0);
    while (row < @min(y + img.h, bottom)) : (row += 1) {
        const from: usize = @intCast((row - y) * img.w + x0 - x);
        pixels.copy(out[@intCast(row * W + x0)..][0..n], img.px[from..][0..n]);
    }
}
/// Draws a picture over another one. Black is not drawn.
fn blitOver(out: Screen, img: Picture, x: i32, y: i32, bottom: i32) void {
    var row = @max(y, 0);
    while (row < @min(y + img.h, bottom)) : (row += 1) {
        var col = @max(x, 0);
        while (col < @min(x + img.w, W)) : (col += 1) {
            const color = img.px[@intCast((row - y) * img.w + col - x)];
            if (color != 0) out[@intCast(row * W + col)] = color;
        }
    }
}
/// The ring of an item: it grows from the top centre, clockwise. `full` has the whole ring, and this copies
/// the part of its edge that the ring reached.
const band = 14; // the ring, with its round corners
fn reveal(out: Screen, full: Picture, x: i32, y: i32, bottom: i32, part: i64) void {
    const w = full.w;
    const h = full.h;
    const to: i32 = @intCast((@min(part, 1 << 16) * 2 * (w + h)) >> 16);
    var row: i32 = @max(-y, 0);
    while (row < @min(h, bottom - y)) : (row += 1) {
        if (row >= band and row < h - band and w > 2 * band) { // only the two sides, and each one whole
            for ([_]i32{ 0, w - band }) |col| if (place(if (col == 0) 0 else w - 1, row, w, h) < to) {
                const from = std.math.clamp(x + col, 0, W);
                const n: usize = @intCast(std.math.clamp(x + col + band, 0, W) - from);
                if (n > 0) pixels.copy(out[@intCast((y + row) * W + from)..][0..n], full.px[@intCast(row * w + from - x)..][0..n]);
            };
            continue;
        }
        var col: i32 = 0;
        while (col < w) : (col += 1) {
            if (x + col < 0 or x + col >= W or place(col, row, w, h) >= to) continue;
            out[@intCast((y + row) * W + x + col)] = full.px[@intCast(row * w + col)];
        }
    }
}
/// How far a point is round an item, from the top centre and clockwise: 0 to 2 * (w + h).
fn place(col: i32, row: i32, w: i32, h: i32) i32 {
    const l = col;
    const r = w - 1 - col;
    const up = row;
    const dn = h - 1 - row;
    const least = @min(@min(l, r), @min(up, dn));
    const half = @divTrunc(w, 2);
    if (least == up) return if (col >= half) col - half else col - half + 2 * (w + h);
    if (least == r) return half + row;
    if (least == dn) return half + h + r;
    return half + h + w + dn;
}

const ring_color = 0xad55; // a light grey
/// The line round an item under the finger, with cut corners.
fn ring(out: Screen, x: i32, y: i32, w: i32, h: i32, bottom: i32) void {
    var row: i32 = @max(-y, 0);
    while (row < @min(h, bottom - y)) : (row += 1) {
        const end = @min(row, h - 1 - row);
        const cut: i32 = @max(10 - end, 0);
        var col: i32 = cut;
        while (col < w - cut) : (col += 1) {
            if (end >= 3 and col - cut >= 3 and w - 1 - cut - col >= 3 and end + @min(col, w - 1 - col) >= 13) {
                col = w - cut - 4; // to the right side
                if (end + @min(col, w - 1 - col) >= 13) continue;
            }
            if (x + col >= 0 and x + col < W) out[@intCast((y + row) * W + x + col)] = ring_color;
        }
    }
}

const testing = std.testing;
const square = [_]u8{ 0x20, 0, 0, 0, 0, 0x62, 0, 4, 0, 0, 0, 0, 0, 4, 0, 0xfc, 0, 0 }; // 128 pixels

/// A player with a store, and what makes books for it.
const Rig = struct {
    store: *Store,
    faces: *Faces,
    p: *Player,

    fn init() !Rig {
        const a = testing.allocator;
        const r: Rig = .{ .store = try a.create(Store), .faces = try a.create(Faces), .p = try a.create(Player) };
        r.store.* = .{};
        r.faces.* = .{};
        r.p.* = .{ .store = r.store, .faces = r.faces };
        return r;
    }
    fn deinit(r: Rig) void {
        testing.allocator.destroy(r.store);
        testing.allocator.destroy(r.faces);
        testing.allocator.destroy(r.p);
    }
    fn put(r: Rig, block: []const u8) Id {
        std.debug.assert(r.store.put(wire.idOf(block), block));
        return wire.idOf(block);
    }
    fn face(r: Rig, w: u16, h: u16, color: u16) Id {
        var b: [64]u8 = undefined;
        return r.put(wire.make.face(&b, w, h, &.{.{ .shape = r.put(&square), .x = 0, .y = 0, .color = color, .alpha = 255 }}));
    }
    /// A page with `rows` rows of two keys. Their touches are 1, 2 and so on.
    fn page(r: Rig, name: u8, rows: u16, motion: wire.Motion) Id {
        var b: [1000]u8 = undefined;
        var items: [20]wire.Item = undefined;
        for (items[0 .. rows * 2], 0..) |*i, n| i.* = .{ .face = r.face(116, 116, 0x1111 * @as(u16, name)), .alt = r.face(116, 116, 0xffff), .x = @intCast(n % 2 * 120 + 2), .y = @intCast(n / 2 * 120 + 2), .touch = @intCast(n + 1), .motion = motion };
        return r.put(wire.make.page(&b, .{ .name = name, .height = rows * 120, .blink_on = 30, .blink_off = 20 }, items[0 .. rows * 2]));
    }
    fn show(r: Rig, turn: u8, open: u8, pages: []const Id) void {
        var b: [100]u8 = undefined;
        r.p.show(r.put(wire.make.book(&b, turn, open, 0, .{}, pages)), 0);
    }
    fn swipe(r: Rig, from: i32, to: i32, t: i64) void {
        r.p.touch(.{ .{ from, 100 }, null }, t);
        var i: i32 = 1;
        while (i <= 5) : (i += 1) r.p.touch(.{ .{ from + @divTrunc((to - from) * i, 5), 102 }, null }, t + i * 12_000);
        _ = r.up(t + 65_000);
        r.settle(t + 65_000);
    }
    fn settle(r: Rig, t: i64) void {
        for (0..200) |n| _ = r.p.step(t + @as(i64, @intCast(n)) * 14_000, 14_000);
    }
    /// The fingers lift. Gives the item of a tap.
    fn up(r: Rig, t: i64) ?Spot {
        r.p.touch(.{ null, null }, t);
        return r.p.tapped();
    }
    fn tap(r: Rig, x: i32, y: i32) !u8 {
        r.p.touch(.{ .{ x, y }, null }, 0);
        return if (r.up(50_000)) |s| s.touch else 0;
    }
};
var screen: [W * H]u16 = undefined;

test "a swipe turns the pages, and they go round both ways" {
    const r = try Rig.init();
    defer r.deinit();
    r.show(0, 0, &.{ r.page(1, 3, .{}), r.page(2, 2, .{}), r.page(3, 1, .{}) });
    for ([_]usize{ 1, 2, 0 }) |n| {
        r.swipe(200, 60, 0);
        try testing.expectEqual(n, r.p.at);
        try testing.expectEqual(0, r.p.off);
    }
    r.swipe(60, 200, 0);
    try testing.expectEqual(2, r.p.at);
}
test "a short slow swipe goes back, and one page stays" {
    const r = try Rig.init();
    defer r.deinit();
    r.show(0, 0, &.{ r.page(1, 3, .{}), r.page(2, 2, .{}) });
    r.p.touch(.{ .{ 100, 100 }, null }, 0);
    r.p.touch(.{ .{ 80, 100 }, null }, 500_000);
    r.p.touch(.{ .{ 60, 100 }, null }, 1_000_000);
    _ = r.up(2_000_000);
    try testing.expectEqual(0, r.p.at);
    r.show(1, 0, &.{r.page(1, 3, .{})});
    r.swipe(200, 20, 0);
    try testing.expectEqual(0, r.p.at);
    try testing.expectEqual(0, r.p.off);
}
test "the ring starts at the top and goes round clockwise" {
    try testing.expectEqual(0, place(60, 0, 120, 120));
    try testing.expectEqual(120, place(119, 60, 120, 120));
    try testing.expectEqual(239, place(60, 119, 120, 120));
    try testing.expectEqual(359, place(0, 60, 120, 120));
    try testing.expectEqual(479, place(59, 0, 120, 120));
    try testing.expectEqual(70, place(79, 30, 80, 60)); // 40 across, then 30 down
}
test "a tap gives the item under the finger, also after a scroll" {
    const r = try Rig.init();
    defer r.deinit();
    const page = r.page(1, 4, .{});
    r.show(0, 0, &.{page});
    try testing.expectEqual(6, try r.tap(180, 280));
    try testing.expectEqual(0, try r.tap(120, 60)); // the gap between two items
    try testing.expectEqual(0, try r.tap(100, 300)); // the title
    r.p.touch(.{ .{ 100, 250 }, null }, 0);
    r.p.touch(.{ .{ 105, 200 }, null }, 20_000);
    r.p.touch(.{ .{ 150, 100 }, null }, 40_000);
    try testing.expectEqual(null, r.up(200_000));
    try testing.expectEqual(100, r.p.scroll().pos);
    try testing.expectEqual(0, r.p.off);
    try testing.expectEqual(7, try r.tap(60, 280));
}
test "a hold comes after its time, and a shorter touch is a tap" {
    const r = try Rig.init();
    defer r.deinit();
    const page = r.page(1, 2, .{ .holdable = true, .lap = true });
    r.show(0, 0, &.{page});
    try testing.expectEqual(2, try r.tap(180, 60));
    r.p.touch(.{ .{ 180, 60 }, null }, 0);
    try testing.expectEqual(null, r.p.step(990_000, 14_000));
    r.p.draw(&screen, 190_000);
    try testing.expectEqual(null, r.p.holdPart(r.p.fingers[0].?, 190_000)); // a tap shows no ring
    r.p.draw(&screen, 600_000); // the ring starts at 0.2 s
    try testing.expectEqual(0xffff, screen[40 * W + 236]); // the ring of the hold is at its half
    try testing.expectEqual(0x1111, screen[60 * W + 123]);
    try testing.expectEqual(Spot{ .page = page, .touch = 2 }, r.p.step(1_000_000, 14_000));
    try testing.expectEqual(null, r.up(1_200_000));
}
test "a page scrolls to its top by itself, until the person scrolls it" {
    const r = try Rig.init();
    defer r.deinit();
    const show = struct {
        fn f(rig: anytype, turn: u8, top: u16) void {
            var b: [200]u8 = undefined;
            const page = rig.put(wire.make.page(&b, .{ .name = 1, .height = 600, .top = top }, &.{.{ .face = 0, .x = 0, .y = 0 }}));
            rig.p.show(rig.put(wire.make.book(&b, turn, 0, 0, .{}, &.{page})), 0);
        }
    }.f;
    show(r, 0, 73);
    try testing.expectEqual(73, r.p.scroll().pos);
    show(r, 0, 146);
    try testing.expectEqual(146, r.p.scroll().pos);
    show(r, 0, 0);
    try testing.expectEqual(0, r.p.scroll().pos);
    show(r, 0, 900);
    try testing.expectEqual(600 - (H - 26), r.p.scroll().pos); // not past the end
    r.p.touch(.{ .{ 100, 100 }, null }, 0);
    r.p.touch(.{ .{ 100, 150 }, null }, 20_000);
    _ = r.up(200_000);
    const at = r.p.scroll().pos;
    show(r, 0, 73);
    try testing.expectEqual(at, r.p.scroll().pos);
    show(r, 1, 73); // a new turn opens the page again
    try testing.expectEqual(73, r.p.scroll().pos);
}
test "each ring starts at the top, and goes on in the next book" {
    const r = try Rig.init();
    defer r.deinit();
    const Case = struct { rings: []const u8, t: i64 };
    for ([_]Case{ .{ .rings = &.{7}, .t = 100_000 }, .{ .rings = &.{ 3, 7 }, .t = 600_000 }, .{ .rings = &.{3}, .t = 700_000 }, .{ .rings = &.{ 3, 7 }, .t = 900_000 } }) |c| {
        var b: [200]u8 = undefined;
        var items: [2]wire.Item = undefined;
        for (c.rings, 0..) |n, i| items[i] = .{ .face = r.face(116, 116, 1), .alt = r.face(116, 116, 2), .track = r.face(116, 116, 3), .x = 2, .y = @intCast(i * 120), .motion = .{ .lap = true }, .ring = n };
        const page = r.put(wire.make.page(&b, .{ .name = 1 }, items[0..c.rings.len]));
        r.p.show(r.put(wire.make.book(&b, 0, 0, 0, .{}, &.{page})), c.t);
    }
    try testing.expectEqual(600_000, r.p.laps[3].?);
    try testing.expectEqual(900_000, r.p.laps[7].?); // it was away
    r.p.draw(&screen, 900_000);
    try testing.expectEqual(3, screen[60 * W + 60]); // the faint ring is in the picture under the ring
    r.p.live = false;
    r.p.draw(&screen, 900_000);
    try testing.expectEqual(1, screen[60 * W + 60]);
}
test "a new book keeps the page and its scroll, and a new Turn opens a page" {
    const r = try Rig.init();
    defer r.deinit();
    const a = r.page(1, 4, .{});
    const b = r.page(2, 4, .{});
    r.show(1, 1, &.{ a, b });
    try testing.expectEqual(1, r.p.at);
    r.p.scroll().* = .{ .max = r.p.scroll().max, .pos = 70, .held = true };
    r.show(1, 0, &.{ r.page(3, 1, .{}), a, b }); // the same page is now the third
    try testing.expectEqual(2, r.p.at);
    try testing.expectEqual(70, r.p.scroll().pos);
    r.show(2, 1, &.{ r.page(3, 1, .{}), a, b });
    try testing.expectEqual(1, r.p.at);
    try testing.expectEqual(-W, r.p.off);
    r.settle(0);
    r.show(2, 1, &.{ r.page(5, 1, .{}), r.page(6, 1, .{}) }); // the page is gone
    try testing.expectEqual(1, r.p.at);
    try testing.expectEqual(0, r.p.off);
    r.show(2, 0, &.{ b, a });
    try testing.expectEqual(0, r.p.at);
    try testing.expectEqual(0, r.p.scroll().pos); // it was away, so its scroll is not kept
}
test "the live item shows when its page comes, and the page does not move while a person looks at it" {
    const r = try Rig.init();
    defer r.deinit();
    const sources = struct { // 4 rows, and the live item is in the given row
        fn f(rig: Rig, row: u16) Id {
            var b: [1000]u8 = undefined;
            var items: [4]wire.Item = undefined;
            for (&items, 0..) |*i, n| i.* = .{ .face = 0x777, .x = 0, .y = @intCast(n * 120), .touch = @intCast(n + 1), .motion = .{ .in_view = n == row } };
            return rig.put(wire.make.page(&b, .{ .name = 1, .height = 480 }, &items));
        }
    }.f;
    const other = r.page(2, 1, .{});
    const s = &r.p.scrolls[1]; // the faces of the page are not there yet
    r.show(0, 1, &.{ sources(r, 2), other });
    try testing.expectEqual(360 - (H - 26), s.pos); // it scrolls no more than it must
    r.show(0, 1, &.{ sources(r, 2), other });
    try testing.expectEqual(360 - (H - 26), s.pos);
    r.swipe(60, 200, 0);
    try testing.expectEqual(0, r.p.at);
    r.show(0, 1, &.{ sources(r, 0), other }); // another source is live, and the person sees the page
    try testing.expectEqual(360 - (H - 26), s.pos);
    r.swipe(200, 60, 5_000_000);
    try testing.expectEqual(0, s.pos); // it moves when it is away
    s.* = .{ .max = s.max, .pos = 20, .held = true };
    r.show(0, 1, &.{ sources(r, 1), other }); // this one shows: the scroll of the person stays
    try testing.expectEqual(20, s.pos);
    s.pos = 100;
    var b: [100]u8 = undefined;
    r.p.show(r.put(wire.make.book(&b, 1, 0, 0, .{ .app = true }, &.{r.page(9, 1, .{ .pad = true })})), 0);
    r.show(2, 1, &.{ sources(r, 1), other }); // after an app
    try testing.expectEqual(1, r.p.at);
    try testing.expectEqual(100, s.pos);
    r.p.at = 0;
    s.pos = 0;
    r.show(2, 0, &.{ sources(r, 3), other });
    try testing.expectEqual(0, s.pos);
    r.p.wake(1_000_000); // the display was off
    try testing.expectEqual(480 - (H - 26), s.pos);
}
test "a finger that is down keeps its item when the book changes" {
    const r = try Rig.init();
    defer r.deinit();
    const first = r.page(1, 2, .{});
    r.show(0, 0, &.{first});
    r.p.touch(.{ .{ 60, 60 }, null }, 0);
    r.show(0, 0, &.{r.page(1, 2, .{ .lap = true })});
    try testing.expectEqual(Spot{ .page = first, .touch = 1 }, r.up(60_000));
    r.p.touch(.{ .{ 60, 180 }, null }, 100_000);
    r.show(0, 0, &.{r.page(1, 1, .{})}); // the item is gone
    try testing.expectEqual(null, r.up(160_000));
}
test "a finger that is down when another page opens does nothing on it" {
    const r = try Rig.init();
    defer r.deinit();
    r.show(0, 0, &.{r.page(1, 2, .{})});
    r.p.touch(.{ .{ 60, 60 }, null }, 0);
    r.show(1, 0, &.{r.page(2, 2, .{})});
    r.p.touch(.{ .{ 61, 60 }, null }, 20_000);
    try testing.expectEqual(null, r.up(40_000));
    try testing.expectEqual(1, try r.tap(60, 60));
}
test "two thumbs that overlap press both keys, in the order in which they came down" {
    const r = try Rig.init();
    defer r.deinit();
    r.show(0, 0, &.{r.page(1, 2, .{})});
    const one: [2]i32 = .{ 60, 60 };
    const two: [2]i32 = .{ 180, 180 };
    for ([_]Fingers{ .{ null, two }, .{ one, null }, .{ null, null } }) |next| { // who lifts first, or both at once
        r.p.touch(.{ one, null }, 0);
        r.p.touch(.{ one, two }, 50_000);
        try testing.expectEqual(null, r.p.tapped());
        r.p.touch(next, 90_000);
        r.p.touch(.{ null, null }, 120_000);
        try testing.expectEqual(1, r.p.tapped().?.touch);
        try testing.expectEqual(4, r.p.tapped().?.touch);
        try testing.expectEqual(null, r.p.tapped());
    }
    r.p.touch(.{ one, two }, 200_000); // each finger has its line
    r.p.draw(&screen, 200_000);
    try testing.expectEqual(ring_color, screen[3 * W + 60]);
    try testing.expectEqual(ring_color, screen[123 * W + 180]);
}
test "a second finger during a scroll or a swipe does nothing, and two fingers that scroll press nothing" {
    const r = try Rig.init();
    defer r.deinit();
    r.show(0, 0, &.{ r.page(1, 5, .{}), r.page(2, 1, .{}) });
    r.p.touch(.{ .{ 60, 280 }, null }, 0);
    r.p.touch(.{ .{ 60, 260 }, null }, 20_000);
    r.p.touch(.{ .{ 60, 220 }, .{ 180, 60 } }, 40_000);
    r.p.touch(.{ .{ 60, 200 }, null }, 60_000);
    try testing.expectEqual(null, r.p.tapped());
    try testing.expectEqual(60, r.p.scroll().pos);
    try testing.expectEqual(null, r.up(300_000));
    r.p.touch(.{ .{ 60, 200 }, null }, 1_000_000);
    r.p.touch(.{ .{ 60, 200 }, .{ 180, 210 } }, 1_010_000);
    r.p.touch(.{ .{ 60, 185 }, .{ 180, 196 } }, 1_030_000);
    r.p.touch(.{ .{ 60, 165 }, .{ 180, 176 } }, 1_050_000);
    try testing.expectEqual(80, r.p.scroll().pos);
    try testing.expectEqual(null, r.up(1_300_000));
    r.p.touch(.{ .{ 200, 100 }, null }, 2_000_000);
    r.p.touch(.{ .{ 150, 100 }, .{ 60, 60 } }, 2_020_000);
    r.p.touch(.{ .{ 60, 100 }, .{ 60, 60 } }, 2_040_000);
    r.p.touch(.{ null, .{ 60, 60 } }, 2_060_000);
    r.settle(2_060_000);
    try testing.expectEqual(1, r.p.at);
    try testing.expectEqual(null, r.up(3_000_000));
}
test "a thumb that rests does not block the other finger, and presses nothing" {
    const r = try Rig.init();
    defer r.deinit();
    r.show(0, 0, &.{r.page(1, 4, .{})});
    for ([_][2]i32{ .{ 120, 60 }, .{ 60, 60 } }) |thumb| { // between two keys, and on one
        r.p.touch(.{ thumb, null }, 0);
        _ = r.p.step(rest_us, 14_000);
        try testing.expect(!r.p.busy());
        r.p.touch(.{ thumb, .{ 180, 180 } }, 2_100_000);
        r.p.touch(.{ thumb, null }, 2_150_000);
        try testing.expectEqual(4, r.p.tapped().?.touch);
        r.p.scroll().pos = 0;
        r.p.touch(.{ thumb, .{ 180, 280 } }, 2_200_000);
        r.p.touch(.{ thumb, .{ 180, 250 } }, 2_220_000);
        r.p.touch(.{ thumb, .{ 180, 200 } }, 2_240_000);
        try testing.expectEqual(50, r.p.scroll().pos);
        r.p.touch(.{ thumb, null }, 2_500_000);
        r.p.touch(.{ thumb, .{ 60, 200 } }, 2_600_000); // and again after the scroll
        r.p.touch(.{ thumb, null }, 2_650_000);
        try testing.expectEqual(5, r.p.tapped().?.touch);
        try testing.expectEqual(null, r.up(2_700_000));
        r.p.scroll().pos = 0;
    }
}
test "a hold goes on while another finger presses a key" {
    const r = try Rig.init();
    defer r.deinit();
    const page = r.page(1, 2, .{ .holdable = true });
    r.show(0, 0, &.{page});
    r.p.touch(.{ .{ 60, 60 }, null }, 0);
    r.p.touch(.{ .{ 60, 60 }, .{ 180, 60 } }, 500_000);
    r.p.touch(.{ .{ 60, 60 }, null }, 550_000);
    try testing.expectEqual(2, r.p.tapped().?.touch);
    try testing.expectEqual(null, r.p.tapped());
    try testing.expectEqual(Spot{ .page = page, .touch = 1 }, r.p.step(1_000_000, 14_000));
    try testing.expectEqual(null, r.up(1_100_000));
}
test "a trackpad takes the touches on it, but not a swipe along the bottom of more than one page" {
    const r = try Rig.init();
    defer r.deinit();
    var b: [100]u8 = undefined;
    const pad = r.put(wire.make.page(&b, .{ .name = 9 }, &.{.{ .face = r.face(236, 292, 1), .x = 2, .y = 2, .motion = .{ .pad = true } }}));
    r.show(0, 0, &.{pad});
    try testing.expect(r.p.owner() == .trackpad and r.p.forPad(100, 285) and !r.p.forPad(100, 300));
    r.show(1, 0, &.{ pad, r.page(1, 1, .{}) });
    try testing.expect(r.p.forPad(100, 100) and !r.p.forPad(100, 285));
}
test "without tally nothing moves by itself, and a long rest opens the first page" {
    const r = try Rig.init();
    defer r.deinit();
    r.show(0, 0, &.{ r.page(1, 4, .{ .blink = true }), r.page(2, 4, .{ .lap = true }) });
    _ = r.p.step(700_000, 14_000);
    r.p.draw(&screen, 700_000);
    try testing.expectEqual(0xffff, screen[60 * W + 60]); // the second face of the blink
    try testing.expect(!r.p.busy());
    r.swipe(200, 60, 0);
    try testing.expect(r.p.moving() and !r.p.busy());
    r.p.live = false;
    try testing.expect(!r.p.moving());
    r.p.scroll().* = .{ .max = r.p.scroll().max, .pos = 50, .held = true };
    r.p.wake(100_000_000);
    try testing.expectEqual(1, r.p.at);
    r.p.wake(200_000_000);
    try testing.expectEqual(0, r.p.at);
    try testing.expectEqual(0, r.p.scrolls[2].pos);
}
test "a gamepad has the whole page, and shows its sticks and the button that is down" {
    const r = try Rig.init();
    defer r.deinit();
    var b: [200]u8 = undefined;
    const held: wire.Motion = .{ .held = true };
    const page = r.put(wire.make.page(&b, .{ .name = 9, .bar = 0, .height = 320 }, &.{
        .{ .face = r.face(80, 80, 0x1111), .alt = r.face(80, 80, 0xffff), .x = 0, .y = 100, .touch = 1, .motion = held },
        .{ .face = r.face(80, 80, 0x3333), .x = 80, .y = 100, .motion = held },
        .{ .face = r.face(10, 10, 0x2222), .x = 100, .y = 40, .motion = .{ .level_x = true }, .ring = 30 },
        .{ .face = r.face(10, 10, 0x4444), .x = 100, .y = 140, .motion = .{ .thumb = true }, .ring = 20 },
    }));
    r.show(0, 0, &.{page});
    try testing.expectEqual(.gamepad, r.p.owner());
    const at = struct {
        fn at(x: usize, y: usize) u16 {
            return screen[y * W + x];
        }
    }.at;
    r.p.draw(&screen, 0);
    try testing.expectEqual(0x1111, at(40, 140));
    try testing.expectEqual(0x4444, at(105, 145));
    const s: wire.Sticks = .{ .x = 127, .y = -127, .thumb_x = -127, .thumb_y = 127, .lit = 1 };
    r.p.showSticks(s);
    try testing.expect(r.p.dirty);
    r.p.draw(&screen, 0);
    try testing.expectEqual(0xffff, at(40, 140));
    try testing.expectEqual(0x2222, at(135, 45));
    try testing.expectEqual(0, at(105, 45));
    try testing.expectEqual(0x4444, at(85, 165));
    try testing.expectEqual(0x3333, at(105, 145)); // the field shows again
    r.p.showSticks(s);
    try testing.expect(!r.p.dirty);
}
test "draws the faces of the pages near before a swipe needs them" {
    const r = try Rig.init();
    defer r.deinit();
    r.show(0, 0, &.{ r.page(1, 2, .{}), r.page(2, 2, .{}), r.page(3, 2, .{}), r.page(4, 2, .{}) });
    while (r.p.prepare()) {}
    try testing.expectEqual(4, r.faces.draws); // one for each of three pages, and the common second face
    r.swipe(200, 60, 0);
    r.p.draw(&screen, 0);
    try testing.expectEqual(4, r.faces.draws);
    while (r.p.prepare()) {}
    try testing.expectEqual(5, r.faces.draws);
}
test "wrong pages and any touch never write outside" {
    const r = try Rig.init();
    defer r.deinit();
    var random = std.Random.DefaultPrng.init(4);
    const x = random.random();
    var t: i64 = 0;
    for (0..3000) |_| {
        if (r.store.count > 900) r.store.clean();
        var pages: [3]Id = undefined;
        for (&pages) |*id| {
            var items: [4]wire.Item = undefined;
            for (&items) |*i| i.* = .{ .face = if (x.uintLessThan(u8, 9) == 0) x.int(u32) else r.face(x.intRangeAtMost(u16, 1, 240), x.intRangeAtMost(u16, 1, 320), x.int(u16)), .alt = if (x.boolean()) r.face(x.intRangeAtMost(u16, 1, 240), x.intRangeAtMost(u16, 1, 320), x.int(u16)) else 0, .x = x.int(u16) >> x.int(u4), .y = x.int(u16) >> x.int(u4), .touch = x.uintLessThan(u8, 3), .motion = @bitCast(x.int(u16)), .ring = x.int(u8) };
            var b: [200]u8 = undefined;
            id.* = r.put(wire.make.page(&b, .{ .name = x.uintLessThan(u8, 4), .hold = x.int(u8), .hold_from = x.int(u8), .lap = x.int(u8), .blink_on = x.int(u8), .blink_off = x.int(u8), .bar = x.int(u8), .height = x.int(u16), .title = r.face(240, 26, 5) }, &items));
        }
        r.show(x.uintLessThan(u8, 2), 0, pages[0..x.intRangeAtMost(usize, 1, 3)]);
        for (0..6) |_| {
            t += x.uintLessThan(u32, 300_000);
            var now: Fingers = .{ null, null };
            for (&now) |*f| if (x.uintLessThan(u8, 4) != 0) {
                f.* = .{ x.uintLessThan(u8, 240), x.uintLessThan(u16, 320) };
            };
            r.p.touch(now, t);
            while (r.p.tapped()) |_| {}
            _ = r.p.step(t, x.uintLessThan(u32, 60_000));
            _ = r.p.forPad(100, 100);
            r.p.draw(&screen, t);
        }
        _ = r.p.prepare();
    }
}
