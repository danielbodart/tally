//! The info screen: battery, power, memory, storage, Linux, radio, speed and live tilt.
const std = @import("std");
const sys = @import("sys.zig");
const text = @import("text.zig");
const Power = @import("power.zig").Power;

/// Percent for a battery voltage at rest. The points come from Harmony-NG's remote_battery.c.
pub fn percent(mv: i32) i32 {
    const curve = [_][2]i32{ .{ 3550, 0 }, .{ 3600, 8 }, .{ 3650, 18 }, .{ 3700, 30 }, .{ 3750, 45 }, .{ 3800, 60 }, .{ 3850, 75 }, .{ 3900, 90 }, .{ 3950, 100 } };
    if (mv <= curve[0][0]) return 0;
    for (curve[0 .. curve.len - 1], curve[1..]) |a, b| {
        if (mv <= b[0]) return a[1] + @divTrunc((mv - a[0]) * (b[1] - a[1]), b[0] - a[0]);
    }
    return 100;
}
/// "4.19 0x02cc" is 4190.
pub fn millivolts(s: []const u8) ?i32 {
    const dot = std.mem.indexOfScalar(u8, s, '.') orelse return null;
    if (s.len < dot + 3) return null;
    const v = std.fmt.parseInt(i32, s[0..dot], 10) catch return null;
    const c = std.fmt.parseInt(i32, s[dot + 1 ..][0..2], 10) catch return null;
    return v * 1000 + c * 10;
}
/// The number after a name in /proc/meminfo, in kB.
pub fn field(s: []const u8, name: []const u8) ?u32 {
    const at = std.mem.indexOf(u8, s, name) orelse return null;
    var it = std.mem.tokenizeAny(u8, s[at + name.len ..], ": \n");
    return std.fmt.parseInt(u32, it.next() orelse return null, 10) catch null;
}
/// The angle between the remote and a flat table, 0 to 90 degrees.
pub fn tilt(v: [3]i32) i32 {
    const x: f32 = @floatFromInt(v[0]);
    const y: f32 = @floatFromInt(v[1]);
    const z: f32 = @floatFromInt(v[2]);
    return @intFromFloat(@round(std.math.atan2(@sqrt(x * x + y * y), @abs(z)) * 180 / std.math.pi));
}

/// Where the dot of the spirit level is, from the middle. The sensor sits a quarter turn away from the screen.
pub fn bubble(v: [3]i32, reach: i32) [2]i32 {
    return .{
        std.math.clamp(@divTrunc(v[1] * reach, 1024), -reach, reach),
        std.math.clamp(@divTrunc(-v[0] * reach, 1024), -reach, reach),
    };
}

const charge_offset = 100; // the charger lifts the voltage by about 0.10 V

