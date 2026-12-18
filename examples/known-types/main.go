package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"time"

	"github.com/tetratelabs/wazero"

	"github.com/runtime-radar/go-plugin-flatbuf/examples/known-types/known"
	"github.com/runtime-radar/go-plugin-flatbuf/types/known/structpb"
	"github.com/runtime-radar/go-plugin-flatbuf/types/known/timestamppb"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	ctx := context.Background()
	mc := wazero.NewModuleConfig().WithStdout(os.Stdout).WithStderr(os.Stderr).WithStartFunctions("_initialize")
	p, err := known.NewWellKnownPlugin(ctx, known.WazeroModuleConfig(mc))
	if err != nil {
		return err
	}

	plugin, err := p.LoadPath(ctx, "plugin/plugin.wasm")
	if err != nil {
		return err
	}
	defer plugin.Close(ctx)

	value, err := structpb.NewValue(map[string]interface{}{
		"A": "Sushi",
		"B": "Tempura",
	})
	if err != nil {
		return err
	}

	start := timestamppb.Now()
	end := timestamppb.New(start.AsTime().Add(1 * time.Hour))
	reply, err := plugin.Diff(ctx, &known.DiffRequest{
		Value: value,
		Start: start,
		End:   end,
	})
	if err != nil {
		return err
	}

	fmt.Printf("Duration: %s\n", reply.GetDuration().AsDuration())

	return nil
}
