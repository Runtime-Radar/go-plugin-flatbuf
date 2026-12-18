# go-plugin-flatbuf

Define a service in a `.proto` file and implement the generated Go interface in a WebAssembly plugin. The host calls the plugin through ordinary Go methods. Plugins can also call functions the host exposes.

`protoc` reads the service and message definitions at build time. At runtime, [wazero](https://github.com/tetratelabs/wazero) runs the plugin and the SDK uses **FlatBuffers for every request and response** in both directions. The generated code handles packing, memory transfers and decoding.

This is a fork of [go-plugin](https://github.com/Runtime-Radar/go-plugin) with its own Go module, generator and binary interface. [Migrating an existing plugin](#migrating-from-go-plugin) requires rebuilding it.

## Run the example

With Go 1.25 or newer, run these commands from the repository root. The generated SDK is included, so you can try the example without installing `protoc`.

```sh
cd examples/helloworld
GOOS=wasip1 GOARCH=wasm go generate main.go
go run .
```

The [host](examples/helloworld/main.go) loads two separate Wasm modules that implement the same `Greeter` interface. Each handles the same request differently.

```text
Good morning, go-plugin
Good evening, go-plugin
```

## Build a plugin

### 1. Define the service

The [greeting schema](examples/helloworld/greeting/greet.proto) uses a service comment to tell the generator which methods the plugin implements. The version belongs to the whole service.

```proto
syntax = "proto3";
package greeting;

option go_package = "github.com/runtime-radar/go-plugin-flatbuf/examples/helloworld/greeting";

// go:plugin type=plugin version=1
service Greeter {
  rpc Greet(GreetRequest) returns (GreetReply) {}
}

message GreetRequest { string name = 1; }
message GreetReply   { string message = 1; }
```

For your own project, set `go_package` to the Go import path of your generated package. Use `// go:plugin type=host` for a service the plugin can call on the host. The [host functions example](examples/host-functions) shows both directions in one schema.

### 2. Generate the Go SDK

Install `protoc` with its standard includes. Run the following commands from the repository root. Make sure your Go binary directory (usually `$(go env GOPATH)/bin`) is on your `PATH`.

```sh
go install ./cmd/protoc-gen-go-plugin-flatbuf

protoc --go-plugin-flatbuf_out=. \
  --go-plugin-flatbuf_opt=paths=source_relative \
  examples/helloworld/greeting/greet.proto
```

The generator writes Go types, getters, FlatBuffers codecs, host and guest bindings, and a companion [FlatBuffers schema](examples/helloworld/greeting/greet.fbs) beside the input file. Generate imported application messages with the same tool. You can use the SDK without running `flatc` or `protoc-gen-go`.

### 3. Implement the guest

The [morning plugin](examples/helloworld/plugin-morning/morning.go) registers its implementation in `init`. The host calls `Greet` through the generated Wasm export.

```go
type GoodMorning struct{}

func main() {}

func init() {
    greeting.RegisterGreeter(GoodMorning{})
}

func (GoodMorning) Greet(_ context.Context, req *greeting.GreetRequest) (*greeting.GreetReply, error) {
    return &greeting.GreetReply{Message: "Good morning, " + req.GetName()}, nil
}
```

**Read guest requests through getters.** The guest reads fields lazily from a borrowed buffer. For example, `req.Name` can be empty even when `req.GetName()` returns a value. Treat the request and its nested values as read-only. Copy any data you need to keep after the call returns.

Build the plugin from the repository root.

```sh
GOOS=wasip1 GOARCH=wasm go build -buildmode=c-shared \
  -o morning.wasm ./examples/helloworld/plugin-morning
```

### 4. Call it from Go

The loader checks the plugin's binary interface and service version. Use `LoadPath` for a file, `LoadReader` for an `io.Reader`, or `LoadBinary` for a byte slice.

```go
func greet(ctx context.Context, name string) (*greeting.GreetReply, error) {
    loader, err := greeting.NewGreeterPlugin(ctx)
    if err != nil {
        return nil, err
    }

    plugin, err := loader.LoadPath(ctx, "morning.wasm")
    if err != nil {
        return nil, err
    }
    defer plugin.Close(ctx)

    return plugin.Greet(ctx, &greeting.GreetRequest{Name: name})
}
```

The host validates the response and copies it into Go-owned memory before releasing the guest buffer. The caller can keep the reply after `plugin.Close`. The host also validates incoming requests from guest callbacks.

### Empty plugin responses

The generated loader opts into empty replies once per service instance through an optional `<service>_enable_empty_responses` export. When the method succeeds and `IsEmptyFB()` reports no populated fields, the guest returns a zero result word. The host creates the zero-valued response directly, skipping guest allocation, serialization, validation and the call to `free`. Nonempty responses still use a validated FlatBuffer. Explicitly present optional values, oneof alternatives, nested messages and non-nil collections retain their presence, including zero and empty values. Errors keep their error flag even when the message is empty.

Older FlatBuffers hosts and plugins continue using ordinary serialized responses. Regenerate and rebuild both sides to use the optimization. Requests and host callbacks are unchanged.

## Run several instances

Each instance reuses its own input buffer. **Run one call at a time per instance.** For parallel work, create a separate instance for each worker.

### Encode once for several plugins

A typed call such as `Greet` packs its argument automatically. When several plugins receive the same input, use [`wire.Marshal`](wire/wire.go) once and pass the resulting bytes to each instance.

```go
func greetAll(ctx context.Context, instances []greeting.GreeterInstance) error {
    data := wire.Marshal(&greeting.GreetRequest{Name: "Go"})
    for _, plugin := range instances {
        reply, err := plugin.GreetEncoded(ctx, data)
        if err != nil {
            return err
        }
        fmt.Println(reply.GetMessage())
    }
    return nil
}
```

`GreetEncoded` expects a trusted FlatBuffer containing the complete request. For untrusted input, use `greeting.UnmarshalGreetRequestFB` to validate and copy the message before calling `Greet`. The low-level `ReadGreetRequestFB` and `DecodeGreetRequestFB` helpers assume a trusted table.

### Compile once for several workers

The `Load*` methods create a runtime for each instance and close it with that instance. To share compiled code across workers, manage the runtime yourself.

1. Create a runtime with `greeting.DefaultWazeroRuntime()(ctx)`. If the service uses host functions, register them once with `loader.InstantiateHost(ctx, r, callbacks)`.
2. Compile the Wasm bytes once with `r.CompileModule(ctx, wasm)`.
3. Call `loader.Instantiate(ctx, r, code)` for each worker.
4. Close the instances, then the compiled module, then the runtime.

If your application already instantiated and initialized the module, call `loader.Bind(ctx, module)`. Success transfers ownership of the module to the returned instance. On failure, the caller still owns it. A `*wasm.ABIError` exposes the complete version word for application-level routing. A service version mismatch within the FlatBuffers ABI is a separate error.

The [shared runtime test](tests/fields/flat_test.go) demonstrates both forms of reuse.

### Encode from an existing Go package

If the host already uses Go types generated from the same proto package, `flat_source` generates host-only packers that accept those types directly. For example, a host using Tetragon can add this option to its generator invocation.

```sh
--go-plugin-flatbuf_opt=flat_source=tetragon:github.com/cilium/tetragon/api/v1/tetragon
```

Give the SDK a separate Go import path. The upstream types reachable from the service must have matching fields, getters and oneof wrappers. For a `DetectReq` containing a single event message, build the event and its request envelope in the same builder.

```go
builder.Reset()
eventOffset := guest.PackGetEventsResponseFB(builder, event)
builder.Finish(api.WrapDetectReqFB(builder, eventOffset))
reply, err := detector.DetectEncoded(ctx, builder.FinishedBytes())
```

Wait until all callers finish before resetting the builder or changing its bytes.

## Schema compatibility

**Field declaration order determines FlatBuffers slots.** Each field takes one slot, including each oneof alternative. Append new fields and keep existing slots in place. Reordering fields or changing their types can break compatibility even when protobuf field numbers stay the same. Increment the service version for incompatible changes.

The generator supports unary services, scalars, enums, explicit presence, nested messages, oneofs, maps, repeated fields and [well-known types](types/known). Maps use vectors of entry tables. Repeated byte strings use vectors of single-field tables. Validation limits nesting to 64 tables and bounds traversal of shared objects.

Streaming methods, extensions, groups and weak fields are unsupported. Generated Go messages do not implement protobuf reflection.

## Migrating from go-plugin

The loader rejects plugins built for the original protobuf ABI. The high 32 bits of the version export identify the FlatBuffers ABI, and the low 32 bits hold the service version.

1. Update Go imports to `github.com/runtime-radar/go-plugin-flatbuf`, including imports for well-known types.
2. Switch to `--go-plugin-flatbuf_out` and `--go-plugin-flatbuf_opt`. Remove per-method format annotations, field projections and format build tags.
3. Remove obsolete generated files and regenerate the SDK for both sides. Use getters in guest request handlers. For manual serialization, use `wire.Marshal` and the generated `Unmarshal<Type>FB` functions.
4. Rebuild the host and every plugin before deploying them together.

## Examples and tests

| Example | What it shows |
| --- | --- |
| [Hello world](examples/helloworld) | Load two plugins with the same interface |
| [Host functions](examples/host-functions) | Call host-provided functions from a guest |
| [Host function library](examples/host-function-library) | Register callbacks from a separate package |
| [WASI](examples/wasi) | Give a plugin access to an embedded filesystem |
| [Well-known types](examples/known-types) | Use timestamps, durations and structured values |

Run `make protoc` to regenerate the repository's SDKs. Run `make test` to build the Wasm modules and run the short Go test suite.
