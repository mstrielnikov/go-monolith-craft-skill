package noinsecuregrpc

import (
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

func BadGRPC() {
	_, _ = grpc.NewClient("svc:50051", grpc.WithTransportCredentials(insecure.NewCredentials())) // want `plaintext gRPC credentials \(insecure\.NewCredentials\) are forbidden`
	_, _ = grpc.NewClient("svc:50051", grpc.WithInsecure())                                      // want `deprecated plaintext grpc\.WithInsecure is forbidden`
}

func GoodJustifiedMeshGRPC() {
	// SAFETY: traffic runs exclusively over an Envoy/Istio mTLS sidecar on localhost.
	_, _ = grpc.NewClient("127.0.0.1:50051", grpc.WithTransportCredentials(insecure.NewCredentials()))
}
