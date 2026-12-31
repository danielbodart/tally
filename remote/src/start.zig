//! Starts the program of the remote, and keeps the remote alive. /data/init.sh runs it after the drivers and SSH.
//! It is a file of its own: an update of the program does not touch it. slots.zig has the rules for the versions.
//!   start run                 runs the program until it gets SIGTERM
//!   start load SHA256 [link]  a new version from the input, which goes on trial at once. link: it came from tally
//!   start keep DIGITS         what tally had when it saw the version that a person loaded (slots.Kept)
//!   start use a|b             makes this version the good one, and starts it
//!   start put FILE MODE SHA256  replaces a file with the input
//!   start stop                ends `start run`
//!   start status
//! For tests, the environment gives another root (TALLY_ROOT) and shorter seconds (TALLY_SECOND_MS).
//! It writes to flash only when a version starts, becomes good or fails. All else is in /tmp, which is RAM.
const std = @import("std");
const linux = std.os.linux;
const sys = @import("sys.zig");
const slots = @import("slots.zig");
const Motor = @import("motor.zig").Motor;
const power_ = @import("power.zig");
const Power = power_.Power;
const screen = @import("screen.zig");
const Pad = @import("pad.zig").Pad;
comptime {
    _ = @import("kuser.zig");
}

fn crash(msg: []const u8, _: ?usize) noreturn {
    @setRuntimeSafety(false);
    sys.write(1, "crash of the starter: ");
    sys.write(1, msg);
    sys.write(1, "\n");
    linux.exit_group(2); // init.sh then feeds the watchdog
}
pub const panic = std.debug.FullPanic(crash);
pub const std_options: std.Options = .{ .enable_segfault_handler = false };

const run_time = 60; // seconds until a version is good, and until a version on trial must be ready
const alone_time = 300; // seconds until a version from the link must have reached tally
const silence = 20; // seconds without a sign of life
const feed_time = 5; // the watchdog restarts the remote after 60 s
const log_max = 256 * 1024;
const rest_time = 600; // seconds on battery at rest until deep sleep
const max_records = 8; // writes of the last failure to flash, for each start of the remote

var root: []const u8 = "";
var second: i64 = 1_000_000;
var environ: [:null]const ?[*:0]const u8 = &.{};

fn rooted(buf: *[256]u8, parts: []const []const u8) [:0]const u8 {
    var w: usize = 0;
    for ([_][]const []const u8{ &.{root}, parts }) |list| for (list) |p| {
        const n = @min(p.len, buf.len - 1 - w);
        @memcpy(buf[w..][0..n], p[0..n]);
        w += n;
    };
    buf[w] = 0;
    return buf[0..w :0];
}
/// Flags of open(2): 1 write, 2 read and write, then create, empty, append, not for a child.
const create = 0o100;
const empty = 0o1000;
const append = 0o2000;
const own = 0o2000000;
fn openAt(parts: []const []const u8, flags: usize, mode: usize) ?i32 {
    var b: [256]u8 = undefined;
    const rc = linux.syscall3(.open, @intFromPtr(rooted(&b, parts).ptr), flags | own, mode);
    return if (sys.failed(rc)) null else @intCast(rc);
}

