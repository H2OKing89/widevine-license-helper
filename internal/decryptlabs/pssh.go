package decryptlabs

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
)

func validPSSH(s string) bool {
	if !validB64(s) {
		return false
	}
	b, _ := base64.StdEncoding.DecodeString(s)
	if len(b) < 8 || string(b[4:8]) != "pssh" {
		return false
	}
	size := binary.BigEndian.Uint32(b[:4])
	header := 8
	switch size {
	case 0:
		return false // No enclosing stream exists to define the extent.
	case 1:
		if len(b) < 16 || binary.BigEndian.Uint64(b[8:16]) != uint64(len(b)) {
			return false
		}
		header = 16
	default:
		if uint64(size) != uint64(len(b)) {
			return false
		}
	}
	if len(b) < header+24 || b[header] > 1 || b[header+1] != 0 || b[header+2] != 0 || b[header+3] != 0 {
		return false
	}
	if !bytes.Equal(b[header+4:header+20], []byte{0xed, 0xef, 0x8b, 0xa9, 0x79, 0xd6, 0x4a, 0xce, 0xa3, 0xc8, 0x27, 0xdc, 0xd5, 0x1d, 0x21, 0xed}) {
		return false
	}
	pos := header + 20
	if b[header] == 1 {
		if len(b)-pos < 8 {
			return false
		}
		count := uint64(binary.BigEndian.Uint32(b[pos : pos+4]))
		pos += 4
		if count > uint64((len(b)-pos-4)/16) {
			return false
		}
		pos += int(count) * 16
	}
	return len(b)-pos >= 4 && uint64(binary.BigEndian.Uint32(b[pos:pos+4])) == uint64(len(b)-pos-4)
}

// ValidPSSH reports whether s is a canonical base64-encoded complete Widevine
// PSSH box accepted by this adapter, without contacting the provider.
func ValidPSSH(s string) bool { return validPSSH(s) }
