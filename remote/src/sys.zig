//! The few system calls the program needs, with the 32-bit time that Linux 2.6.37 knows.
const std = @import("std");
const linux = std.os.linux;

pub const Event = extern struct { sec: i32, usec: i32, type: u16, code: u16, value: i32 };
pub const PollFd = extern struct { fd: i32, events: i16 = 1, revents: i16 = 0 };

pub fn failed(rc: usize) bool { return rc > @as(usize, 0) -% 4096; }
pub fn open(path: [*:0]const u8, flags: usize) ?i32 {
    const rc = linux.syscall3(.open, @intFromPtr(path), flags, 0);
    return if (failed(rc)) null else @intCast(rc);
}
pub fn read(fd: i32, buf: []u8) ?usize {
    const rc = linux.syscall3(.read, @intCast(fd), @intFromPtr(buf.ptr), buf.len);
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
    _ = linux.syscall3(.poll, @intFromPtr(fds.ptr), fds.len, @bitCast(ms));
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
