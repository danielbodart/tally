//! The player of tally on the Harmony remote. It shows the newest book that tally sends, and tells tally what a
//! person does. It knows no device and no page. If tally does not answer, a hard key sends its infrared code.
//! It runs from RAM and writes nothing to flash.
//! The display goes off after 30 seconds without use. A key wakes it and also works; a touch only wakes it.
//! On battery, deep sleep follows 2 seconds later. A key or motion ends it.
//! Arguments, all optional: milliseconds to run (0: no limit), screen, keys, touch, infrared, milliseconds
//! until the display goes off, another place for the power files, the own port, the address of tally, its port.
const std = @import("std");
const sys = @import("sys.zig");
const wire = @import("wire.zig");
const ir = @import("ir.zig");
const power_ = @import("power.zig");
const look = @import("look.zig");
const store_ = @import("store.zig");
const link_ = @import("link.zig");
const keys_ = @import("keys.zig");
const player_ = @import("player.zig");
const Info = @import("info.zig").Info;
const Motor = @import("motor.zig").Motor;
const Pad = @import("pad.zig").Pad;
const Screen = @import("screen.zig").Screen;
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

const W = wire.max_w;
const H = wire.max_h;

// The large parts have a fixed place: the program allocates nothing.
var store: store_.Store = .{};
var faces: store_.Faces = .{};
var player: player_.Player = .{ .store = &store, .faces = &faces };
var udp: sys.Udp = .{};
var link: link_.Link = .{ .store = &store, .net = .{ .context = &udp, .send = sys.Udp.send }, .me = .{ .caps = .{ .touch = true, .hard_keys = true, .ir = true, .vibrate = true } } };
var info: Info = .{ .power = .{} };
var sender: ir.Sender = .{ .fd = -1 };
var keys: keys_.Keys = .{};
var pad: Pad = .{};
var motor: Motor = .{ .fd = null, .bus = null };

