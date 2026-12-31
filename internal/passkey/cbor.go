package passkey

import "encoding/binary"

// The little of CBOR (RFC 8949) that a registration needs, in the shortest
// form, as CTAP2 requires.
const (
	cborUnsigned = 0 << 5
	cborNegative = 1 << 5
	cborByteText = 2 << 5
	cborString   = 3 << 5
	cborMap      = 5 << 5
)

func cborHead(b []byte, major byte, n uint64) []byte {
	switch {
	case n < 24:
		return append(b, major|byte(n))
	case n <= 0xff:
		return append(b, major|24, byte(n))
	case n <= 0xffff:
		return binary.BigEndian.AppendUint16(append(b, major|25), uint16(n))
	}
	return binary.BigEndian.AppendUint32(append(b, major|26), uint32(n))
}

func cborInt(b []byte, n int) []byte {
	if n < 0 {
		return cborHead(b, cborNegative, uint64(-1-n))
	}
	return cborHead(b, cborUnsigned, uint64(n))
}

func cborBytes(b, value []byte) []byte {
	return append(cborHead(b, cborByteText, uint64(len(value))), value...)
}

func cborText(b []byte, value string) []byte {
	return append(cborHead(b, cborString, uint64(len(value))), value...)
}
