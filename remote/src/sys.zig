//! The few system calls the program needs, with the 32-bit time that Linux 2.6.37 knows.
const std = @import("std");
const linux = std.os.linux;

pub const Event = extern struct { sec: i32, usec: i32, type: u16, code: u16, value: i32 };
pub const PollFd = extern struct { fd: i32, events: i16 = 1, revents: i16 = 0 };

pub fn failed(rc: usize) bool {
    return rc > @as(usize, 0) -% 4096;
}
pub fn open(path: [*:0]const u8, flags: usize) ?i32 {
    const rc = linux.syscall3(.open, @intFromPtr(path), flags, 0);
    return if (failed(rc)) null else @intCast(rc);
}
pub fn read(fd: i32, buf: []u8) ?usize {
    const rc = linux.syscall3(.read, @intCast(fd), @intFromPtr(buf.ptr), buf.len);
    return if (failed(rc)) null else rc;
}
/// Reads from the start of a file.
pub fn readStart(fd: i32, buf: []u8) ?usize {
    const rc = linux.pread(fd, buf.ptr, buf.len, 0);
    return if (failed(rc)) null else rc;
}
pub fn close(fd: i32) void {
    _ = linux.syscall1(.close, @intCast(fd));
}
/// 0, or the error number.
pub fn writeError(fd: i32, s: []const u8) usize {
    const rc = linux.syscall3(.write, @intCast(fd), @intFromPtr(s.ptr), s.len);
    return if (failed(rc)) @as(usize, 0) -% rc else 0;
}
pub fn write(fd: i32, s: []const u8) void {
    _ = linux.syscall3(.write, @intCast(fd), @intFromPtr(s.ptr), s.len);
}
pub fn writeAll(fd: i32, s: []const u8) bool {
    return linux.syscall3(.write, @intCast(fd), @intFromPtr(s.ptr), s.len) == s.len;
}
pub fn ioctl(fd: i32, req: usize, arg: usize) bool {
    return !failed(linux.syscall3(.ioctl, @intCast(fd), req, arg));
}
/// Also true for a file that knows no ioctl: the one of a test.
pub fn control(fd: i32, req: usize, arg: usize) bool {
    const rc = linux.syscall3(.ioctl, @intCast(fd), req, arg);
    return !failed(rc) or @as(usize, 0) -% rc == @intFromEnum(linux.E.NOTTY);
}
pub fn mapShared(fd: i32, len: usize) ?[*]u16 {
    const rc = linux.syscall6(.mmap2, 0, len, 3, 1, @intCast(fd), 0);
    return if (failed(rc)) null else @ptrFromInt(rc);
}
/// Read only, through /dev/mem.
pub fn mapPhys(mem: i32, addr: u32, len: usize) ?[*]u8 {
    const rc = linux.syscall6(.mmap2, 0, len, 1, 1, @intCast(mem), addr >> 12);
    return if (failed(rc)) null else @ptrFromInt(rc);
}
pub fn unmap(p: [*]u8, len: usize) void {
    _ = linux.syscall2(.munmap, @intFromPtr(p), len);
}
pub fn freeMb(path: [*:0]const u8) ?u32 {
    var s: [11]u64 align(8) = @splat(0); // struct statfs64 of ARM: type, block size, then blocks, free, available
    if (failed(linux.syscall3(.statfs64, @intFromPtr(path), 88, @intFromPtr(&s)))) return null;
    const block = @as([*]const u32, @ptrCast(&s))[1];
    return @truncate(s[3] * block >> 20);
}
pub fn poll(fds: []PollFd, ms: i32) void {
    _ = linux.syscall3(.poll, @intFromPtr(fds.ptr), fds.len, @bitCast(@as(isize, ms)));
}
pub const I2c = extern struct { addr: u16, flags: u16 = 0, len: u16, buf: [*]u8 }; // struct i2c_msg, flag 1 reads
pub fn i2c(bus: i32, msgs: []I2c) bool {
    var a: extern struct { msgs: [*]I2c, n: u32 } = .{ .msgs = msgs.ptr, .n = msgs.len };
    return control(bus, 0x0707, @intFromPtr(&a)); // I2C_RDWR
}
/// The bytes of a small file, or none.
pub fn readFile(path: [*:0]const u8, buf: []u8) []const u8 {
    const fd = open(path, 0) orelse return buf[0..0];
    defer close(fd);
    return buf[0 .. read(fd, buf) orelse 0];
}
/// Writes a file as one change that a loss of power cannot break: a new file, then a rename. Only root can read it.
pub fn replaceFile(path: [:0]const u8, bytes: []const u8) bool {
    var b: [256]u8 = undefined;
    const new = std.fmt.bufPrintZ(&b, "{s}.new", .{path}) catch return false;
    const rc = linux.syscall3(.open, @intFromPtr(new.ptr), 0o1101, 0o600); // write, create, cut
    if (failed(rc)) return false;
    const fd: i32 = @intCast(rc);
    const written = writeAll(fd, bytes) and synced(fd);
    close(fd);
    if (!written or failed(linux.syscall2(.rename, @intFromPtr(new.ptr), @intFromPtr(path.ptr)))) return false;
    const dir = std.fmt.bufPrintZ(&b, "{s}", .{std.fs.path.dirname(path) orelse "."}) catch return false;
    const dir_fd = open(dir, 0) orelse return false;
    defer close(dir_fd);
    return synced(dir_fd);
}
fn synced(fd: i32) bool {
    return !failed(linux.syscall1(.fsync, @intCast(fd)));
}
/// A number that is different at each start.
pub fn random() u8 {
    var b = [1]u8{@truncate(@as(u64, @bitCast(now())) >> 4)};
    const fd = open("/dev/urandom", 0) orelse return b[0];
    defer close(fd);
    _ = read(fd, &b);
    return b[0];
}
/// Random bytes for a key. False while the kernel does not have enough of them, soon after its start. It needs
/// Linux 3.17: the kernel of Logitech has no getrandom, so there is no link on it.
pub fn secret(buf: []u8) bool {
    for (0..2) |_| {
        if (linux.getrandom(buf.ptr, buf.len, 1) == buf.len) return true; // it does not wait
        _ = random(); // a read of /dev/urandom makes the kernel collect more
    }
    return false;
}
/// Microseconds since the start of the system.
pub fn now() i64 {
    var ts: [2]i32 = .{ 0, 0 };
    _ = linux.syscall2(.clock_gettime, 1, @intFromPtr(&ts));
    return @as(i64, ts[0]) * 1_000_000 + @divTrunc(ts[1], 1000);
}
pub fn print(comptime fmt: []const u8, args: anytype) void {
    var buf: [256]u8 = undefined;
    write(1, std.fmt.bufPrint(&buf, fmt, args) catch return);
}

