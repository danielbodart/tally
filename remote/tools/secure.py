"""The side of tally of the secure link (internal/player/secure in Go), for the simulated cases."""
import hashlib, hmac, os, struct

M = (1 << 64) - 1
OPEN, ACCEPT, PAIR = 0x28, 0x2B, 0x2D  # the first piece of each


# Noise_NNpsk0_25519_ChaChaPoly_SHA256, from RFC 7748, RFC 8439 and noiseprotocol.org. Python has none of it.
# It is for the tests only: it does not take the same time for each key.
def x25519(k, u=(9).to_bytes(32, "little")):
    P = 2**255 - 19
    k = int.from_bytes(k, "little") & ~(7 | 1 << 255) | 1 << 254
    u = int.from_bytes(u, "little") & (1 << 255) - 1
    a, b, c, d, swap = 1, 0, u, 1, 0
    for i in reversed(range(255)):
        bit = k >> i & 1
        if swap ^ bit:
            a, b, c, d = c, d, a, b
        swap = bit
        s, t, v, w = a + b, a - b, c + d, c - d
        e, f, x, y = s * s, t * t, w * s, v * t
        g = e - f
        a, b, c, d = e * f % P, g * (e + 121665 * g) % P, (x + y) ** 2 % P, u * (x - y) ** 2 % P
    if swap:
        a, b = c, d
    return (a * pow(b, P - 2, P) % P).to_bytes(32, "little")


def chacha(key, count):
    """A block with a nonce of 0."""
    start = [*struct.unpack("<4I", b"expand 32-byte k"), *struct.unpack("<8I", key), count, 0, 0, 0]
    s = start[:]
    for i in range(20):
        for n in range(4):
            a, b, c, d = (n, n + 4, n + 8, n + 12) if i % 2 == 0 else (n, (n + 1) % 4 + 4, (n + 2) % 4 + 8, (n + 3) % 4 + 12)
            for x, y, z, r in ((a, b, d, 16), (c, d, b, 12), (a, b, d, 8), (c, d, b, 7)):
                s[x] = s[x] + s[y] & 0xFFFFFFFF
                v = s[z] ^ s[x]
                s[z] = (v << r | v >> 32 - r) & 0xFFFFFFFF
    return struct.pack("<16I", *(x + y & 0xFFFFFFFF for x, y in zip(s, start)))


def chachapoly(key, ad, data, decrypt=False):
    """At most 64 bytes, with a nonce of 0: the other text, and the tag."""
    out = bytes(x ^ y for x, y in zip(data, chacha(key, 1)))
    pad = lambda b: b + bytes(-len(b) % 16)
    sealed = data if decrypt else out
    text = pad(ad) + pad(sealed) + struct.pack("<QQ", len(ad), len(sealed))
    r, s = (int.from_bytes(chacha(key, 0)[i:i + 16], "little") for i in (0, 16))
    r, a = r & 0x0FFFFFFC0FFFFFFC0FFFFFFC0FFFFFFF, 0
    for i in range(0, len(text), 16):
        a = (a + int.from_bytes(text[i:i + 16] + b"\1", "little")) * r % (2**130 - 5)
    return out, (a + s & (1 << 128) - 1).to_bytes(16, "little")


def noise(key, private, message, prologue=b"tally-remote", ours=b""):
    """The side that answers: the payload, the answer and the keys to tally and to the player. None for another key."""
    h = ck = hashlib.sha256(b"Noise_NNpsk0_25519_ChaChaPoly_SHA256").digest()
    k = b""

    def mix(data):
        nonlocal h
        h = hashlib.sha256(h + data).digest()

    def hkdf(data, n):
        temp, out = hmac.digest(ck, data, "sha256"), [b""]
        for i in range(n):
            out.append(hmac.digest(temp, out[-1] + bytes([i + 1]), "sha256"))
        return out[1:]

    mix(prologue)
    ck, x, k = hkdf(key, 3)
    mix(x)
    theirs, sealed = message[:32], message[32:]
    mix(theirs)
    ck, k = hkdf(theirs, 2)
    payload, tag = chachapoly(k, h, sealed[:-16], True)
    if tag != sealed[-16:]:
        return None
    mix(sealed)
    public = x25519(private)
    mix(public)
    ck, k = hkdf(public, 2)
    ck, k = hkdf(x25519(private, theirs), 2)
    return payload, public + b"".join(chachapoly(k, h, ours)), *hkdf(b"", 2)


def pieces(kind, m, size, marked):
    """The frames of a message."""
    return [bytes([kind + n]) + m[:marked] + m[i:i + size] for n, i in enumerate(range(0, len(m), size))]


