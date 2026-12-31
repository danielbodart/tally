//! The two versions of the program on the flash of the remote, and the rules that choose one. No input and output
//! here: `disk` is start.zig's Disk, or a fake one that loses its power (the tests).
//! In /data/tally: a/program and a/sha256, the same in b, the state, "refused": a version that did not work here,
//! and "kept": a version that a person loaded.
//! A file changes in this order: write FILE.new, fsync, rename, fsync of the directory. So a power cut leaves the old
//! file or the new one. The state names a slot only when all of the slot is on the flash.
const std = @import("std");

// What the program and the starter say to each other. The starter stays on the remote for years, and the program
// changes. So this never changes: the test "the interface that never changes" has it a second time.

/// What the program writes on its output for the starter, between the lines of the log.
pub const alive = 0;
pub const ready = 1;
/// tally gave a piece of a program, so the program can take the next version over the link.
pub const linked = 2;
/// The names in its environment. The first one is there with each starter.
pub const env_starter = "TALLY_STARTER";
/// The checksums of the version that runs, and of a version that did not work here.
pub const env_runs = "TALLY_RUNS";
pub const env_refused = "TALLY_REFUSED";
/// For a version that a person loaded: what tally had when it saw this version first, or `Kept.not_seen`.
pub const env_kept = "TALLY_KEPT";
/// All files of tally are under this folder. "" on the remote, and another one in a test.
pub const env_root = "TALLY_ROOT";
/// The file of the starter. The program runs it: "load SHA256 link" with the program on its input, and "keep DIGITS".
pub const starter = "/data/tally/start";
pub const word_load = "load";
pub const word_link = "link";
pub const word_keep = "keep";
/// The answers of the starter.
pub const code_done = 0;
pub const code_not_taken = 1;
pub const code_later = 3; // it is not the time for a new version

pub const max_tries = 3; // starts of a version on trial that did not become good
pub const max_fails = 5; // starts of a version with no other one behind it, then it rests
/// Failures of a version until it is refused for good. A person who restarts the remote, or a tally that is off, looks
/// like a failure. So one is not enough. After each one, the good version runs. Only when that one has a link, the next
/// trial can come.
pub const max_refused = 3;
/// In place of the failures: a person chose the other version. tally must not send this one again at once.
pub const left = max_refused + 1;

pub const Slot = enum {
    a,
    b,
    pub fn other(s: Slot) Slot {
        return if (s == .a) .b else .a;
    }
    pub fn program(s: Slot) [:0]const u8 {
        return if (s == .a) "a/program" else "b/program";
    }
    pub fn sum(s: Slot) [:0]const u8 {
        return if (s == .a) "a/sha256" else "b/sha256";
    }
    pub fn of(name: []const u8) ?Slot {
        return std.meta.stringToEnum(Slot, name);
    }
};
pub const Sum = [64]u8; // SHA-256 in hexadecimal digits

pub const State = struct {
    good: ?Slot = null,
    trial: ?Slot = null,
    /// Starts of the trial, or starts of the remote with the good version, since a version was good.
    tries: u8 = 0,
    /// The trial came over the link to tally. So it must also reach tally, before it is good.
    link: bool = false,

    fn name(s: ?Slot) []const u8 {
        return if (s) |x| @tagName(x) else "-";
    }
    pub fn format(s: State, buf: *[64]u8) []const u8 {
        const text = std.fmt.bufPrint(buf, "good {s} trial {s} tries {d} {s}", .{ name(s.good), name(s.trial), s.tries, if (s.link) "link " else "" }) catch unreachable;
        const crc = std.fmt.bufPrint(buf[text.len..], "{x:0>8}\n", .{std.hash.Crc32.hash(text)}) catch unreachable;
        return buf[0 .. text.len + crc.len];
    }
    /// Null for any other text than that of `format`.
    pub fn parse(text: []const u8) ?State {
        var words = std.mem.tokenizeScalar(u8, text, ' ');
        var w: [6][]const u8 = undefined;
        for (&w) |*x| x.* = words.next() orelse return null;
        const s: State = .{ .good = Slot.of(w[1]), .trial = Slot.of(w[3]), .tries = std.fmt.parseInt(u8, w[5], 10) catch return null, .link = std.mem.eql(u8, words.next() orelse "", "link") };
        var buf: [64]u8 = undefined;
        return if (std.mem.eql(u8, s.format(&buf), text)) s else null;
    }
};

