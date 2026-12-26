//go:build !windows

package ipc

import (
	"context"
	"encoding/json"
	"errors"
	"time"
)

type Server struct{}

func NewServer(string, Handler) *Server { return &Server{} }
func (s *Server) HasActiveTray() bool   { return false }
func (s *Server) LastTraySeenUnix() int64 { return 0 }
func (s *Server) Serve(ctx context.Context) error {
	<-ctx.Done()
	return ctx.Err()
}
func (s *Server) CallTray(context.Context, string, any) (json.RawMessage, error) {
	return nil, errors.New("named pipe unsupported on non-windows")
}

type Client struct{}

func NewClient(string, Handler) *Client                      { return &Client{} }
func (c *Client) Connect(context.Context, time.Duration) error { return errors.New("unsupported") }
func (c *Client) Connected() bool                            { return false }
func (c *Client) Close() error                               { return nil }
func (c *Client) CallService(context.Context, string, any) (json.RawMessage, error) {
	return nil, errors.New("unsupported")
}
func (c *Client) RunAutoReconnect(ctx context.Context) { <-ctx.Done() }
