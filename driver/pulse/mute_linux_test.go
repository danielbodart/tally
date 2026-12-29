package pulse

import (
	"bytes"
	"context"
	"encoding/binary"
	"io"
	"net"
	"path/filepath"
	"testing"

	"github.com/jfreymuth/pulse/proto"
)

// fakeServer answers the requests of one client on a unix socket, as a
// sound server does: Auth, SetClientName and SetSourceMute. It sends
// the payload of each SetSourceMute to mutes.
func fakeServer(t *testing.T) (addr string, mutes <-chan []byte) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "native")
	l, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	out := make(chan []byte, 4)
	go func() {
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			go serve(conn, out)
		}
	}()
	return "unix:" + path, out
}

func serve(conn net.Conn, mutes chan<- []byte) {
	defer conn.Close()
	for {
		head := make([]byte, 20)
		if _, err := io.ReadFull(conn, head); err != nil {
			return
		}
		body := make([]byte, binary.BigEndian.Uint32(head))
		if _, err := io.ReadFull(conn, body); err != nil || len(body) < 10 {
			return
		}
		// The body starts with 'L' command and 'L' tag.
		op, tag := binary.BigEndian.Uint32(body[1:5]), binary.BigEndian.Uint32(body[6:10])
		var reply []byte
		switch op {
		case proto.OpAuth:
			reply = tagU32(uint32(proto.Version(32)))
		case proto.OpSetClientName:
			reply = tagU32(7)
		case proto.OpSetSourceMute:
			mutes <- body[10:]
		}
		msg := append(append(tagU32(proto.OpReply), tagU32(tag)...), reply...)
		frame := make([]byte, 20, 20+len(msg))
		binary.BigEndian.PutUint32(frame[0:], uint32(len(msg)))
		binary.BigEndian.PutUint32(frame[4:], 0xFFFFFFFF)
		if _, err := conn.Write(append(frame, msg...)); err != nil {
			return
		}
	}
}

func tagU32(v uint32) []byte {
	b := []byte{'L', 0, 0, 0, 0}
	binary.BigEndian.PutUint32(b[1:], v)
	return b
}

func TestMuteSetsTheMuteOfTheDefaultSource(t *testing.T) {
	addr, mutes := fakeServer(t)
	t.Setenv("PULSE_SERVER", addr)
	t.Setenv("PULSE_COOKIE", filepath.Join(t.TempDir(), "none"))
	for _, muted := range []bool{true, false} {
		if err := (Mute{}).SetSourceMute(context.Background(), muted); err != nil {
			t.Fatal(err)
		}
		got := <-mutes
		// 'L' no index, 't' the name, then '1' (true) or '0' (false).
		want := append(append(tagU32(proto.Undefined), 't'), defaultSourceName+"\x00"...)
		flag := byte('0')
		if muted {
			flag = '1'
		}
		want = append(want, flag)
		if !bytes.Equal(got, want) {
			t.Errorf("muted %v: the request was %q, want %q", muted, got, want)
		}
	}
}

func TestMuteWithNoServer(t *testing.T) {
	t.Setenv("PULSE_SERVER", "unix:"+t.TempDir()+"/none")
	if err := (Mute{}).SetSourceMute(context.Background(), true); err == nil {
		t.Fatal("no error without a server")
	}
}
