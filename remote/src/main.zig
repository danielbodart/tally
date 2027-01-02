//! The player of tally on the Harmony remote. It shows the newest book that tally sends, and tells tally what a
//! person does. It knows no device and no page. If tally does not answer, a hard key sends its infrared code.
//! It writes nothing to flash. start.zig starts it, gets a sign of life each second, and writes an update.
//! The display goes off after 30 seconds without use. A key wakes it and also works; a touch only wakes it.
//! On battery, deep sleep follows 2 seconds later. A key or motion ends it.
//! Arguments, all optional: milliseconds to run (0: no limit; less: crash after that time, for a test), screen, keys, touch, infrared, milliseconds
//! until the display goes off, another place for the power files, the own port, the address of tally, its port.
const std = @import("std");
const sys = @import("sys.zig");
const wire = @import("wire.zig");
const ir = @import("ir.zig");
const power_ = @import("power.zig");
const look = @import("look.zig");
const store_ = @import("store.zig");
const link_ = @import("link.zig");
const secure_ = @import("secure.zig");
const radio_ = @import("radio.zig");
const keys_ = @import("keys.zig");
const touch_ = @import("touch.zig");
const player_ = @import("player.zig");
const slots = @import("slots.zig");
const update_ = @import("update.zig");
const info_ = @import("info.zig");
const Info = info_.Info;
const Motor = @import("motor.zig").Motor;
const Pad = @import("pad.zig").Pad;
const gamepad_ = @import("gamepad.zig");
const Gamepad = gamepad_.Gamepad;
const Screen = @import("screen.zig").Screen;
comptime {
    _ = @import("kuser.zig");
}

/// The screen, for the crash.
var crash_screen: ?*Screen = null;
var crashed = false;

/// Says why the program ends, and switches off what would stay on. Zig's own report needs threads and atomics.
fn crash(msg: []const u8, _: ?usize) noreturn {
    @setRuntimeSafety(false);
    if (!crashed) { // not again, if this fails too
        crashed = true;
        sys.write(1, "crash: ");
        sys.write(1, msg);
        sys.write(1, "\n");
        if (crash_screen) |s| s.sleep();
        motor.stop();
    }
    std.os.linux.exit_group(2);
}
fn onSignal(signal: std.os.linux.SIG) callconv(.c) void {
    crash(switch (signal) {
        .SEGV => "signal SEGV",
        .BUS => "signal BUS",
        .ILL => "signal ILL",
        else => "signal FPE",
    }, null);
}
fn catchSignals() void {
    const action: std.os.linux.Sigaction = .{ .handler = .{ .handler = onSignal }, .mask = std.os.linux.sigemptyset(), .flags = 0 };
    for ([_]std.os.linux.SIG{ .SEGV, .BUS, .ILL, .FPE }) |signal| _ = std.os.linux.sigaction(signal, &action, null);
}
pub const panic = std.debug.FullPanic(crash);
pub const std_options: std.Options = .{ .enable_segfault_handler = false };

const W = wire.max_w;
const H = wire.max_h;

// The large parts have a fixed place: the program allocates nothing.
var store: store_.Store = .{};
var faces: store_.Faces = .{};
var player: player_.Player = .{ .store = &store, .faces = &faces };
var net: radio_.Net = .{ .secure = &secure, .allow = allowRadio };
var secure: secure_.Secure = .{ .net = .{ .context = &net, .send = radio_.Net.send }, .save = saveKey, .clock = sys.now, .random = sys.secret };
var key_file: [:0]const u8 = "";
var radio_file: [:0]const u8 = "";
var link: link_.Link = .{ .store = &store, .net = .{ .context = &secure, .send = secure_.Secure.send }, .me = .{ .caps = .{ .touch = true, .hard_keys = true, .ir = true, .vibrate = true, .tilt = true } } };
var update: update_.Update = .{ .net = .{ .context = &secure, .send = secure_.Secure.send }, .whole = sys.inChild };
var info: Info = .{ .power = .{} };
var sender: ir.Sender = .{ .fd = -1 };
var keys: keys_.Keys = .{};
var pad: Pad = .{};
var gamepad: Gamepad = .{};
var motor: Motor = .{ .fd = null, .bus = null };

