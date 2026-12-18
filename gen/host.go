package gen

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"google.golang.org/protobuf/compiler/protogen"
)

func (gg *Generator) generateHostFile(f *fileInfo) {
	filename := f.GeneratedFilenamePrefix + "_host.pb.go"
	g := gg.plugin.NewGeneratedFile(filename, f.GoImportPath)

	if len(f.pluginServices) == 0 && f.hostService == nil {
		g.Skip()
	}

	// Build constraints
	g.P("//go:build !wasip1")

	gg.generateHeader(g, f)
	gg.genHostFunctions(g, f)

	for _, service := range f.pluginServices {
		genHost(g, f, service)
	}
}

func (gg *Generator) genHostFunctions(g *protogen.GeneratedFile, f *fileInfo) {
	if f.hostService == nil {
		return
	}

	// Define host functions
	structName := "_" + strings.ToLower(f.hostService.GoName[:1]) + f.hostService.GoName[1:]
	g.P(fmt.Sprintf(`
		const (
			i32 = api.ValueTypeI32
			i64 = api.ValueTypeI64
		)

		type %s struct {
			%s
		}
		`, structName, f.hostService.GoName))

	// Define exporting functions
	// If it is only distributable host-functions, i.e. there is no plugin service definition
	if len(f.pluginServices) == 0 {
		g.P(fmt.Sprintf(`
		// Instantiate a Go-defined module named "%s" that exports host functions.
		func Instantiate(ctx %s, r %s, hostFunctions %s) error {
			envBuilder := r.NewHostModuleBuilder("%s")
			h := %s{hostFunctions}`,
			f.hostService.Module,
			g.QualifiedGoIdent(contextPackage.Ident("Context")),
			g.QualifiedGoIdent(wazeroPackage.Ident("Runtime")),
			f.hostService.GoName,
			f.hostService.Module,
			structName))
	} else {
		g.P(fmt.Sprintf(`
		// Instantiate a Go-defined module named "%s" that exports host functions.
		func (h %s) Instantiate(ctx %s, r %s) error {
			envBuilder := r.NewHostModuleBuilder("%s")`,
			f.hostService.Module,
			structName,
			g.QualifiedGoIdent(contextPackage.Ident("Context")),
			g.QualifiedGoIdent(wazeroPackage.Ident("Runtime")),
			f.hostService.Module))
	}

	for _, method := range f.hostService.Methods {
		g.P(fmt.Sprintf(`
			envBuilder.NewFunctionBuilder().
			WithGoModuleFunction(api.GoModuleFunc(h._%s), []api.ValueType{i32, i32}, []api.ValueType{i64}).
			WithParameterNames("offset", "size").
			Export("%s")`,
			method.GoName, toSnakeCase(method.GoName)))
	}
	g.P(`
			_, err := envBuilder.Instantiate(ctx)
			return err
		}
`)

	errorHandling := `if err != nil {
			panic(err)
		}`
	for _, method := range f.hostService.Methods {
		g.P(method.Comments.Leading, fmt.Sprintf(`
			func (h %s) _%s(ctx %s, m %s, stack []uint64) {`,
			structName,
			method.GoName,
			g.QualifiedGoIdent(contextPackage.Ident("Context")),
			g.QualifiedGoIdent(wazeroAPIPackage.Ident("Module")),
		))
		g.P("offset, size := uint32(stack[0]), uint32(stack[1])")
		g.P("buf, err := ", g.QualifiedGoIdent(pluginWasmPackage.Ident("ReadMemory")), "(m.Memory(), offset, size)")
		g.P(errorHandling)

		g.P("request,err:=", helper(method.Input, "Unmarshal"), "(buf)")
		g.P(errorHandling)

		g.P("resp, err := h.", method.GoName, "(ctx, request)")
		g.P("var mask uint64;if err!=nil{buf=[]byte(err.Error());mask=", ErrorMaskBit, "}else{buf=", wire.Ident("Marshal"), "(resp)}")
		g.P("ptr, err := ", g.QualifiedGoIdent(pluginWasmPackage.Ident("WriteMemory")), "(ctx, m, buf)")
		g.P(errorHandling)

		g.P("ptrLen := (ptr << uint64(32)) | uint64(len(buf))")
		g.P("stack[0] = ptrLen | mask")
		g.P("}")
	}
}

