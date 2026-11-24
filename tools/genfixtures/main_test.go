package main

import (
	"encoding/binary"
	"testing"
)

func TestGeneratedPGSHasCompleteDisplaySets(t *testing.T) {
	raw := pgs()
	var kinds []byte
	for offset := 0; offset < len(raw); {
		if len(raw)-offset < 13 || string(raw[offset:offset+2]) != "PG" {
			t.Fatalf("invalid segment at %d", offset)
		}
		length := int(binary.BigEndian.Uint16(raw[offset+11 : offset+13]))
		if offset+13+length > len(raw) {
			t.Fatal("truncated segment")
		}
		kinds = append(kinds, raw[offset+10])
		offset += 13 + length
	}
	want := []byte{0x16, 0x17, 0x14, 0x15, 0x80, 0x16, 0x80}
	if string(kinds) != string(want) {
		t.Fatalf("display segments: %x", kinds)
	}
}
