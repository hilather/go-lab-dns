package mcp

import (
	"testing"
)

// TestStreamKeepAliveDisabled pins the SDK Streamable HTTP options: the go-sdk
// 1.9.0 SSE keep-alive is disabled so an idle stream gets no SSE comment. It
// checks the options builder only; the SDK handler keeps its options
// unexported, so New's use of the builder is covered by review, not this test.
func TestStreamKeepAliveDisabled(t *testing.T) {
	opts := streamableHTTPOptions(nil, 1<<20)
	if opts.StreamKeepAlive != -1 {
		t.Fatalf("StreamKeepAlive = %v, want -1 (disabled)", opts.StreamKeepAlive)
	}
	if !opts.Stateless {
		t.Fatal("Stateless = false, want true (protocol 2026-07-28)")
	}
	if !opts.PropagateRequestCancellation {
		t.Fatal("PropagateRequestCancellation = false, want true")
	}
	if opts.MaxRequestBodyBytes != 1<<20 {
		t.Fatalf("MaxRequestBodyBytes = %d, want %d", opts.MaxRequestBodyBytes, 1<<20)
	}
}
