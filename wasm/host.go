//go:build !wasip1

// This file is designed to be imported by hosts.

package wasm

import (
	"context"
	"errors"
	"fmt"

	"github.com/tetratelabs/wazero/api"
)

// ABIError reports the complete version word returned by an incompatible
// module. A caller of Bind can route it to a different host implementation.
type ABIError struct{ Version uint64 }

func (e *ABIError) Error() string {
	return fmt.Sprintf("incompatible plugin ABI (%#x): rebuild with protoc-gen-go-plugin-flatbuf", e.Version)
}

func ReadMemory(mem api.Memory, offset, size uint32) ([]byte, error) {
	buf, ok := mem.Read(offset, size)
	if !ok {
		return nil, fmt.Errorf("Memory.Read(%d, %d) out of range", offset, size)
	}
	return buf, nil
}

func WriteMemory(ctx context.Context, m api.Module, data []byte) (uint64, error) {
	malloc := m.ExportedFunction("malloc")
	if malloc == nil {
		return 0, errors.New("malloc is not exported")
	}

	l := uint64(len(data))
	if l == 0 {
		return 0, nil
	}

	results, err := malloc.Call(ctx, l)
	if err != nil {
		return 0, err
	}
	if len(results) != 1 || results[0] == 0 || results[0] > 0xffffffff {
		return 0, errors.New("guest allocation failed")
	}
	dataPtr := results[0]

	// The pointer is a linear memory offset, which is where we write the name.
	if !m.Memory().Write(uint32(dataPtr), data) {
		return 0, fmt.Errorf("Memory.Write(%d, %d) out of range of memory size %d",
			dataPtr, len(data), m.Memory().Size())
	}

	return dataPtr, nil
}

// InputBuffer belongs to one instance. As with wazero.Function.Call,
// callers must serialize calls on the same instance.
type InputBuffer struct {
	emptyResponses bool
	free           api.Function
	ptr            uint64
	capacity       int
}

// EnableEmptyResponses negotiates the zero result once at instantiation.
// Older guests lack the export and must still return a valid FlatBuffer.
func (input *InputBuffer) EnableEmptyResponses(ctx context.Context, m api.Module, export string) error {
	enable := m.ExportedFunction(export)
	if enable == nil {
		return nil
	}
	if _, err := enable.Call(ctx); err != nil {
		return err
	}
	input.emptyResponses = true
	return nil
}

// Call copies the request to reusable guest storage. Decode must validate
// and copy the response before the guest allocation is released.
func Call[T any](ctx context.Context, m api.Module, input *InputBuffer, fn api.Function, data []byte, decode func([]byte) (*T, error)) (*T, error) {
	if len(data) < 8 || len(data) > 0x7fffffff {
		return nil, errors.New("invalid request size")
	}
	if input.free == nil {
		input.free = m.ExportedFunction("free")
		if input.free == nil {
			return nil, errors.New("free is not exported")
		}
	}
	free := input.free
	if len(data) > input.capacity {
		if input.capacity > 0 {
			if _, err := free.Call(ctx, input.ptr); err != nil {
				return nil, err
			}
			input.capacity = 0
		}
		ptr, err := WriteMemory(ctx, m, data)
		if err != nil {
			return nil, err
		}
		input.ptr, input.capacity = ptr, len(data)
	} else if !m.Memory().Write(uint32(input.ptr), data) {
		return nil, errors.New("invalid request buffer")
	}
	ret, err := fn.Call(ctx, input.ptr, uint64(len(data)))
	if err != nil {
		return nil, err
	}
	if len(ret) != 1 {
		return nil, errors.New("invalid RPC result")
	}
	// Only the entire zero word means success without a buffer. An
	// error with an empty message still has the high size bit set.
	if input.emptyResponses && ret[0] == 0 {
		return new(T), nil
	}
	ptr, size := uint32(ret[0]>>32), uint32(ret[0])
	buf, err := ReadMemory(m.Memory(), ptr, size&0x7fffffff)
	if err != nil {
		return nil, err
	}
	if ptr != 0 {
		defer free.Call(ctx, uint64(ptr))
	}
	if size>>31 != 0 {
		return nil, errors.New(string(buf))
	}
	return decode(buf)
}