/// The files of the slots. The paths are relative to `dir`.
const Disk = struct {
    dir: []const u8 = "/data/tally/",

    pub fn write(d: Disk, path: []const u8, data: []const u8, mode: u32) bool {
        const fd = openAt(&.{ d.dir, path }, 1 | create | empty, mode) orelse return false;
        defer sys.close(fd);
        var at: usize = 0;
        while (at < data.len) {
            const rc = linux.write(fd, data[at..].ptr, data.len - at);
            if (sys.failed(rc) or rc == 0) return false;
            at += rc;
        }
        return !sys.failed(linux.syscall2(.fchmod, @intCast(fd), mode)) and !sys.failed(linux.fsync(fd));
    }
    pub fn rename(d: Disk, from: []const u8, to: []const u8) bool {
        var a: [256]u8 = undefined;
        var b: [256]u8 = undefined;
        return !sys.failed(linux.rename(rooted(&a, &.{ d.dir, from }), rooted(&b, &.{ d.dir, to })));
    }
    /// Of the directory that has the file.
    pub fn syncDir(d: Disk, path: []const u8) bool {
        var b: [256]u8 = undefined;
        const all = rooted(&b, &.{ d.dir, path });
        const end = std.mem.lastIndexOfScalar(u8, all, '/') orelse return false;
        b[end] = 0;
        const rc = linux.syscall3(.open, @intFromPtr(&b), own, 0);
        if (sys.failed(rc)) return false;
        defer sys.close(@intCast(rc));
        return !sys.failed(linux.fsync(@intCast(rc)));
    }
    pub fn remove(d: Disk, path: []const u8) void {
        var b: [256]u8 = undefined;
        _ = linux.unlink(rooted(&b, &.{ d.dir, path }));
    }
    pub fn read(d: Disk, path: []const u8, buf: []u8) ?[]const u8 {
        const fd = openAt(&.{ d.dir, path }, 0, 0) orelse return null;
        defer sys.close(fd);
        return buf[0 .. sys.read(fd, buf) orelse return null];
    }
    pub fn sum(d: Disk, path: []const u8) ?slots.Sum {
        const fd = openAt(&.{ d.dir, path }, 0, 0) orelse return null;
        defer sys.close(fd);
        var h = std.crypto.hash.sha2.Sha256.init(.{});
        while (true) {
            const n = sys.read(fd, &chunk) orelse return null;
            if (n == 0) break;
            h.update(chunk[0..n]);
        }
        return std.fmt.bytesToHex(h.finalResult(), .lower);
    }
    fn makeDir(d: Disk, path: []const u8) void {
        var b: [256]u8 = undefined;
        if (!sys.failed(linux.mkdir(rooted(&b, &.{ d.dir, path }), 0o755))) _ = d.syncDir(path);
    }
};
const disk: Disk = .{};
var chunk: [64 * 1024]u8 = undefined;

/// The log in RAM: at most two files of 256 KB. It has the output of the program too.
const Log = struct {
    fd: i32 = -1,
    size: usize = 0,

    fn write(l: *Log, s: []const u8) void {
        if (l.fd < 0 or l.size + s.len > log_max) {
            if (l.fd >= 0) sys.close(l.fd);
            var a: [256]u8 = undefined;
            var b: [256]u8 = undefined;
            _ = linux.rename(rooted(&a, &.{"/tmp/tally/log"}), rooted(&b, &.{"/tmp/tally/log.1"}));
            l.fd = openAt(&.{"/tmp/tally/log"}, 1 | create | append, 0o644) orelse -1;
            l.size = 0;
        }
        if (l.fd >= 0) sys.write(l.fd, s);
        l.size += s.len;
    }
    fn line(l: *Log, comptime fmt: []const u8, args: anytype) void {
        var b: [400]u8 = undefined;
        l.write(std.fmt.bufPrint(&b, "starter, {d} s: " ++ fmt ++ "\n", .{@divTrunc(sys.now(), 1_000_000)} ++ args) catch return);
    }
};
var log: Log = .{};

/// The driver of this chip knows no stop and no other time than 60 s, and it has no code for a deep sleep. In deep
/// sleep the oscillator stops, and so does the counter. After the wake it goes on where it was. So the
/// starter only feeds, and a hang on the way in or out of deep sleep also ends in a restart.
/// While another program has it (the one of BusyBox), nothing is to do.
const Watchdog = struct {
    fd: ?i32 = null,
    at: i64 = 0,

    fn feed(w: *Watchdog) void {
        const t = sys.now();
        if (w.at != 0 and t - w.at < feed_time * second) return;
        w.at = t;
        if (w.fd == null) {
            w.fd = openAt(&.{"/dev/watchdog"}, 1, 0);
            if (w.fd != null) log.line("the watchdog is on", .{});
        }
        if (w.fd) |fd| sys.write(fd, "\x00");
    }
};
var watchdog: Watchdog = .{};

