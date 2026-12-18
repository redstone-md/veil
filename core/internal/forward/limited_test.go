package forward

import (
	"context"
	"io"
	"testing"
	"time"

	"github.com/redstone-md/veil/core/internal/control"
	"github.com/redstone-md/veil/core/internal/frame"
)

type stubControl struct{}

func (stubControl) Hello(context.Context, control.HelloRequest) (control.Hello, error) {
	return control.Hello{State: "limited", NodesDigest: "d"}, nil
}
func (stubControl) Devices(context.Context) ([]control.DeviceInfo, error) { return nil, nil }
func (stubControl) RemoveDevice(context.Context, string) error            { return nil }

func TestLimitedSessionRefusesTraffic(t *testing.T) {
	_, port := echoes(t, "127.0.0.1")
	cli := serve(t, Options{Limited: true, Control: stubControl{}, AllowPrivateTargets: true}, nil)

	if got, err := tcpEcho(cli, frame.Address{Host: "127.0.0.1", Port: port}); err == nil {
		t.Fatalf("reliable stream carried data on a limited session: %q", got)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c := &control.Client{Open: func(ctx context.Context) (io.ReadWriteCloser, error) {
		return cli.OpenStreamWithType(ctx, frame.ControlTarget, frame.StreamTypeControl)
	}}
	h, err := c.Hello(ctx, "")
	if err != nil || h.State != "limited" {
		t.Fatalf("hello = %+v, %v", h, err)
	}
}

func TestControlStreamClosedWithoutHandler(t *testing.T) {
	cli := serve(t, Options{}, nil)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c := &control.Client{Open: func(ctx context.Context) (io.ReadWriteCloser, error) {
		return cli.OpenStreamWithType(ctx, frame.ControlTarget, frame.StreamTypeControl)
	}}
	if _, err := c.Hello(ctx, ""); err == nil {
		t.Fatal("control stream answered with no handler")
	}
}
