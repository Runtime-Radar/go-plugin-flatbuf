package main

import (
	"bytes"
	"encoding/binary"
	"os"
	"testing"

	fb "github.com/google/flatbuffers/go"
	"github.com/runtime-radar/go-plugin-flatbuf/tests/fields/proto"
	pluginwasm "github.com/runtime-radar/go-plugin-flatbuf/wasm"
	"github.com/runtime-radar/go-plugin-flatbuf/wire"
	"github.com/stretchr/testify/require"
	"github.com/tetratelabs/wazero"
)

func payload() *proto.Payload {
	return &proto.Payload{
		Count: new(int32), Name: new(string), Raw: []byte{},
		Data: [][]byte{{1, 2}, {}, {3}}, Codes: []proto.Enum{proto.Enum_B, -7}, Samples: []float64{1.25, -2},
		Labels: map[int32]string{-1: "negative", 0: ""}, Flags: map[bool][]byte{false: {}, true: {42}},
		Choice: &proto.Payload_Enabled{Enabled: false},
		Children: []*proto.Payload{
			{Choice: &proto.Payload_Text{}},
			{Choice: &proto.Payload_Binary{Binary: []byte{}}},
			{Choice: &proto.Payload_Kind{Kind: proto.Enum_A}},
			{Choice: &proto.Payload_Nested{Nested: &proto.Payload{Choice: &proto.Payload_Text{Text: "nested"}}}},
			{},
		},
	}
}

func TestFlatOwnershipAndPresence(t *testing.T) {
	want := payload()
	data := wire.Marshal(want)
	view := proto.ReadPayloadFB(wire.Root(data))
	require.Nil(t, view.Children)
	require.Equal(t, "nested", view.GetChildren()[3].GetNested().GetText())
	require.NotNil(t, view.Count)
	require.IsType(t, &proto.Payload_Enabled{}, view.GetChoice())
	got, err := proto.UnmarshalPayloadFB(data)
	require.NoError(t, err)
	clear(data)
	require.Equal(t, want, got)
}

func TestEncodedSharedRuntime(t *testing.T) {
	ctx := t.Context()
	r, err := proto.DefaultWazeroRuntime()(ctx)
	require.NoError(t, err)
	defer r.Close(ctx)
	wasm, err := os.ReadFile("plugin/plugin.wasm")
	require.NoError(t, err)
	code, err := r.CompileModule(ctx, wasm)
	require.NoError(t, err)
	defer code.Close(ctx)
	loader, err := proto.NewFieldTestPlugin(ctx)
	require.NoError(t, err)
	first, err := loader.Instantiate(ctx, r, code)
	require.NoError(t, err)
	module, err := r.InstantiateModule(ctx, code, wazero.NewModuleConfig().WithName("").WithStartFunctions("_initialize"))
	require.NoError(t, err)
	second, err := loader.Bind(ctx, module)
	require.NoError(t, err)
	defer func() { require.NoError(t, second.Close(ctx)); require.True(t, module.IsClosed()) }()
	want := payload()
	data := wire.Marshal(want)
	got, err := first.EchoEncoded(ctx, data)
	require.NoError(t, err)
	require.NoError(t, first.Close(ctx))
	again, err := second.EchoEncoded(ctx, data)
	require.NoError(t, err)
	for _, n := range []int{1024, 16, 4096, 0} {
		req := &proto.Payload{Raw: bytes.Repeat([]byte{7}, n)}
		resp, err := second.Echo(ctx, req)
		require.NoError(t, err)
		require.Equal(t, req, resp)
	}
	require.Equal(t, want, got)
	require.Equal(t, want, again)
}

func TestMalformedFlatBuffers(t *testing.T) {
	bad := func(data []byte) {
		t.Helper()
		_, err := proto.UnmarshalPayloadFB(data)
		require.ErrorIs(t, err, wire.ErrInvalid)
	}
	bad(nil)
	data := wire.Marshal(payload())
	bad(data[:len(data)/2])
	root := wire.Root(data)
	// Corrupt a nested vector count before the reader attempts allocation.
	binary.LittleEndian.PutUint32(data[root.Vector(fb.UOffsetT(root.Offset(10)))-4:], 0xffffffff)
	bad(data)
	binary.LittleEndian.PutUint32(data[root.Pos:], 0x80000000)
	bad(data)
	binary.LittleEndian.PutUint32(data, 0xffffffff)
	bad(data)

	b := fb.NewBuilder(32)
	b.StartObject(14)
	b.PrependBoolSlot(9, true, false)
	b.PrependInt32Slot(13, 1, 0)
	b.Finish(b.EndObject())
	bad(b.FinishedBytes()) // two members of the same oneof
	deep := &proto.Payload{}
	for range 70 {
		deep = &proto.Payload{Children: []*proto.Payload{deep}}
	}
	bad(wire.Marshal(deep))
}

func FuzzPayload(f *testing.F) {
	f.Add(wire.Marshal(payload()))
	f.Add(wire.Marshal(&proto.Payload{}))
	f.Fuzz(func(t *testing.T, data []byte) {
		if x, err := proto.UnmarshalPayloadFB(data); err == nil {
			_, err = proto.UnmarshalPayloadFB(wire.Marshal(x))
			require.NoError(t, err)
		}
	})
}

func TestRejectLegacyPlugin(t *testing.T) {
	// Minimal WASM module exporting field_test_api_version() i64 = 1.
	// Its application version matches, but the FlatBuffers ABI marker is absent.
	wasm := []byte("\x00asm\x01\x00\x00\x00" +
		"\x01\x05\x01\x60\x00\x01\x7e" +
		"\x03\x02\x01\x00" +
		"\x07\x1a\x01\x16field_test_api_version\x00\x00" +
		"\x0a\x06\x01\x04\x00\x42\x01\x0b")
	ctx := t.Context()
	loader, err := proto.NewFieldTestPlugin(ctx)
	require.NoError(t, err)
	_, err = loader.LoadBinary(ctx, wasm)
	require.ErrorContains(t, err, "incompatible plugin ABI")
	r, err := proto.DefaultWazeroRuntime()(ctx)
	require.NoError(t, err)
	defer r.Close(ctx)
	module, err := r.Instantiate(ctx, wasm)
	require.NoError(t, err)
	defer module.Close(ctx)
	inst, err := loader.Bind(ctx, module)
	require.Nil(t, inst)
	var mismatch *pluginwasm.ABIError
	require.ErrorAs(t, err, &mismatch)
	require.Equal(t, uint64(1), mismatch.Version)
	require.False(t, module.IsClosed())
}