var stop_asked = false;
var again_asked = false;
fn onSignal(signal: linux.SIG) callconv(.c) void {
    const flag: *volatile bool = if (signal == .USR1) &again_asked else &stop_asked;
    flag.* = true;
}
fn asked() bool {
    return @as(*volatile bool, &stop_asked).* or @as(*volatile bool, &again_asked).*;
}
/// Waits, but not after a signal.
fn wait(fds: []sys.PollFd, us: i64) void {
    for (fds) |*f| f.revents = 0;
    sys.poll(fds, @intCast(@max(@divTrunc(us, 1000), 1)));
}

/// Whether the touch chip answered a question before the trial. The program asks the same one. It needs no finger.
var chip = false;
fn askChip() void {
    chip = false;
    const power: Power = .{ .root = root };
    const bus = power.open("/dev/i2c-1", 2) orelse return;
    defer sys.close(bus);
    chip = for (0..5) |_| {
        if (Pad.report(bus) != null) break true;
        sys.poll(&.{}, 20);
    } else false;
}

/// No light, no picture and no vibration stays from a program that ended.
fn dark() void {
    for (screen.light_paths) |path| {
        const fd = openAt(&.{path}, 1, 0) orelse continue;
        sys.write(fd, "0");
        sys.close(fd);
    }
    if (openAt(&.{"/dev/fb0"}, 2, 0)) |fd| {
        screen.blank(fd, true);
        sys.close(fd);
    }
    const power: Power = .{ .root = root };
    if (power.open("/dev/i2c-1", 2)) |bus| {
        var motor: Motor = .{ .fd = null, .bus = bus };
        motor.stop();
        sys.close(bus);
    }
}

/// The last line of the output, or the line of a crash.
const LastLine = struct {
    buf: [160]u8 = undefined,
    len: usize = 0,
    new: bool = false, // the next byte starts a line
    kept: bool = false,

    fn add(l: *LastLine, s: []const u8) void {
        for (s) |c| {
            if (c == '\n') {
                l.new = true;
                if (std.mem.startsWith(u8, l.buf[0..l.len], "crash: ")) l.kept = true;
                continue;
            }
            if (l.kept) return;
            if (l.new) l.len = 0;
            l.new = false;
            if (l.len < l.buf.len) {
                l.buf[l.len] = c;
                l.len += 1;
            }
        }
    }
};

const End = struct { why: []const u8, code: ?u32 = null, hopeless: bool = false, alone: bool = false };

