package main

import (
	"bytes"
	"fmt"
	"testing"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/descriptorpb"
	"google.golang.org/protobuf/types/pluginpb"
)

func buildBenchmarkRequest(fileCount, messagesPerFile int) []byte {
	request := &pluginpb.CodeGeneratorRequest{}
	for fileIndex := 0; fileIndex < fileCount; fileIndex++ {
		filename := fmt.Sprintf("game/netcode/v1/module_%03d.proto", fileIndex)
		packageName := fmt.Sprintf("game.netcode.v1.mod%03d", fileIndex)
		fileDescriptor := &descriptorpb.FileDescriptorProto{
			Name:    proto.String(filename),
			Package: proto.String(packageName),
			Syntax:  proto.String("proto3"),
		}
		if fileIndex > 0 {
			fileDescriptor.Dependency = []string{"game/netcode/v1/module_000.proto"}
		}
		fileDescriptor.EnumType = []*descriptorpb.EnumDescriptorProto{{
			Name: proto.String("State"),
			Value: []*descriptorpb.EnumValueDescriptorProto{
				{Name: proto.String("STATE_UNSPECIFIED"), Number: proto.Int32(0)},
				{Name: proto.String("STATE_ACTIVE"), Number: proto.Int32(1)},
				{Name: proto.String("STATE_DONE"), Number: proto.Int32(2)},
			},
		}}

		for messageIndex := 0; messageIndex < messagesPerFile; messageIndex++ {
			messageName := fmt.Sprintf("Payload%02d", messageIndex)
			fields := []*descriptorpb.FieldDescriptorProto{
				{
					Name:   proto.String("id"),
					Number: proto.Int32(1),
					Label:  descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(),
					Type:   descriptorpb.FieldDescriptorProto_TYPE_UINT64.Enum(),
				},
				{
					Name:   proto.String("label"),
					Number: proto.Int32(2),
					Label:  descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(),
					Type:   descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum(),
				},
				{
					Name:   proto.String("score"),
					Number: proto.Int32(3),
					Label:  descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(),
					Type:   descriptorpb.FieldDescriptorProto_TYPE_FLOAT.Enum(),
				},
				{
					Name:     proto.String("state"),
					Number:   proto.Int32(4),
					Label:    descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(),
					Type:     descriptorpb.FieldDescriptorProto_TYPE_ENUM.Enum(),
					TypeName: proto.String("." + packageName + ".State"),
				},
				{
					Name:   proto.String("tags"),
					Number: proto.Int32(5),
					Label:  descriptorpb.FieldDescriptorProto_LABEL_REPEATED.Enum(),
					Type:   descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum(),
				},
			}
			if fileIndex > 0 {
				fields = append(fields, &descriptorpb.FieldDescriptorProto{
					Name:     proto.String("shared_reference"),
					Number:   proto.Int32(6),
					Label:    descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(),
					Type:     descriptorpb.FieldDescriptorProto_TYPE_MESSAGE.Enum(),
					TypeName: proto.String(".game.netcode.v1.mod000.Payload00"),
				})
			}
			fileDescriptor.MessageType = append(fileDescriptor.MessageType, &descriptorpb.DescriptorProto{
				Name:  proto.String(messageName),
				Field: fields,
			})
		}
		request.ProtoFile = append(request.ProtoFile, fileDescriptor)
		request.FileToGenerate = append(request.FileToGenerate, filename)
	}
	encoded, err := proto.Marshal(request)
	if err != nil {
		panic(err)
	}
	return encoded
}

func BenchmarkPluginRun125Files500Messages(b *testing.B) {
	requestBytes := buildBenchmarkRequest(125, 4)
	var output bytes.Buffer
	b.ReportAllocs()
	b.ResetTimer()
	for index := 0; index < b.N; index++ {
		output.Reset()
		if err := run(bytes.NewReader(requestBytes), &output); err != nil {
			b.Fatal(err)
		}
	}
}