/// Frames over UDP, to and from one address.
pub const Udp = struct {
    fd: i32 = -1,
    peer: Address = undefined,

    const Address = extern struct { family: u16 = linux.AF.INET, port: [2]u8, ip: [4]u8, _: [8]u8 = @splat(0) };

    pub fn open(own_port: u16, ip: [4]u8, port: u16) Udp {
        const rc = linux.syscall3(.socket, linux.AF.INET, 2 | 0o4000, 0); // datagrams, does not wait
        if (failed(rc)) return .{};
        const own: Address = .{ .port = @bitCast(std.mem.nativeToBig(u16, own_port)), .ip = @splat(0) };
        if (failed(linux.syscall3(.bind, rc, @intFromPtr(&own), @sizeOf(Address)))) {
            print("network: port {d} is not free\n", .{own_port});
            _ = linux.syscall1(.close, rc);
            return .{};
        }
        return .{ .fd = @intCast(rc), .peer = .{ .port = @bitCast(std.mem.nativeToBig(u16, port)), .ip = ip } };
    }
    /// A frame that cannot go is as good as a lost one.
    pub fn send(context: *anyopaque, frame: []const u8) void {
        const u: *Udp = @ptrCast(@alignCast(context));
        if (u.fd < 0) return;
        _ = linux.syscall6(.sendto, @intCast(u.fd), @intFromPtr(frame.ptr), frame.len, 0, @intFromPtr(&u.peer), @sizeOf(Address));
    }
    /// The next frame that is here. Frames from another address give an empty one.
    pub fn receive(u: *Udp, buf: []u8) ?[]const u8 {
        if (u.fd < 0) return null;
        var from: Address = undefined;
        var len: u32 = @sizeOf(Address);
        const rc = linux.syscall6(.recvfrom, @intCast(u.fd), @intFromPtr(buf.ptr), buf.len, 0, @intFromPtr(&from), @intFromPtr(&len));
        if (failed(rc)) return null;
        const right = len >= 8 and std.mem.eql(u8, std.mem.asBytes(&from)[0..8], std.mem.asBytes(&u.peer)[0..8]);
        return if (right) buf[0..rc] else buf[0..0];
    }
};

