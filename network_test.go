package main

import "testing"

func TestMAC(t *testing.T) {
	for in, ok := range map[string]bool{"2c:f0:5d:9d:f6:ca": true, "2C-F0-5D-9D-F6-CA": true, "2cf05d9df6ca": true, "2cf0.5d9d.f6ca": true, "zz:f0:5d:9d:f6:ca": false, "2c:f0:5d": false} {
		_, err := parseMAC(in)
		if (err == nil) != ok {
			t.Errorf("%s: %v", in, err)
		}
	}
	hw, _ := parseMAC("2c:f0:5d:9d:f6:ca")
	p := magicPacket(hw)
	if len(p) != 102 || p[0] != 0xFF || p[6] != 0x2c || p[101] != 0xca {
		t.Fatal("pakket klopt niet")
	}
	if (&App{}).FormatMAC("2cf05d9df6ca") != "2C-F0-5D-9D-F6-CA" {
		t.Fatal("format")
	}
}
