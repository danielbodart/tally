//! The panel, its backlight and the light behind the hard keys, and the way of a frame to the panel.
const std = @import("std");
const sys = @import("sys.zig");
const wire = @import("wire.zig");
const Power = @import("power.zig").Power;
const pixels = @import("pixels.zig");
const W = wire.max_w;
const H = wire.max_h;
const pages = 3;

/// The frame before it is copied to the screen, for a DRM display driver.
var back: [W * H]u16 = @splat(0);

/// The backlight, and the light behind the hard keys.
pub const light_paths = [2][:0]const u8{ "/sys/class/backlight/ap3156_backlight/brightness", "/sys/class/leds/tps6507x:white/brightness" };
/// Puts the panel off or on.
pub fn blank(fb: i32, off: bool) void {
    _ = sys.ioctl(fb, 0x4611, if (off) 4 else 0); // FBIOBLANK
}

pub const Screen = struct {
    fb: i32,
    map: [*]u16,
    drm: bool,
    can_pan: bool,
    scanout: Scanout,
    vinfo: [40]u32, // struct fb_var_screeninfo, yoffset is word 5
    page: usize = 0,
    light: ?i32,
    key_light: ?i32,
    on: bool = true,
    light_due: bool = true, // the lights go on only after a new picture is there

    frames: u32 = 0,
    draw_us: i64 = 0, // without the faces
    faces: u32 = 0, // that a frame had to draw first
    faces_us: i64 = 0,
    worst_faces: i64 = 0, // in one frame
    show_us: i64 = 0,
    copy_us: i64 = 0,
    worst: i64 = 0,
    began: i64 = 0,
    shown: i64 = 0, // when the last frame was shown
    gap_us: i64 = 0, // time between frames in motion
    gaps: u32 = 0,

    pub fn open(path: [*:0]const u8, power: Power) ?Screen {
        // The text console of Linux draws its cursor on the same screen, until the console is in graphics mode.
        if (power.open("/dev/tty0", 2)) |console| {
            if (!sys.control(console, 0x4b3a, 1)) sys.print("the text console stays on the screen\n", .{}); // KDSETMODE
            sys.close(console);
        }
        const fb = sys.open(path, 2) orelse return null;
        const map = sys.mapShared(fb, W * H * 2 * pages) orelse return null;
        var fix: [32]u32 = @splat(0); // struct fb_fix_screeninfo starts with a 16-byte name
        const drm = sys.ioctl(fb, 0x4602, @intFromPtr(&fix)) and std.mem.indexOf(u8, std.mem.sliceAsBytes(&fix)[0..16], "drm") != null;
        var vinfo: [40]u32 = @splat(0);
        const has_pages = sys.ioctl(fb, 0x4600, @intFromPtr(&vinfo)) and vinfo[3] >= H * pages;
        var s: Screen = .{
            .fb = fb,
            .map = map,
            .drm = drm,
            // On Linux 6.18 (tilcdc) a pan waits two refreshes and often ends in "Sync lost". There each
            // frame is copied into the page on the screen, right after a refresh.
            .can_pan = has_pages and !drm,
            .scanout = if (drm and has_pages) .open() else .{ .page = 0 },
            .vinfo = vinfo,
            .light = power.open(light_paths[0], 1),
            .key_light = power.open(light_paths[1], 1),
        };
        // The panel keeps the boot logo until it is blanked and unblanked once.
        s.sleep();
        s.wake();
        return s;
    }
    /// The boot loader leaves the key light on, while Linux reports 0: only a write switches it off.
    pub fn lights(s: Screen, yes: bool) void {
        s.levels(if (yes) "26" else "0", yes);
    }
    /// The brightest light, or none: for a person who looks for the remote.
    pub fn beacon(s: Screen, yes: bool) void {
        s.levels(if (yes) "31" else "0", yes);
    }
    fn levels(s: Screen, screen: []const u8, yes: bool) void {
        // The levels of Logitech's software.
        if (s.light) |fd| sys.write(fd, screen);
        if (s.key_light) |fd| sys.write(fd, if (yes) "42" else "0");
    }
    pub fn sleep(s: *Screen) void {
        s.lights(false);
        blank(s.fb, true);
        s.on = false;
    }
    pub fn wake(s: *Screen) void {
        blank(s.fb, false);
        s.on = true;
        s.light_due = true;
    }
    /// Where the next frame is drawn.
    pub fn begin(s: *Screen) *[W * H]u16 {
        s.began = sys.now();
        s.page = if (s.can_pan) (s.page + 1) % pages else 0;
        return if (s.drm) &back else @ptrCast(s.map + s.page * W * H);
    }
    /// Shows that frame. `moving`: the time from the last one counts for the speed. `faces` were not drawn
    /// before, and took `faces_us` of the time.
    pub fn show(s: *Screen, moving: bool, faces: u32, faces_us: i64) void {
        const drawn = sys.now();
        if (s.can_pan) {
            s.vinfo[5] = @intCast(s.page * H);
            _ = sys.ioctl(s.fb, 0x4606, @intFromPtr(&s.vinfo));
        }
        if (s.drm) {
            var crtc: u32 = 0;
            _ = sys.ioctl(s.fb, 0x40044620, @intFromPtr(&crtc)); // FBIO_WAITFORVSYNC
            const v = sys.now();
            s.scanout.update(s.map);
            for (0..pages) |n| if (n == s.scanout.page orelse n) pixels.copy((s.map + n * W * H)[0 .. W * H], &back);
            s.copy_us += sys.now() - v;
        }
        const t = sys.now();
        if (moving and t - s.shown < 60_000) {
            s.gap_us += t - s.shown;
            s.gaps += 1;
        }
        s.shown = t;
        s.frames += 1;
        s.draw_us += drawn - s.began - faces_us;
        s.faces += faces;
        s.faces_us += faces_us;
        s.worst_faces = @max(s.worst_faces, faces_us);
        s.show_us += t - drawn;
        s.worst = @max(s.worst, t - s.began - faces_us);
        if (s.light_due) s.lights(true);
        s.light_due = false;
    }
    /// Frames per second in motion, 0 when not known.
    pub fn rate(s: Screen) u32 {
        if (s.gaps == 0 or s.gap_us <= 0) return 0;
        return @intCast(@divTrunc(@as(i64, s.gaps) * 1_000_000 + @divTrunc(s.gap_us, 2), s.gap_us));
    }
    pub fn report(s: Screen, name: []const u8) void {
        const n = @max(s.frames, 1);
        sys.print("{s}: {d} frames, draw {d} us, show {d} us, worst {d} us, copy {d} us, a frame each {d} us; {d} missing faces, {d} us, worst frame {d} us\n", .{ name, s.frames, @divTrunc(s.draw_us, n), @divTrunc(s.show_us, n), s.worst, @divTrunc(s.copy_us, n), @divTrunc(s.gap_us, @max(s.gaps, 1)), s.faces, s.faces_us, s.worst_faces });
    }
};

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
        for (0..pages) |n| {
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
