package wire_test

import (
	"testing"

	fb "github.com/google/flatbuffers/go"
	"github.com/runtime-radar/go-plugin-flatbuf/wire"
	"github.com/stretchr/testify/require"
)

func TestSharedVtableWithDifferentWidths(t *testing.T) {
	b := fb.NewBuilder(64)
	b.StartObject(1)
	b.PrependUint32Slot(0, 1, 0)
	b.EndObject()
	// Align the second table's field at the same slot offset as the first.
	b.Prep(8, 0)
	b.StartObject(1)
	b.PrependUint64Slot(0, 1<<48, 0)
	b.Finish(b.EndObject())
	data := b.FinishedBytes()
	root := wire.Root(data)
	require.Negative(t, root.GetSOffsetT(root.Pos), "the builder should reuse the first table's vtable")
	schema := func() []wire.Field { return []wire.Field{{Kind: wire.DoubleWord}} }
	require.NoError(t, wire.Verify(data, schema))
	require.ErrorIs(t, wire.Verify(data[:root.Pos+8], schema), wire.ErrInvalid)
}