const Child = struct {
    pid: i32,
    out: [1]sys.PollFd,
    last: LastLine = .{},
    started: i64,
    life: i64,
    is_ready: bool = false,
    is_linked: bool = false,
    gone: bool = false,

    fn start(slot: slots.Slot) ?Child {
        var b: [256]u8 = undefined;
        const path = rooted(&b, &.{ disk.dir, slot.program() });
        var env: [256:null]?[*:0]const u8 = @splat(null);
        env[0] = slots.env_starter ++ "=1";
        var runs: [100]u8 = undefined;
        var refused: [100]u8 = undefined;
        var kept: [100]u8 = undefined;
        var given: usize = 1;
        if (slots.wanted(disk, slot)) |sum| {
            env[given] = std.fmt.bufPrintZ(&runs, slots.env_runs ++ "={s}", .{&sum}) catch unreachable;
            given += 1;
            if (slots.Kept.read(disk)) |k| if (std.mem.eql(u8, &k.sum, &sum)) {
                env[given] = std.fmt.bufPrintZ(&kept, slots.env_kept ++ "={s}", .{&k.tally}) catch unreachable;
                given += 1;
            };
        }
        if (slots.Refused.read(disk)) |r| if (r.times >= slots.max_refused) {
            env[given] = std.fmt.bufPrintZ(&refused, slots.env_refused ++ "={s}", .{&r.sum}) catch unreachable;
            given += 1;
        };
        const n = @min(environ.len, env.len - given);
        @memcpy(env[given..][0..n], environ[0..n]);
        const argv = [_:null]?[*:0]const u8{path.ptr};
        var pipe: [2]i32 = undefined;
        if (sys.failed(linux.pipe2(&pipe, .{ .CLOEXEC = true }))) return null;
        const rc = linux.fork();
        if (rc == 0) {
            _ = linux.setsid();
            _ = linux.prctl(1, @intFromEnum(linux.SIG.KILL), 0, 0, 0); // PR_SET_PDEATHSIG: it does not stay alone
            const null_fd = sys.open("/dev/null", 0) orelse 0;
            _ = linux.dup2(null_fd, 0);
            _ = linux.dup2(pipe[1], 1);
            _ = linux.dup2(pipe[1], 2);
            const err = linux.execve(path, &argv, &env);
            sys.print("cannot start the program, error {d}\n", .{@as(usize, 0) -% err});
            linux.exit_group(127);
        }
        sys.close(pipe[1]);
        if (sys.failed(rc)) {
            sys.close(pipe[0]);
            return null;
        }
        const t = sys.now();
        return .{ .pid = @intCast(rc), .out = .{.{ .fd = pipe[0] }}, .started = t, .life = t };
    }
    /// The output: signs of life, and lines for the log. Not more than a full pipe (64 KB) for each call: a program
    /// that writes without pause must not stop the starter.
    fn read(c: *Child) void {
        for (0..17) |_| {
            if (c.out[0].revents & 0x11 == 0) return;
            var b: [4096]u8 = undefined;
            const got = sys.read(c.out[0].fd, &b) orelse 0;
            if (got == 0) return c.close();
            var text: usize = 0;
            for (b[0..got]) |x| switch (x) {
                slots.alive => c.life = sys.now(),
                slots.ready => c.is_ready = true,
                slots.linked => c.is_linked = true,
                else => {
                    b[text] = x;
                    text += 1;
                },
            };
            if (text > 0) log.write(b[0..text]);
            c.last.add(b[0..text]);
            c.out[0].revents = 0;
            sys.poll(&c.out, 0);
        }
    }
    fn close(c: *Child) void {
        if (c.out[0].fd >= 0) sys.close(c.out[0].fd);
        c.out[0].fd = -1;
        c.out[0].revents = 0;
    }
    /// The status, if it ended.
    fn status(c: *Child) ?u32 {
        var s: u32 = 0;
        if (linux.waitpid(c.pid, &s, 1) != @as(usize, @intCast(c.pid))) return null; // WNOHANG
        c.gone = true;
        wait(&c.out, 1000); // what it wrote last
        c.read();
        c.close();
        return s;
    }
    /// False: it does not end, because the kernel holds it.
    fn kill(c: *Child) bool {
        _ = linux.kill(-c.pid, .KILL);
        _ = linux.kill(c.pid, .KILL);
        const t = sys.now();
        while (c.status() == null) {
            if (sys.now() - t > 10 * second) return false;
            sys.poll(&.{}, 10);
        }
        return true;
    }
    /// Until it ends or must end. Null: a signal asked for that.
    fn watch(c: *Child, keeper: *slots.Keeper) ?End {
        var good = false;
        while (!asked()) {
            wait(&c.out, @divTrunc(second, 2));
            c.read();
            if (c.status()) |s| return .{ .why = "it ended", .code = s };
            const t = sys.now();
            if (t - c.life > silence * second) return .{ .why = "it hangs" };
            watchdog.feed();
            if (good or t - c.started < run_time * second) continue;
            // The touch chip can fail later: that is no reason to stop a version that was good.
            // A silent touch chip is no fault of the version, if it was silent before.
            if (keeper.trial and !c.is_ready and chip) return .{ .why = "the screen or the touch chip does not work with it", .hopeless = true };
            if (keeper.trial and keeper.s.link and !c.is_linked) {
                if (t - c.started > alone_time * second) return .{ .why = "it does not reach tally", .alone = true };
                continue; // it is not good, so its start still counts
            }
            good = true;
            const trial = keeper.trial;
            keeper.good(disk);
            if (trial) log.line("version {s} is good", .{@tagName(keeper.slot)});
        }
        return null;
    }
};

