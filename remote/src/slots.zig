//! The two versions of the program on the flash of the remote, and the rules that choose one. No input and output
//! here: `disk` is start.zig's Disk, or a fake one that loses its power (the tests).
//! In /data/tally: a/program and a/sha256, the same in b, the state, "refused": a version that did not work here,
//! and "kept": a version that a person loaded.
//! A file changes in this order: write FILE.new, fsync, rename, fsync of the directory. So a power cut leaves the old
//! file or the new one. The state names a slot only when all of the slot is on the flash.
const std = @import("std");

/// What the program writes on its output for the starter, between the lines of the log.
pub const alive = 0;
pub const ready = 1;
/// tally answered, so the program can take the next version over the link.
pub const linked = 2;
/// The names in its environment: the checksums of the version that runs, and of a version that did not work here.
pub const env_runs = "TALLY_RUNS";
pub const env_refused = "TALLY_REFUSED";
/// For a version that a person loaded: what tally had when it saw this version first, or `Kept.not_seen`.
pub const env_kept = "TALLY_KEPT";
/// The answer of `start load`, if it is not the time for a new version.
pub const code_later = 3;

pub const max_tries = 3; // starts of a version on trial that did not run for a minute
pub const max_fails = 5; // the same for the good version, then it rests
/// Trials of a version that ran, but did not reach tally. tally can be off, so one is not enough. After each one, the
/// good version runs. Only when that one has a link, the next trial can come.
pub const max_alone = 3;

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
    /// Starts since the last minute of good work: of the trial, or restarts of the remote with the good version.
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
    /// Notes the version in the slot. `times`: it is refused for good at max_alone.
    pub fn add(disk: anytype, s: Slot, times: u8) void {
        const sum = wanted(disk, s) orelse return;
        const old = Refused.read(disk);
        const before = if (old) |r| (if (std.mem.eql(u8, &r.sum, &sum)) r.times else 0) else 0;
        if (before >= max_alone) return;
        var b: [80]u8 = undefined;
        const text = std.fmt.bufPrint(&b, "{s} {d}\n", .{ &sum, @min(before + times, max_alone) }) catch return;
        _ = save(disk, "refused", text, 0o644);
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
    if (link and (s.good == null or s.trial != null)) return .later;
    if (s.good) |g| if (std.mem.eql(u8, &(wanted(disk, g) orelse @as(Sum, @splat(0))), &want) and valid(disk, g)) return .same;
    const spare = if (s.good) |g| g.other() else .a;
    if (s.trial != null) { // no state may name a slot that changes
        s = .{ .good = s.good };
        if (!saveState(disk, s)) return .not_written;
    }
    // After a trial that did not reach tally, the version is still there.
    const there = std.mem.eql(u8, &(wanted(disk, spare) orelse @as(Sum, @splat(0))), &want) and valid(disk, spare);
    if (!there and (!save(disk, spare.program(), program, 0o755) or !save(disk, spare.sum(), &want, 0o644) or !valid(disk, spare))) return .not_written;
    if (!link and !(Kept{ .sum = want, .tally = Kept.not_seen.* }).write(disk)) return .not_written;
    return if (saveState(disk, .{ .good = s.good, .trial = spare, .link = link })) .trial else .not_written;
}

