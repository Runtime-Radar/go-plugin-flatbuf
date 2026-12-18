package main

import (
	"flag"

	"google.golang.org/protobuf/compiler/protogen"
	"google.golang.org/protobuf/types/pluginpb"

	"github.com/runtime-radar/go-plugin-flatbuf/gen"
)

func main() {
	var flags flag.FlagSet
	source := flags.String("flat_source", "", "upstream proto.package:go/import/path for direct host encoding")
	protogen.Options{ParamFunc: flags.Set}.Run(func(plugin *protogen.Plugin) error {
		g, err := gen.NewGenerator(plugin)
		if err != nil {
			return err
		}

		if err := g.ConfigureFlatSource(*source); err != nil {
			return err
		}
		for _, f := range plugin.Files {
			if !f.Generate {
				continue
			}
			g.GenerateFiles(f)
		}

		plugin.SupportedFeatures = uint64(pluginpb.CodeGeneratorResponse_FEATURE_PROTO3_OPTIONAL)

		return nil
	})
}
