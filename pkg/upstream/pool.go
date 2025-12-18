package upstream

import (
	"context"
	"fmt"
	"net"
	"sync"
)

// Pool is a minimal upstream dialer with round-robin selection.
type Pool struct {
	network string
	servers []string
	mu      sync.Mutex
	next    int
	dialer  net.Dialer
	mode    Mode
	idle    []net.Conn
	maxIdle int
}

func NewPool(network string, servers []string, mode Mode) *Pool {
	if mode == "" {
		mode = ModeDedicated
	}

	return &Pool{
		network: network,
		servers: servers,
		mode:    mode,
		maxIdle: 32,
	}
}

func (p *Pool) Get(ctx context.Context) (net.Conn, error) {
	if p.mode == ModeReuse {
		if conn := p.popIdle(); conn != nil {
			return conn, nil
		}
	}

	addr, err := p.nextServer()
	if err != nil {
		return nil, err
	}
	return p.dialer.DialContext(ctx, p.network, addr)
}

func (p *Pool) Put(conn net.Conn) {
	if conn == nil {
		return
	}

	if p.mode != ModeReuse {
		conn.Close()
		return
	}

	p.mu.Lock()
	if len(p.idle) >= p.maxIdle {
		p.mu.Unlock()
		conn.Close()
		return
	}
	p.idle = append(p.idle, conn)
	p.mu.Unlock()
}

func (p *Pool) HealthCheck(ctx context.Context) error {
	_, err := p.Get(ctx)
	return err
}

func (p *Pool) nextServer() (string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	if len(p.servers) == 0 {
		return "", fmt.Errorf("no upstream servers configured")
	}

	addr := p.servers[p.next%len(p.servers)]
	p.next++
	return addr, nil
}

func (p *Pool) popIdle() net.Conn {
	p.mu.Lock()
	defer p.mu.Unlock()

	if len(p.idle) == 0 {
		return nil
	}

	idx := len(p.idle) - 1
	conn := p.idle[idx]
	p.idle[idx] = nil
	p.idle = p.idle[:idx]
	return conn
}
