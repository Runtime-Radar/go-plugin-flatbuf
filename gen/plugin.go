package gen

import (
	"fmt"
	"strings"

	"google.golang.org/protobuf/compiler/protogen"
)

func (gg *Generator) generatePluginFile(f *fileInfo) {
	// This file will be imported by plugins written in Go
	filename := f.GeneratedFilenamePrefix + "_plugin.pb.go"
	g := gg.plugin.NewGeneratedFile(filename, f.GoImportPath)

	if len(f.pluginServices) == 0 && f.hostService == nil {
		g.Skip()
	}

	// Build constraints
	g.P("//go:build wasip1")

	// Generate header
	gg.generateHeader(g, f)

	// Generate exported functions that wrap interfaces
	for _, service := range f.pluginServices {
		genPlugin(g, f, service)
	}

	genHostFunctions(g, f)
}

func genPlugin(g *protogen.GeneratedFile, f *fileInfo, service *serviceInfo) {
	serviceVar := strings.ToLower(service.GoName[:1]) + service.GoName[1:]

	// API version
	g.P("const ", service.GoName, "PluginAPIVersion = ", service.Version)
	g.P(fmt.Sprintf(`
		//go:wasmexport %s_api_version
		func _%s_api_version() uint64 {
			return %s | %sPluginAPIVersion
		}`,
		toSnakeCase(service.GoName), toSnakeCase(service.GoName), g.QualifiedGoIdent(wire.Ident("ABI")), service.GoName,
	))

	// New hosts opt in once per service instance. Older hosts need a full
	// FlatBuffer even for the zero value.
	enabled := serviceVar + "EmptyResponses"
	g.P("var ", enabled, " bool")
	g.P("//go:wasmexport ", toSnakeCase(service.GoName), "_enable_empty_responses")
	g.P("func _enable", service.GoName, "EmptyResponses(){", enabled, "=true}")

	// Variable definition
	g.P("var ", serviceVar, " ", service.GoName)

	// Register function
	g.P("func Register", service.GoName, "(p ", service.GoName, ") {")
	g.P(serviceVar, "= p")
	g.P("}")

	// Exported functions
	for _, method := range service.Methods {
		exportedName := toSnakeCase(service.GoName + method.GoName)
		g.P("//go:wasmexport ", exportedName)
		g.P("func _", exportedName, "(ptr, size uint32) uint64 {")
		g.P("b := ", g.QualifiedGoIdent(pluginWasmPackage.Ident("PtrToByte")), "(ptr, size)")

		g.P("req:=", helper(method.Input, "Read"), "(", wire.Ident("Root"), "(b))")
		g.P("resp,err:=", serviceVar, ".", method.GoName, "(", contextPackage.Ident("Background"), "(),req)")
		g.P("if err==nil && ", enabled, " && resp.IsEmptyFB(){return 0}")
		g.P("var out []byte;var mask uint64;if err!=nil{out=[]byte(err.Error());mask=", ErrorMaskBit, "}else{out=", wire.Ident("Marshal"), "(resp)}")
		g.P("p,n:=", pluginWasmPackage.Ident("ByteToPtr"), "(out);return uint64(p)<<32|uint64(n)|mask}")
	}
}

func genHostFunctions(g *protogen.GeneratedFile, f *fileInfo) {
	if f.hostService == nil {
		return
	}

	g.Import(unsafePackage)

	// Host functions
	structName := strings.ToLower(f.hostService.GoName[:1]) + f.hostService.GoName[1:]
	g.P("type ", structName, " struct{}")
	g.P()
	g.P("func New", f.hostService.GoName, "()", f.hostService.GoName, "{")
	g.P("	return ", structName, "{}")
	g.P("}")

	for _, method := range f.hostService.Methods {
		importedName := toSnakeCase(method.GoName)
		g.P("//go:wasmimport ", f.hostService.Module, " ", importedName)
		g.P("func _", importedName, "(ptr,size uint32)uint64")
		g.P("func(h ", structName, ") ", method.GoName, "(ctx ", contextPackage.Ident("Context"), ",request *", method.Input.GoIdent, ")(*", method.Output.GoIdent, ",error){")
		g.P("ptr,size:=", pluginWasmPackage.Ident("ByteToPtr"), "(", wire.Ident("Marshal"), "(request))")
		g.P("defer ", pluginWasmPackage.Ident("Free"), "(ptr)")
		g.P("result:=_", importedName, "(ptr,size);ptr,size=uint32(result>>32),uint32(result)")
		g.P("defer ", pluginWasmPackage.Ident("Free"), "(ptr)")
		g.P("if size & ", ErrorMaskBit, "!=0{return nil,", errorsPackage.Ident("New"), "(string(", pluginWasmPackage.Ident("PtrToByte"), "(ptr,size &^ ", ErrorMaskBit, ")))}")
		g.P("return ", helper(method.Output, "Unmarshal"), "(", pluginWasmPackage.Ident("PtrToByte"), "(ptr,size))}")
	}
}