/// The status of wait4 in words.
fn codeText(status_: ?u32, buf: *[40]u8) []const u8 {
    const s = status_ orelse return "";
    const n = s & 0x7f;
    if (n == 0) return std.fmt.bufPrint(buf, ", with exit code {d}", .{s >> 8 & 0xff}) catch "";
    return std.fmt.bufPrint(buf, ", by signal {d} ({s})", .{ n, std.enums.tagName(linux.SIG, @enumFromInt(n)) orelse "?" }) catch "";
}

var records: u8 = 0;
fn record(k: slots.Keeper, end: End, last: []const u8, seconds: i64) void {
    var b: [400]u8 = undefined;
    var c: [40]u8 = undefined;
    const text = std.fmt.bufPrint(&b, "version {s}{s}, {d} s after the start of the remote: {s} after {d} s{s}. {s}\n", .{ @tagName(k.slot), if (k.trial) " on trial" else "", @divTrunc(sys.now(), 1_000_000), end.why, seconds, codeText(end.code, &c), last }) catch return;
    log.line("{s}", .{text[0 .. text.len - 1]});
    if (records >= max_records) return;
    records += 1;
    _ = slots.save(disk, "failure", text, 0o644);
}

/// What the starter does now, for `status`.
fn tell(what: []const u8, slot: []const u8) void {
    const fd = openAt(&.{"/tmp/tally/now"}, 1 | create | empty, 0o644) orelse return;
    defer sys.close(fd);
    var b: [32]u8 = undefined;
    sys.write(fd, std.fmt.bufPrint(&b, "{s}{s}\n", .{ what, slot }) catch "");
}

/// Nothing runs. On USB power the remote stays on for SSH. On battery it goes to deep sleep after 10 minutes, and
/// again soon after a wake by motion or by the alarm. The return is for one more try: a key ended the sleep.
fn rest() void {
    log.line("no version works. The remote only waits for SSH", .{});
    tell("rests", "");
    dark();
    const power: Power = .{ .root = root };
    var sleep_at = sys.now() + rest_time * second;
    while (!asked()) {
        watchdog.feed();
        wait(&.{}, second);
        if (!power.onBattery()) {
            sleep_at = sys.now() + rest_time * second;
        } else if (sys.now() >= sleep_at) {
            const slept = power.sleep();
            log.line("deep sleep for {d} s, its end: {s}", .{ slept.seconds, @tagName(slept.wake) });
            if (slept.wake == .key) return;
            sleep_at = sys.now() + @as(i64, if (slept.wake == .failed) 60 else power_.sure_seconds) * second;
        }
    }
}

fn run() u8 {
    var b: [256]u8 = undefined;
    _ = linux.mkdir(rooted(&b, &.{"/tmp/tally"}), 0o755);
    const lock = openAt(&.{"/tmp/tally/pid"}, 2 | create, 0o644) orelse return 1;
    if (sys.failed(linux.syscall2(.flock, @intCast(lock), 6))) { // exclusive, does not wait
        sys.print("the starter runs already\n", .{});
        return 1;
    }
    _ = linux.ftruncate(lock, 0);
    var n: [16]u8 = undefined;
    sys.write(lock, std.fmt.bufPrint(&n, "{d}\n", .{linux.getpid()}) catch "");
    const action: linux.Sigaction = .{ .handler = .{ .handler = onSignal }, .mask = linux.sigemptyset(), .flags = 0 };
    for ([_]linux.SIG{ .TERM, .INT, .USR1 }) |s| _ = linux.sigaction(s, &action, null);

    var keeper: slots.Keeper = .{ .s = slots.read(disk) };
    while (true) {
        if (@as(*volatile bool, &stop_asked).*) return 0;
        if (@as(*volatile bool, &again_asked).*) {
            again_asked = false;
            keeper = .{ .s = slots.read(disk) };
        }
        watchdog.feed();
        // Not between two starts of one trial: this version can have stopped the chip.
        if (!keeper.trial) askChip();
        const slot = keeper.next(disk) orelse {
            rest();
            keeper.once();
            continue;
        };
        log.line("start of version {s}{s}", .{ @tagName(slot), if (keeper.trial) ", on trial" else "" });
        tell("runs ", @tagName(slot));
        var child = Child.start(slot) orelse {
            keeper.ended();
            wait(&.{}, second);
            continue;
        };
        const end = child.watch(&keeper);
        const seconds = @divTrunc(sys.now() - child.started, second);
        // First the note, because a program that does not end can take the remote with it.
        if (end) |e| {
            if (e.code == null) child.last.kept = true;
            record(keeper, e, child.last.buf[0..child.last.len], seconds);
            if (e.alone) keeper.alone() else if (e.hopeless) keeper.hopeless() else keeper.ended();
        }
        if (!child.gone and !child.kill()) {
            log.line("the program does not end: the watchdog restarts the remote", .{});
            while (true) sys.poll(&.{}, 1000);
        }
        dark();
        // Also after a new version came: the old one can still be in a write to the radio, which only one program can use.
        if (!@as(*volatile bool, &stop_asked).*) wait(&.{}, second);
    }
}

