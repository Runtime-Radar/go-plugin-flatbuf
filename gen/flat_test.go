package gen

import (
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/compiler/protogen"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/descriptorpb"
	"google.golang.org/protobuf/types/pluginpb"
)

func TestUpstreamPackers(t *testing.T) {
	// Only the service graph has to match the upstream Go binding. The local
	// SDK still covers every message in the file, including Unused.
	file := &descriptorpb.FileDescriptorProto{
		Name: proto.String("service.proto"), Package: proto.String("sample"), Syntax: proto.String("proto3"),
		Options: &descriptorpb.FileOptions{GoPackage: proto.String("example.org/sdk")},
		MessageType: []*descriptorpb.DescriptorProto{
			{Name: proto.String("Request"), Field: []*descriptorpb.FieldDescriptorProto{{
				Name: proto.String("event"), Number: proto.Int32(1), Type: descriptorpb.FieldDescriptorProto_TYPE_MESSAGE.Enum(), TypeName: proto.String(".sample.Event"),
			}}},
			{Name: proto.String("Event")},
			{Name: proto.String("Unused")},
		},
		Service: []*descriptorpb.ServiceDescriptorProto{{
			Name: proto.String("Example"), Method: []*descriptorpb.MethodDescriptorProto{{
				Name: proto.String("Call"), InputType: proto.String(".sample.Request"), OutputType: proto.String(".sample.Event"),
			}},
		}},
	}
	plugin, err := (protogen.Options{}).New(&pluginpb.CodeGeneratorRequest{
		ProtoFile: []*descriptorpb.FileDescriptorProto{file}, FileToGenerate: []string{"service.proto"},
	})
	require.NoError(t, err)
	plugin.Files[0].Services[0].Comments.Leading = " go:plugin type=plugin version=2"
	gen, err := NewGenerator(plugin)
	require.NoError(t, err)
	for _, bad := range []string{"sample", "sample:example.org/sdk", "other:example.org/source"} {
		require.Error(t, gen.ConfigureFlatSource(bad))
	}
	require.NoError(t, gen.ConfigureFlatSource("sample:example.org/source"))
	gen.GenerateFiles(plugin.Files[0])
	resp := plugin.Response()
	require.Empty(t, resp.GetError())
	out := map[string]string{}
	for _, f := range resp.File {
		out[f.GetName()] = f.GetContent()
	}
	host := out["example.org/sdk/service_flat_source.pb.go"]
	require.Contains(t, host, "//go:build !wasip1")
	require.Contains(t, host, "PackRequestFB(")
	require.Contains(t, host, "PackEventFB(")
	require.NotContains(t, host, "Unused")
	require.Contains(t, out["example.org/sdk/service_flat.pb.go"], "WrapRequestFB(")
	require.Contains(t, out["example.org/sdk/service.fbs"], "table sample_Unused")
}
