//! A Sky remote for the Harmony Ultimate One. The hard keys send the infrared codes of the Sky Stream
//! remote. The screen shows Tally's keys two across with Sky live: another key shows FAILED, then the
//! screen returns to Sky. Runs from RAM and writes nothing to flash.
//! The display goes off after 30 seconds without use. A key wakes it and also works; a touch only wakes it.
//! Arguments, all optional: milliseconds to run (0: no limit), screen, keys, touch, infrared, milliseconds
//! until the display goes off, another place for the power files (tests), the port of the trackpad.
//! PC opens the trackpad, which moves the pointer of a computer (tools/trackpad.py). Exit closes it.
//! Menu held for a second opens the info screen; Menu, Back or a tap closes it. A tap gives a short vibration.
//! On battery, deep sleep follows 2 seconds after the display goes off. A key or motion ends it.
const std = @import("std");
const sys = @import("sys.zig");
const Scroll = @import("scroll.zig").Scroll;
const ir = @import("ir.zig");
const power_ = @import("power.zig");
const text = @import("text.zig");
const info_ = @import("info.zig");
const Pad = @import("pad.zig").Pad;
comptime {
    _ = @import("kuser.zig");
}

/// A small crash message: Zig's own report needs threads and atomics.
fn crash(msg: []const u8, _: ?usize) noreturn {
    sys.write(1, "crash: ");
    sys.write(1, msg);
    sys.write(1, "\n");
    std.os.linux.exit_group(2);
}
pub const panic = std.debug.FullPanic(crash);
pub const std_options: std.Options = .{ .enable_segfault_handler = false };

const W = text.W;
const H = text.H;
const K = 120;
const rows = 4;
const bar = 44;
const images = std.mem.bytesAsSlice(u16, @as([]align(2) const u8, &img_bytes));
const img_bytes align(2) = @embedFile("assets/keys.rgb565").*;
const GW = text.GW;
const names = [_][]const u8{ "Sky", "Google TV", "Blu-ray", "All off", "Switch", "PC", "PlayStation", "Lights" };

const Page = text.Page;

/// The panel, its backlight and the light behind the hard keys. The lights go on only after a new picture is
/// there. The boot loader leaves the key light on, while Linux reports 0: only a write switches it off.
const Display = struct {
    fb: i32,
    light: ?i32,
    key_light: ?i32,
    on: bool = true,

    fn setLights(d: Display, screen: []const u8, hard_keys: []const u8) void {
        if (d.light) |fd| sys.write(fd, screen);
        if (d.key_light) |fd| sys.write(fd, hard_keys);
    }
    fn sleep(d: *Display) void {
        d.setLights("0", "0");
        _ = sys.ioctl(d.fb, 0x4611, 4); // FBIOBLANK, power down
        d.on = false;
    }
    fn wake(d: *Display) void {
        _ = sys.ioctl(d.fb, 0x4611, 0);
        d.on = true;
    }
};

fn keyName(code: u16) []const u8 {
    return switch (code) {
        116 => "Power", 103 => "Up", 108 => "Down", 105 => "Left", 106 => "Right", 352, 28 => "OK",
        174 => "Exit", 158, 412 => "Back", 139, 127 => "Menu", 358 => "Info", 395 => "Guide", 389 => "DVR",
        115 => "Volume +", 114 => "Volume -", 113 => "Mute", 402 => "Channel +", 403 => "Channel -",
        207 => "Play", 119 => "Pause", 167 => "Record", 159 => "Forward", 168 => "Rewind", 128 => "Stop",
        398 => "Red", 399 => "Green", 400 => "Yellow", 401 => "Blue", 364 => "Star", 102 => "Home",
        else => "Unknown key",
    };
}

const Action = struct { code: ir.Code, frames: u8 = 3, repeat: bool = false };