/// Replaces a file. False: the old file is still there, or the new one is not surely on the flash.
pub fn save(disk: anytype, path: [:0]const u8, data: []const u8, mode: u32) bool {
    var b: [160]u8 = undefined;
    const new = std.fmt.bufPrintZ(&b, "{s}.new", .{path}) catch return false;
    if (disk.write(new, data, mode) and disk.rename(new, path)) return disk.syncDir(path);
    disk.remove(new);
    return false;
}
pub fn saveState(disk: anytype, s: State) bool {
    var b: [64]u8 = undefined;
    return save(disk, "state", s.format(&b), 0o644);
}
pub fn sumOf(data: []const u8) Sum {
    var d: [32]u8 = undefined;
    std.crypto.hash.sha2.Sha256.hash(data, &d, .{});
    return std.fmt.bytesToHex(d, .lower);
}
/// The checksum in the file of the slot.
pub fn wanted(disk: anytype, s: Slot) ?Sum {
    var b: [80]u8 = undefined;
    const text = disk.read(s.sum(), &b) orelse return null;
    return if (text.len >= 64) text[0..64].* else null;
}
pub fn valid(disk: anytype, s: Slot) bool {
    const want = wanted(disk, s) orelse return false;
    const got: Sum = disk.sum(s.program()) orelse return false;
    return std.mem.eql(u8, &want, &got);
}
/// The state on the flash. If it is lost or damaged, the first slot that is whole is the good one.
pub fn read(disk: anytype) State {
    var b: [80]u8 = undefined;
    if (disk.read("state", &b)) |text| if (State.parse(text)) |s| return s;
    for ([_]Slot{ .a, .b }) |s| if (valid(disk, s)) return .{ .good = s };
    return .{};
}

/// A version that did not work here, and how many times.
pub const Refused = struct {
    sum: Sum,
    times: u8,

    pub fn read(disk: anytype) ?Refused {
        var b: [80]u8 = undefined;
        const text = disk.read("refused", &b) orelse return null;
        if (text.len != 67 or text[64] != ' ') return null;
        return .{ .sum = text[0..64].*, .times = std.fmt.parseInt(u8, text[65..66], 10) catch return null };
    }
    /// The version in the slot failed here. One that a person left did not.
    pub fn failed(disk: anytype, s: Slot) bool {
        const r = Refused.of(disk, s) orelse return false;
        return r.times <= max_refused;
    }
    fn of(disk: anytype, s: Slot) ?Refused {
        const r = Refused.read(disk) orelse return null;
        return if (std.mem.eql(u8, &r.sum, &(wanted(disk, s) orelse return null))) r else null;
    }
    /// Notes the version in the slot. It is refused for good at max_refused. False: the flash did not take it.
    pub fn add(disk: anytype, s: Slot, times: u8) bool {
        const sum = wanted(disk, s) orelse return false;
        const before = if (Refused.of(disk, s)) |r| r.times else 0;
        const all: u8 = if (times == left) left else @min((if (before == left) 0 else before) + times, max_refused);
        if (all == before) return true;
        var b: [80]u8 = undefined;
        const text = std.fmt.bufPrint(&b, "{s} {d}\n", .{ &sum, all }) catch return false;
        return save(disk, "refused", text, 0o644);
    }
};

/// A person loaded this version. It stays while tally has the same program as at that time. So a release of tally does
/// not replace the build of a developer at once, and the next release still comes.
pub const Kept = struct {
    sum: Sum,
    /// The first digits of the checksum of the program that tally had, or 0 if that was this version.
    tally: [12]u8,

    pub const not_seen = "------------";

    pub fn read(disk: anytype) ?Kept {
        var b: [80]u8 = undefined;
        const text = disk.read("kept", &b) orelse return null;
        if (text.len != 78 or text[64] != ' ') return null;
        return .{ .sum = text[0..64].*, .tally = text[65..77].* };
    }
    pub fn write(k: Kept, disk: anytype) bool {
        var b: [80]u8 = undefined;
        return save(disk, "kept", std.fmt.bufPrint(&b, "{s} {s}\n", .{ &k.sum, &k.tally }) catch return false, 0o644);
    }
};