/// The starter, which writes an update. Another one is for a test.
var loader: [:0]const u8 = "";
var environ: [:null]const ?[*:0]const u8 = &.{};

fn saveKey(bytes: []const u8) bool {
    return sys.replaceFile(key_file, bytes);
}
/// Keeps if tally has a radio for this remote: after a restart with no cable, nothing else can tell it.
fn allowRadio(on: bool) void {
    _ = sys.replaceFile(radio_file, if (on) "on" else "off");
}
/// A place on the touch sensor in pixels.
fn pixel(at: touch_.Place, max: [2]i32) [2]i32 {
    return .{ std.math.clamp(@divTrunc(at.x *| W, max[0] +| 1), 0, W - 1), std.math.clamp(@divTrunc(at.y *| H, max[1] +| 1), 0, H - 1) };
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

/// Tells the starter that the main loop runs, and one time that the screen and the touch chip work.
const Life = struct {
    on: bool, // the starter reads the output
    ready: bool = false,
    linked: bool = false,
    at: i64 = 0,

    fn step(l: *Life, drawn: bool, touch: *const touch_.Touch, t: i64) void {
        if (!l.on or t - l.at < 1_000_000) return;
        l.at = t;
        sys.write(1, &.{slots.alive});
        if (update.reached and !l.linked) sys.write(1, &.{slots.linked});
        l.linked = update.reached;
        if (l.ready or !drawn or touch.read() == null) return;
        l.ready = true;
        sys.write(1, &.{slots.ready});
    }
};

const Remote = struct {
    screen: Screen,
    power: power_.Power,
    touch: touch_.Touch,
    state: link_.State = .waiting,
    peer: ?u8 = null,
    dirty: bool = true,
    info_on: bool = false,
    hello_seen: i64 = 0, // the last one that the update knows
    later: i64 = 0, // when the starter can take an update, after it said no

    pad_touch: bool = false, // the trackpad has the fingers that are down
    owner: player_.Owner = .page, // who has the page that shows
    touch_key_at: i64 = 0,

    used: i64, // the last key or touch, or what else keeps the display on
    input_at: i64, // the last key or touch
    off_at: i64, // when the display went off
    away_us: i64 = 0, // the time off before the last deep sleep, and in it
    wake_due: bool = false,
    wake_at: i64 = 0,
    new_session: bool = false, // after a deep sleep
    find: ?struct { until: i64, next: i64, light: bool = false } = null, // "find me"

    fds: [5]sys.PollFd, // keys, touch, motion, network
    key_state: i32, // a second connection to the keys, for their state
    // The touch driver of Linux 6.18 can miss a signal of the sensor. Then the lift never comes, or the
    // sensor stays silent. "inhibited" on and off lets go of the touch and reads the sensor again.
    inhibit: ?i32,
    touched: i64, // the last touch event, or the last time the sensor was read again
    last: i64, // the last step
    on_battery: bool,
    battery_since: i64,
    source_at: i64, // when the power source was read
    retry_at: i64, // deep sleep after one that failed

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
        r.endTouch();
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
        if (!r.info_on) r.endTouch();
    }
    fn sendPad(t: i64) void {
        if (pad.take(t)) |m| link.send(.{ .pointer = m });
        if (gamepad.take(t)) |m| link.send(.{ .tilt = m });
    }
    /// A trackpad or a gamepad gets touches and keys while its page shows.
    fn stepPad(r: *Remote, t: i64) void {
        const owner: player_.Owner = if ((r.screen.on or r.wake_due) and r.state != .gone and !r.info_on) player.owner() else .page;
        if (r.owner != owner) {
            switch (r.owner) {
                .page => {},
                .trackpad => {
                    pad.release();
                    sys.print("trackpad left, {d} movements\n", .{pad.reports});
                },
                .gamepad => {
                    gamepad.release();
                    r.sensorRate("0x30"); // 25 readings a second, as the driver has it
                    sys.print("gamepad left\n", .{});
                },
            }
            if (r.pad_touch or owner == .gamepad) r.endTouch(); // the gamepad takes all touches
            if (owner == .gamepad) r.sensorRate("0x50"); // 100 readings a second
        }
        if (r.owner != owner or r.peer != link.peer) switch (owner) {
            .page => {},
            .trackpad => pad.open(),
            .gamepad => {
                gamepad.open(t);
                link.sticks = .{};
            },
        };
        r.owner = owner;
        r.peer = link.peer;
        if (pad.step(t)) motor.pulse(40);
        if (owner == .gamepad) {
            // The sensor feels the vibration too, and a moment longer. The last tilt stays until then.
            if (motor.more == 0 and t > motor.free_at + 20_000) gamepad.sensor(info_.turned(info_.sensor(r.power)), t);
        }
        gamepad.tick(t);
        if (owner == .gamepad) player.showSticks(link.sticks);
        sendPad(t);
    }
    fn sensorRate(r: *Remote, rate: []const u8) void {
        const fd = r.power.open("/sys/bus/i2c/devices/1-0019/data_rate", 1) orelse return;
        defer sys.close(fd);
        sys.write(fd, rate);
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
                const ok = link.event(.{ .kind = e.kind, .code = e.code, .page = player.showing() }, e.at, t);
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
        r.endTouch();
        if (on) info.open();
        sys.print("info screen {s}\n", .{if (on) "on" else "off"});
    }
    /// A hard key, or Star or Home. `value`: 1 down, 0 up, 2 a repeat of Linux.
    fn key(r: *Remote, code: u16, value: i32, t: i64) void {
        if (value == 1 and r.found(t)) {
            r.touch_key_at = t;
            return;
        }
        if (r.owner == .gamepad) if (link.heldBit(code)) |bit| {
            gamepad.key(bit, value != 0, t);
            return sendPad(t);
        };
        if (r.owner == .trackpad and Pad.takes(code)) {
            pad.key(code, value, t);
            sendPad(t);
            if (value != 0) return;
        }
        if (value == 0) return keys.up(code, r.state, t);
        if (value != 1) return;
        if (r.info_on) switch (code) {
            keys_.info, 174, 412 => return r.setInfo(false), // Info, Exit, Back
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
    /// The fingers are at other places, or one came or lifted. Who has the page gets all of them.
    fn fingers(r: *Remote, t: i64) void {
        const now = r.touch.fingers();
        const first = now[0] orelse now[1];
        if (first != null and r.found(t)) {
            r.endTouch();
        } else if (r.info_on) {
            if (first == null) return;
            r.setInfo(false);
            motor.pulse(30);
        } else if (player.count() == 0) {
            if (first == null) return;
            r.endTouch();
            motor.refuse();
        } else if (r.owner == .gamepad) {
            var at = gamepad_.none;
            for (&at, now) |*to, finger| if (finger) |f| {
                const p = pixel(f, r.touch.max);
                to.* = .{ .x = @intCast(p[0] + 1), .y = @intCast(@divTrunc(p[1], 2)) };
            };
            gamepad.touch(at, t);
            r.pad_touch = first != null;
            sendPad(t);
        } else if (r.pad_touch or (r.owner == .trackpad and first != null and r.forPad(first.?))) {
            r.pad_touch = first != null;
            if (pad.touch(now, t)) motor.pulse(20);
            sendPad(t);
        } else {
            const at = player.at;
            const before = player.touched();
            var places: player_.Fingers = .{ null, null };
            for (&places, now) |*to, finger| if (finger) |f| {
                to.* = pixel(f, r.touch.max);
            };
            player.touch(places, t);
            while (player.tapped()) |s| event(.tap, s, t);
            if (player.at != at) sys.print("page {d}\n", .{player.at});
            if (before and !player.touched()) r.screen.report("speed");
        }
    }
    /// The first finger comes down on the trackpad.
    fn forPad(r: *Remote, finger: touch_.Place) bool {
        const p = pixel(finger, r.touch.max);
        if (!player.forPad(p[0], p[1])) return false;
        pad.edge = player.padEdge(p[0], p[1]);
        return true;
    }
    /// The fingers that are down do nothing until they lift.
    fn endTouch(r: *Remote) void {
        r.touch.ignore();
        r.pad_touch = false;
        pad.cancel();
        player.forget();
    }
    /// Reads the fingers from the chip. `bell`: the driver gave events just now.
    fn readTouch(r: *Remote, bell: bool, t: i64) void {
        const was = r.touch;
        if (!r.touch.chip(r.touch.read(), bell, t)) {
            sys.print("touch: the chip does not answer\n", .{});
            r.endTouch();
            r.touch.forget();
        }
        if (was.key != r.touch.key) {
            if (was.key) |k| r.keyEvent(.{ .sec = 0, .usec = 0, .type = 1, .code = k, .value = 0 }, t);
            if (r.touch.key) |k| r.keyEvent(.{ .sec = 0, .usec = 0, .type = 1, .code = k, .value = 1 }, t);
        } else if (std.meta.eql(was.at, r.touch.at)) return;
        r.used = t;
        r.input_at = t;
        if (!r.screen.on and was.at[1] == null and r.touch.at[1] != null) r.wakeTouch(t);
        r.fingers(t);
    }
    /// A touch of the dark display only wakes it.
    fn wakeTouch(r: *Remote, t: i64) void {
        r.wakeUp(t);
        r.endTouch();
    }

    fn buzz(r: *Remote, b: wire.Buzz, t: i64) void {
        sys.print("feedback {d}\n", .{@intFromEnum(b)});
        switch (b) {
            .fail => motor.twice(120, 100),
            .find => {
                r.wakeUp(t);
                r.endTouch();
                if (r.owner == .gamepad) gamepad.release();
                // tally ends it after 60 s. This limit is for a tally that is gone.
                r.find = .{ .until = t + 65_000_000, .next = t };
            },
            .stop => r.endFind(),
            .once => motor.pulse(20),
            .twice => motor.twice(20, 60),
            _ => {},
        }
    }
    fn stepFind(r: *Remote, t: i64) void {
        const f = if (r.find) |*f| f else return;
        r.used = t;
        if (t >= f.until) {
            r.endFind();
        } else if (t >= f.next and r.screen.on and !r.screen.light_due) {
            f.next = t + 300_000;
            f.light = !f.light;
            r.screen.beacon(f.light);
            if (f.light) motor.pulse(250);
        }
    }
    fn endFind(r: *Remote) void {
        if (r.find == null) return;
        r.find = null;
        r.dirty = true;
        if (r.screen.on) r.screen.lights(true);
    }
    /// A person has the remote. True if that ends "find me": the key or touch then does nothing more.
    fn found(r: *Remote, t: i64) bool {
        if (r.find == null) return false;
        r.endFind();
        _ = link.event(.{ .kind = .found }, t, t);
        sys.print("found\n", .{});
        return true;
    }

    fn draw(r: *Remote, t: i64) void {
        const moving = player.busy() and !r.info_on;
        const out = r.screen.begin();
        const draws = faces.draws;
        const draw_us = faces.draw_us;
        r.dirty = false;
        if (r.find != null) {
            @memset(out, 0xffff); // the picture that gives the most light
            player.dirty = false;
        } else if (r.info_on) {
            info.draw(out, r.state, link.round_trip, r.screen.rate(), update.runs, update.progress());
        } else if (player.count() == 0) {
            look.nothing(out, r.state == .gone, secure.full);
            player.dirty = false;
        } else {
            player.draw(out, t);
            if (r.state == .gone) look.gone(out);
        }
        r.screen.show(moving, faces.draws - draws, faces.draw_us - draw_us);
    }
    /// Goes to deep sleep. The time in it and before it counts for the page after the wake.
    fn deepSleep(r: *Remote) power_.Wake {
        motor.check("before deep sleep");
        const start = sys.now();
        secure.end(); // the clock stands still, and tally keeps no session that long
        const slept = r.power.sleep();
        motor.check("after deep sleep");
        const t = sys.now();
        sender.clock = 0; // set the carrier again
        if (slept.wake == .failed) return .failed;
        r.away_us += start - r.off_at + slept.seconds * 1_000_000;
        r.off_at = t; // after an alarm: 2 seconds, then deep sleep again
        r.new_session = true;
        // What came before the sleep is no sign that tally is there now.
        net.slept();
        // A finger that is on the screen at the wake does nothing until it lifts.
        _ = r.touch.chip(r.touch.read(), false, t);
        r.endTouch();
        if (slept.wake != .alarm) r.wakeUp(t);
        return slept.wake;
    }

    /// What tally sent, and the timers of the link.
    fn stepLink(r: *Remote, t: i64) void {
        const full = secure.full;
        for (0..64) |_| {
            var b: [64]u8 = undefined;
            const in = net.receive(&b) orelse break;
            switch (secure.receive(in.bytes, in.cable, sys.now())) {
                .nothing => {},
                .opened => {
                    update.opened();
                    link.hello(sys.now());
                },
                .frame => |f| if (f[0] == radio_.test_type) net.tested(f[1..], sys.now()) else if (!update.receive(f, sys.now())) link.receive(f, sys.now()),
            }
        }
        secure.step(t);
        if (t - r.used > 1_000_000 and !player.busy()) secure.prepare();
        link.step(t);
        if (secure.full != full) r.dirty = true;
        const waiting = link.busy(t) or update.waits(t);
        net.step(t, r.screen.on or r.wake_due or waiting, waiting);
        r.fds[4].fd = net.radio.fd;
        link.wait_us = if (net.onAir(t)) link_.radio_wait_us else link_.cable_wait_us;
        link.event_us = if (net.on) link_.radio_event_us else link_.cable_event_us;
        if (r.screen.on or r.wake_due) r.setState(link.state(t));
        if (link.shown != player.book) {
            player.show(link.shown, t);
            sys.print("book {d}: {d} pages, page {d}\n", .{ link.me.shown, player.count(), player.at });
        }
        if (link.buzz) |b| r.buzz(b, t);
        link.buzz = null;
    }
    /// Loads a new program while nobody uses the remote, and starts it while the display is off.
    fn stepUpdate(r: *Remote, t: i64) void {
        const quiet = update_.quiet(.{
            .touching = r.touch.down(),
            .unused_for = t - r.input_at,
            .finding = r.find != null,
            .waking = r.wake_due,
            .moving = player.busy(),
            .loading = link.loading,
            .events = link.waiting > 0,
            .infrared = sender.active(),
            .keys = keys.busy(),
            .pointer = pad.busy(),
            .app = player.isApp(),
            .dark_for = if (r.screen.on) null else t - r.off_at,
        });
        const charge = info.charge() orelse 0;
        update.step(.{
            .hello = link.hello_last != r.hello_seen,
            .display = r.screen.on,
            .linked = r.state == .ok,
            .quiet = quiet,
            .power = !r.on_battery or charge > 30,
        }, t);
        r.hello_seen = link.hello_last;
        if (quiet) if (update.seen()) |digits| {
            _ = sys.run(&.{ loader, slots.word_keep, (digits.* ++ .{0})[0..12 :0] }, environ, "");
        };
        if (!quiet or r.screen.on or t - r.off_at < 1_000_000 or t < r.later or !update.power or !update.complete() or keyDown(r.key_state)) return;
        const new = update.take() orelse return sys.print("update: the program is wrong, and comes again\n", .{});
        sys.print("update: {s}\n", .{new.sum[0..8]});
        // If the starter takes it, it ends this program here.
        const code = sys.run(&.{ loader, slots.word_load, (new.sum ++ .{0})[0..64 :0], slots.word_link }, environ, new.program);
        sys.print("update: not taken, code {d}\n", .{code});
        if (code == slots.code_later) r.later = sys.now() + 60_000_000 else update.failed = true;
    }
    /// The parts that change with the time.
    fn stepUse(r: *Remote, t: i64) void {
        r.stepFind(t);
        motor.step(t);
        sender.step(t);
        keys.step(r.state, t);
        while (keys.next()) |a| r.act(a, t);
        if (player.step(t, t - r.last)) |s| event(.hold, s, t);
        r.last = t;
        r.stepPad(t);
        // While the chip tells a finger, the driver is not necessary.
        if (r.inhibit) |fd| if (t - r.touched > 2_000_000 and !r.touch.seen()) {
            r.touched = t;
            if (r.touch.down()) {
                sys.print("touch: no signal for 2 s, cancelled\n", .{});
                r.endTouch();
                r.touch.lost(t);
                r.fingers(t);
            }
            sys.write(fd, "1");
            sys.write(fd, "0");
        };
        if (r.info_on and r.screen.on) {
            info.update(t);
            r.dirty = true;
        }
    }
    /// Reads the power source once a second, and goes to deep sleep when it is time.
    fn stepPower(r: *Remote, t: i64) void {
        if (t - r.source_at > 1_000_000) {
            r.source_at = t;
            const now_battery = r.power.onBattery();
            if (now_battery != r.on_battery) {
                r.battery_since = t;
                sys.print("power: {s}\n", .{if (now_battery) "battery" else "external"});
                motor.check("after a power change");
            }
            r.on_battery = now_battery;
            if (r.screen.on) info.battery(now_battery);
            link.status(info.charge() orelse 255, !now_battery, t);
        }
        if (r.wake_due or r.find != null or !power_.due(.{
            .battery_for = if (r.on_battery) t - r.battery_since else 0,
            .display_on = r.screen.on,
            .off_for = t - r.off_at,
            .unused_for = t - r.used,
            .key_down = !r.screen.on and keyDown(r.key_state),
            // A long cable can carry data but too little power: the remote then reports "battery".
            .touching = r.touch.down(),
            .sending = sender.active() or sender.idle_at > t,
            .retry_in = r.retry_at - t,
        })) return;
        const wake = r.deepSleep();
        r.last = sys.now();
        r.touched = r.last;
        r.source_at = 0;
        if (wake == .failed) r.retry_at = r.last + 30_000_000;
    }
    /// How long to wait for the next input, in ms. `more`: there are faces to draw.
    fn pause(r: *Remote, t: i64, more: bool) i32 {
        const most = r.pace(t, more);
        return if (r.touch.down()) @min(most, @as(i32, @intCast(@divTrunc(r.touch.wait(sys.now()) + 999, 1000)))) else most;
    }
    fn pace(r: *Remote, t: i64, more: bool) i32 {
        if (more) return 0;
        if (r.screen.on and !r.info_on and player.moving()) {
            if (r.screen.drm) return 0; // the wait for the refresh sets the pace
            // 12 ms for one frame: the panel shows about 85 frames each second.
            return @intCast(12 - std.math.clamp(@divTrunc(sys.now() - t, 1000), 0, 12));
        }
        if (sender.active() or pad.busy() or r.owner == .gamepad or gamepad.out.left > 0 or keys.busy() or link.busy(t) or secure.busy() or net.busy(t) or update.busy() or motor.more > 0 or r.wake_due) return 10;
        if (r.screen.on and player.blinks()) return 20;
        return if (r.info_on or r.find != null) 50 else 100;
    }
    fn readInputs(r: *Remote) void {
        var bell = false;
        for (r.fds[0..3], 0..) |*f, i| { // the network has its own step
            if (f.revents & 0x11 == 0) continue; // data, or the other end is closed
            var ev: [16]sys.Event = undefined;
            const got = (sys.read(f.fd, std.mem.sliceAsBytes(&ev)) orelse 0) / @sizeOf(sys.Event);
            if (got == 0) {
                f.fd = -1; // the end of a test file
                continue;
            }
            const t = sys.now();
            if (i == 2) {
                r.motionEvents(ev[0..got], t);
                continue;
            }
            r.used = t;
            r.input_at = t;
            if (i == 1) {
                r.touched = t;
                bell = true;
            }
            for (ev[0..got]) |e| {
                // Star and Home come from the touch driver too.
                if (e.type == 1 and !(i == 1 and e.code == 330)) r.keyEvent(e, t) else if (i == 1) r.touchEvent(e, t);
            }
        }
        // All events of the driver come first: they are older than what the chip has now.
        const t = sys.now();
        if (r.touch.due(bell, t)) r.readTouch(bell, t);
    }
    /// Motion wakes the display, only on battery, and ends "find me".
    fn motionEvents(r: *Remote, events: []const sys.Event, t: i64) void {
        for (events) |e| {
            if (e.type != 3 or e.code != 40 or e.value != 1) continue;
            if (r.find != null) {
                // The sensor feels the vibration too, and a moment longer.
                if (t > motor.free_at + 100_000) _ = r.found(t);
            } else if (!r.screen.on and t - r.off_at > 2_000_000) r.wakeUp(t); // not when a person puts it down
        }
    }
    fn keyEvent(r: *Remote, e: sys.Event, t: i64) void {
        if (e.value == 1 and !r.screen.on) {
            r.wakeUp(t);
            r.stepPad(t); // OK on a trackpad is a click, also for a wake
        }
        r.key(e.code, e.value, t);
        while (keys.next()) |a| r.act(a, t);
    }
    fn touchEvent(r: *Remote, e: sys.Event, t: i64) void {
        switch (e.type) {
            1 => r.touch.contact = e.value != 0,
            3 => switch (e.code) {
                0, 1 => r.touch.raw[e.code] = e.value,
                24 => r.touch.contact = e.value > 0,
                else => {},
            },
            0 => {
                r.touch.driver(t);
                if (!r.screen.on and r.touch.contact) r.wakeTouch(t);
                r.fingers(t);
            },
            else => {},
        }
    }
    /// The inputs of a test are at their end, and nothing is left to do.
    fn ended(r: *Remote) bool {
        return r.fds[0].fd < 0 and r.fds[1].fd < 0 and !player.busy() and !(r.screen.on and (r.dirty or player.dirty)) and
            !sender.active() and !keys.busy() and link.waiting == 0;
    }
};

const Arguments = struct {
    run_ms: i64,
    screen: [*:0]const u8,
    keys: [*:0]const u8,
    touch: [*:0]const u8,
    infrared: [*:0]const u8,
    idle_us: i64,
    power: power_.Power,
    own_port: u16,
    tally: [4]u8,
    port: u16,
    radio: [*:0]const u8,
    key: [:0]const u8,

    /// With TALLY_ROOT, a start by the starter in a test writes nothing outside this folder.
    var key_path: [200]u8 = undefined;
    var loader_path: [200]u8 = undefined;

    fn read(init: std.process.Init.Minimal) ?Arguments {
        const root = init.environ.getPosix(slots.env_root) orelse "";
        const key = std.fmt.bufPrintZ(&key_path, "{s}/mnt/data/tally-remote.key", .{root}) catch return null;
        loader = std.fmt.bufPrintZ(&loader_path, "{s}" ++ slots.starter, .{root}) catch return null;
        var args = init.args.iterate();
        _ = args.skip();
        // The fields of a struct literal are read in this order.
        return .{
            .run_ms = number(i64, args.next(), 0),
            .screen = args.next() orelse "/dev/fb0",
            .keys = args.next() orelse "/dev/input/event0",
            .touch = args.next() orelse "/dev/input/event2",
            .infrared = args.next() orelse "/dev/ir",
            .idle_us = number(i64, args.next(), 30_000) * 1000,
            .power = .{ .root = args.next() orelse root },
            .own_port = number(u16, args.next(), 5578),
            .tally = (std.Io.net.Ip4Address.parse(args.next() orelse "192.168.2.2", 0) catch return null).bytes,
            .port = number(u16, args.next(), 5578),
            .radio = args.next() orelse "/dev/rfspi",
            .key = args.next() orelse key,
        };
    }
    fn number(comptime T: type, s: ?[]const u8, default: T) T {
        return std.fmt.parseInt(T, s orelse return default, 10) catch default;
    }
};

/// Opens the devices. Null, with a line in the log, if one that it needs is not there.
fn open(a: Arguments) ?Remote {
    const screen = Screen.open(a.screen, a.power) orelse return missing("the screen");
    const key_fd = sys.open(a.keys, 0) orelse return missing("the keys");
    const touch_fd = sys.open(a.touch, 0) orelse return missing("the touch panel");
    sender.fd = sys.open(a.infrared, 1) orelse return missing("the infrared transmitter");
    net.cable = .open(a.own_port, a.tally, a.port);
    net.device = a.radio;
    info.power = a.power;
    motor = .{ .fd = a.power.open("/dev/drv2605", 1), .bus = a.power.open("/dev/i2c-1", 2) };
    motor.check("at the start");
    const t = sys.now();
    return .{
        .screen = screen,
        .power = a.power,
        .touch = .{
            .max = .{ absMax(touch_fd, 0, 782), absMax(touch_fd, 1, 1009) },
            .bus = motor.bus,
            .file = if (a.power.root.len > 0) a.power.open("/touch-chip", 0) else null,
        },
        .used = t,
        .input_at = t,
        .off_at = t,
        .fds = .{ .{ .fd = key_fd }, .{ .fd = touch_fd }, .{ .fd = a.power.openMotion() }, .{ .fd = net.cable.fd }, .{ .fd = net.radio.fd } },
        .key_state = sys.open(a.keys, 0o4000) orelse key_fd,
        .inhibit = a.power.open("/sys/class/input/event2/device/inhibited", 1),
        .touched = t,
        .last = t,
        .on_battery = a.power.onBattery(),
        .battery_since = t,
        .source_at = t,
        .retry_at = t,
    };
}
fn missing(what: []const u8) ?Remote {
    sys.print("cannot open {s}\n", .{what});
    return null;
}

pub fn main(init: std.process.Init.Minimal) void {
    const args = Arguments.read(init) orelse return sys.print("wrong arguments\n", .{});
    var r = open(args) orelse return;
    crash_screen = &r.screen;
    catchSignals();
    defer sender.finish();
    // A picture that stays on after the program ends looks like a freeze.
    defer r.screen.sleep();
    sys.print("start: pan={} drm={} touch 0-{d} x 0-{d}\n", .{ r.screen.can_pan, r.screen.drm, r.touch.max[0], r.touch.max[1] });
    faces.clock = sys.now;
    info.battery(r.on_battery);
    link.me.battery = info.charge() orelse 255;
    link.me.on_power = !r.on_battery;
    const start = r.last;
    key_file = args.key;
    var file: [64]u8 = undefined;
    secure.start(sys.readFile(key_file, &file));
    var name: [256]u8 = undefined;
    radio_file = std.fmt.bufPrintZ(&name, "{s}.radio", .{key_file}) catch return;
    net.on = std.mem.eql(u8, sys.readFile(radio_file, &file), "on");
    net.kept = net.on;
    link.start(sys.random(), start);
    var life: Life = .{ .on = init.environ.getPosix(slots.env_starter) != null };
    update.runs = init.environ.getPosix(slots.env_runs) orelse "";
    update.refused = init.environ.getPosix(slots.env_refused) orelse "";
    update.kept = init.environ.getPosix(slots.env_kept) orelse "";
    environ = init.environ.block.slice;
    loader = init.environ.getPosix("TALLY_LOADER") orelse loader;

    while (!r.ended()) {
        const t = sys.now();
        life.step(r.screen.frames > 0, &r.touch, t);
        if (args.run_ms > 0 and t - start > args.run_ms * 1000) break;
        if (args.run_ms < 0 and t - start > -args.run_ms * 1000) @panic("a test");
        r.stepLink(t);
        r.stepUse(t);
        r.stepUpdate(t);
        // A press runs. The limit is 10 minutes: a fault in tally must not drain the battery.
        if (r.screen.on and player.stays() and r.state == .ok and t - r.input_at < 20 * args.idle_us) r.used = t;
        // A hand holds the gamepad: a minute with no movement and no key comes first.
        if (r.owner == .gamepad and t - gamepad.moved_at < 2 * args.idle_us) r.used = t;
        if (net.test_until > t) r.used = t; // `tally radio` needs the messages of a remote that is on
        if (r.screen.on and t - r.used > args.idle_us and !sender.active() and !player.busy()) r.displayOff(t);
        r.stepPower(t);
        // Without a book, the first moment decides between two pictures.
        const undecided = player.count() == 0 and r.state == .waiting and !r.info_on;
        if (r.screen.on and (r.dirty or player.dirty) and !undecided) r.draw(t);
        const more = r.screen.on and player.prepare();
        sys.poll(&r.fds, r.pause(t, more));
        r.readInputs();
        if (r.wake_due and (keys.lates == 0 or sys.now() >= r.wake_at)) r.wakeNow();
    }
    r.screen.report("end");
}
