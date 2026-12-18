# Hello World Example
This example shows how to define plugin interfaces, generate Go code and use it.

## Generate Go code
A proto file is under `./greeting`.

```shell
$ protoc --go-plugin-flatbuf_out=. --go-plugin-flatbuf_opt=paths=source_relative greeting/greet.proto
```

## Compile a plugin
Use Go to compile the plugin to Wasm.

```shell
$ GOOS=wasip1 GOARCH=wasm go generate main.go
```

## Run
`main.go` loads the above two plugins.

```shell
$ go run main.go
Good morning, go-plugin
Good evening, go-plugin
```
