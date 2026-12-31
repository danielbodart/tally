//! Deep sleep (suspend to RAM) of the remote on Linux 6.18. The MSP430 chip wakes it: a key, motion, or
//! the hourly alarm. The power driver refuses to sleep on USB power, as Logitech's did.
const std = @import("std");
const sys = @import("sys.zig");

const pmic = "/sys/bus/i2c/devices/1-0048/tps6507x-juniper/";
const mcu = "/sys/bus/i2c/devices/1-0034/";

/// The power chip can report "battery" for a moment while the cable is in: one reading is not enough.
pub const sure_seconds = 10;

pub const State = struct {
    battery_for: i64, // microseconds that the power source is the battery without a break, 0 on USB
    display_on: bool,
    off_for: i64, // microseconds since the display went off
    unused_for: i64, // microseconds since the last key or touch
    key_down: bool,
    touching: bool,
    sending: bool, // infrared is not finished
    retry_in: i64, // after a sleep that failed
};

/// The display goes off first. Deep sleep follows 2 seconds later, as in Logitech's software.
pub fn due(s: State) bool {
    if (s.battery_for < sure_seconds * 1_000_000 or s.display_on or s.sending or s.touching or s.retry_in > 0) return false;
    // A key that is stuck for 5 minutes, for example under a cushion, must not empty the battery.
    if (s.key_down and s.unused_for < 300_000_000) return false;
    return s.off_for >= 2_000_000 and s.unused_for >= 2_000_000;
}

pub const Wake = enum { key, motion, alarm, other, failed };

pub fn wakeOf(event: []const u8) Wake {
    if (std.mem.startsWith(u8, event, "key")) return .key;
    if (std.mem.startsWith(u8, event, "touch")) return .motion; // the MSP430's name for the motion sensor's line
    if (std.mem.startsWith(u8, event, "alarm")) return .alarm;
    return .other;
}

/// A register of the power chip, a TPS6507x.
fn chip(bus: i32, register: u8) ?u8 {
    var reg = [1]u8{register};
    var got = [1]u8{0};
    var ask = [2]sys.I2c{ .{ .addr = 0x48, .len = 1, .buf = &reg }, .{ .addr = 0x48, .flags = 1, .len = 1, .buf = &got } };
    return if (sys.i2c(bus, &ask)) got[0] else null;
}

/// Finds a driver that disagrees with its chip. The driver itself needs up to 5 seconds after a change. The limit is
/// below `sure_seconds`: a wrong "battery" then never starts a sleep.
const Doubt = struct {
    const limit = 7;
    readings: u8 = 0,

    /// `input` is the register PPATH1: bits 7 and 6 say that USB or the cradle gives power. The driver always sets
    /// some of the lower bits, so 0 is no answer of the chip.
    fn lost(d: *Doubt, battery: bool, input: u8) bool {
        d.readings = if (input != 0 and battery == (input & 0xc0 != 0)) d.readings + 1 else 0;
        if (d.readings < limit) return false;
        d.readings = 0;
        return true;
    }
};
var doubt: Doubt = .{};

