package gen

import (
	"fmt"
	"strings"

	"google.golang.org/protobuf/compiler/protogen"
	pr "google.golang.org/protobuf/reflect/protoreflect"
)

// Upstream messages have the same getters but live in another Go package.
// Generate host-only functions so guests never import the upstream runtime.
type sourcePack struct {
	pkg    string
	path   protogen.GoImportPath
	prefix string
	files  map[string]*protogen.File
}

func (s *sourcePack) ident(m *protogen.Message, id protogen.GoIdent) protogen.GoIdent {
	if s == nil {
		return id
	}
	if string(m.Desc.ParentFile().Package()) == s.pkg {
		return s.path.Ident(id.GoName)
	}
	return s.files[m.Desc.ParentFile().Path()].GoImportPath.Ident(id.GoName)
}

func (s *sourcePack) function(m *protogen.Message) string {
	if string(m.Desc.ParentFile().Package()) == s.pkg {
		return "Pack" + m.GoIdent.GoName + "FB"
	}
	return s.prefix + tableName(m)
}

func (gg *Generator) generateSource(file *fileInfo) {
	g := gg.plugin.NewGeneratedFile(file.GeneratedFilenamePrefix+"_flat_source.pb.go", file.GoImportPath)
	g.P("//go:build !wasip1")
	gg.generateHeader(g, file)
	s := &sourcePack{gg.sourcePackage, gg.sourcePath, fileVarName(file.File, "pack"), gg.plugin.FilesByPath}
	seen := map[*protogen.Message]bool{}
	var visit func(*protogen.Message)
	visit = func(m *protogen.Message) {
		if seen[m] {
			return
		}
		seen[m] = true
		if !m.Desc.IsMapEntry() {
			generatePack(g, m, s)
		}
		for _, f := range m.Fields {
			child := f.Message
			if child == nil {
				continue
			}
			if child.Desc.IsMapEntry() || string(child.Desc.ParentFile().Package()) != s.pkg {
				visit(child)
			}
		}
	}
	for _, m := range file.allMessages {
		if gg.sourceMessages[m.Message] {
			visit(m.Message)
		}
	}
	if len(seen) == 0 {
		g.Skip()
	}
}

func generatePack(g *protogen.GeneratedFile, m *protogen.Message, s *sourcePack) {
	if s == nil {
		generateEmpty(g, m)
		// A single-message envelope can wrap a prebuilt upstream offset without
		// converting the child into SDK types or discarding the request table.
		if len(m.Fields) == 1 && m.Fields[0].Message != nil && !vector(m.Fields[0]) && !oneof(m.Fields[0]) {
			g.P("func ", helper(m, "Wrap"), "(b *", fb.Ident("Builder"), ", child ", fb.Ident("UOffsetT"), ") ", fb.Ident("UOffsetT"), "{")
			g.P("b.StartObject(1);b.PrependUOffsetTSlot(0,child,0);return b.EndObject()}")
		}
		g.P("func(x *", m.GoIdent, ") PackFB(b *", fb.Ident("Builder"), ") ", fb.Ident("UOffsetT"), "{")
	} else {
		g.P("func ", s.function(m), "(b *", fb.Ident("Builder"), ", x *", s.ident(m, m.GoIdent), ") ", fb.Ident("UOffsetT"), "{")
	}
	// A nil RPC root still has a valid empty table. Nested nil messages
	// are omitted by the caller, preserving their presence.
	g.P("if x==nil{b.StartObject(0);return b.EndObject()}")
	packTable(g, m, s)
	g.P("return b.EndObject()}")
}