pub const Loaded = enum { trial, same, wrong_sum, not_written, later };
/// Puts a new version in the slot that is not good, and on trial. `link`: it came over the link to tally.
pub fn load(disk: anytype, program: []const u8, want: Sum, link: bool) Loaded {
    if (!std.mem.eql(u8, &sumOf(program), &want)) return .wrong_sum;
    var s = read(disk);
    // Over the link comes a new version only from a good one. Else there would be nothing to go back to.
    if (link and (s.trial != null or !valid(disk, s.good orelse return .later))) return .later;
    if (s.good) |g| if (std.mem.eql(u8, &(wanted(disk, g) orelse @as(Sum, @splat(0))), &want) and valid(disk, g)) {
        if (link) return .same;
        // A person wants this one, and not the one on trial.
        if (s.trial != null and !saveState(disk, .{ .good = g })) return .not_written;
        return if ((Kept{ .sum = want, .tally = Kept.not_seen.* }).write(disk)) .same else .not_written;
    };
    const spare = if (s.good) |g| g.other() else .a;
    if (s.trial != null) { // no state may name a slot that changes
        s = .{ .good = s.good };
        if (!saveState(disk, s)) return .not_written;
    }
    // After a trial that failed, the version is still there.
    const there = std.mem.eql(u8, &(wanted(disk, spare) orelse @as(Sum, @splat(0))), &want) and valid(disk, spare);
    if (!there and (!save(disk, spare.program(), program, 0o755) or !save(disk, spare.sum(), &want, 0o644) or !valid(disk, spare))) return .not_written;
    if (!link and !(Kept{ .sum = want, .tally = Kept.not_seen.* }).write(disk)) return .not_written;
    return if (saveState(disk, .{ .good = s.good, .trial = spare, .link = link })) .trial else .not_written;
}

pub const Used = enum { good, trial, not_there, not_written };
/// A person chooses a version. It goes on trial if there is a good one to go back to.
pub fn use(disk: anytype, slot: Slot) Used {
    if (!valid(disk, slot)) return .not_there;
    const s = read(disk);
    const o = slot.other();
    const back = s.good == o and valid(disk, o);
    if (!saveState(disk, if (back) .{ .good = o, .trial = slot } else .{ .good = slot })) return .not_written;
    if (s.good == o or s.trial == o) _ = Refused.add(disk, o, left);
    return if (back) .trial else .good;
}

/// Chooses what runs, from the start of the remote until its end. docs/harmony-remote.md has the table of the states.
/// Each start of a trial counts, on the flash. Only a good version ends the count.
pub const Keeper = struct {
    s: State,
    /// What runs.
    slot: Slot = .a,
    trial: bool = false,
    fails: u8 = 0, // ends of the version by itself, since it was good or the remote started
    first: bool = true, // the good version did not start since the start of the remote

    /// Null: nothing starts now.
    pub fn next(k: *Keeper, disk: anytype) ?Slot {
        k.trial = false;
        const t = k.s.trial orelse return k.settled(disk, k.s.good);
        const whole = valid(disk, t);
        if (whole and !(if (k.s.good) |g| valid(disk, g) else false)) {
            k.trial = true;
            return k.settled(disk, t);
        }
        const failed = k.fails >= max_tries or k.s.tries >= max_tries;
        if (whole and !failed) {
            // The count goes to the flash before the start: the version can hang the remote. If the flash takes no
            // count, a trial could go on without an end, so there is none.
            k.s.tries += 1;
            if (saveState(disk, k.s)) {
                k.trial = true;
                k.slot = t;
                return t;
            }
        }
        if (whole and failed) _ = Refused.add(disk, t, if (k.fails >= max_tries) max_refused else 1);
        k.s = .{ .good = k.s.good };
        k.fails = 0;
        if (!whole or failed) _ = saveState(disk, k.s);
        return k.settled(disk, k.s.good);
    }
    /// A version with nothing behind it: the good one, or the only one.
    fn settled(k: *Keeper, disk: anytype, slot: ?Slot) ?Slot {
        var g = slot orelse return null;
        if (!valid(disk, g)) {
            g = g.other();
            if (!valid(disk, g)) return null;
            k.s.good = g;
            _ = saveState(disk, k.s);
        }
        // It failed, or it hangs the remote each time.
        if (k.fails >= max_fails or (k.first and k.s.tries >= max_fails)) {
            // The other version can be better, if it did not fail here too. It can also be one that never ran, so it goes
            // on trial. The note comes first, so there is no change without an end. A flat battery also ends the
            // remote: this counts once.
            const o = g.other();
            const change: State = .{ .good = g, .trial = o };
            if (!valid(disk, o) or Refused.failed(disk, o) or !Refused.add(disk, g, if (k.fails >= max_fails) max_refused else 1) or !saveState(disk, change)) {
                // The next start of the remote begins to count again. So a person can always try.
                k.clear(disk);
                return null;
            }
            k.* = .{ .s = change };
            return k.next(disk);
        }
        if (k.first) { // only once for each start of the remote: a crash each minute must not wear out the flash
            k.s.tries += 1;
            _ = saveState(disk, k.s);
        }
        k.first = false;
        k.slot = g;
        return g;
    }
    fn clear(k: *Keeper, disk: anytype) void {
        if (k.s.tries == 0) return;
        k.s.tries = 0;
        _ = saveState(disk, k.s);
    }
    /// It did all that a good version must do.
    pub fn good(k: *Keeper, disk: anytype) void {
        k.fails = 0;
        if (!k.trial) return k.clear(disk);
        k.trial = false;
        k.first = false;
        if (Refused.of(disk, k.slot) != null) disk.remove("refused");
        k.s = .{ .good = k.slot };
        _ = saveState(disk, k.s);
    }
    /// It ended.
    pub fn ended(k: *Keeper) void {
        k.fails +|= 1;
    }
    /// The screen or the touch chip does not work with it: no other try.
    pub fn hopeless(k: *Keeper) void {
        k.fails = max_fails;
    }
    /// It ran for a long time, and did not reach tally: the trial is over, but this can be the fault of tally.
    pub fn alone(k: *Keeper) void {
        k.s.tries = max_tries;
        k.fails = 0;
    }
    /// After a rest: one more try.
    pub fn once(k: *Keeper) void {
        k.fails = max_fails - 1;
    }
};

