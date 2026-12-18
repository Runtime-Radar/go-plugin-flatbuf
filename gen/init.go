// Copyright 2019 The Go Authors. All rights reserved.
// Copyright 2022 Teppei Fukuda. All rights reserved.

package gen

import (
	"errors"
	"fmt"

	"google.golang.org/protobuf/compiler/protogen"
	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/types/descriptorpb"
)

type fileInfo struct {
	*protogen.File

	allEnums       []*protogen.Enum
	allMessages    []*messageInfo
	allServices    []*serviceInfo
	pluginServices []*serviceInfo // For plugin interfaces
	hostService    *serviceInfo   // For host functions

}

func (gg *Generator) newFileInfo(file *protogen.File) *fileInfo {
	f := &fileInfo{File: file}

	// Collect all enums, messages, and services in "flattened ordering".
	// See filetype.TypeBuilder.
	initEnumInfos := func(enums []*protogen.Enum) {
		f.allEnums = append(f.allEnums, enums...)
	}
	initMessageInfos := func(messages []*protogen.Message) {
		for _, message := range messages {
			f.allMessages = append(f.allMessages, newMessageInfo(message))
		}
	}
	initServices := func(services []*protogen.Service) {
		for _, service := range services {
			param, err := parseParam(service.Comments.Leading.String())
			if err != nil {
				gg.plugin.Error(err)
				return
			}

			if param.Type == ServiceHost || param.Type == ServicePlugin {
				for _, method := range service.Methods {
					if method.Desc.IsStreamingClient() || method.Desc.IsStreamingServer() {
						gg.plugin.Error(fmt.Errorf("%s: plugin methods must be unary", method.Desc.FullName()))
						return
					}
				}
			}
			si := newServiceInfo(service, param)
			switch param.Type {
			case ServicePlugin:
				f.pluginServices = append(f.pluginServices, si)
			case ServiceHost:
				if f.hostService != nil {
					gg.plugin.Error(errors.New("type=host can be defined only once"))
					return
				}
				f.hostService = si
			case ServiceUnknown:
				gg.plugin.Error(errors.New("unknown go-plugin type"))
			}
			f.allServices = append(f.allServices, si)
		}
	}
	initEnumInfos(f.Enums)
	initMessageInfos(f.Messages)
	if len(f.Extensions) != 0 {
		gg.plugin.Error(errors.New("extensions not supported"))
		return nil
	}
	initServices(f.Services)
	walkMessages(f.Messages, func(m *protogen.Message) {
		initEnumInfos(m.Enums)
		initMessageInfos(m.Messages)
	})

	return f
}

func walkMessages(messages []*protogen.Message, f func(*protogen.Message)) {
	for _, m := range messages {
		f(m)
		walkMessages(m.Messages, f)
	}
}

type messageInfo struct {
	*protogen.Message
	isTracked bool
}

func newMessageInfo(message *protogen.Message) *messageInfo {
	m := &messageInfo{Message: message}
	m.isTracked = isTrackedMessage(m)
	return m
}

// isTrackedMessage reports whether field tracking is enabled on the message.
func isTrackedMessage(m *messageInfo) (tracked bool) {
	const trackFieldUse_fieldNumber = 37383685

	// Decode the option from unknown fields to avoid a dependency on the
	// annotation proto from protoc-gen-go.
	b := m.Desc.Options().(*descriptorpb.MessageOptions).ProtoReflect().GetUnknown()
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		b = b[n:]
		if num == trackFieldUse_fieldNumber && typ == protowire.VarintType {
			v, _ := protowire.ConsumeVarint(b)
			tracked = protowire.DecodeBool(v)
		}
		m := protowire.ConsumeFieldValue(num, typ, b)
		b = b[m:]
	}
	return tracked
}

type serviceInfo struct {
	*protogen.Service
	Version int
	Type    ServiceType
	Module  string
}

func newServiceInfo(service *protogen.Service, param Parameter) *serviceInfo {
	x := &serviceInfo{
		Service: service,
		Type:    param.Type,
		Version: param.APIVersion,
		Module:  param.Module,
	}
	return x
}