pub const Power = struct {
    root: []const u8 = "", // another place for the files, for tests

    pub fn open(p: Power, path: []const u8, flags: usize) ?i32 {
        var b: [160]u8 = undefined;
        return sys.open((std.fmt.bufPrintZ(&b, "{s}{s}", .{ p.root, path }) catch return null).ptr, flags);
    }
    pub fn get(p: Power, path: []const u8, buf: []u8) []const u8 {
        const fd = p.open(path, 0) orelse return "";
        defer sys.close(fd);
        return std.mem.trimEnd(u8, buf[0 .. sys.read(fd, buf) orelse 0], "\n ");
    }
    /// Free storage at a path, in MB.
    pub fn freeMb(p: Power, path: []const u8) ?u32 {
        var b: [160]u8 = undefined;
        return sys.freeMb((std.fmt.bufPrintZ(&b, "{s}{s}", .{ p.root, path }) catch return null).ptr);
    }
    pub fn openMotion(p: Power) i32 {
        return p.open("/dev/input/event1", 0) orelse -1;
    }
    /// Call it about once a second. The power driver can lose the signal of the power chip. It then keeps the last
    /// source for ever: the remote never sleeps, and Linux does not see an empty battery. So this asks the chip too.
    pub fn onBattery(p: Power) bool {
        var b: [32]u8 = undefined;
        const battery = std.mem.eql(u8, p.get(pmic ++ "powersource", &b), "battery");
        const bus = p.open("/dev/i2c-1", 2) orelse return battery;
        defer sys.close(bus);
        const input = chip(bus, 0x01) orelse return battery;
        if (!doubt.lost(battery, input)) return battery;
        _ = chip(bus, 0x02); // this read ends the old signal, so that the chip can give a new one
        const source = if (battery) "usb" else "battery";
        const fd = p.open(pmic ++ "powersource", 1) orelse return battery;
        defer sys.close(fd);
        sys.print("power: the driver lost the signal of the chip, set to {s}, error {d}\n", .{ source, sys.writeError(fd, source) });
        return !battery;
    }
    /// "configured" while a computer uses the USB network. Only for the log.
    fn usbState(p: Power, buf: []u8) []const u8 {
        return p.get("/sys/class/udc/musb-hdrc.1.auto/state", buf);
    }
    fn seconds(p: Power) i64 {
        var b: [32]u8 = undefined;
        return std.fmt.parseInt(i64, p.get(mcu ++ "time", &b), 10) catch 0;
    }
    pub const Slept = struct { wake: Wake, seconds: i64 = 0 };

    /// Sleeps until something wakes the remote. The program stops in here, and so does the clock of Linux.
    pub fn sleep(p: Power) Slept {
        var a: [32]u8 = undefined;
        var b: [32]u8 = undefined;
        sys.print("deep sleep: start, battery {s} V, USB {s}\n", .{ p.get(pmic ++ "vbat", &a), p.usbState(&b) });
        const from = p.seconds();
        const t = sys.now();
        const fd = p.open("/sys/power/state", 1) orelse {
            sys.print("deep sleep: not possible on this kernel\n", .{});
            return .{ .wake = .failed };
        };
        const err = sys.writeError(fd, "mem\n");
        sys.close(fd);
        if (err != 0) {
            sys.print("deep sleep: refused, error {d}\n", .{err});
            return .{ .wake = .failed };
        }
        const event = p.get(mcu ++ "wakeup_event", &b);
        const slept = @max(p.seconds() - from, 0);
        sys.print("deep sleep: end after {d} s, woken by {s}, battery {s} V, {d} ms to go in and out\n", .{
            slept, event, p.get(pmic ++ "vbat", &a), @divTrunc(sys.now() - t, 1000) });
        return .{ .wake = wakeOf(event), .seconds = slept };
    }
};

const asleep_ok: State = .{ .battery_for = 10_000_000, .display_on = false, .off_for = 2_000_000, .unused_for = 32_000_000, .key_down = false, .touching = false, .sending = false, .retry_in = 0 };

test "sleeps on battery, 2 seconds after the display went off" {
    try std.testing.expect(due(asleep_ok));
    var s = asleep_ok;
    s.off_for = 1_999_999;
    try std.testing.expect(!due(s));
}
test "never sleeps on USB, with the display on, or while something is in use" {
    inline for (.{ .{ "battery_for", 0 }, .{ "battery_for", 9_999_999 }, .{ "display_on", true }, .{ "key_down", true }, .{ "touching", true }, .{ "sending", true }, .{ "retry_in", 1 }, .{ "unused_for", 1_000_000 } }) |c| {
        var s = asleep_ok;
        @field(s, c[0]) = c[1];
        try std.testing.expect(!due(s));
    }
}
test "a stuck key stops the sleep for 5 minutes only" {
    var s = asleep_ok;
    s.key_down = true;
    s.unused_for = 300_000_000;
    try std.testing.expect(due(s));
}
test "the names of the wake events" {
    try std.testing.expectEqual(Wake.key, wakeOf("key\n"));
    try std.testing.expectEqual(Wake.motion, wakeOf("touch"));
    try std.testing.expectEqual(Wake.alarm, wakeOf("alarm"));
    try std.testing.expectEqual(Wake.other, wakeOf("none"));
}
test "a driver that disagrees with the chip for 7 readings lost its signal" {
    var d: Doubt = .{};
    for ([_]struct { bool, u8 }{ .{ false, 0x0d }, .{ true, 0x8d } }) |c| {
        for (0..6) |_| try std.testing.expect(!d.lost(c[0], c[1]));
        try std.testing.expect(d.lost(c[0], c[1]));
        try std.testing.expect(!d.lost(c[0], c[1])); // and it counts from the start again
        try std.testing.expect(!d.lost(!c[0], c[1])); // they agree
        for (0..6) |_| try std.testing.expect(!d.lost(c[0], c[1]));
        try std.testing.expect(!d.lost(!c[0], c[1]));
    }
    for (0..20) |_| try std.testing.expect(!d.lost(false, 0)); // no answer
}