/// A disk in RAM. After `cut` steps the power is off. What had no fsync is then lost, or half there, or all there.
const Fake = struct {
    const File = struct { name: []const u8 = "", now: ?[]const u8 = null, flash: ?[]const u8 = null, synced: bool = true };
    const After = enum { lost, half, kept };
    files: [24]File = @splat(.{}),
    cut: usize = std.math.maxInt(usize),
    after: After = .lost,
    steps: usize = 0,
    full: bool = false,
    arena: std.heap.ArenaAllocator,

    fn init() Fake {
        return .{ .arena = .init(std.testing.allocator) };
    }
    fn copy(f: *Fake, s: []const u8) []const u8 {
        return f.arena.allocator().dupe(u8, s) catch unreachable;
    }
    fn file(f: *Fake, name: []const u8) *File {
        for (&f.files) |*x| if (std.mem.eql(u8, x.name, name)) return x;
        for (&f.files) |*x| if (x.name.len == 0) {
            x.name = f.copy(name);
            return x;
        };
        unreachable;
    }
    fn step(f: *Fake) bool {
        f.steps += 1;
        return f.steps <= f.cut;
    }
    pub fn write(f: *Fake, name: []const u8, data: []const u8, _: u32) bool {
        const x = f.file(name);
        if (!f.step()) return false;
        x.* = .{ .name = x.name, .now = "", .flash = x.flash, .synced = false };
        if (f.full) return false;
        if (!f.step()) return false;
        x.now = f.copy(data);
        if (!f.step()) return false; // the fsync
        x.flash = x.now;
        x.synced = true;
        return true;
    }
    pub fn rename(f: *Fake, from: []const u8, to: []const u8) bool {
        if (!f.step()) return false;
        const a = f.file(from);
        const b = f.file(to);
        b.now = a.now;
        b.synced = false;
        a.now = null;
        return true;
    }
    pub fn syncDir(f: *Fake, _: []const u8) bool {
        if (!f.step()) return false;
        for (&f.files) |*x| x.flash = x.now;
        for (&f.files) |*x| x.synced = true;
        return true;
    }
    pub fn remove(f: *Fake, name: []const u8) void {
        if (f.step()) f.file(name).now = null;
    }
    pub fn read(f: *Fake, name: []const u8, buf: []u8) ?[]const u8 {
        const data = f.file(name).now orelse return null;
        const n = @min(data.len, buf.len);
        @memcpy(buf[0..n], data[0..n]);
        return buf[0..n];
    }
    pub fn sum(f: *Fake, name: []const u8) ?Sum {
        return sumOf(f.file(name).now orelse return null);
    }
    /// The power comes back.
    fn boot(f: *Fake) void {
        for (&f.files) |*x| {
            if (!x.synced) switch (f.after) {
                .lost => x.now = x.flash,
                // A rename moves a whole file. Only a file with its first name can be cut.
                .half => if (std.mem.endsWith(u8, x.name, ".new")) {
                    if (x.now) |d| x.now = d[0 .. d.len / 2];
                },
                .kept => {},
            };
            x.flash = x.now;
            x.synced = true;
        }
        f.steps = 0;
        f.cut = std.math.maxInt(usize);
        f.full = false;
    }
    fn holds(f: *Fake, s: ?Slot, program: []const u8) bool {
        return valid(f, s orelse return false) and std.mem.eql(u8, f.file(s.?.program()).now.?, program);
    }
};
const expect = std.testing.expect;

