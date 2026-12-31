//! The info screen: battery, power, the link to tally, memory, storage, radio, speed and live tilt.
const std = @import("std");
const sys = @import("sys.zig");
const look = @import("look.zig");
const pixels = @import("pixels.zig");
const State = @import("link.zig").State;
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
/// Reads the motion sensor: x, y and z, about 1000 for the gravity. All 0 if it does not answer.
pub fn sensor(p: Power) [3]i32 {
    var b: [40]u8 = undefined;
    var it = std.mem.tokenizeScalar(u8, p.get("/sys/bus/i2c/devices/1-0019/xyz", &b), ' ');
    var v: [3]i32 = undefined;
    for (&v) |*x| x.* = std.fmt.parseInt(i32, it.next() orelse "0", 10) catch 0;
    return v;
}
/// How far the right side, the top and the front of the remote point up. The sensor sits a quarter turn away
/// from the screen. Change a sign here if a direction is wrong.
pub fn turned(v: [3]i32) [3]i32 {
    return .{ v[1], v[0], -v[2] };
}
/// Where the dot of the spirit level is, from the middle.
pub fn bubble(v: [3]i32, reach: i32) [2]i32 {
    const right, const up, _ = turned(v);
    return .{
        std.math.clamp(@divTrunc(right * reach, 1024), -reach, reach),
        std.math.clamp(@divTrunc(-up * reach, 1024), -reach, reach),
    };
}

const charge_offset = 100; // the charger lifts the voltage by about 0.10 V

/// The parts of the picture that do not change.
var still: [240 * 320]u16 = @splat(0);

