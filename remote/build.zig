//! Builds the program for the Harmony remote, and runs its unit tests on this computer.
//!   zig build        the program, in zig-out/bin/tally-remote
//!   zig build test   the unit tests
const std = @import("std");

pub fn build(b: *std.Build) void {
    // An ARM926EJ-S: ARMv5TE, with no floating point unit and no atomic instructions (src/kuser.zig).
    // The program needs no libc. It runs on Linux 2.6.37, the kernel of Logitech, and on 6.18.
    const target = b.resolveTargetQuery(.{
        .cpu_arch = .arm,
        .cpu_model = .{ .explicit = &std.Target.arm.cpu.arm926ej_s },
        .os_tag = .linux,
        .os_version_min = .{ .semver = .{ .major = 2, .minor = 6, .patch = 37 } },
        .abi = .none,
    });
    const exe = b.addExecutable(.{
        .name = "tally-remote",
        .root_module = b.createModule(.{
            .root_source_file = b.path("src/main.zig"),
            .target = target,
            .optimize = b.option(std.builtin.OptimizeMode, "optimize", "The default is ReleaseSafe") orelse .ReleaseSafe,
            .strip = true,
            .single_threaded = true,
        }),
    });
    b.installArtifact(exe);

    // First: go run ./remote/tools/assets remote/src/assets remote/src/bench.vec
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
    b.step("bench", "Build the bench of the drawing, for the remote").dependOn(&b.addInstallArtifact(bench, .{}).step);

    const step = b.step("test", "Run the unit tests on this computer");
    for ([_][]const u8{ "scroll", "ir", "power", "info", "pad", "ui", "vector" }) |name| {
        const t = b.addTest(.{
            .name = name,
            .root_module = b.createModule(.{
                .root_source_file = b.path(b.fmt("src/{s}.zig", .{name})),
                .target = b.graph.host,
            }),
        });
        step.dependOn(&b.addRunArtifact(t).step);
    }
}