/// What a hard key sends. Null: the Sky remote has no such key.
fn action(key: u16) ?Action {
    const sky = struct {
        fn f(code: u28) ir.Code { return .{ .sky = code }; }
    }.f;
    return switch (key) {
        116 => .{ .code = sky(0x0081A0C), .frames = 5 },
        103 => .{ .code = sky(0x0081658), .repeat = true },
        108 => .{ .code = sky(0x0081659), .repeat = true },
        105 => .{ .code = sky(0x008165A), .repeat = true },
        106 => .{ .code = sky(0x008165B), .repeat = true },
        352, 28 => .{ .code = sky(0x008165C) },
        158, 412 => .{ .code = sky(0x0081683) }, // the Ultimate One sends 412
        102, 174 => .{ .code = sky(0x0081ACC) }, // Home, and Exit
        207, 119 => .{ .code = sky(0x008163E) }, // Play and Pause are one key
        139, 127 => .{ .code = sky(0x008162C) }, // Menu is the "..." key
        364 => .{ .code = sky(0x0081630) }, // Star is the "+" key
        398...401 => .{ .code = sky(0x008162F) }, // one key for all the colours
        115 => .{ .code = .{ .sony = 0x12 }, .repeat = true },
        114 => .{ .code = .{ .sony = 0x13 }, .repeat = true },
        113 => .{ .code = .{ .sony = 0x14 } },
        else => null,
    };
}

/// The try of a key that is not Sky: live for a moment, then FAILED with a short shake.
const Try = struct {
    key: usize,
    start: i64,
    const trying = 350_000;
    const shake = 400_000;
    const end = trying + 1_500_000; // Tally shows a failure for 1.5 s

    fn failed(a: Try, t: i64) bool { return t - a.start >= trying; }
    fn done(a: Try, t: i64) bool { return t - a.start >= end; }
    fn offset(a: Try, t: i64) i32 {
        const e = t - a.start - trying;
        if (e < 0 or e >= shake) return 0;
        const swing = [_]i32{ 0, 7, 10, 7, 0, -7, -10, -7 };
        const amount: i32 = @intCast(shake - e);
        return @divTrunc(swing[@intCast(@divTrunc(e, 12_000) & 7)] * @divTrunc(amount, 1000), shake / 1000);
    }
};

const Label = struct { text: []const u8, until: i64, bad: bool = false };

const Look = struct { scroll: i32, pressed: ?usize = null, label: ?Label = null, attempt: ?Try = null, now: i64 };

const failed_faces = 8;
const sky_on = 16;

fn draw(p: Page, look: Look) void {
    const top: usize = @intCast(look.scroll);
    const list_h: usize = if (look.label != null) H - bar else H;
    for (0..list_h) |y| {
        const cy = y + top;
        const row = cy / K;
        const iy = cy % K;
        for (0..2) |col| {
            const k = row * 2 + col;
            var face = k;
            var dx: i32 = 0;
            var ring: ?u16 = if (look.pressed == k) 0xffff else null;
            if (look.attempt) |a| {
                if (k == 0) face = sky_on;
                if (k == a.key) {
                    if (a.failed(look.now)) {
                        face = failed_faces + k;
                        dx = a.offset(look.now);
                    } else ring = 0xffff;
                }
            }
            const src = images[(face * K + iy) * K ..][0..K];
            const dst = p[y * W + col * K ..][0..K];
            if (dx == 0) @memcpy(dst, src) else {
                const n: usize = @abs(dx);
                if (dx > 0) {
                    @memset(dst[0..n], 0);
                    @memcpy(dst[n..], src[0 .. K - n]);
                } else {
                    @memcpy(dst[0 .. K - n], src[n..]);
                    @memset(dst[K - n ..], 0);
                }
            }
            if (ring) |c| {
                if (iy < 4 or iy >= K - 4) @memset(dst, c) else {
                    @memset(dst[0..4], c);
                    @memset(dst[K - 4 ..], c);
                }
            }
        }
    }
    if (look.label) |l| drawLabel(p, l);
}
fn drawLabel(p: Page, l: Label) void {
    @memset(p[(H - bar) * W ..], if (l.bad) 0xfd80 else 0x2ecd);
    const n: usize = @min(l.text.len, W / GW);
    text.write(p, (W - n * GW) / 2, H - bar + 8, l.text[0..n], 0);
}