/// The process of `start run`, if there is one.
fn runner() ?i32 {
    const fd = openAt(&.{"/tmp/tally/pid"}, 2, 0) orelse return null;
    defer sys.close(fd);
    if (!sys.failed(linux.syscall2(.flock, @intCast(fd), 6))) return null;
    var b: [16]u8 = undefined;
    const pid = std.fmt.parseInt(i32, std.mem.trimEnd(u8, b[0 .. sys.read(fd, &b) orelse 0], "\n"), 10) catch return null;
    return if (pid > 1) pid else null;
}
fn startAgain() void {
    if (runner()) |pid| _ = linux.kill(pid, .USR1);
}
fn stop() u8 {
    const pid = runner() orelse return 0;
    _ = linux.kill(pid, .TERM);
    for (0..150) |_| {
        if (runner() == null) return 0;
        sys.poll(&.{}, 100);
    }
    return say(slots.code_not_taken, "the starter does not end");
}
fn say(code: u8, text: []const u8) u8 {
    sys.print("{s}\n", .{text});
    return code;
}

var input: [8 * 1024 * 1024]u8 = @splat(0);
fn readInput() ?[]const u8 {
    var n: usize = 0;
    while (n < input.len) {
        const got = sys.read(0, input[n..]) orelse return null;
        if (got == 0) return input[0..n];
        n += got;
    }
    return null;
}
fn sumArg(s: []const u8) ?slots.Sum {
    return if (s.len == 64) s[0..64].* else null;
}

