module buf.build/gen/go/stawi/socialtrader/connectrpc/go/v2

go 1.27.5

// The protos are vendored, not published to the BSR, so the message module
// is the sibling directory rather than a buf.build/gen release.
replace buf.build/gen/go/stawi/socialtrader/protocolbuffers/go => ../protocolbuffers

require (
	buf.build/gen/go/stawi/socialtrader/protocolbuffers/go v0.0.0-00010101000000-000000000000
	connectrpc.com/connect/v2 v2.2.0
)

require (
	buf.build/gen/go/antinvestor/common/protocolbuffers/go v1.36.12-20261210190408-e1a7c9965ee3.2 // indirect
	buf.build/gen/go/bufbuild/protovalidate/protocolbuffers/go v1.36.12-20261204210525-474a40234d2e.2 // indirect
	buf.build/gen/go/gnostic/gnostic/protocolbuffers/go v1.36.12-20230414000709-087bc8072ce4.2 // indirect
	google.golang.org/protobuf v1.36.12 // indirect
)
