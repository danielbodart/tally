//! Builds the program for the Harmony remote, and runs its unit tests on this computer.
//!   zig build        the program and its starter, zig-out/bin/tally-remote and tally-start
//!   zig build test   the unit tests
const std = @import("std");

pub fn build(b: *std.Build) void {
    // An ARM926EJ-S: ARMv5TE, with no floating point unit and no atomic instructions (src/kuser.zig).
    // The program needs no libc. It runs on Linux 6.18. On 2.6.37, the kernel of Logitech, it has no link (sys.secret).
    const target = b.resolveTargetQuery(.{
        .cpu_arch = .arm,
        .cpu_model = .{ .explicit = &std.Target.arm.cpu.arm926ej_s },
        .os_tag = .linux,
        .os_version_min = .{ .semver = .{ .major = 2, .minor = 6, .patch = 37 } },
        .abi = .none,
    });
    const optimize = b.option(std.builtin.OptimizeMode, "optimize", "The default is ReleaseSafe") orelse .ReleaseSafe;
    for ([_][2][]const u8{ .{ "tally-remote", "src/main.zig" }, .{ "tally-start", "src/start.zig" } }) |program| {
        b.installArtifact(b.addExecutable(.{
            .name = program[0],
            .root_module = b.createModule(.{
                .root_source_file = b.path(program[1]),
                .target = target,
                .optimize = optimize,
                .strip = true,
                .single_threaded = true,
            }),
        }));
    }

    // First: go run ./remote/tools/assets remote/src/assets/look.bin remote/tools/faces.txt remote/src/bench.vec
    const bench = b.addExecutable(.{
        .name = "bench",
        .root_module = b.createModule(.{
            .root_source_file = b.path("src/bench.zig"),
            .target = target,
            .optimize = .ReleaseSafe,
            .strip = true,
            .single_threaded = true,
        }),
    });
    bench.root_module.addAnonymousImport("faces.txt", .{ .root_source_file = b.path("tools/faces.txt") });
    b.step("bench", "Build the bench of the drawing, for the remote").dependOn(&b.addInstallArtifact(bench, .{}).step);

    const step = b.step("test", "Run the unit tests on this computer");
    for ([_][]const u8{ "scroll", "ir", "power", "info", "touch", "pad", "gamepad", "vector", "wire", "store", "link", "noise", "secure", "keys", "player", "look", "pixels", "slots", "radio", "update" }) |name| {
        const t = b.addTest(.{
            .name = name,
            .root_module = b.createModule(.{
                .root_source_file = b.path(b.fmt("src/{s}.zig", .{name})),
                .target = b.graph.host,
            }),
        });
        // The examples of the messages, which the tests of Go read too.
        t.root_module.addAnonymousImport("messages.txt", .{ .root_source_file = b.path("../internal/player/wire/testdata/messages.txt") });
        t.root_module.addAnonymousImport("frozen.txt", .{ .root_source_file = b.path("../internal/player/wire/frozen/testdata/messages.txt") });
        for ([_][]const u8{ "ascon.txt", "frames.txt", "noise.txt" }) |file| {
            t.root_module.addAnonymousImport(file, .{ .root_source_file = b.path(b.fmt("../internal/player/secure/testdata/{s}", .{file})) });
        }
        t.root_module.addAnonymousImport("radio.txt", .{ .root_source_file = b.path("../internal/radio/testdata/radio.txt") });
        step.dependOn(&b.addRunArtifact(t).step);
    }
}
