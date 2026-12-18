package gen

import (
	"strings"

	"google.golang.org/protobuf/compiler/protogen"
	pr "google.golang.org/protobuf/reflect/protoreflect"
)

func generateRead(g *protogen.GeneratedFile, file *fileInfo, m *protogen.Message) {
	name := m.GoIdent.GoName
	table := fb.Ident("Table")
	g.P("// Read", name, "FB borrows a trusted table. Access fields through getters during the call.")
	g.P("func Read", name, "FB(t ", table, ") *", name, "{return Decode", name, "FB(t,false)}")
	g.P("// Unmarshal", name, "FB validates the buffer and returns an independent Go object.")
	g.P("func Unmarshal", name, "FB(data []byte)(*", name, ",error){")
	g.P("if err:=", wire.Ident("Verify"), "(data,Schema", name, "FB);err!=nil{return nil,err}")
	g.P("return Decode", name, "FB(", wire.Ident("Root"), "(data),true),nil}")
	g.P("// Decode", name, "FB reads an already validated table, recursively copying fields when owned.")
	g.P("func Decode", name, "FB(t ", table, ",owned bool)*", name, "{")
	if m.Desc.ParentFile().Package() == "google.protobuf" {
		// Existing well-known type helpers access exported fields directly.
		g.P("owned=true")
	}
	g.P("x:=&", name, "{flatView:&t}")
	for i, f := range m.Fields {
		if lazyField(f) {
			continue
		}
		_, ptr := fieldGoType(g, file, f)
		g.P("if t.Offset(", 4+i*2, ")!=0 {")
		read := "x.read" + f.GoName + "FB(owned)"
		switch {
		case oneof(f):
			g.P("x.", f.Oneof.GoName, "=&", f.GoIdent, "{", f.GoName, ":", read, "}")
		case ptr:
			g.P("v:=", read, ";x.", f.GoName, "=&v")
		default:
			g.P("x.", f.GoName, "=", read)
		}
		g.P("}")
	}
	g.P("if owned{")
	for _, f := range m.Fields {
		if lazyField(f) {
			g.P("x.", f.GoName, "=x.read", f.GoName, "FB(true)")
		}
	}
	g.P("x.flatView=nil};return x}")
	for i, f := range m.Fields {
		typ, _ := fieldGoType(g, file, f)
		g.P("func(x *", name, ") read", f.GoName, "FB(owned bool) ", typ, "{")
		g.P("t:=x.flatView;o:=", fb.Ident("UOffsetT"), "(t.Offset(", 4+i*2, "));if o==0{var zero ", typ, ";return zero}")
		if vector(f) {
			width := scalars[f.Desc.Kind()].size
			if width == 0 {
				width = 4
			}
			g.P("n:=t.VectorLen(o);v:=make(", typ, ",n);start:=t.Vector(o);for i:=0;i<n;i++{")
			g.P("pos:=start+", fb.Ident("UOffsetT"), "(i)*", width)
		} else {
			g.P("pos:=t.Pos+o")
		}
		result := "return "
		if vector(f) {
			result = "v[i]="
		}
		switch f.Desc.Kind() {
		case pr.MessageKind:
			g.P("child:=", table, "{Bytes:t.Bytes,Pos:t.Indirect(pos)}")
			if f.Desc.IsMap() {
				g.P("entry:=", helper(f.Message, "Decode"), "(child,owned);v[entry.GetKey()]=entry.GetValue()")
			} else {
				g.P(result, helper(f.Message, "Decode"), "(child,owned)")
			}
		case pr.EnumKind:
			g.P(result, strings.TrimPrefix(typ, "[]"), "(t.GetInt32(pos))")
		case pr.StringKind:
			g.P(result, wire.Ident("String"), "(*t,pos,owned)")
		case pr.BytesKind:
			fn := "Bytes"
			if vector(f) {
				fn = "ReadBytes"
			}
			g.P(result, wire.Ident(fn), "(*t,pos,owned)")
		default:
			g.P(result, "t.Get", scalars[f.Desc.Kind()].name, "(pos)")
		}
		if vector(f) {
			g.P("};return v")
		}
		g.P("}")
	}
}