func genHost(g *protogen.GeneratedFile, f *fileInfo, service *serviceInfo) {
	pluginName := service.GoName + "Plugin"

	if f.hostService != nil {
		g.P("func(p *", pluginName, ") InstantiateHost(ctx ", contextPackage.Ident("Context"), ",r ", wazeroPackage.Ident("Runtime"), ",h ", f.hostService.GoName, ") error{return (_", strings.ToLower(f.hostService.GoName[:1])+f.hostService.GoName[1:], "{h}).Instantiate(ctx,r)}")
	}
	g.P("const ", pluginName, "APIVersion = ", service.Version)
	g.P(fmt.Sprintf(`
		type %s struct {
			newRuntime   func(%s) (%s, error)
			moduleConfig %s
		}`,
		pluginName,
		g.QualifiedGoIdent(contextPackage.Ident("Context")),
		g.QualifiedGoIdent(wazeroPackage.Ident("Runtime")),
		g.QualifiedGoIdent(wazeroPackage.Ident("ModuleConfig")),
	))

	g.P(fmt.Sprintf(
		"func New%s(ctx %s, opts ...wazeroConfigOption) (*%s, error) {",
		pluginName,
		g.QualifiedGoIdent(contextPackage.Ident("Context")),
		pluginName,
	))
	g.P(fmt.Sprintf(`o := &WazeroConfig{
				newRuntime: DefaultWazeroRuntime(),
				moduleConfig: %s().WithStartFunctions("_initialize"),
			}

			for _, opt := range opts {
				opt(o)
			}

			return &%s{
				newRuntime:   o.newRuntime,
				moduleConfig: o.moduleConfig,
			}, nil
		}
	`,
		g.QualifiedGoIdent(wazeroPackage.Ident("NewModuleConfig")),
		pluginName,
	))

	// Plugin loading
	structName := strings.ToLower(service.GoName[:1]) + service.GoName[1:]
	var hostFunctionsArg, hostFunctionsCallArg, exportHostFunctions string
	if f.hostService != nil {
		hostFunctionsArg = ", hostFunctions " + f.hostService.GoName
		hostFunctionsCallArg = ", hostFunctions"
		exportHostFunctions = `
		h := _` + strings.ToLower(f.hostService.GoName[:1]) + f.hostService.GoName[1:] + `{hostFunctions}

		if err := h.Instantiate(ctx, r); err != nil {
			return nil, err
		}`
	}

	instanceName := service.GoName + "Instance"
	g.P("// ", instanceName, " owns one guest. Serialize calls on each instance.")
	g.P("type ", instanceName, " interface {")
	g.P("Close(ctx ", contextPackage.Ident("Context"), ") error")
	g.P(service.GoName)
	for _, m := range service.Methods {
		g.P(m.GoName, "Encoded(ctx ", contextPackage.Ident("Context"), ", data []byte)(*", m.Output.GoIdent, ",error)")
	}
	g.P("}")

	// LoadPath: read file, delegate to LoadBinary.
	g.P(fmt.Sprintf("func (p *%s) LoadPath(ctx %s, pluginPath string %s) (%s, error) {",
		pluginName,
		g.QualifiedGoIdent(contextPackage.Ident("Context")),
		hostFunctionsArg,
		instanceName,
	))
	g.P(fmt.Sprintf(`b, err := %s(pluginPath)
		if err != nil {
			return nil, err
		}
		return p.LoadBinary(ctx, b%s)
	}
`,
		g.QualifiedGoIdent(osPackage.Ident("ReadFile")),
		hostFunctionsCallArg,
	))

	// LoadReader: read all, delegate to LoadBinary.
	g.P(fmt.Sprintf("func (p *%s) LoadReader(ctx %s, reader %s %s) (%s, error) {",
		pluginName,
		g.QualifiedGoIdent(contextPackage.Ident("Context")),
		g.QualifiedGoIdent(ioPackage.Ident("Reader")),
		hostFunctionsArg,
		instanceName,
	))
	g.P(fmt.Sprintf(`b, err := %s(reader)
		if err != nil {
			return nil, err
		}
		return p.LoadBinary(ctx, b%s)
	}
`,
		g.QualifiedGoIdent(ioPackage.Ident("ReadAll")),
		hostFunctionsCallArg,
	))

	// LoadBinary: canonical implementation.
	g.P(fmt.Sprintf("func (p *%s) LoadBinary(ctx %s, b []byte %s) (%s, error) {",
		pluginName,
		g.QualifiedGoIdent(contextPackage.Ident("Context")),
		hostFunctionsArg,
		instanceName,
	))

	// Ownership differs between LoadBinary and Instantiate. Only LoadBinary
	// owns the runtime. Neither path should retain a failed module.
	g.P("r,err:=p.newRuntime(ctx); if err!=nil{return nil,err}")
	g.P("success:=false;defer func(){if !success{r.Close(ctx)}}()")
	g.P(exportHostFunctions)
	g.P("code,err:=r.CompileModule(ctx,b);if err!=nil{return nil,err}")
	g.P("instance,err:=p.instantiate(ctx,r,code,p.moduleConfig);if err!=nil{return nil,err};instance.runtime=r;success=true;return instance,nil}")
	g.P("// Instantiate borrows r and code. Install WASI and any host imports once on r before use.")
	g.P("func(p *", pluginName, ") Instantiate(ctx ", contextPackage.Ident("Context"), ",r ", wazeroPackage.Ident("Runtime"), ",code ", wazeroPackage.Ident("CompiledModule"), ")(", instanceName, ",error){")
	g.P("instance,err:=p.instantiate(ctx,r,code,p.moduleConfig.WithName(\"\"));if err!=nil{return nil,err};return instance,nil}")
	g.P("func(p *", pluginName, ") instantiate(ctx ", contextPackage.Ident("Context"), ",r ", wazeroPackage.Ident("Runtime"), ",code ", wazeroPackage.Ident("CompiledModule"), ", config ", wazeroPackage.Ident("ModuleConfig"), ")(*", structName, "Plugin,error){")
	g.P("module,err:=r.InstantiateModule(ctx,code,config);if err!=nil{return nil,err}")
	g.P("instance,err:=p.bind(ctx,module);if err!=nil{module.Close(ctx);return nil,err};return instance,nil}")
	g.P("// Bind takes ownership of an initialized module on success only. The caller owns its runtime.")
	g.P("func(p *", pluginName, ") Bind(ctx ", contextPackage.Ident("Context"), ",module ", wazeroAPIPackage.Ident("Module"), ")(", instanceName, ",error){")
	g.P("instance,err:=p.bind(ctx,module);if err!=nil{return nil,err};return instance,nil}")
	g.P("func(p *", pluginName, ") bind(ctx ", contextPackage.Ident("Context"), ",module ", wazeroAPIPackage.Ident("Module"), ")(*", structName, "Plugin,error){")
	g.P(fmt.Sprintf(`
		// Compare API versions with the loading plugin
		apiVersion := module.ExportedFunction("%s_api_version")
		if apiVersion == nil {
			return nil, %s("%s_api_version is not exported")
		}
		results, err := apiVersion.Call(ctx)
		if err != nil {
			return nil, err
		} else if len(results) != 1 || apiVersion.Definition().ResultTypes()[0] != %s {
			return nil, %s("invalid %s_api_version signature")
		}
		if results[0] & 0xffffffff00000000 != %s { return nil, &%s{Version:results[0]} }
 if uint32(results[0]) != %sAPIVersion {
			return nil, %s("API version mismatch, host: %%d, plugin: %%d", %sAPIVersion, uint32(results[0]))
		}
`,
		toSnakeCase(service.GoName),
		g.QualifiedGoIdent(errorsPackage.Ident("New")),
		toSnakeCase(service.GoName),
		g.QualifiedGoIdent(wazeroAPIPackage.Ident("ValueTypeI64")),
		g.QualifiedGoIdent(errorsPackage.Ident("New")),
		toSnakeCase(service.GoName),
		g.QualifiedGoIdent(wire.Ident("ABI")), g.QualifiedGoIdent(pluginWasmPackage.Ident("ABIError")), pluginName, g.QualifiedGoIdent(fmtPackage.Ident("Errorf")), pluginName,
	))

	errorsNew := g.QualifiedGoIdent(errorsPackage.Ident("New"))
	for _, method := range service.Methods {
		varName := "rpc" + method.GoName
		funcName := toSnakeCase(service.GoName + method.GoName)
		g.P(varName, `:= module.ExportedFunction("`, funcName, `")`)
		g.P("if ", varName, `== nil { return nil, `, errorsNew, `("`, funcName, ` is not exported")}`)
	}

	g.P("if module.ExportedFunction(\"malloc\")==nil || module.ExportedFunction(\"free\")==nil{return nil,", errorsNew, "(\"missing guest allocator\")}")
	g.P("var input ", pluginWasmPackage.Ident("InputBuffer"))
	g.P("if err:=input.EnableEmptyResponses(ctx,module,", strconv.Quote(toSnakeCase(service.GoName)+"_enable_empty_responses"), ");err!=nil{return nil,err}")
	g.P("return &", structName, "Plugin{module:module,input:input,")
	for _, method := range service.Methods {
		varName := "rpc" + method.GoName
		g.P(varName, ": ", varName, ",")
	}
	g.P("},nil}")
	g.P("func(p *", structName, "Plugin) Close(ctx ", contextPackage.Ident("Context"), ")error{if p.runtime!=nil{return p.runtime.Close(ctx)};return p.module.Close(ctx)}")
	// Struct definition
	moduleType := g.QualifiedGoIdent(wazeroAPIPackage.Ident("Module"))
	funcType := g.QualifiedGoIdent(wazeroAPIPackage.Ident("Function"))
	g.P("type ", structName, "Plugin struct{")
	g.P("runtime ", wazeroPackage.Ident("Runtime"))
	g.P("module ", moduleType)
	g.P("input ", pluginWasmPackage.Ident("InputBuffer"))
	for _, m := range service.Methods {
		g.P("rpc"+m.GoName, " ", funcType)
	}
	g.P("}")
	for _, m := range service.Methods {
		ctx := contextPackage.Ident("Context")
		field := "rpc" + m.GoName
		g.P("func(p *", structName, "Plugin) ", m.GoName, "(ctx ", ctx, ", request *", m.Input.GoIdent, ")(*", m.Output.GoIdent, ",error){")
		g.P("return p.", m.GoName, "Encoded(ctx,", wire.Ident("Marshal"), "(request))}")
		g.P("// ", m.GoName, "Encoded accepts a trusted FlatBuffer containing the full request.")
		g.P("func(p *", structName, "Plugin) ", m.GoName, "Encoded(ctx ", ctx, ", data []byte)(*", m.Output.GoIdent, ",error){")
		g.P("return ", pluginWasmPackage.Ident("Call"), "(ctx,p.module,&p.input,p.", field, ",data,", helper(m.Output, "Unmarshal"), ")}")
	}
}

var matchFirstCap = regexp.MustCompile("(.)([A-Z][a-z]+)")
var matchAllCap = regexp.MustCompile("([a-z0-9])([A-Z])")

func toSnakeCase(str string) string {
	snake := matchFirstCap.ReplaceAllString(str, "${1}_${2}")
	snake = matchAllCap.ReplaceAllString(snake, "${1}_${2}")
	return strings.ToLower(snake)
}