/// A child that somebody waits for. radio.zig lets Linux forget the children that end, and then their exit code is gone.
const Child = struct {
    pid: usize,
    before: linux.Sigaction = undefined,

    fn start() ?Child {
        var c: Child = .{ .pid = 0 };
        const keep: linux.Sigaction = .{ .handler = .{ .handler = linux.SIG.DFL }, .mask = linux.sigemptyset(), .flags = 0 };
        _ = linux.sigaction(.CHLD, &keep, &c.before);
        c.pid = linux.fork();
        if (!failed(c.pid)) return c;
        _ = linux.sigaction(.CHLD, &c.before, null);
        return null;
    }
    /// Its exit code, or 127 if it did not end well.
    fn ended(c: Child) u32 {
        defer _ = linux.sigaction(.CHLD, &c.before, null);
        var status: u32 = 0;
        while (true) {
            const rc = linux.waitpid(@intCast(c.pid), &status, 0);
            if (rc == c.pid) return if (status & 0x7f == 0) status >> 8 & 0xff else 127;
            if (@as(usize, 0) -% rc != @intFromEnum(linux.E.INTR)) return 127;
        }
    }
};
/// The answer of a function that can crash. It runs in a child, so the crash ends only that one.
pub fn inChild(f: *const fn () bool) bool {
    const child = Child.start() orelse return false;
    if (child.pid == 0) {
        for (0..64) |fd| close(@intCast(fd)); // a crash also says nothing, and touches no device
        linux.exit_group(if (f()) 0 else 1);
    }
    return child.ended() == 0;
}
/// Runs a program with this input, and waits for its end. Gives its exit code, or 127 if it did not run or end well.
pub fn run(argv: [*:null]const ?[*:0]const u8, env: [*:null]const ?[*:0]const u8, input: []const u8) u32 {
    const child = Child.start() orelse return 127;
    if (child.pid == 0) {
        // The next version needs the network port and the screen of this one at once.
        for (3..64) |fd| close(@intCast(fd));
        var pipe: [2]i32 = undefined;
        if (failed(linux.pipe2(&pipe, .{}))) linux.exit_group(127);
        const writer = linux.fork(); // a pipe takes only 64 KB at a time
        if (failed(writer)) linux.exit_group(127);
        if (writer == 0) {
            close(pipe[0]);
            var at: usize = 0;
            while (at < input.len) {
                const rc = linux.write(pipe[1], input[at..].ptr, input.len - at);
                if (failed(rc) or rc == 0) break;
                at += rc;
            }
            linux.exit_group(0);
        }
        close(pipe[1]);
        _ = linux.dup2(pipe[0], 0);
        _ = linux.execve(argv[0].?, argv, env);
        linux.exit_group(127);
    }
    return child.ended();
}

test "the exit code of a child, also after the radio is on" {
    const yes = struct {
        fn f() bool {
            return true;
        }
    }.f;
    const ignore: linux.Sigaction = .{ .handler = .{ .handler = linux.SIG.IGN }, .mask = linux.sigemptyset(), .flags = 0 };
    _ = linux.sigaction(.CHLD, &ignore, null);
    try std.testing.expect(inChild(yes));
    try std.testing.expectEqual(3, run(&.{ "/bin/sh", "-c", "read x; exit $x" }, &.{}, "3"));
    var now_: linux.Sigaction = undefined;
    _ = linux.sigaction(.CHLD, null, &now_);
    try std.testing.expect(now_.handler.handler == linux.SIG.IGN);
}
