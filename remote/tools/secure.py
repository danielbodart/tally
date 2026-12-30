"""The side of tally of the secure link (internal/player/secure in Go), for the simulated cases."""
import hashlib, hmac, os, struct

M = (1 << 64) - 1
OPEN, ACCEPT, PAIR, KEYS = 0x21, 0x22, 0x23, 0x24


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
        self.key, self.live, self.next, self.newest, self.accept = key, None, None, -1, b""
        self.kinds = []  # the frames of handshakes that came and went

    def restart(self):
        self.__init__(self.key)

    def mac(self, label, *fresh):
        return hmac.new(self.key, bytes([label]) + b"".join(fresh), hashlib.sha256).digest()

    def seal(self, frame):
        """None if there is no session."""
        if not self.live:
            return None
        form, tag = (0xC0, 4) if frame[0] == 0x82 else (0x80, 8)
        n, self.live["n"] = self.live["n"], self.live["n"] + 1
        text, t = ascon(self.live["down"], struct.pack("<QQ", form, n), frame[1:] if form == 0xC0 else frame)
        return struct.pack(">H", form << 8 | n % 16384) + text + t[:tag]

    def open(self, b, answer):
        """The frame, or None. `answer` sends a frame of the handshake."""
        assert len(b) <= 25, "a frame is too long for the radio"
        if b[0] == OPEN and len(b) == 25:
            self.kinds.append(OPEN)
            fresh = b[1:17]
            if self.mac(OPEN, fresh)[:8] != b[17:]:
                self.kinds.append(PAIR)
                return answer(bytes([PAIR]) + self.key)
            count = struct.unpack("<Q", fresh[:8])[0]
            if count > self.newest:
                mine = os.urandom(16)
                k = self.mac(KEYS, fresh, mine)
                self.newest, self.next = count, {"up": k[:16], "down": k[16:], "n": 0, "seen": set()}
                self.accept = bytes([ACCEPT]) + mine + self.mac(ACCEPT, fresh, mine)[:8]
            if self.next:
                self.kinds.append(ACCEPT)
                answer(self.accept)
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
