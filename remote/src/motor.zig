//! The vibration motor. The kernel driver stops it by itself. Its chip, a DRV2605, can lose the settings that
//! the driver wrote at the start: it resets when a pulse starts less than 2 ms after the last one ended, and the
//! driver ends a pulse just before the next. So no pulse starts while another one runs. After a reset the chip
//! drives the motor as another type, about 10 times weaker.
const sys = @import("sys.zig");

pub const Motor = struct {
    fd: ?i32,
    bus: ?i32,
    free_at: i64 = 0,
    more: u8 = 0, // pulses that follow
    ms: u8 = 0,
    gap: i64 = 0,

    const settings = [_][2]u8{ .{ 0x01, 0 }, .{ 0x16, 0x50 }, .{ 0x17, 0x92 }, .{ 0x18, 0x0a }, .{ 0x19, 0x80 }, .{ 0x1a, 0xba }, .{ 0x1c, 0xe5 }, .{ 0x1d, 0x90 }, .{ 0x03, 6 }, .{ 0x01, 0x40 } };
    const addr = 0x5a;

    /// Writes the settings again when they are lost. `when` is for the log.
    pub fn check(m: *Motor, when: []const u8) void {
        const bus = m.bus orelse return;
        var reg = [1]u8{0x1a};
        var got = [1]u8{0};
        var ask = [2]sys.I2c{ .{ .addr = addr, .len = 1, .buf = &reg }, .{ .addr = addr, .flags = 1, .len = 1, .buf = &got } };
        if (!sys.i2c(bus, &ask) or got[0] == 0xba) return;
        for (settings) |s| {
            var pair = s;
            var w = [1]sys.I2c{.{ .addr = addr, .len = 2, .buf = &pair }};
            _ = sys.i2c(bus, &w);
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
    /// Two pulses with a gap: something does not work. `step` gives the second one.
    pub fn twice(m: *Motor, ms: u8, gap_ms: u8) void {
        if (m.more > 0 or sys.now() < m.free_at) return;
        m.pulse(ms);
        m.more = 1;
        m.ms = ms;
        m.gap = @as(i64, gap_ms) * 1000;
    }
    /// At once, after a crash: the chip goes to its rest state.
    pub fn stop(m: *Motor) void {
        var off = settings[settings.len - 1];
        var w = [1]sys.I2c{.{ .addr = addr, .len = 2, .buf = &off }};
        if (m.bus) |bus| _ = sys.i2c(bus, &w);
    }
    pub fn refuse(m: *Motor) void {
        m.twice(30, 60);
    }
    pub fn step(m: *Motor, t: i64) void {
        if (m.more == 0 or t < m.free_at - 20_000 + m.gap) return;
        m.more -= 1;
        m.pulse(m.ms);
    }
};