pub const Info = struct {
    power: Power,
    mv: i32 = 0, // smoothed: the voltage moves with the load
    usb: bool = false,
    memory_mb: ?u32 = null,
    storage_mb: ?u32 = null,
    minutes: u32 = 0,
    linux: [12]u8 = undefined,
    linux_len: usize = 0,
    radio: ?u8 = null, // firmware version, two hex digits read as decimal hundreds: 0x48 is 72
    xyz: [3]i32 = .{ 0, 0, 0 },
    read_at: ?i64 = null,

    pub fn open(i: *Info) void {
        i.mv = 0;
        i.read_at = null;
        i.radio = radioVersion(i.power);
    }
    /// Reads the tilt each time and the rest once a second.
    pub fn update(i: *Info, t: i64, on_battery: bool) void {
        var b: [1500]u8 = undefined;
        var it = std.mem.tokenizeScalar(u8, i.power.get("/sys/bus/i2c/devices/1-0019/xyz", &b), ' ');
        for (&i.xyz) |*v| v.* = std.fmt.parseInt(i32, it.next() orelse "0", 10) catch 0;
        if (i.read_at) |at| if (t - at < 1_000_000) return;
        i.read_at = t;
        i.usb = !on_battery;
        if (millivolts(i.power.get("/sys/bus/i2c/devices/1-0048/tps6507x-juniper/vbat", &b))) |mv|
            i.mv = if (i.mv == 0) mv else @divTrunc(i.mv * 3 + mv + 2, 4);
        i.memory_mb = if (field(i.power.get("/proc/meminfo", &b), "MemAvailable")) |kb| kb / 1024 else null;
        i.storage_mb = i.power.freeMb("/mnt/data");
        const up = i.power.get("/proc/uptime", &b);
        i.minutes = (std.fmt.parseInt(u32, up[0 .. std.mem.indexOfScalar(u8, up, '.') orelse 0], 10) catch 0) / 60;
        var words = std.mem.tokenizeScalar(u8, i.power.get("/proc/version", &b), ' ');
        _ = words.next();
        _ = words.next();
        const all = words.next() orelse "?";
        const v = all[0 .. std.mem.indexOfScalar(u8, all, '-') orelse all.len];
        i.linux_len = @min(v.len, i.linux.len);
        @memcpy(i.linux[0..i.linux_len], v[0..i.linux_len]);
    }
    /// `rate`: pictures per second in the last scroll, 0 when not known.
    pub fn draw(i: *const Info, p: text.Page, rate: u32) void {
        const white = 0xffff;
        const grey = 0xad55;
        @memset(p, 0);
        const pct = percent(if (i.usb) i.mv - charge_offset else i.mv);
        const color: u16 = if (pct < 15) 0xf9a6 else if (pct < 35) 0xfd80 else 0x2ecd;
        text.fill(p, 0, 0, 240, 44, 0x2945);
        text.fill(p, 0, 0, @intCast(@divTrunc(240 * pct, 100)), 44, color);
        var b: [40]u8 = undefined;
        const line = struct {
            fn f(page: text.Page, n: usize, c: u16, s: []const u8) void {
                text.write(page, 6, 48 + n * 27, s, c);
            }
        }.f;
        const volts: u32 = @intCast(@max(i.mv, 0));
        text.write(p, 8, 8, std.fmt.bufPrint(&b, "{d}%", .{pct}) catch "", if (pct > 25) 0 else white);
        text.write(p, 150, 8, std.fmt.bufPrint(&b, "{d}.{d:0>2} V", .{ volts / 1000, volts % 1000 / 10 }) catch "", if (pct > 95) 0 else white);
        line(p, 0, white, if (i.usb) "USB power" else "On battery");
        line(p, 1, white, if (i.memory_mb) |m| std.fmt.bufPrint(&b, "Memory {d} MB", .{m}) catch "" else "Memory ?");
        line(p, 2, white, if (i.storage_mb) |m| std.fmt.bufPrint(&b, "Storage {d} MB", .{m}) catch "" else "Storage ?");
        line(p, 3, white, std.fmt.bufPrint(&b, "Linux {s}", .{i.linux[0..i.linux_len]}) catch "");
        line(p, 4, white, std.fmt.bufPrint(&b, "Up {d} h {d} min", .{ i.minutes / 60, i.minutes % 60 }) catch "");
        line(p, 5, white, if (i.radio) |r| std.fmt.bufPrint(&b, "Radio v{d}", .{r}) catch "" else "Radio ?");
        line(p, 6, white, if (rate > 0) std.fmt.bufPrint(&b, "{d} pictures/s", .{rate}) catch "" else "Scroll to test");
        // A spirit level: the dot is in the middle when the remote lies flat.
        const size = 74;
        const top = 242;
        text.fill(p, 6, top, size, size, 0x2945);
        text.fill(p, 6 + size / 2, top, 1, size, grey);
        text.fill(p, 6, top + size / 2, size, 1, grey);
        const reach = (size - 12) / 2;
        const dx, const dy = bubble(i.xyz, reach);
        text.fill(p, @intCast(6 + size / 2 - 6 + dx), @intCast(top + size / 2 - 6 + dy), 12, 12, 0x2ecd);
        text.write(p, 92, top + 8, "Tilt", grey);
        text.write(p, 92, top + 38, std.fmt.bufPrint(&b, "{d} deg", .{tilt(i.xyz)}) catch "", white);
    }
};

