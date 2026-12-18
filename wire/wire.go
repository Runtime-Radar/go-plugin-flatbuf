// Package wire implements the shared FlatBuffers ABI for generated SDKs.
package wire

import (
	"bytes"
	"errors"
	"strings"

	fb "github.com/google/flatbuffers/go"
)

// The high word identifies the FlatBuffers ABI. The low word is the
// application service version. Legacy plugins returned only the low word.
const ABI uint64 = 0x46420001 << 32

func Marshal(x interface{ PackFB(*fb.Builder) fb.UOffsetT }) []byte {
	b := fb.NewBuilder(256)
	root := x.PackFB(b)
	b.Finish(root)
	return b.FinishedBytes()
}

// Root is for trusted, host-built requests. Guest-originated data must
// pass Verify before any generated accessors can run.
func Root(data []byte) fb.Table {
	return fb.Table{Bytes: data, Pos: fb.GetUOffsetT(data)}
}

func String(t fb.Table, pos fb.UOffsetT, owned bool) string {
	s := t.String(pos)
	if owned {
		return strings.Clone(s)
	}
	return s
}

func Bytes(t fb.Table, pos fb.UOffsetT, owned bool) []byte {
	b := t.ByteVector(pos)
	if owned {
		return bytes.Clone(b)
	}
	return b[:len(b):len(b)]
}

// FlatBuffers has no nested vectors. Each repeated bytes element is a table.
func ByteListEntry() []Field { return []Field{{Kind: Blob}} }

func PackBytes(b *fb.Builder, data []byte) fb.UOffsetT {
	v := b.CreateByteVector(data)
	b.StartObject(1)
	b.PrependUOffsetTSlot(0, v, 0)
	return b.EndObject()
}

func ReadBytes(t fb.Table, pos fb.UOffsetT, owned bool) []byte {
	t.Pos = t.Indirect(pos)
	if o := t.Offset(4); o != 0 {
		return Bytes(t, t.Pos+fb.UOffsetT(o), owned)
	}
	return nil
}

func Offsets(b *fb.Builder, offsets []fb.UOffsetT) fb.UOffsetT {
	b.StartVector(4, len(offsets), 4)
	for i := len(offsets) - 1; i >= 0; i-- {
		b.PrependUOffsetT(offsets[i])
	}
	return b.EndVector(len(offsets))
}

var ErrInvalid = errors.New("invalid FlatBuffer")