/// Raw touch range to pixels, as the touch controller reports 0-782 and 0-1009.
fn scale(v: i32, max: i32, px: i32) i32 {
    return std.math.clamp(@divTrunc(v * px, max + 1), 0, px - 1);
}
/// Whether a hard key is down now (EVIOCGKEY). Linux then deletes the key events that wait on this
/// connection, so it must not be the one that reads the keys.
fn keyDown(fd: i32) bool {
    var down: [96]u8 = @splat(0);
    return sys.ioctl(fd, 0x80604518, @intFromPtr(&down)) and !std.mem.allEqual(u8, &down, 0);
}
fn absMax(fd: i32, axis: usize, default: i32) i32 {
    var a: [6]i32 = @splat(0); // struct input_absinfo: value, minimum, maximum, ...
    return if (sys.ioctl(fd, 0x80184540 + axis, @intFromPtr(&a)) and a[2] > 0) a[2] else default;
}

/// The frame before it is copied to the screen, for a DRM display driver.
var back: [W * H]u16 = undefined;

fn isDrm(fb: i32) bool {
    var fix: [32]u32 = @splat(0); // struct fb_fix_screeninfo starts with a 16-byte name
    return sys.ioctl(fb, 0x4602, @intFromPtr(&fix)) and std.mem.indexOf(u8, std.mem.sliceAsBytes(&fix)[0..16], "drm") != null;
}

/// Finds the page that the LCD controller of the DA850 really reads. On Linux 6.18 this is often not the
/// page that the kernel reports, and a frame in another page stays invisible.
const Scanout = struct {
    mem: ?i32 = null,
    regs: ?[*]volatile u32 = null,
    base: u32 = 0, // the address that `page` belongs to
    page: ?usize = null, // null: not known, so a frame goes into every page

    fn open() Scanout {
        const mem = sys.open("/dev/mem", 0o4010000) orelse return .{};
        return .{ .mem = mem, .regs = @ptrCast(@alignCast(sys.mapPhys(mem, 0x01e13000, 4096))) };
    }
    /// Before each frame: looks again only when the address changed.
    fn update(s: *Scanout, map: [*]volatile u16) void {
        const regs = s.regs orelse return;
        const base = regs[0x44 / 4]; // LCDDMA_FB0_BASE
        if (base == s.base) return;
        s.base = base;
        s.page = null;
        const view = sys.mapPhys(s.mem.?, base & ~@as(u32, 4095), 4096) orelse return;
        defer sys.unmap(view, 4096);
        const pixel: *volatile u16 = @ptrCast(@alignCast(view + (base & 4095)));
        // Two different values in the first pixel of a page show if it is the one in use.
        for (0..3) |n| {
            const own = &map[n * W * H];
            const old = own.*;
            own.* = 0x1234;
            const a = pixel.*;
            own.* = 0x4321;
            const b = pixel.*;
            own.* = old;
            if (a == 0x1234 and b == 0x4321) s.page = n;
        }
        if (s.page) |n| sys.print("the screen reads page {d}\n", .{n}) else sys.print("the screen page is not known\n", .{});
    }
};