func packTable(g *protogen.GeneratedFile, m *protogen.Message, s *sourcePack) {
	value := func(f *protogen.Field) string {
		if m.Desc.IsMapEntry() && s != nil {
			return "entry" + f.GoName
		}
		return "x.Get" + f.GoName + "()"
	}
	// Child objects must be finished before their parent starts.
	for i, f := range m.Fields {
		if !vector(f) && scalars[f.Desc.Kind()].size != 0 {
			continue
		}
		off := fmt.Sprintf("o%d", i)
		g.P("var ", off, " ", fb.Ident("UOffsetT"))
		switch {
		case oneof(f):
			g.P("if _,ok:=x.Get", f.Oneof.GoName, "().(*", s.ident(m, f.GoIdent), ");ok{")
		case f.Desc.HasPresence() && f.Message == nil:
			g.P("if x.", f.GoName, "!=nil{")
		default:
			g.P("{")
		}
		g.P("v:=", value(f))
		switch {
		case vector(f):
			g.P("if v!=nil{")
			packVector(g, f, off, s)
			g.P("}")
		case f.Message != nil:
			if !oneof(f) {
				g.P("if v!=nil{")
			}
			packChild(g, f.Message, off, "v", s)
			if !oneof(f) {
				g.P("}")
			}
		case f.Desc.Kind() == pr.StringKind:
			if !f.Desc.HasPresence() {
				g.P("if v!=\"\"{")
			}
			g.P(off, "=b.CreateString(v)")
			if !f.Desc.HasPresence() {
				g.P("}")
			}
		case f.Desc.Kind() == pr.BytesKind:
			if oneof(f) {
				g.P(off, "=b.CreateByteVector(v)")
			} else {
				g.P("if v!=nil{", off, "=b.CreateByteVector(v)}")
			}
		}
		g.P("}")
	}
	g.P("b.StartObject(", len(m.Fields), ")")
	for i, f := range m.Fields {
		sc := scalars[f.Desc.Kind()]
		if vector(f) || sc.size == 0 {
			g.P("b.PrependUOffsetTSlot(", i, ",o", i, ",0)")
			continue
		}
		v := strings.ToLower(sc.name) + "(" + value(f) + ")"
		switch {
		case oneof(f):
			g.P("if _,ok:=x.Get", f.Oneof.GoName, "().(*", s.ident(m, f.GoIdent), ");ok{")
		case f.Desc.HasPresence():
			g.P("if x.", f.GoName, "!=nil{")
		default:
			g.P("b.Prepend", sc.name, "Slot(", i, ",", v, ",", sc.zero, ")")
			continue
		}
		g.P("b.Prepend", sc.name, "(", v, ");b.Slot(", i, ")}")
	}
}

func packVector(g *protogen.GeneratedFile, f *protogen.Field, off string, s *sourcePack) {
	if sc := scalars[f.Desc.Kind()]; sc.size != 0 {
		g.P("b.StartVector(", sc.size, ",len(v),", sc.size, ");for j:=len(v)-1;j>=0;j--{b.Prepend", sc.name, "(", strings.ToLower(sc.name), "(v[j]))}")
		g.P(off, "=b.EndVector(len(v))")
		return
	}
	g.P("offsets:=make([]", fb.Ident("UOffsetT"), ",len(v))")
	if f.Desc.IsMap() {
		g.P("j:=0;for entryKey,entryValue:=range v{")
		if s == nil {
			g.P("offsets[j]=(&", f.Message.GoIdent, "{Key:entryKey,Value:entryValue}).PackFB(b)")
		} else {
			packTable(g, f.Message, s)
			g.P("offsets[j]=b.EndObject()")
		}
		g.P("j++}")
	} else {
		g.P("for j,item:=range v{")
		switch f.Desc.Kind() {
		case pr.MessageKind:
			packChild(g, f.Message, "offsets[j]", "item", s)
		case pr.StringKind:
			g.P("offsets[j]=b.CreateString(item)")
		case pr.BytesKind:
			g.P("offsets[j]=", wire.Ident("PackBytes"), "(b,item)")
		}
		g.P("}")
	}
	g.P(off, "=", wire.Ident("Offsets"), "(b,offsets)")
}

func packChild(g *protogen.GeneratedFile, m *protogen.Message, target, value string, s *sourcePack) {
	if s == nil {
		g.P(target, "=", value, ".PackFB(b)")
		return
	}
	g.P(target, "=", s.function(m), "(b,", value, ")")
}

// A response can bypass serialization only if it would pack no slots.
// A present optional, oneof, child or vector has a slot even when empty.
func generateEmpty(g *protogen.GeneratedFile, m *protogen.Message) {
	g.P("// IsEmptyFB reports whether packing this message would omit every field.")
	g.P("func (x *", m.GoIdent, ") IsEmptyFB() bool {")
	if len(m.Fields) > 0 {
		g.P("if x==nil{return true}")
		// A borrowed view can be returned directly by an echo method. Inspect
		// the table without materializing its nested messages or vectors.
		g.P("if x.flatView!=nil { for i:=0;i<", len(m.Fields), ";i++ {if x.flatView.Offset(", fb.Ident("VOffsetT"), "(4+2*i))!=0{return false}};return true}")
		for _, f := range m.Fields {
			name, zero := f.GoName, "nil"
			switch {
			case oneof(f):
				if f.Oneof.Fields[0] != f {
					continue
				}
				name = f.Oneof.GoName
			case vector(f) || f.Desc.HasPresence() || f.Desc.Kind() == pr.BytesKind:
			case f.Desc.Kind() == pr.StringKind:
				zero = `""`
			default:
				zero = scalars[f.Desc.Kind()].zero
			}
			g.P("if x.", name, "!=", zero, "{return false}")
		}
	}
	g.P("return true}")
}