test "the state comes back, and a damaged one does not" {
    var b: [64]u8 = undefined;
    for ([_]State{ .{}, .{ .good = .a }, .{ .good = .b, .trial = .a, .tries = 255 }, .{ .good = .a, .trial = .b, .link = true } }) |s| {
        const text = s.format(&b);
        try std.testing.expectEqual(s, State.parse(text).?);
        for (0..text.len) |n| {
            try expect(State.parse(text[0..n]) == null);
            text_flip(&b, n);
            try expect(State.parse(text) == null);
            text_flip(&b, n);
        }
    }
}
fn text_flip(b: []u8, n: usize) void {
    b[n] ^= 1;
}

test "a power cut at each step of a new version" {
    // `before`: how many versions the remote has. The third one replaces a trial that never became good.
    for (0..4) |before| for ([_]Fake.After{ .lost, .half, .kept }) |after| {
        var cut: usize = 0;
        while (true) : (cut += 1) {
            var f: Fake = .init();
            defer f.arena.deinit();
            if (before >= 1) try std.testing.expectEqual(.trial, load(&f, "one", sumOf("one"), false));
            if (before >= 1) {
                var k: Keeper = .{ .s = read(&f) };
                _ = k.next(&f);
                k.good(&f);
            }
            if (before >= 2) try std.testing.expectEqual(.trial, load(&f, "two", sumOf("two"), false));
            if (before == 3) {
                var k: Keeper = .{ .s = read(&f) };
                _ = k.next(&f);
                k.good(&f);
            }
            f.steps = 0;
            f.cut = cut;
            f.after = after;
            const loaded = load(&f, "new", sumOf("new"), false);
            const done = f.steps <= cut;
            f.boot();
            const s = read(&f);
            const good = if (before == 3) "two" else "one";
            if (before > 0) try expect(f.holds(s.good, good)) else try expect(s.good == null or f.holds(s.good, "new"));
            // On trial is a whole version, and never half of the new one.
            if (s.trial) |t| try expect(f.holds(t, "new") or f.holds(t, "two"));
            var k: Keeper = .{ .s = s };
            const slot = k.next(&f);
            if (before > 0) try expect(slot != null);
            if (slot) |x| try expect(valid(&f, x));
            // The same again, with no cut, always works.
            const again = load(&f, "new", sumOf("new"), false);
            try expect(again == .trial or again == .same);
            if (done) {
                try std.testing.expectEqual(.trial, loaded);
                break;
            }
        }
        try expect(cut > 12);
    };
}

test "a power cut while the starter writes" {
    for ([_]Fake.After{ .lost, .half, .kept }) |after| for (0..40) |cut| {
        var f: Fake = .init();
        defer f.arena.deinit();
        _ = load(&f, "one", sumOf("one"), false);
        var k: Keeper = .{ .s = read(&f) };
        _ = k.next(&f);
        k.good(&f);
        _ = load(&f, "two", sumOf("two"), false);
        f.steps = 0;
        f.cut = cut;
        f.after = after;
        k = .{ .s = read(&f) };
        const slot = k.next(&f);
        if (slot != null and k.trial) k.good(&f) else k.ended();
        f.boot();
        const s = read(&f);
        try expect(f.holds(s.good, "one") or f.holds(s.good, "two"));
        k = .{ .s = s };
        try expect(k.next(&f) != null);
    };
}