/// Chooses what runs, from the start of the remote until its end.
pub const Keeper = struct {
    s: State,
    /// What runs.
    slot: Slot = .a,
    trial: bool = false,
    ends: u8 = 0, // of the version on trial, since the start of the remote
    fails: u8 = 0, // ends of the good version, with no minute of good work between them
    first: bool = true, // the good version did not start since the start of the remote

    /// Null: nothing starts now.
    pub fn next(k: *Keeper, disk: anytype) ?Slot {
        k.trial = false;
        if (k.s.trial) |t| {
            const failed = k.ends >= max_tries;
            if (valid(disk, t) and !(failed or k.s.tries >= max_tries)) return k.tryIt(disk, t);
            // The only version is never dropped. A person can restart the remote before the minute is over, and that
            // looks like a version that hangs the remote. So it only rests, until the next start of the remote.
            if (valid(disk, t) and (k.s.good == null or !valid(disk, k.s.good.?))) {
                if (!failed and k.s.tries < max_fails) return k.tryIt(disk, t);
                k.clear(disk);
                return null;
            }
            if (valid(disk, t)) Refused.add(disk, t, max_alone);
            k.drop(disk);
        }
        return k.startGood(disk);
    }
    /// The count goes to the flash before the start: the version can hang the remote. If the flash takes no count, a
    /// trial could go on without an end, so there is none.
    fn tryIt(k: *Keeper, disk: anytype, t: Slot) ?Slot {
        k.s.tries += 1;
        if (saveState(disk, k.s)) {
            k.trial = true;
            k.slot = t;
            return t;
        }
        k.s = .{ .good = k.s.good };
        return k.startGood(disk);
    }
    /// Ends the trial.
    fn drop(k: *Keeper, disk: anytype) void {
        k.s = .{ .good = k.s.good };
        k.ends = 0;
        _ = saveState(disk, k.s);
    }
    fn startGood(k: *Keeper, disk: anytype) ?Slot {
        var g = k.s.good orelse return null;
        if (!valid(disk, g)) {
            g = g.other();
            if (!valid(disk, g)) return null;
            k.s.good = g;
            _ = saveState(disk, k.s);
        }
        // The next start of the remote begins to count again. So a person can always try.
        if (k.fails >= max_fails or (k.first and k.s.tries >= max_fails)) {
            k.clear(disk);
            return null;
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
    /// It ran for a minute, but did not reach tally yet. Then restarts of the remote say nothing against it.
    pub fn works(k: *Keeper, disk: anytype) void {
        k.ends = 0;
        k.clear(disk);
    }
    /// It ran for a long time, and did not reach tally. The good version is next.
    pub fn alone(k: *Keeper, disk: anytype) void {
        Refused.add(disk, k.slot, 1);
        k.drop(disk);
    }
    /// It ran for a minute.
    pub fn good(k: *Keeper, disk: anytype) void {
        k.fails = 0;
        k.ends = 0;
        if (!k.trial) return k.clear(disk);
        k.trial = false;
        k.first = false;
        k.s = .{ .good = k.slot };
        _ = saveState(disk, k.s);
    }
    /// It ended. `hopeless`: a version on trial gets no other try.
    pub fn ended(k: *Keeper, hopeless: bool) void {
        if (!k.trial) k.fails +|= 1 else k.ends = if (hopeless) max_tries else k.ends +| 1;
    }
    /// After a rest: one more try.
    pub fn once(k: *Keeper) void {
        k.ends = max_tries - 1;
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
        if (slot != null and k.trial) k.good(&f) else k.ended(false);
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
        if (n == 1) k = .{ .s = read(&f) } else k.ended(false);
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
    k.ended(true);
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
    // Its own ends give a rest after three, also with restarts before them.
    for (0..3) |hopeless| {
        k = .{ .s = read(&f) };
        for (0..if (hopeless == 2) 1 else max_tries) |_| {
            try expect(k.next(&f) != null);
            k.ended(hopeless == 2);
        }
        try expect(k.next(&f) == null);
        k.once();
        try expect(k.next(&f) != null);
        k.ended(false);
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
        k.ended(false);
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
    k.ended(false);
    f.steps = 0;
    for (0..100) |_| {
        try expect(k.next(&f) != null);
        k.good(&f);
        k.ended(false);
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
test "a version that does not work is refused, and one that waits for tally is not" {
    var f: Fake = .init();
    defer f.arena.deinit();
    var k = update(&f);
    // tally is off, and a person restarts the remote again and again.
    for (0..10) |_| {
        k.works(&f);
        k = .{ .s = read(&f) };
        try std.testing.expectEqual(.b, k.next(&f).?);
    }
    try expect(Refused.read(&f) == null);
    for (1..max_alone + 1) |n| {
        k.alone(&f);
        try std.testing.expectEqual(n, Refused.read(&f).?.times);
        try std.testing.expectEqual(State{ .good = .a }, read(&f));
        try std.testing.expectEqual(.a, k.next(&f).?);
        k.good(&f);
        const program = f.file("b/program").now.?.ptr;
        try std.testing.expectEqual(.trial, load(&f, "two", sumOf("two"), true));
        try expect(program == f.file("b/program").now.?.ptr); // not written again
        k = .{ .s = read(&f) };
        _ = k.next(&f);
    }
    // Another version crashes.
    k.alone(&f);
    _ = load(&f, "three", sumOf("three"), true);
    k = .{ .s = read(&f) };
    for (0..max_tries) |_| {
        try std.testing.expectEqual(.b, k.next(&f).?);
        k.ended(false);
    }
    try std.testing.expectEqual(.a, k.next(&f).?);
    try std.testing.expectEqual(Refused{ .sum = sumOf("three"), .times = max_alone }, Refused.read(&f).?);
}