/// Asks the CC2544 for its firmware version. It changes nothing in the radio.
fn radioVersion(p: Power) ?u8 {
    const fd = p.open("/dev/rfspi", 2 | 0o4000) orelse return null;
    defer sys.close(fd);
    sys.write(fd, &.{ 0x10, 0xff, 0x81, 0xf1, 1, 0, 0 });
    for (0..20) |_| {
        var b: [64]u8 = undefined;
        const n = sys.read(fd, &b) orelse 0;
        if (n >= 7 and std.mem.eql(u8, b[0..5], &.{ 0x10, 0xff, 0x81, 0xf1, 1 })) return b[5];
        if (n == 0) sys.poll(&.{}, 1);
    }
    return null;
}

/// The motor. The kernel driver stops it by itself. Its chip, a DRV2605, can lose the settings that the
/// driver wrote at the start: it resets when a pulse starts less than 2 ms after the last one ended, and the
/// driver ends a pulse just before the next. So no pulse starts while another one runs. After a reset the chip
/// drives the motor as another type, about 10 times weaker.
pub const Motor = struct {
    fd: ?i32,
    bus: ?i32,
    free_at: i64 = 0,
    const Msg = extern struct { addr: u16 = 0x5a, flags: u16 = 0, len: u16, buf: [*]u8 };
    const settings = [_][2]u8{ .{ 0x01, 0 }, .{ 0x16, 0x50 }, .{ 0x17, 0x92 }, .{ 0x18, 0x0a }, .{ 0x19, 0x80 }, .{ 0x1a, 0xba }, .{ 0x1c, 0xe5 }, .{ 0x1d, 0x90 }, .{ 0x03, 6 }, .{ 0x01, 0x40 } };

    fn transfer(bus: i32, msgs: []Msg) bool {
        var a: extern struct { msgs: [*]Msg, n: u32 } = .{ .msgs = msgs.ptr, .n = msgs.len };
        return sys.ioctl(bus, 0x0707, @intFromPtr(&a)); // I2C_RDWR
    }
    /// Writes the settings again when they are lost. `when` is for the log.
    pub fn check(m: *Motor, when: []const u8) void {
        const bus = m.bus orelse return;
        var reg = [1]u8{0x1a};
        var got = [1]u8{0};
        var ask = [2]Msg{ .{ .len = 1, .buf = &reg }, .{ .flags = 1, .len = 1, .buf = &got } };
        if (!transfer(bus, &ask) or got[0] == 0xba) return;
        for (settings) |s| {
            var pair = s;
            var w = [1]Msg{.{ .len = 2, .buf = &pair }};
            _ = transfer(bus, &w);
        }
        sys.poll(&.{}, 5); // the rest that the chip needs
        sys.print("vibration: settings lost, found {s}, restored\n", .{when});
    }
    pub fn pulse(m: *Motor, ms: u8) void {
        const fd = m.fd orelse return;
        if (sys.now() < m.free_at) return;
        m.check("before a pulse");
        sys.write(fd, &.{ 3, ms, 0 });
        m.free_at = sys.now() + (@as(i64, ms) + 20) * 1000;
    }
};

test "battery percent" {
    try std.testing.expectEqual(0, percent(3400));
    try std.testing.expectEqual(52, percent(3775));
    try std.testing.expectEqual(100, percent(4100));
}
test "reads the voltage and the memory" {
    try std.testing.expectEqual(4190, millivolts("4.19 0x02cc").?);
    try std.testing.expectEqual(null, millivolts(""));
    try std.testing.expectEqual(44032, field("MemFree:  30000 kB\nMemAvailable:   44032 kB\n", "MemAvailable").?);
}
test "tilt" {
    try std.testing.expectEqual(0, tilt(.{ 0, 0, -1024 }));
    try std.testing.expectEqual(45, tilt(.{ 0, 1000, 1000 }));
    try std.testing.expectEqual(90, tilt(.{ 1024, 0, 0 }));
}
test "the sensor axes are a quarter turn from the screen" {
    try std.testing.expectEqual([2]i32{ 0, -30 }, bubble(.{ 1024, 0, 0 }, 30)); // was right, is up
    try std.testing.expectEqual([2]i32{ 30, 0 }, bubble(.{ 0, 1024, 0 }, 30)); // was down, is right
    try std.testing.expectEqual([2]i32{ -30, 30 }, bubble(.{ -5000, -5000, 0 }, 30));
}