pub fn main(init: std.process.Init.Minimal) void {
    var args = init.args.iterate();
    _ = args.skip();
    const run_ms = std.fmt.parseInt(i64, args.next() orelse "0", 10) catch 0;
    const fb = sys.open(args.next() orelse "/dev/fb0", 2) orelse return sys.print("cannot open the screen\n", .{});
    const keys_path = args.next() orelse "/dev/input/event0";
    const keys = sys.open(keys_path, 0) orelse return sys.print("cannot open the keys\n", .{});
    const touch = sys.open(args.next() orelse "/dev/input/event2", 0) orelse return sys.print("cannot open the touch panel\n", .{});
    var sender: ir.Sender = .{ .fd = sys.open(args.next() orelse "/dev/ir", 1) orelse return sys.print("cannot open the infrared transmitter\n", .{}) };
    defer sender.finish();
    const idle_ms = std.fmt.parseInt(i64, args.next() orelse "30000", 10) catch 30_000;
    const power: power_.Power = .{ .root = args.next() orelse "" };
    var pad: Pad = .{};
    pad.open(std.fmt.parseInt(u16, args.next() orelse "5577", 10) catch 5577);
    var pad_on = false;
    const trace = power.open("/tmp/touch.log", 0o1101); // write, create, empty
    var pad_shown = false; // the state of the connection in the picture
    var raw = [2]i32{ 0, 0 };

    const map = sys.mapShared(fb, W * H * 2 * 3) orelse return sys.print("cannot map the screen\n", .{});
    var vinfo: [40]u32 = @splat(0); // struct fb_var_screeninfo, yoffset is word 5
    const drm = isDrm(fb);
    const has_pages = sys.ioctl(fb, 0x4600, @intFromPtr(&vinfo)) and vinfo[3] >= H * 3;
    // On Linux 6.18 (tilcdc) a pan waits two refreshes and often ends in "Sync lost". There each
    // frame is copied into the page on the screen, right after a refresh.
    const can_pan = has_pages and !drm;
    var scanout: Scanout = if (drm and has_pages) .open() else .{ .page = 0 };
    // The panel keeps the boot logo until it is blanked and unblanked once (FBIOBLANK 4, then 0).
    var display: Display = .{ .fb = fb, .light = sys.open("/sys/class/backlight/ap3156_backlight/brightness", 1), .key_light = sys.open("/sys/class/leds/tps6507x:white/brightness", 1) };
    display.sleep();
    display.wake();
    var light_due = true;
    // A picture that stays on after the program ends looks like a freeze.
    defer display.sleep();
    const max_x = absMax(touch, 0, 782);
    const max_y = absMax(touch, 1, 1009);
    sys.print("start: pan={} drm={} touch 0-{d} x 0-{d}\n", .{ can_pan, drm, max_x, max_y });

    var scroll: Scroll = .{ .max = rows * K - H };
    var fds = [_]sys.PollFd{ .{ .fd = keys }, .{ .fd = touch }, .{ .fd = power.openMotion() }, .{ .fd = pad.fd } };
    var page: usize = 0;
    var pressed: ?usize = null;
    var label: ?Label = null;
    var attempt: ?Try = null;
    var info: info_.Info = .{ .power = power };
    var info_on = false;
    var menu_at: ?i64 = null; // Menu is down: its function depends on how long
    var motor: info_.Motor = .{ .fd = power.open("/dev/drv2605", 1), .bus = power.open("/dev/i2c-1", 2) };
    motor.check("at the start");
    var buzzes: u8 = 0; // of the two for a failure
    var home = false; // the list glides back to Sky
    var held_key: u16 = 0;
    var touch_key_at: i64 = 0;
    var x: i32 = 0;
    var y: i32 = 0;
    var contact = false;
    var dirty = true;
    var frames: u32 = 0;
    var draw_us: i64 = 0;
    var pan_us: i64 = 0;
    var worst: i64 = 0;
    var copy_us: i64 = 0;
    var shown: i64 = 0; // when the last frame was shown
    var gap_us: i64 = 0; // time between frames in motion
    var gaps: u32 = 0;
    const start = sys.now();
    var last = start;
    var used = start;
    var off_at = start; // when the display went off
    var wake_due = false; // after the key is sent: the panel needs 0.15 s to start
    var on_battery = false;
    var battery_since: i64 = 0;
    var source_at: i64 = 0; // when the power source was read
    var retry_at = start;
    var waking_touch = false; // this touch does nothing until it lifts: it woke the display, or was cancelled
    // The touch driver of Linux 6.18 can miss a signal of the sensor. Then the lift never comes, or the
    // sensor stays silent. "inhibited" on and off lets go of the touch and reads the sensor again.
    const key_state = sys.open(keys_path, 0o4000) orelse keys;
    const inhibit = sys.open("/sys/class/input/event2/device/inhibited", 1);
    var touched = start; // the last touch event, or the last time the sensor was read again

    while (true) {
        const t = sys.now();
        if (run_ms > 0 and t - start > run_ms * 1000) break;
        sender.step(t);
        if (pad.step(t)) motor.pulse(40);
        if (pad_on and pad_shown != pad.connected(t)) {
            pad_shown = !pad_shown;
            dirty = true;
        }
        if (scroll.moving()) {
            scroll.step(t - last);
            dirty = true;
        }
        last = t;
        if (label) |l| if (t > l.until) {
            label = null;
            dirty = true;
        };
        if (attempt) |a| {
            if (buzzes < 2 and t - a.start >= Try.trying + @as(i64, buzzes) * 150_000) {
                motor.pulse(60);
                buzzes += 1;
            }
            if (a.done(t)) {
                attempt = null;
                home = true;
            }
            dirty = true;
        }
        if (home) {
            scroll.pos -= @min(scroll.pos, @divTrunc(scroll.pos, 6) + 1);
            home = scroll.pos > 0;
            dirty = true;
        }
        if (inhibit) |fd| if (t - touched > 2_000_000) {
            touched = t;
            if (contact) {
                sys.print("touch: no signal for 2 s, cancelled\n", .{});
                pad.cancel(t);
                waking_touch = !pad_on; // the trackpad goes on with a finger that rests
                scroll.down = false;
                scroll.speed = 0;
                pressed = null;
                dirty = true;
            }
            sys.write(fd, "1");
            sys.write(fd, "0");
        };
        if (menu_at) |m| if (t - m >= 1_000_000) {
            menu_at = null;
            info_on = !info_on;
            sys.print("info screen {s}\n", .{if (info_on) "on" else "off"});
            if (info_on) info.open();
            attempt = null;
            pressed = null;
            motor.pulse(40);
            dirty = true;
        };
        if (info_on and display.on) {
            info.update(t, on_battery);
            dirty = true;
        }
        if (display.on and t - used > idle_ms * 1000 and !sender.active() and !scroll.down and !scroll.moving() and attempt == null) {
            display.sleep();
            info_on = false;
            label = null;
            pressed = null;
            home = false;
            scroll.pos = 0;
            off_at = t;
            sys.print("display off\n", .{});
        }
        if (t - source_at > 1_000_000) {
            source_at = t;
            const now_battery = power.onBattery();
            if (now_battery != on_battery) {
                battery_since = t;
                sys.print("power: {s}\n", .{if (now_battery) "battery" else "external"});
                motor.check("after a power change");
            }
            on_battery = now_battery;
        }
        if (!wake_due and power_.due(.{
            .battery_for = if (on_battery) t - battery_since else 0,
            .display_on = display.on,
            .off_for = t - off_at,
            .unused_for = t - used,
            .key_down = !display.on and keyDown(key_state),
            // A long cable can carry data but too little power: the remote then reports "battery".
            .touching = contact or pad.connected(t),
            .sending = sender.active() or sender.idle_at > t,
            .retry_in = retry_at - t,
        })) {
            motor.check("before deep sleep");
            const wake = power.sleep();
            motor.check("after deep sleep");
            const now = sys.now();
            sender.clock = 0; // set the carrier again
            touched = now;
            last = now;
            source_at = 0;
            off_at = now; // after an alarm: 2 seconds, then deep sleep again
            switch (wake) {
                .failed => retry_at = now + 30_000_000,
                .alarm => {},
                else => wake_due = true,
            }
        }
        if (dirty and display.on) {
            page = if (can_pan) (page + 1) % 3 else 0;
            const a = sys.now();
            const target: Page = if (drm) &back else @ptrCast(map + page * W * H);
            if (info_on) {
                info.draw(target, if (gaps > 0 and gap_us > 0) @intCast(@divTrunc(@as(i64, gaps) * 1_000_000 + @divTrunc(gap_us, 2), gap_us)) else 0);
                if (label) |l| drawLabel(target, l);
            } else if (pad_on) {
                pad.draw(target, t);
                if (label) |l| drawLabel(target, l);
            } else draw(target, .{ .scroll = scroll.pos, .pressed = pressed, .label = label, .attempt = attempt, .now = t });
            const b = sys.now();
            if (can_pan) {
                vinfo[5] = @intCast(page * H);
                _ = sys.ioctl(fb, 0x4606, @intFromPtr(&vinfo));
            }
            if (drm) {
                var crtc: u32 = 0;
                _ = sys.ioctl(fb, 0x40044620, @intFromPtr(&crtc)); // FBIO_WAITFORVSYNC
                const v = sys.now();
                scanout.update(map);
                for (0..3) |n| if (n == scanout.page orelse n) @memcpy((map + n * W * H)[0 .. W * H], &back);
                copy_us += sys.now() - v;
            }
            const c = sys.now();
            if (c - shown < 60_000 and !info_on) {
                gap_us += c - shown;
                gaps += 1;
            }
            shown = c;
            frames += 1;
            draw_us += b - a;
            pan_us += c - b;
            worst = @max(worst, c - a);
            dirty = false;
            if (light_due) {
                display.setLights("26", "42"); // the levels of Logitech's software
                light_due = false;
            }
        }
        // 12 ms for one frame: the panel shows about 85 frames each second.
        const spent: i32 = @intCast(@min(@divTrunc(sys.now() - t, 1000), 12));
        // The wait for the refresh sets the pace on a DRM driver.
        sys.poll(&fds, if (scroll.moving() or attempt != null or home) (if (drm) 0 else 12 - spent) else if (sender.active() or pad.busy()) 10 else if (info_on or menu_at != null) 50 else 100);
        for (&fds, 0..) |*f, i| {
            if (f.revents & 1 == 0) continue;
            if (i == 3) {
                pad.receive(sys.now());
                continue;
            }
            var ev: [16]sys.Event = undefined;
            const got = (sys.read(f.fd, std.mem.sliceAsBytes(&ev)) orelse 0) / @sizeOf(sys.Event);
            if (got == 0) f.fd = -1; // the end of a test file
            if (i == 2) {
                // Motion only wakes the display, and only on battery.
                if (!display.on and on_battery) for (ev[0..got]) |e| {
                    if (e.type == 3 and e.code == 40 and e.value == 1 and sys.now() - off_at > 2_000_000) wake_due = true;
                };
                continue;
            }
            if (got > 0) used = sys.now();
            if (got > 0 and i == 1) touched = used;
            for (ev[0..got]) |e| {
                if (!display.on and !wake_due and ((e.type == 1 and e.code != 330 and e.value == 1) or (i == 1 and e.type == 0 and contact))) {
                    waking_touch = e.type == 0;
                    wake_due = true;
                }
                if (e.type == 1 and e.code != 330) {
                    const et = sys.now();
                    if (e.value == 0 and e.code == held_key) sender.release();
                    // The trackpad takes every key but Power, Volume and Mute.
                    if (pad_on and !info_on and !(e.code >= 113 and e.code <= 116)) {
                        if (e.code == 174 and e.value == 1) {
                            sys.print("trackpad closed, {d} movements\n", .{pad.reports});
                            pad.release(et);
                            pad_on = false;
                        } else pad.key(e.code, e.value, et);
                        if (e.code >= 174) dirty = true;
                        continue;
                    }
                    const is_menu = e.code == 139 or e.code == 127;
                    if (is_menu and e.value == 1) {
                        menu_at = et;
                        continue;
                    }
                    // Menu acts when it goes up, unless the long press took it.
                    const short_menu = is_menu and e.value == 0 and menu_at != null;
                    if (short_menu) menu_at = null;
                    if (e.value != 1 and !short_menu) continue;
                    if (info_on and (short_menu or e.code == 412 or e.code == 158)) {
                        info_on = false;
                        dirty = true;
                        continue;
                    }
                    // One touch of Star or Home can come as 2 or 3 presses.
                    if (e.code == 364 or e.code == 102) {
                        if (et - touch_key_at < 300_000) continue;
                        touch_key_at = et;
                        motor.pulse(30);
                    }
                    held_key = e.code;
                    sender.release();
                    dirty = true;
                    if (action(e.code)) |a| {
                        const r = sender.press(a.code, a.frames, a.repeat, et);
                        sys.print("key {d} {s}: {s}, {d} us\n", .{ e.code, keyName(e.code), @tagName(r), sys.now() - et });
                        label = .{ .text = if (r == .failed) "Infrared failed" else keyName(e.code), .until = et + 700_000, .bad = r == .failed };
                    } else {
                        sys.print("key {d} {s}: no Sky code\n", .{ e.code, keyName(e.code) });
                        label = .{ .text = "Not on Sky", .until = et + 1_000_000, .bad = true };
                    }
                } else if (i == 1) switch (e.type) {
                    1 => contact = e.value != 0,
                    3 => switch (e.code) {
                        0 => {
                            raw[0] = e.value;
                            x = scale(e.value, max_x, W);
                        },
                        1 => {
                            raw[1] = e.value;
                            y = scale(e.value, max_y, H);
                        },
                        24 => contact = e.value > 0,
                        else => {},
                    },
                    0 => {
                        const et = sys.now();
                        if (waking_touch) {
                            waking_touch = contact;
                        } else if (info_on) {
                            if (contact) {
                                info_on = false;
                                waking_touch = true; // the rest of this touch does nothing
                                motor.pulse(30);
                                dirty = true;
                            }
                        } else if (pad_on) {
                            if (pad.touch(contact, contact and pad.second(motor.bus, trace, et), raw[0], raw[1], et)) motor.pulse(20);
                        } else if (contact and !scroll.down) {
                            home = false;
                            scroll.press(y, et);
                            pressed = @intCast(@divTrunc(y + scroll.pos, K) * 2 + @divTrunc(x, K));
                            dirty = true;
                        } else if (contact) {
                            const before = scroll.pos;
                            scroll.move(y, et);
                            if (scroll.moved and pressed != null) {
                                pressed = null;
                                dirty = true;
                            }
                            if (scroll.pos != before) dirty = true;
                        } else if (scroll.down) {
                            if (scroll.release(et)) {
                                const k = pressed.?;
                                sys.print("tap {s} at {d},{d}\n", .{ names[k], x, y });
                                motor.pulse(30);
                                buzzes = 0;
                                if (k == 5) {
                                    pad_on = true;
                                    pad_shown = pad.connected(et);
                                } else if (k > 0) attempt = .{ .key = k, .start = et } else home = true;
                            } else sys.print("scroll to {d}, speed {d}; {d} frames, draw {d} us, show {d} us, worst {d} us, copy {d} us, a frame each {d} us\n", .{
                                scroll.pos, scroll.speed, frames, @divTrunc(draw_us, frames), @divTrunc(pan_us, frames), worst, @divTrunc(copy_us, frames), @divTrunc(gap_us, @max(gaps, 1)) });
                            pressed = null;
                            dirty = true;
                        }
                    },
                    else => {},
                };
            }
        }
        if (wake_due) {
            wake_due = false;
            if (!display.on) {
                const w = sys.now();
                display.wake();
                light_due = true;
                dirty = true;
                used = sys.now();
                sys.print("display on, {d} ms\n", .{@divTrunc(used - w, 1000)});
            }
        }
        if (fds[0].fd < 0 and fds[1].fd < 0 and !scroll.moving() and !dirty and attempt == null and !home and !sender.active() and menu_at == null) break;
    }
    sys.print("end: {d} frames, draw {d} us, show {d} us, worst {d} us\n", .{ frames, @divTrunc(draw_us, @max(frames, 1)), @divTrunc(pan_us, @max(frames, 1)), worst });
}
