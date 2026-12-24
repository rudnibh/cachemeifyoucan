package worker

import (
	"context"
	"errors"
	"net"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"
	"google.golang.org/protobuf/types/known/structpb"
)

func TestCallContextErrors(t *testing.T) {
	for _, mode := range []string{"cancel", "deadline", "remote failure"} {
		t.Run(mode, func(t *testing.T) {
			listener := bufconn.Listen(1 << 20)
			started := make(chan struct{})
			server := grpc.NewServer(grpc.UnknownServiceHandler(func(_ any, stream grpc.ServerStream) error {
				if err := stream.RecvMsg(&structpb.Struct{}); err != nil {
					return err
				}
				close(started)
				if mode == "remote failure" {
					return status.Error(codes.Unavailable, "worker unavailable")
				}
				<-stream.Context().Done()
				return status.FromContextError(stream.Context().Err()).Err()
			}))
			go func() { _ = server.Serve(listener) }()
			t.Cleanup(server.Stop)
			t.Cleanup(func() { _ = listener.Close() })
			conn, err := grpc.NewClient("passthrough:///worker", grpc.WithTransportCredentials(insecure.NewCredentials()), grpc.WithContextDialer(func(context.Context, string) (net.Conn, error) {
				return listener.Dial()
			}))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = conn.Close() })
			timeout := 5 * time.Second
			if mode == "deadline" {
				timeout = 250 * time.Millisecond
			}
			ctx, cancel := context.WithTimeout(context.Background(), timeout)
			defer cancel()
			result := make(chan error, 1)
			go func() {
				_, err := call(ctx, &Endpoint{conn: conn}, "Execute", map[string]any{})
				result <- err
			}()
			select {
			case <-started:
			case <-ctx.Done():
				t.Fatal("RPC did not reach worker", ctx.Err())
			}
			if mode == "cancel" {
				cancel()
			}
			err = <-result
			switch mode {
			case "cancel":
				if !errors.Is(err, context.Canceled) {
					t.Fatalf("expected context cancellation, got %v", err)
				}
			case "deadline":
				if !errors.Is(err, context.DeadlineExceeded) {
					t.Fatalf("expected context deadline, got %v", err)
				}
			case "remote failure":
				if status.Code(err) != codes.Unavailable {
					t.Fatalf("remote error was lost: %v", err)
				}
			}
		})
	}
}
