//go:build !windows

package spout

import "fmt"

type Sender struct{ name string }
type Receiver struct{}

func NewSender(name string, w, h int) (*Sender, error) {
	return nil, fmt.Errorf("spout2 requires Windows")
}
func (s *Sender) SendRGBA(w, h int, px []byte) error { return fmt.Errorf("spout2 requires Windows") }
func (s *Sender) Name() string                       { return s.name }
func (s *Sender) Close()                             {}

func OpenReceiver(name string, maxW, maxH int) (*Receiver, error) {
	return nil, fmt.Errorf("spout2 requires Windows")
}
func (r *Receiver) ReceiveRGBA(dst []byte) (int, int, uint64, error) {
	return 0, 0, 0, fmt.Errorf("spout2 requires Windows")
}
func (r *Receiver) Close() {}