fn two(f: *Fake) void {
    _ = load(f, "one", sumOf("one"), false);
    var k: Keeper = .{ .s = read(f) };
    _ = k.next(f);
    k.good(f);
    _ = load(f, "two", sumOf("two"), false);
}
test "three ends of a trial, then the good one" {
    var f: Fake = .init();
    defer f.arena.deinit();
    two(&f);
    var k: Keeper = .{ .s = read(&f) };
    for (0..3) |n| {
        try std.testing.expectEqual(.b, k.next(&f).?);
        // The remote itself can restart in between.
        if (n == 1) k = .{ .s = read(&f) } else k.ended();
    }
    try std.testing.expectEqual(.a, k.next(&f).?);
    try std.testing.expectEqual(State{ .good = .a, .tries = 1 }, read(&f));
    k.good(&f);
    try std.testing.expectEqual(State{ .good = .a }, read(&f));
}
test "a trial that is not ready has no other try" {
    var f: Fake = .init();
    defer f.arena.deinit();
    two(&f);
    var k: Keeper = .{ .s = read(&f) };
    _ = k.next(&f);
    k.hopeless();
    try std.testing.expectEqual(.a, k.next(&f).?);
}
test "the only version is not dropped" {
    var f: Fake = .init();
    defer f.arena.deinit();
    _ = load(&f, "one", sumOf("one"), false);
    var k: Keeper = undefined;
    // A person restarts the remote again and again, or the version hangs it: a rest ends that, for one start.
    for (0..3) |_| {
        for (0..max_fails) |_| {
            k = .{ .s = read(&f) };
            try std.testing.expectEqual(.a, k.next(&f).?);
        }
        k = .{ .s = read(&f) };
        try expect(k.next(&f) == null);
    }
    // Its own ends give a rest too, also with restarts before them.
    for ([_]bool{ false, true }) |hopeless| {
        k = .{ .s = read(&f) };
        for (0..if (hopeless) 1 else max_fails) |_| {
            try expect(k.next(&f) != null);
            if (hopeless) k.hopeless() else k.ended();
        }
        try expect(k.next(&f) == null);
        k.once();
        try expect(k.next(&f) != null);
        k.ended();
        try expect(k.next(&f) == null);
    }
    k = .{ .s = read(&f) };
    _ = k.next(&f);
    k.good(&f);
    try std.testing.expectEqual(State{ .good = .a }, read(&f));
}
test "the good version that fails again and again rests, and the next start of the remote tries again" {
    var f: Fake = .init();
    defer f.arena.deinit();
    _ = load(&f, "one", sumOf("one"), false);
    var k: Keeper = .{ .s = read(&f) };
    _ = k.next(&f);
    k.good(&f);
    k = .{ .s = read(&f) };
    for (0..max_fails) |_| {
        try expect(k.next(&f) != null);
        k.ended();
    }
    try expect(k.next(&f) == null);
    // Now it hangs the remote each time: the watchdog restarts it.
    for (0..max_fails) |_| {
        k = .{ .s = read(&f) };
        try expect(k.next(&f) != null);
    }
    k = .{ .s = read(&f) };
    try expect(k.next(&f) == null);
    k = .{ .s = read(&f) };
    try expect(k.next(&f) != null);
}
test "a crash each two minutes writes nothing more" {
    var f: Fake = .init();
    defer f.arena.deinit();
    _ = load(&f, "one", sumOf("one"), false);
    var k: Keeper = .{ .s = read(&f) };
    _ = k.next(&f);
    k.good(&f);
    k.ended();
    f.steps = 0;
    for (0..100) |_| {
        try expect(k.next(&f) != null);
        k.good(&f);
        k.ended();
    }
    try std.testing.expectEqual(0, f.steps);
}
test "damaged slots" {
    var f: Fake = .init();
    defer f.arena.deinit();
    two(&f);
    f.file("b/program").now = "twe";
    var k: Keeper = .{ .s = read(&f) };
    try std.testing.expectEqual(.a, k.next(&f).?);
    f.file("b/program").now = "two";
    f.file("a/program").now = "";
    k = .{ .s = read(&f) };
    try std.testing.expectEqual(.b, k.next(&f).?); // whole, so better than nothing
    f.file("b/sha256").now = null;
    k = .{ .s = read(&f) };
    try expect(k.next(&f) == null);
    f.file("state").now = "x";
    try std.testing.expectEqual(State{}, read(&f));
}
test "a full flash: no new version, no trial, but the good one runs" {
    var f: Fake = .init();
    defer f.arena.deinit();
    two(&f);
    f.full = true;
    try std.testing.expectEqual(.not_written, load(&f, "three", sumOf("three"), false));
    f.full = false;
    _ = load(&f, "two", sumOf("two"), false);
    f.full = true;
    var k: Keeper = .{ .s = read(&f) };
    try std.testing.expectEqual(.a, k.next(&f).?);
    f.boot();
    try std.testing.expectEqual(State{ .good = .a, .trial = .b }, read(&f));
}
test "a wrong checksum changes nothing" {
    var f: Fake = .init();
    defer f.arena.deinit();
    two(&f);
    f.steps = 0;
    try std.testing.expectEqual(.wrong_sum, load(&f, "thre", sumOf("three"), false));
    try std.testing.expectEqual(0, f.steps);
}
/// "one" is good, and "two" is on trial, from the link.
fn update(f: *Fake) Keeper {
    _ = load(f, "one", sumOf("one"), false);
    var k: Keeper = .{ .s = read(f) };
    _ = k.next(f);
    k.good(f);
    std.testing.expectEqual(.trial, load(f, "two", sumOf("two"), true)) catch unreachable;
    k = .{ .s = read(f) };
    std.testing.expectEqual(.b, k.next(f).?) catch unreachable;
    return k;
}
test "a version from the link comes only from a good one" {
    var f: Fake = .init();
    defer f.arena.deinit();
    try std.testing.expectEqual(.later, load(&f, "two", sumOf("two"), true));
    var k = update(&f);
    f.steps = 0;
    try std.testing.expectEqual(.later, load(&f, "three", sumOf("three"), true));
    try std.testing.expectEqual(0, f.steps);
    k.good(&f);
    try std.testing.expectEqual(State{ .good = .b }, read(&f));
    try std.testing.expectEqual(.trial, load(&f, "three", sumOf("three"), true));
}
test "a version that a person loads is kept, and one of the link is not" {
    var f: Fake = .init();
    defer f.arena.deinit();
    try expect(Kept.read(&f) == null);
    _ = update(&f);
    try std.testing.expectEqual(Kept{ .sum = sumOf("one"), .tally = Kept.not_seen.* }, Kept.read(&f).?);
    const k: Kept = .{ .sum = sumOf("one"), .tally = "0123456789ab".* };
    try expect(k.write(&f));
    try std.testing.expectEqual(k, Kept.read(&f).?);
}
test "a version that cannot reach tally has three trials, and a good one after that has a clean name" {
    var f: Fake = .init();
    defer f.arena.deinit();
    var k = update(&f);
    for (1..max_refused + 1) |n| {
        k.alone();
        try std.testing.expectEqual(.a, k.next(&f).?);
        try std.testing.expectEqual(n, Refused.read(&f).?.times);
        k.good(&f);
        try std.testing.expectEqual(State{ .good = .a }, read(&f));
        const program = f.file("b/program").now.?.ptr;
        try std.testing.expectEqual(.trial, load(&f, "two", sumOf("two"), true));
        try expect(program == f.file("b/program").now.?.ptr); // not written again
        k = .{ .s = read(&f) };
        _ = k.next(&f);
    }
    k.good(&f);
    try expect(Refused.read(&f) == null);
}
test "a trial from the link that never becomes good ends, whatever it does" {
    // 0: it ends by itself, also after a minute. 1: it hangs the remote each time, or a person restarts it.
    for (0..2) |case| {
        var f: Fake = .init();
        defer f.arena.deinit();
        _ = update(&f);
        var k: Keeper = .{ .s = read(&f) };
        f.steps = 0;
        var starts: usize = 1; // the one of update()
        while (k.next(&f).? == .b) : (starts += 1) {
            if (case == 0) k.ended() else k = .{ .s = read(&f) };
        }
        try std.testing.expectEqual(max_tries, starts);
        try expect(f.steps < 40);
        try std.testing.expectEqual(Refused{ .sum = sumOf("two"), .times = 1 }, Refused.read(&f).?);
        // With no restart in between, it is the fault of the version.
        if (case == 1) continue;
        k.good(&f);
        _ = load(&f, "two", sumOf("two"), true);
        k = .{ .s = read(&f) };
        while (k.next(&f).? == .b) k.ended();
        try std.testing.expectEqual(max_refused, Refused.read(&f).?.times);
    }
}
test "the good version fails later: the other one runs" {
    for ([_]bool{ false, true }) |hangs| {
        var f: Fake = .init();
        defer f.arena.deinit();
        var k = update(&f);
        k.good(&f);
        k = .{ .s = read(&f) };
        for (0..max_fails) |_| {
            try std.testing.expectEqual(.b, k.next(&f).?);
            if (hangs) k = .{ .s = read(&f) } else k.ended();
        }
        try std.testing.expectEqual(.a, k.next(&f).?);
        try expect(k.trial);
        k.good(&f);
        try std.testing.expectEqual(State{ .good = .a }, read(&f));
        try std.testing.expectEqual(Refused{ .sum = sumOf("two"), .times = if (hangs) 1 else max_refused }, Refused.read(&f).?);
        // The next version of tally comes as always.
        try std.testing.expectEqual(.trial, load(&f, "three", sumOf("three"), true));
        k = .{ .s = read(&f) };
        try std.testing.expectEqual(.b, k.next(&f).?);
        k.good(&f);
        try std.testing.expectEqual(State{ .good = .b }, read(&f));
    }
}
test "both versions fail later: a rest, and the newer one stays the good one" {
    for ([_]bool{ false, true }) |hangs| {
        var f: Fake = .init();
        defer f.arena.deinit();
        var k = update(&f);
        k.good(&f);
        k = .{ .s = read(&f) };
        var starts = [2]usize{ 0, 0 };
        f.steps = 0;
        while (k.next(&f)) |s| {
            starts[@intFromEnum(s)] += 1;
            try expect(starts[0] + starts[1] < 100);
            if (hangs) k = .{ .s = read(&f) } else k.ended();
        }
        try std.testing.expectEqual([2]usize{ max_tries, 2 * max_fails }, starts);
        try expect(f.steps < 150);
        // The fault is gone.
        k = .{ .s = read(&f) };
        try std.testing.expectEqual(.b, k.next(&f).?);
        k.good(&f);
        try std.testing.expectEqual(State{ .good = .b }, read(&f));
    }
}
test "no change to a version that is damaged, or if the flash does not take the note" {
    for (0..2) |case| {
        var f: Fake = .init();
        defer f.arena.deinit();
        var k = update(&f);
        k.good(&f);
        if (case == 0) f.file("a/program").now = "on" else f.full = true;
        for (0..max_fails) |_| {
            try std.testing.expectEqual(.b, k.next(&f).?);
            k.ended();
        }
        try expect(k.next(&f) == null);
        try std.testing.expectEqual(.b, k.s.good.?);
    }
}
test "a version from the link does not replace the spare one while the good one is damaged" {
    var f: Fake = .init();
    defer f.arena.deinit();
    var k = update(&f);
    k.good(&f);
    f.file("b/program").now = "tw";
    try std.testing.expectEqual(.later, load(&f, "three", sumOf("three"), true));
    try expect(f.holds(.a, "one"));
    // A person can.
    try std.testing.expectEqual(.trial, load(&f, "three", sumOf("three"), false));
}
test "a person goes back to the other version: it is on trial" {
    for ([_]bool{ false, true }) |works| {
        var f: Fake = .init();
        defer f.arena.deinit();
        var k = update(&f);
        k.good(&f);
        try std.testing.expectEqual(.trial, use(&f, .a));
        try std.testing.expectEqual(State{ .good = .b, .trial = .a }, read(&f));
        // tally does not send the one that the person left, and that one did not fail.
        try std.testing.expectEqual(Refused{ .sum = sumOf("two"), .times = left }, Refused.read(&f).?);
        try expect(!Refused.failed(&f, .b));
        k = .{ .s = read(&f) };
        if (works) {
            _ = k.next(&f);
            k.good(&f);
            try std.testing.expectEqual(State{ .good = .a }, read(&f));
            // It fails later: the one that the person left is better than nothing.
            for (0..max_fails) |_| {
                try std.testing.expectEqual(.a, k.next(&f).?);
                k.ended();
            }
            try std.testing.expectEqual(.b, k.next(&f).?);
            continue;
        }
        // The failed one of before: after three starts, the working one is back.
        for (0..max_tries) |_| {
            try std.testing.expectEqual(.a, k.next(&f).?);
            k.ended();
        }
        try std.testing.expectEqual(.b, k.next(&f).?);
        try expect(!k.trial and Refused.failed(&f, .a) and !Refused.failed(&f, .b));
    }
}
test "a person chooses the good version, or one with nothing behind it" {
    var f: Fake = .init();
    defer f.arena.deinit();
    _ = update(&f);
    try std.testing.expectEqual(.good, use(&f, .a)); // the trial is over
    try std.testing.expectEqual(State{ .good = .a }, read(&f));
    try std.testing.expectEqual(left, Refused.read(&f).?.times);
    f.file("a/program").now = "on";
    try std.testing.expectEqual(.not_there, use(&f, .a));
    try std.testing.expectEqual(.good, use(&f, .b));
    try std.testing.expectEqual(State{ .good = .b }, read(&f));
}
test "an install of the good version ends the trial" {
    var f: Fake = .init();
    defer f.arena.deinit();
    _ = update(&f);
    try std.testing.expectEqual(.later, load(&f, "one", sumOf("one"), true));
    try std.testing.expectEqual(State{ .good = .a, .trial = .b, .tries = 1, .link = true }, read(&f));
    try std.testing.expectEqual(.same, load(&f, "one", sumOf("one"), false));
    try std.testing.expectEqual(State{ .good = .a }, read(&f));
    try std.testing.expectEqual(sumOf("one"), Kept.read(&f).?.sum); // so tally does not send the other one again
}
test "the interface that never changes" {
    // Do not change this test to make it pass. The starter on a remote is as old as the last install by SSH, and it
    // must start each later program. docs/harmony-remote.md, "What never changes".
    try std.testing.expectEqualSlices(u8, &.{ 0, 1, 2 }, &.{ alive, ready, linked });
    try std.testing.expectEqualSlices(u8, &.{ 0, 1, 3 }, &.{ code_done, code_not_taken, code_later });
    const names = .{ env_starter, env_runs, env_refused, env_kept, env_root, starter, word_load, word_link, word_keep, Kept.not_seen };
    const all = "TALLY_STARTER TALLY_RUNS TALLY_REFUSED TALLY_KEPT TALLY_ROOT /data/tally/start load link keep ------------ ";
    var b: [200]u8 = undefined;
    var n: usize = 0;
    inline for (names) |x| n += (try std.fmt.bufPrint(b[n..], "{s} ", .{x})).len;
    try std.testing.expectEqualStrings(all, b[0..n]);
}
