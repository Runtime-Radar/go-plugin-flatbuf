# WASI Example
This example shows how to access the local files.

## Generate Go code
A proto file is under `./cat`.

```shell
$ protoc --go-plugin-flatbuf_out=. --go-plugin-flatbuf_opt=paths=source_relative cat/cat.proto
```

## Pass fs.FS in a host
A host can control which files/dirs plugins can access.

```go
import (
    "github.com/runtime-radar/go-plugin-flatbuf/examples/wasi/cat"
)

//go:embed testdata/hello.txt

var f embed.FS

func run() error {
        ctx := context.Background()
		mc := wazero.NewModuleConfig().
            WithStdout(os.Stdout). // Attach stdout so that the plugin can write outputs to stdout
            WithStderr(os.Stderr). // Attach stderr so that the plugin can write errors to stderr
            WithStartFunctions("_initialize").WithFS(f) // Loaded plugins can access only files that the host allows.
        p, err := cat.NewFileCatPlugin(ctx, cat.WazeroModuleConfig(mc))
```

In this example, the host just passes `testdata/hello.txt` via `FileCatPluginOption`, but you can pass whatever you want.
Please refer to [io/fs][io/fs].

## Open a file in a plugin
A plugin can open a file as usual.

```go
b, err := os.ReadFile(request.GetFilePath())
if err != nil {
    return nil, err
}
```

## Compile a plugin
Use Go to compile the plugin to Wasm.

```shell
$ GOOS=wasip1 GOARCH=wasm go build -buildmode=c-shared -o plugin/plugin.wasm plugin/plugin.go
```

## Run
`main.go` loads the above plugin.

```shell
$ go run main.go
File loading...
Hello WASI!
```

[io/fs]: https://pkg.go.dev/io/fs
