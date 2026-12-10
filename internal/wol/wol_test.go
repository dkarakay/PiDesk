package wol

import (
	"bytes"
	"testing"
)

func TestPacket(t *testing.T) {
	for _, s := range []string{"04-7C-16-E6-76-08", "04:7c:16:e6:76:08", "047C16E67608"} {
		mac, err := ParseMAC(s)
		if err != nil {
			t.Fatal(s, err)
		}
		p := Packet(mac)
		if len(p) != 102 || !bytes.Equal(p[:6], []byte{255, 255, 255, 255, 255, 255}) || !bytes.Equal(p[96:], mac) {
			t.Fatalf("%s: bad packet", s)
		}
	}
	if _, err := ParseMAC("04-7C"); err == nil {
		t.Fatal("short MAC accepted")
	}
}