/// Raw touch range to pixels, as the touch controller reports 0-782 and 0-1009.
fn scale(v: i32, max: i32, px: i32) i32 {
    return std.math.clamp(@divTrunc(v *| px, max +| 1), 0, px - 1);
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

const Remote = struct {
    screen: Screen,
    power: power_.Power,
    max: [2]i32, // of the touch sensor
    state: link_.State = .waiting,
    peer: ?u8 = null,
    dirty: bool = true,
    info_on: bool = false,

    raw: [2]i32 = .{ 0, 0 },
    contact: bool = false,
    dead_touch: bool = false, // this touch does nothing until it lifts: it woke the display, or was cancelled
    pad_touch: bool = false, // the trackpad has this touch
    pad_on: bool = false,
    touch_key_at: i64 = 0,

    used: i64, // the last key or touch
    off_at: i64, // when the display went off
    away_us: i64 = 0, // the time off before the last deep sleep, and in it
    wake_due: bool = false,
    wake_at: i64 = 0,
    new_session: bool = false, // after a deep sleep
    find: ?struct { until: i64, next: i64, light: bool = false } = null, // "find me"

    /// The display must go on. The panel needs 0.15 s to start, so the key of the wake goes out first if tally
    /// answers at once.
    fn wakeUp(r: *Remote, t: i64) void {
        if (r.wake_due or r.screen.on) return;
        r.wake_due = true;
        r.wake_at = t + 20_000;
        if (r.new_session) link.start(sys.random(), t) else link.wake(t);
        r.new_session = false;
        r.setState(link.state(t));
    }
    fn wakeNow(r: *Remote) void {
        r.wake_due = false;
        if (r.screen.on) return;
        const t = sys.now();
        r.screen.wake();
        r.used = sys.now();
        player.wake(r.away_us + t - r.off_at);
        r.away_us = 0;
        r.dirty = true;
        sys.print("display on, {d} ms\n", .{@divTrunc(r.used - t, 1000)});
    }
    fn displayOff(r: *Remote, t: i64) void {
        r.screen.sleep();
        r.info_on = false;
        r.off_at = t;
        player.cancel();
        link.rest();
        sys.print("display off\n", .{});
    }
    fn setState(r: *Remote, state: link_.State) void {
        if (state == r.state) return;
        r.state = state;
        r.dirty = true;
        player.live = state != .gone;
        if (state != .waiting) sys.print("tally: {s}\n", .{if (state == .ok) "connected" else "gone"});
        if (state != .gone) return;
        player.cancel();
        if (r.contact and !r.info_on) r.dead_touch = true;
    }
    fn sendPad(t: i64) void {
        if (pad.take(t)) |m| link.send(.{ .pointer = m });
    }
    /// The trackpad gets touches and keys while its page shows.
    fn stepPad(r: *Remote, t: i64) void {
        const on = (r.screen.on or r.wake_due) and r.state != .gone and !r.info_on and player.padPage();
        if (r.pad_on and !on) {
            pad.release();
            if (r.pad_touch) r.dead_touch = r.contact;
            r.pad_touch = false;
            sys.print("trackpad left, {d} movements\n", .{pad.reports});
        }
        if (on and (!r.pad_on or r.peer != link.peer)) pad.open();
        r.pad_on = on;
        r.peer = link.peer;
        if (pad.step(t)) motor.pulse(40);
        sendPad(t);
    }

    fn event(kind: wire.Kind, spot: player_.Spot, t: i64) void {
        sys.print("{s} {d} on {x:0>8}\n", .{ @tagName(kind), spot.touch, spot.page });
        if (!link.event(.{ .kind = kind, .page = spot.page, .touch = spot.touch }, t, t)) return motor.refuse();
        motor.pulse(if (kind == .hold) 80 else 30);
    }
    fn act(r: *Remote, a: keys_.Action, t: i64) void {
        switch (a) {
            .event => |e| {
                // A repeat only follows when tally has all before it, so the repeats never pile up.
                if (e.kind == .key_repeat and link.waiting > 0) return;
                const ok = link.event(.{ .kind = e.kind, .code = e.code }, e.at, t);
                sys.print("key {d}: {s}{s}\n", .{ e.code, @tagName(e.kind), if (ok) "" else ", not possible" });
                if (e.kind == .key_hold) motor.pulse(80);
                if (!ok and e.kind == .key_press) motor.refuse();
            },
            .infrared => |k| {
                const code = ir.Code.of(k) orelse return motor.refuse();
                const result = sender.press(code, std.math.clamp(k.frames, 1, ir.max_frames), k.flags.repeats, t);
                sys.print("key {d}: infrared {s}, {d} us\n", .{ k.code, @tagName(result), sys.now() - t });
                if (result == .failed) motor.refuse();
            },
            .infrared_up => sender.release(),
            .info => r.setInfo(!r.info_on),
            .refused => {
                sys.print("a key with no function\n", .{});
                motor.refuse();
            },
        }
    }
    fn setInfo(r: *Remote, on: bool) void {
        r.info_on = on;
        r.dirty = true;
        player.cancel();
        if (r.contact) r.dead_touch = true; // the rest of this touch does nothing
        if (on) info.open();
        sys.print("info screen {s}\n", .{if (on) "on" else "off"});
    }
    /// A hard key, or Star or Home. `value`: 1 down, 0 up, 2 a repeat of Linux.
    fn key(r: *Remote, code: u16, value: i32, t: i64) void {
        if (value == 1 and r.endFind()) return;
        if (r.pad_on and Pad.takes(code)) {
            pad.key(code, value, t);
            sendPad(t);
            if (value != 0) return;
        }
        if (value == 0) return keys.up(code, r.state, t);
        if (value != 1) return;
        if (r.info_on) switch (code) {
            keys_.info, 174, 412, 158 => return r.setInfo(false), // Info, Exit, Back
            else => {},
        };
        // One touch of Star or Home can come as 2 or 3 presses.
        if (code == 364 or code == 102) {
            if (t - r.touch_key_at < 300_000) return;
            r.touch_key_at = t;
            motor.pulse(30);
        }
        keys.down(code, link.key(code), r.state, t);
    }
    /// One report of the touch panel.
    fn touch(r: *Remote, t: i64) void {
        const x = scale(r.raw[0], r.max[0], W);
        const y = scale(r.raw[1], r.max[1], H);
        if (r.dead_touch) {
            r.dead_touch = r.contact;
        } else if (r.contact and r.endFind()) {
            r.dead_touch = true;
        } else if (r.info_on) {
            if (!r.contact) return;
            r.setInfo(false);
            motor.pulse(30);
        } else if (r.state == .gone) {
            if (!r.contact) return;
            r.dead_touch = true;
            sys.print("a touch without tally\n", .{});
            motor.refuse();
        } else if (r.pad_touch or (r.contact and r.pad_on and player.forPad(x, y))) {
            r.pad_touch = r.contact;
            if (pad.touch(r.contact, r.contact and Pad.second(motor.bus), r.raw[0], r.raw[1], t)) motor.pulse(20);
            sendPad(t);
        } else {
            const at = player.at;
            const was_down = player.down;
            switch (player.touch(r.contact, x, y, t)) {
                .tap => |s| event(.tap, s, t),
                else => {},
            }
            if (player.at != at) sys.print("page {d}\n", .{player.at});
            if (was_down and !r.contact) r.screen.report("speed");
        }
    }
    fn cancelTouch(r: *Remote, t: i64) void {
        sys.print("touch: no signal for 2 s, cancelled\n", .{});
        pad.cancel(t);
        r.dead_touch = !r.pad_on; // the trackpad goes on with a finger that rests
        r.pad_touch = false;
        player.cancel();
    }

    fn buzz(r: *Remote, b: wire.Buzz, t: i64) void {
        sys.print("feedback {d}\n", .{@intFromEnum(b)});
        switch (b) {
            .tick => motor.pulse(30),
            .fail => motor.twice(120, 100),
            .find => {
                r.wakeUp(t);
                r.find = .{ .until = t + 60_000_000, .next = t };
            },
            _ => {},
        }
    }
    fn stepFind(r: *Remote, t: i64) void {
        const f = if (r.find) |*f| f else return;
        r.used = t;
        if (t >= f.until) {
            _ = r.endFind();
        } else if (t >= f.next and r.screen.on and !r.screen.light_due) {
            f.next = t + 300_000;
            f.light = !f.light;
            r.screen.lights(f.light);
            if (f.light) motor.pulse(150);
        }
    }
    /// True if the key or touch ends "find me": then it does nothing more.
    fn endFind(r: *Remote) bool {
        if (r.find == null) return false;
        r.find = null;
        if (r.screen.on) r.screen.lights(true);
        sys.print("found\n", .{});
        return true;
    }

    fn draw(r: *Remote, t: i64) void {
        const moving = player.busy() and !r.info_on;
        const out = r.screen.begin();
        r.dirty = false;
        if (r.info_on) {
            info.draw(out, r.state, link.round_trip, r.screen.rate());
        } else if (player.count() == 0) {
            look.nothing(out, r.state == .gone);
            player.dirty = false;
        } else {
            player.draw(out, t);
            if (r.state == .gone) look.gone(out);
        }
        r.screen.show(moving);
    }
    /// Goes to deep sleep. The time in it and before it counts for the page after the wake.
    fn deepSleep(r: *Remote) power_.Wake {
        motor.check("before deep sleep");
        const start = sys.now();
        const slept = r.power.sleep();
        motor.check("after deep sleep");
        const t = sys.now();
        sender.clock = 0; // set the carrier again
        if (slept.wake == .failed) return .failed;
        r.away_us += start - r.off_at + slept.seconds * 1_000_000;
        r.off_at = t; // after an alarm: 2 seconds, then deep sleep again
        r.new_session = true;
        // What came before the sleep is no sign that tally is there now.
        var b: [64]u8 = undefined;
        while (udp.receive(&b) != null) {}
        if (slept.wake != .alarm) r.wakeUp(t);
        return slept.wake;
    }
};

pub fn main(init: std.process.Init.Minimal) void {
    var args = init.args.iterate();
    _ = args.skip();
    const run_ms = std.fmt.parseInt(i64, args.next() orelse "0", 10) catch 0;
    const screen = Screen.open(args.next() orelse "/dev/fb0") orelse return sys.print("cannot open the screen\n", .{});
    const keys_path = args.next() orelse "/dev/input/event0";
    const key_fd = sys.open(keys_path, 0) orelse return sys.print("cannot open the keys\n", .{});
    const touch_fd = sys.open(args.next() orelse "/dev/input/event2", 0) orelse return sys.print("cannot open the touch panel\n", .{});
    sender.fd = sys.open(args.next() orelse "/dev/ir", 1) orelse return sys.print("cannot open the infrared transmitter\n", .{});
    defer sender.finish();
    const idle_ms = std.fmt.parseInt(i64, args.next() orelse "30000", 10) catch 30_000;
    const power: power_.Power = .{ .root = args.next() orelse "" };
    const own_port = std.fmt.parseInt(u16, args.next() orelse "5578", 10) catch 5578;
    const address = std.Io.net.Ip4Address.parse(args.next() orelse "192.168.2.2", 0) catch return sys.print("wrong address\n", .{});
    udp = .open(own_port, address.bytes, std.fmt.parseInt(u16, args.next() orelse "5578", 10) catch 5578);
    info.power = power;
    motor = .{ .fd = power.open("/dev/drv2605", 1), .bus = power.open("/dev/i2c-1", 2) };
    motor.check("at the start");

    const start = sys.now();
    var r: Remote = .{ .screen = screen, .power = power, .max = .{ absMax(touch_fd, 0, 782), absMax(touch_fd, 1, 1009) }, .used = start, .off_at = start };
    // A picture that stays on after the program ends looks like a freeze.
    defer r.screen.sleep();
    sys.print("start: pan={} drm={} touch 0-{d} x 0-{d}\n", .{ r.screen.can_pan, r.screen.drm, r.max[0], r.max[1] });

    var fds = [_]sys.PollFd{ .{ .fd = key_fd }, .{ .fd = touch_fd }, .{ .fd = power.openMotion() }, .{ .fd = udp.fd } };
    var last = start;
    var on_battery = power.onBattery();
    var battery_since = start;
    var source_at = start; // when the power source was read
    var retry_at = start;
    // The touch driver of Linux 6.18 can miss a signal of the sensor. Then the lift never comes, or the
    // sensor stays silent. "inhibited" on and off lets go of the touch and reads the sensor again.
    const key_state = sys.open(keys_path, 0o4000) orelse key_fd;
    const inhibit = sys.open("/sys/class/input/event2/device/inhibited", 1);
    var touched = start; // the last touch event, or the last time the sensor was read again
    info.battery(on_battery);
    link.me.battery = info.charge() orelse 255;
    link.me.on_power = !on_battery;
    link.start(sys.random(), start);

    while (true) {
        const t = sys.now();
        if (run_ms > 0 and t - start > run_ms * 1000) break;
        for (0..64) |_| {
            var b: [64]u8 = undefined;
            link.receive(udp.receive(&b) orelse break, sys.now());
        }
        link.step(t);
        if (r.screen.on or r.wake_due) r.setState(link.state(t));
        if (link.shown != player.book) {
            player.show(link.shown, t);
            sys.print("book {d}: {d} pages, page {d}\n", .{ link.me.shown, player.count(), player.at });
        }
        if (link.buzz) |b| r.buzz(b, t);
        link.buzz = null;
        r.stepFind(t);
        motor.step(t);
        sender.step(t);
        keys.step(r.state, t);
        while (keys.next()) |a| r.act(a, t);
        switch (player.step(t, t - last)) {
            .hold => |s| Remote.event(.hold, s, t),
            else => {},
        }
        last = t;
        r.stepPad(t);
        if (inhibit) |fd| if (t - touched > 2_000_000) {
            touched = t;
            if (r.contact) r.cancelTouch(t);
            sys.write(fd, "1");
            sys.write(fd, "0");
        };
        if (r.info_on and r.screen.on) {
            info.update(t);
            r.dirty = true;
        }
        if (r.screen.on and t - r.used > idle_ms * 1000 and !sender.active() and !player.busy()) r.displayOff(t);
        if (t - source_at > 1_000_000) {
            source_at = t;
            const now_battery = power.onBattery();
            if (now_battery != on_battery) {
                battery_since = t;
                sys.print("power: {s}\n", .{if (now_battery) "battery" else "external"});
                motor.check("after a power change");
            }
            on_battery = now_battery;
            if (r.screen.on) info.battery(on_battery);
            link.status(info.charge() orelse 255, !on_battery, t);
        }
        if (!r.wake_due and r.find == null and power_.due(.{
            .battery_for = if (on_battery) t - battery_since else 0,
            .display_on = r.screen.on,
            .off_for = t - r.off_at,
            .unused_for = t - r.used,
            .key_down = !r.screen.on and keyDown(key_state),
            // A long cable can carry data but too little power: the remote then reports "battery".
            .touching = r.contact,
            .sending = sender.active() or sender.idle_at > t,
            .retry_in = retry_at - t,
        })) {
            const wake = r.deepSleep();
            last = sys.now();
            touched = last;
            source_at = 0;
            if (wake == .failed) retry_at = last + 30_000_000;
        }
        // Without a book, the first moment decides between two pictures.
        if (r.screen.on and (r.dirty or player.dirty) and !(player.count() == 0 and r.state == .waiting and !r.info_on)) r.draw(t);
        const more = r.screen.on and player.prepare();

        // 12 ms for one frame: the panel shows about 85 frames each second.
        const spent: i32 = @intCast(std.math.clamp(@divTrunc(sys.now() - t, 1000), 0, 12));
        // The wait for the refresh sets the pace on a DRM driver.
        sys.poll(&fds, if (more) 0 else if (r.screen.on and !r.info_on and player.moving())
            (if (r.screen.drm) 0 else 12 - spent)
        else if (sender.active() or pad.busy() or keys.busy() or link.busy(t) or motor.more > 0 or r.wake_due)
            10
        else if (r.screen.on and player.blinks())
            20
        else if (r.info_on or r.find != null) 50 else 100);
        for (&fds, 0..) |*f, i| {
            if (f.revents & 0x11 == 0 or i == 3) continue; // data, or the other end is closed
            var ev: [16]sys.Event = undefined;
            const got = (sys.read(f.fd, std.mem.sliceAsBytes(&ev)) orelse 0) / @sizeOf(sys.Event);
            if (got == 0) {
                f.fd = -1; // the end of a test file
                continue;
            }
            const now = sys.now();
            if (i == 2) {
                // Motion only wakes the display, and only on battery.
                if (!r.screen.on and on_battery) for (ev[0..got]) |e| {
                    if (e.type == 3 and e.code == 40 and e.value == 1 and now - r.off_at > 2_000_000) r.wakeUp(now);
                };
                continue;
            }
            r.used = now;
            if (i == 1) touched = now;
            for (ev[0..got]) |e| switch (e.type) {
                1 => if (i == 1 and e.code == 330) {
                    r.contact = e.value != 0;
                } else {
                    if (e.value == 1 and !r.screen.on) {
                        r.wakeUp(now);
                        r.stepPad(now); // OK on a trackpad is a click, also for a wake
                    }
                    r.key(e.code, e.value, now);
                    while (keys.next()) |a| r.act(a, now);
                },
                3 => if (i == 1) switch (e.code) {
                    0, 1 => r.raw[e.code] = e.value,
                    24 => r.contact = e.value > 0,
                    else => {},
                },
                0 => if (i == 1) {
                    if (!r.screen.on and r.contact) {
                        r.wakeUp(now);
                        r.dead_touch = true;
                    }
                    r.touch(now);
                },
                else => {},
            };
        }
        if (r.wake_due and (keys.lates == 0 or sys.now() >= r.wake_at)) r.wakeNow();
        if (fds[0].fd < 0 and fds[1].fd < 0 and !player.busy() and !(r.screen.on and (r.dirty or player.dirty)) and !sender.active() and !keys.busy() and link.waiting == 0) break;
    }
    r.screen.report("end");
}
