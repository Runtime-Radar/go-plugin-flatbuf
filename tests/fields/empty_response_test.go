package main

import (
	"os"
	"testing"

	"github.com/runtime-radar/go-plugin-flatbuf/tests/fields/proto"
	"github.com/runtime-radar/go-plugin-flatbuf/wasm"
	"github.com/runtime-radar/go-plugin-flatbuf/wire"
	"github.com/stretchr/testify/require"
	"github.com/tetratelabs/wazero"
)

func TestEmptyFBPresence(t *testing.T) {
	require.True(t, (*proto.Payload)(nil).IsEmptyFB())
	require.True(t, (&proto.Response{}).IsEmptyFB())
	require.False(t, (&proto.Response{R: &proto.Response_Nested{}}).IsEmptyFB())
	require.False(t, (&proto.Response{O: []byte{}}).IsEmptyFB())
	require.False(t, (&proto.Response{M: true}).IsEmptyFB())
	require.False(t, (&proto.Response{N: "reason"}).IsEmptyFB())
	require.False(t, (&proto.Response{S: proto.Enum_B}).IsEmptyFB())
	for _, p := range []*proto.Payload{
		{}, {Count: new(int32)}, {Name: new(string)}, {Raw: []byte{}},
		{Data: [][]byte{}}, {Labels: map[int32]string{}},
		{Choice: &proto.Payload_Enabled{Enabled: false}},
		{Choice: &proto.Payload_Nested{Nested: &proto.Payload{}}},
	} {
		want := p.Count == nil && p.Name == nil && p.Raw == nil && p.Data == nil && p.Labels == nil && p.Choice == nil
		require.Equal(t, want, p.IsEmptyFB())
		view := proto.ReadPayloadFB(wire.Root(wire.Marshal(p)))
		require.Equal(t, want, view.IsEmptyFB())
	}
}

func TestEmptyResponseNegotiation(t *testing.T) {
	ctx := t.Context()
	r, err := proto.DefaultWazeroRuntime()(ctx)
	require.NoError(t, err)
	defer r.Close(ctx)
	data, err := os.ReadFile("plugin/plugin.wasm")
	require.NoError(t, err)
	m, err := r.InstantiateWithConfig(ctx, data, wazero.NewModuleConfig().WithName("").WithStartFunctions("_initialize"))
	require.NoError(t, err)
	var input wasm.InputBuffer
	echo := m.ExportedFunction("field_test_echo")
	calls := 0
	decode := func(data []byte) (*proto.Payload, error) { calls++; return proto.UnmarshalPayloadFB(data) }
	call := func(req *proto.Payload) {
		t.Helper()
		got, err := wasm.Call(ctx, m, &input, echo, wire.Marshal(req), decode)
		require.NoError(t, err)
		require.Equal(t, req, got)
	}
	// An old host would not opt in, so it must still get a complete table.
	call(&proto.Payload{})
	require.Equal(t, 1, calls)
	require.NoError(t, input.EnableEmptyResponses(ctx, m, "field_test_enable_empty_responses"))
	call(&proto.Payload{})
	require.Equal(t, 1, calls)
	call(&proto.Payload{Count: new(int32)})
	call(&proto.Payload{Labels: map[int32]string{}})
	call(&proto.Payload{Choice: &proto.Payload_Enabled{Enabled: false}})
	require.Equal(t, 4, calls)
	call(&proto.Payload{})
	require.Equal(t, 4, calls)
}

func TestEmptyErrorStillFails(t *testing.T) {
	ctx := t.Context()
	loader, err := proto.NewFieldTestPlugin(ctx)
	require.NoError(t, err)
	plugin, err := loader.LoadPath(ctx, "plugin/plugin.wasm")
	require.NoError(t, err)
	defer plugin.Close(ctx)
	_, err = plugin.TestError(ctx, &proto.ErrorRequest{})
	require.EqualError(t, err, "")
}