fn load(want: slots.Sum, link: bool) u8 {
    const program = readInput() orelse return say(slots.code_not_taken, "no program, or it is too large");
    disk.makeDir("a");
    disk.makeDir("b");
    const on_trial = slots.read(disk).trial != null;
    switch (slots.load(disk, program, want, link)) {
        .later => return say(slots.code_later, "there is no good version yet, so this one must wait"),
        .wrong_sum => return say(slots.code_not_taken, "the checksum is wrong. Nothing changed"),
        .not_written => return say(slots.code_not_taken, "the flash did not take it. The good version stays"),
        .same => {
            if (on_trial and !link) startAgain();
            return say(slots.code_done, "this is the good version already");
        },
        .trial => {},
    }
    startAgain();
    return say(slots.code_done, "loaded. It is on trial");
}
fn keep(digits: []const u8) u8 {
    var k = slots.Kept.read(disk) orelse return 1;
    if (digits.len != k.tally.len) return 1;
    k.tally = digits[0..k.tally.len].*;
    return if (k.write(disk)) say(slots.code_done, "noted what tally has") else 1;
}
fn use(slot: slots.Slot) u8 {
    const used = slots.use(disk, slot);
    switch (used) {
        .not_there => return say(slots.code_not_taken, "this version is not there, or damaged. Nothing changed"),
        .not_written => return say(slots.code_not_taken, "the flash did not take it"),
        .good, .trial => startAgain(),
    }
    return say(slots.code_done, if (used == .trial) "this version is on trial. If it fails, the last one comes back" else "this version is the good one now");
}
fn put(path: []const u8, mode: []const u8, want: slots.Sum) u8 {
    const data = readInput() orelse return say(slots.code_not_taken, "no input");
    if (!std.mem.eql(u8, &slots.sumOf(data), &want)) return say(slots.code_not_taken, "the checksum is wrong. Nothing changed");
    var b: [160]u8 = undefined;
    const name = std.fmt.bufPrintZ(&b, "{s}", .{path}) catch return 1;
    const here: Disk = .{ .dir = "" };
    const right = slots.save(here, name, data, std.fmt.parseInt(u32, mode, 8) catch return say(slots.code_not_taken, "the mode is wrong"));
    if (!right or !std.mem.eql(u8, &(here.sum(name) orelse return 1), &want)) return say(slots.code_not_taken, "the flash did not take it");
    return say(slots.code_done, "written");
}
fn readNow(buf: []u8) []const u8 {
    const fd = openAt(&.{"/tmp/tally/now"}, 0, 0) orelse return "";
    defer sys.close(fd);
    return buf[0 .. sys.read(fd, buf) orelse 0];
}
fn status() u8 {
    var b: [80]u8 = undefined;
    const known = if (disk.read("state", &b)) |text| slots.State.parse(text) != null else false;
    const s = slots.read(disk);
    if (runner()) |pid| sys.print("starter: runs, process {d}\n", .{pid}) else sys.print("starter: does not run\n", .{});
    var now: [32]u8 = undefined;
    if (runner() != null) sys.print("now: {s}\n", .{std.mem.trimEnd(u8, readNow(&now), "\n")});
    if (!known) sys.print("state: not there, or damaged\n", .{});
    for ([_]slots.Slot{ .a, .b }) |slot| {
        const word = if (s.good == slot) "good" else if (s.trial == slot) "on trial" else "spare";
        const sum = slots.wanted(disk, slot) orelse {
            sys.print("{s}: empty\n", .{@tagName(slot)});
            continue;
        };
        sys.print("{s}: {s}, {s}\n", .{ @tagName(slot), if (slots.valid(disk, slot)) word else "damaged", sum });
    }
    sys.print("starts without a minute of good work: {d}\n", .{s.tries});
    if (slots.Refused.read(disk)) |r| {
        sys.print("refused: {s}, ", .{&r.sum});
        if (r.times == slots.left) sys.print("a person left it\n", .{}) else sys.print("it failed here\n", .{});
    }
    var text: [400]u8 = undefined;
    sys.print("last failure: ", .{});
    sys.write(1, disk.read("failure", &text) orelse "none\n");
    return 0;
}

pub fn main(init: std.process.Init.Minimal) u8 {
    environ = init.environ.block.slice;
    root = init.environ.getPosix(slots.env_root) orelse "";
    if (init.environ.getPosix("TALLY_SECOND_MS")) |ms| second = 1000 * (std.fmt.parseInt(i64, ms, 10) catch 1000);
    var it = init.args.iterate();
    _ = it.skip();
    var a: [4][]const u8 = @splat("");
    for (&a) |*x| x.* = it.next() orelse break;
    const is = struct {
        fn f(x: []const u8, y: []const u8) bool {
            return std.mem.eql(u8, x, y);
        }
    }.f;
    if (is(a[0], "run")) return run();
    if (is(a[0], "stop")) return stop();
    if (is(a[0], "status")) return status();
    if (is(a[0], slots.word_load)) if (sumArg(a[1])) |s| return load(s, is(a[2], slots.word_link));
    if (is(a[0], slots.word_keep)) return keep(a[1]);
    if (is(a[0], "use")) if (slots.Slot.of(a[1])) |s| return use(s);
    if (is(a[0], "put")) if (sumArg(a[3])) |s| return put(a[1], a[2], s);
    return say(2, "start run | stop | status | load SHA256 [link] | keep DIGITS | use a|b | put FILE MODE SHA256");
}