pub const Info = struct {
    power: Power,
    mv: i32 = 0, // smoothed: the voltage moves with the load
    usb: bool = false,
    memory_mb: ?u32 = null,
    storage_mb: ?u32 = null,
    minutes: u32 = 0,
    radio: ?[2]u8 = null, // the firmware version: 0x48 0x00 is 72.00
    xyz: [3]i32 = .{ 0, 0, 0 },
    read_at: ?i64 = null,

    pub fn open(i: *Info) void {
        i.read_at = null;
        i.xyz = .{ 0, 0, 0 };
        @memset(&still, 0);
        look.draw(&still, .info, 0, 0, null);
        i.radio = radioVersion(i.power);
    }
    /// Reads the battery. Call it once a second.
    pub fn battery(i: *Info, on_battery: bool) void {
        var b: [32]u8 = undefined;
        i.usb = !on_battery;
        if (millivolts(i.power.get("/sys/bus/i2c/devices/1-0048/tps6507x-juniper/vbat", &b))) |mv|
            i.mv = if (i.mv == 0) mv else @divTrunc(i.mv * 3 + mv + 2, 4);
    }
    /// The charge, or null when it is not known.
    pub fn charge(i: *const Info) ?u8 {
        if (i.mv == 0) return null;
        return @intCast(percent(if (i.usb) i.mv - charge_offset else i.mv));
    }
    /// Reads the tilt each time and the rest once a second.
    pub fn update(i: *Info, t: i64) void {
        var b: [1500]u8 = undefined;
        i.xyz = sensor(i.power);
        if (i.read_at) |at| if (t - at < 1_000_000) return;
        i.read_at = t;
        i.memory_mb = if (field(i.power.get("/proc/meminfo", &b), "MemAvailable")) |kb| kb / 1024 else null;
        i.storage_mb = i.power.freeMb("/mnt/data");
        const up = i.power.get("/proc/uptime", &b);
        i.minutes = (std.fmt.parseInt(u32, up[0 .. std.mem.indexOfScalar(u8, up, '.') orelse 0], 10) catch 0) / 60;
    }
    /// `rate`: pictures per second in the last scroll, 0 when not known. `round_trip`: from a Hello to its answer.
    /// `runs`: the checksum of the program, or "". `new`: the percent of an update that is here, 100 if it waits, or null.
    pub fn draw(i: *const Info, p: *[240 * 320]u16, state: State, round_trip: ?i64, rate: u32, runs: []const u8, new: ?u32) void {
        pixels.copy(p, &still);
        var b: [40]u8 = undefined;
        const line = struct {
            fn f(page: *[240 * 320]u16, x: i32, y: i32, s: []const u8) void {
                _ = look.text(page, .value, x + 12, y + 41, s, look.white);
            }
        }.f;
        const free = struct {
            fn f(buf: []u8, mb: ?u32) []const u8 {
                const n = mb orelse return "Not known";
                return (if (n < 10_000) std.fmt.bufPrint(buf, "{d} MB free", .{n}) else std.fmt.bufPrint(buf, "{d} GB free", .{n / 1000})) catch "";
            }
        }.f;
        if (i.charge()) |pct| {
            const end = look.text(p, .huge, 16, 58, std.fmt.bufPrint(&b, "{d}", .{pct}) catch "", look.white);
            _ = look.text(p, .percent, end + 4, 58, "%", look.dim);
            const color: u16 = if (pct < 15) look.battery_critical else if (pct < 35) look.battery_low else look.green;
            // At least the round end shows.
            const right = 16 + @max(7, @divTrunc(208 * @as(i32, pct), 100));
            look.drawCut(p, .battery, 16, 70, right - 3, color);
            look.draw(p, .page_dot, right - 7, 70, color);
            const volts: u32 = @intCast(@max(i.mv, 0));
            look.textEnd(p, .title, 224, 34, std.fmt.bufPrint(&b, "{d}.{d:0>2} V", .{ volts / 1000, volts % 1000 / 10 }) catch "", look.white);
        } else _ = look.text(p, .huge, 16, 58, "?", look.dim);
        look.textEnd(p, .soft, 224, 56, if (i.usb) "USB power" else "On battery", look.dim);
        line(p, 0, 88, switch (state) {
            .ok => "Connected",
            .waiting => "Waiting",
            .gone => look.no_connection,
        });
        line(p, 120, 88, if (state != .ok) "Not in use" else if (round_trip) |us|
            (if (us < 1000) "Cable, < 1 ms" else std.fmt.bufPrint(&b, "Cable, {d} ms", .{@min(@divTrunc(us + 500, 1000), 9999)}) catch "")
        else
            "Cable");
        line(p, 0, 140, free(&b, i.memory_mb));
        line(p, 120, 140, free(&b, i.storage_mb));
        const hours = i.minutes / 60;
        line(p, 0, 192, if (hours < 48) std.fmt.bufPrint(&b, "{d} h {d} min", .{ hours, i.minutes % 60 }) catch "" else std.fmt.bufPrint(&b, "{d} d {d} h", .{ hours / 24, hours % 24 }) catch "");
        line(p, 120, 192, if (rate > 0) std.fmt.bufPrint(&b, "{d} per second", .{rate}) catch "" else "Not measured");
        line(p, 0, 244, if (i.radio) |r| std.fmt.bufPrint(&b, "{d}.{d:0>2}", .{ r[0], r[1] }) catch "" else "Not known");
        look.textEnd(p, .soft, 232, 313, if (runs.len < 8)
            look.no_updates
        else if (new) |pct|
            (if (pct < 100) std.fmt.bufPrint(&b, look.update_runs, .{pct}) catch "" else look.update_waits)
        else
            std.fmt.bufPrint(&b, "Version {s}", .{runs[0..8]}) catch "", if (new != null) look.white else look.dim);
        // A spirit level: the dot is in the middle when the remote lies flat.
        const dx, const dy = bubble(i.xyz, 14);
        look.draw(p, .bubble, 175 + dx, 265 + dy, null);
    }
};

/// Asks the CC2544 for its firmware version. It changes nothing in the radio.
fn radioVersion(p: Power) ?[2]u8 {
    const fd = p.open("/dev/rfspi", 2 | 0o4000) orelse return null;
    defer sys.close(fd);
    sys.write(fd, &.{ 0x10, 0xff, 0x81, 0xf1, 1, 0, 0 });
    for (0..20) |_| {
        var b: [64]u8 = undefined;
        const n = sys.read(fd, &b) orelse 0;
        if (n >= 7 and std.mem.eql(u8, b[0..5], &.{ 0x10, 0xff, 0x81, 0xf1, 1 })) return b[5..7].*;
        if (n == 0) sys.poll(&.{}, 1);
    }
    return null;
}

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
test "the sensor axes are a quarter turn from the screen" {
    try std.testing.expectEqual([2]i32{ 0, -30 }, bubble(.{ 1024, 0, 0 }, 30)); // was right, is up
    try std.testing.expectEqual([2]i32{ 30, 0 }, bubble(.{ 0, 1024, 0 }, 30)); // was down, is right
    try std.testing.expectEqual([2]i32{ -30, 30 }, bubble(.{ -5000, -5000, 0 }, 30));
}
test "the charge, on the battery and on USB" {
    var i: Info = .{ .power = .{} };
    try std.testing.expectEqual(null, i.charge());
    i.mv = 3850;
    try std.testing.expectEqual(75, i.charge().?);
    i.usb = true;
    try std.testing.expectEqual(45, i.charge().?);
}
