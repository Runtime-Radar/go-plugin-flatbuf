package main

import (
	"os"
	"testing"

	"github.com/runtime-radar/go-plugin-flatbuf/tests/fields/proto"
	"github.com/runtime-radar/go-plugin-flatbuf/wasm"
	"github.com/runtime-radar/go-plugin-flatbuf/wire"
	"github.com/stretchr/testify/require"
	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
)

type countedModule struct {
	api.Module
	freeLookups int
}

func (m *countedModule) ExportedFunction(name string) api.Function {
	if name == "free" {
		m.freeLookups++
	}
	return m.Module.ExportedFunction(name)
}

func TestFreeHandlePerInstance(t *testing.T) {
	ctx := t.Context()
	r, err := proto.DefaultWazeroRuntime()(ctx)
	require.NoError(t, err)
	defer r.Close(ctx)
	data, err := os.ReadFile("plugin/plugin.wasm")
	require.NoError(t, err)
	code, err := r.CompileModule(ctx, data)
	require.NoError(t, err)
	defer code.Close(ctx)
	for range 2 {
		mod, err := r.InstantiateModule(ctx, code, wazero.NewModuleConfig().WithName("").WithStartFunctions("_initialize"))
		require.NoError(t, err)
		m := &countedModule{Module: mod}
		var input wasm.InputBuffer
		echo := m.ExportedFunction("field_test_echo")
		for _, size := range []int{32, 32, 2048, 16} {
			req := &proto.Payload{Raw: make([]byte, size)}
			got, err := wasm.Call(ctx, m, &input, echo, wire.Marshal(req), proto.UnmarshalPayloadFB)
			require.NoError(t, err)
			require.Equal(t, req, got)
		}
		require.Equal(t, 1, m.freeLookups)
		require.NoError(t, mod.Close(ctx))
	}
}
