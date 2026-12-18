GOPATH := $(shell go env GOPATH)
GOBIN ?= $(if $(GOPATH),$(GOPATH)/bin,/usr/local/bin)

go_sources := $(shell find cmd encoding gen genid version wasm wire -name "*.go")
ifdef VERSION
	LDFLAGS := -ldflags="-X github.com/runtime-radar/go-plugin-flatbuf/version.Version=${VERSION}"
endif

.PHONY: build
build: $(GOBIN)/protoc-gen-go-plugin-flatbuf

$(GOBIN)/protoc-gen-go-plugin-flatbuf: $(go_sources)
	go build ${LDFLAGS} -o $(GOBIN)/protoc-gen-go-plugin-flatbuf cmd/protoc-gen-go-plugin-flatbuf/main.go

go_examples := $(shell find examples -path "*/plugin*/*.go")
.PHONY: build.examples
build.examples: $(go_examples:.go=.wasm)

go_tests := $(shell find tests -path "*/plugin*/*.go")
.PHONY: build.tests
build.tests: $(go_tests:.go=.wasm)

%.wasm: %.go $(GOBIN)/protoc-gen-go-plugin-flatbuf
	GOOS=wasip1 GOARCH=wasm go build -o $@ -buildmode=c-shared $<

proto_files := $(shell find examples tests types -name "*.proto")
.PHONY: protoc
protoc: build
	@set -e; for f in $(proto_files); do \
		protoc --plugin=protoc-gen-go-plugin-flatbuf=$(GOBIN)/protoc-gen-go-plugin-flatbuf \
			--go-plugin-flatbuf_out=. --go-plugin-flatbuf_opt=paths=source_relative "$$f"; \
	done

.PHONY: fmt
fmt: $(proto_files)
	@for f in $^; do \
		clang-format -i $$f; \
	done

.PHONY: test
test: build.tests build.examples
	go test -v -short ./...