def permute(s, rounds):
    a, b, c, d, e = s
    r = lambda x, n: (x >> n | x << 64 - n) & M
    for i in range(12 - rounds, 12):
        c ^= 0xF0 - 0x0F * i
        a ^= e
        e ^= d
        c ^= b
        a, b, c, d, e = a ^ ~b & c, b ^ ~c & d, c ^ ~d & e, d ^ ~e & a, e ^ ~a & b
        b ^= a
        a ^= e
        d ^= c
        c ^= M
        a, b, c, d, e = a & M, b & M, c & M, d & M, e & M
        a, b, c, d, e = a ^ r(a, 19) ^ r(a, 28), b ^ r(b, 61) ^ r(b, 39), c ^ r(c, 1) ^ r(c, 6), d ^ r(d, 10) ^ r(d, 17), e ^ r(e, 7) ^ r(e, 41)
    return [a, b, c, d, e]


def ascon(key, nonce, data, decrypt=False):
    """Ascon-AEAD128 with no associated data: the other text, and the tag."""
    k, out = struct.unpack("<QQ", key), b""
    s = permute([0x00001000808C0001, *k, *struct.unpack("<QQ", nonce)], 12)
    s[3] ^= k[0]
    s[4] ^= k[1] ^ 1 << 63
    while True:
        b, data = data[:16], data[16:]
        rate = struct.pack("<QQ", *s[:2])
        text = bytes(x ^ y for x, y in zip(b, rate))
        out += text
        full = b if decrypt else text
        if len(b) == 16:
            s = permute([*struct.unpack("<QQ", full), *s[2:]], 8)
            continue
        n = len(b)
        s[:2] = struct.unpack("<QQ", full + bytes([rate[n] ^ 1]) + rate[n + 1:])
        s[2] ^= k[0]
        s[3] ^= k[1]
        s = permute(s, 12)
        return out, struct.pack("<QQ", s[3] ^ k[0], s[4] ^ k[1])


class Secure:
    """Gives frames to and from the remote. `key` stays over a restart of tally, and the session does not."""

    def __init__(self, key):
        self.key, self.live, self.next, self.got, self.asked, self.accept = key, None, None, {}, None, []
        self.kinds = []  # the frames of handshakes that came and went

    def restart(self):
        self.__init__(self.key)

    def seal(self, frame):
        """None if there is no session."""
        if not self.live:
            return None
        form = 0xC0 if frame[0] == 0x82 else 0x80
        n, self.live["n"] = self.live["n"], self.live["n"] + 1
        text, t = ascon(self.live["down"], struct.pack("<QQ", form, n), frame[1:] if form == 0xC0 else frame)
        return struct.pack(">H", form << 8 | n % 16384) + text + t[:8]

    def open(self, b, answer):
        """The frame, or None. `answer` sends a frame of the handshake."""
        assert len(b) <= 25, "a frame is too long for the radio"
        if b[0] in (OPEN, OPEN + 1, OPEN + 2):
            if self.got and {g[0] for g in self.got.values()} != {b[1]}:
                self.got = {}
            self.got[b[0]] = b[1:]
            if len(self.got) < 3:
                return None
            m = b"".join(self.got[OPEN + i][1:] for i in range(3))
            self.got = {}
            self.kinds.append(OPEN)
            if m != self.asked or not self.next:
                made = noise(self.key, os.urandom(32), m)
                if not made:
                    self.kinds.append(PAIR)
                    for f in pieces(PAIR, self.key, 16, 1):
                        answer(f)
                    return None
                self.asked, self.accept = m, pieces(ACCEPT, made[1], 24, 0)
                self.next = {"up": made[2][:16], "down": made[3][:16], "n": 0, "seen": set()}
            self.kinds.append(ACCEPT)
            for f in self.accept:
                answer(f)
            return None
        for s in (self.live, self.next):
            if s and b[0] & 0xC0 == 0x80 and len(b) >= 10:
                low, top = struct.unpack(">H", b[:2])[0] % 16384, max(s["seen"], default=0)
                n = min((top - top % 16384 + low + d for d in (-16384, 0, 16384)), key=lambda n: (n < 0, abs(n - top)))
                text, tag = ascon(s["up"], struct.pack("<QQ", 0x80, n), b[2:-8], True)
                if tag[:8] == b[-8:] and n not in s["seen"]:
                    s["seen"].add(n)
                    if s is self.next:
                        self.live, self.next = s, None
                    return text
        return None


if __name__ == "__main__":  # the public vectors
    lines = [l.split() for l in open(os.path.join(os.path.dirname(__file__), "../../internal/player/secure/testdata/noise.txt")) if l[0] != "#"]
    assert len(lines) == 4
    for l in lines:
        _, private, prologue, key, text, m, ours, answer, third, sealed = (bytes.fromhex(x.strip("-")) for x in l)
        payload, out, up, _ = noise(key, private, m, prologue, ours)
        assert (payload, out, b"".join(chachapoly(up, b"", third))) == (text, answer, sealed)
        assert noise(key[1:] + key[:1], private, m, prologue) is None
    print("ok: the vectors of Noise")
