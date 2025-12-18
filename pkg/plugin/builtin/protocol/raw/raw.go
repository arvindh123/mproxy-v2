package raw

import (
	"context"
	"errors"
	"io"
	"log"
	"net"
	"sync"
	"sync/atomic"
	"time"

	"github.com/arvindh123/mproxy-v2/pkg/plugin"
)

// Parser is a raw passthrough protocol parser for stream and datagram traffic.
type Parser struct{}

func New() plugin.ProtocolPlugin {
	return &Parser{}
}

func (p *Parser) Name() string {
	return "raw"
}

func (p *Parser) Parse(ctx context.Context, conn *plugin.Connection) error {
	if conn == nil {
		return errors.New("nil connection")
	}
	if conn.PacketConn != nil {
		return p.parseUDP(ctx, conn)
	}
	if conn.Conn == nil {
		return errors.New("no connection provided")
	}
	return p.parseTCP(ctx, conn)
}

func (p *Parser) Detect(data []byte) (float32, error) {
	return 0.1, nil
}

func (p *Parser) UpstreamReuseAllowed() bool {
	return false
}

func (p *Parser) parseTCP(ctx context.Context, conn *plugin.Connection) error {
	upstreamConn, err := conn.UpstreamPool.Get(ctx)
	if err != nil {
		return err
	}

	var closeOnce sync.Once
	closeAll := func() {
		_ = conn.Conn.Close()
		conn.UpstreamPool.Put(upstreamConn)
	}

	errCh := make(chan error, 2)
	go func() {
		errCh <- pipeTCP(ctx, conn, conn.Conn, upstreamConn, plugin.DirectionInbound)
	}()
	go func() {
		errCh <- pipeTCP(ctx, conn, upstreamConn, conn.Conn, plugin.DirectionOutbound)
	}()

	err = <-errCh
	closeOnce.Do(closeAll)
	<-errCh

	callOnClose(ctx, conn.L4Plugins, conn.RemoteAddr)
	return err
}

func (p *Parser) parseUDP(ctx context.Context, conn *plugin.Connection) error {
	pc := conn.PacketConn
	if pc == nil {
		return errors.New("packet connection missing")
	}

	bufferSize := defaultBufferSize(conn)
	idleTimeout := defaultIdleTimeout(conn)

	sessions := make(map[string]*udpSession)
	var mu sync.Mutex

	cleanupTicker := time.NewTicker(idleTimeout / 2)
	defer cleanupTicker.Stop()

	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case <-cleanupTicker.C:
				mu.Lock()
				for key, sess := range sessions {
					if sess.idleFor() > idleTimeout {
						closeSession(ctx, conn, key, sess, sessions)
					}
				}
				mu.Unlock()
			}
		}
	}()

	for {
		if err := pc.SetReadDeadline(time.Now().Add(time.Second)); err != nil {
			return err
		}

		buf := getBuffer(conn, bufferSize)
		n, addr, err := pc.ReadFrom(buf)
		if err != nil {
			putBuffer(conn, buf)
			if ne, ok := err.(net.Error); ok && ne.Timeout() {
				if ctx.Err() != nil {
					break
				}
				continue
			}
			return err
		}

		payload := append([]byte(nil), buf[:n]...)
		putBuffer(conn, buf)

		key := addr.String()
		mu.Lock()
		sess := sessions[key]
		if sess == nil {
			accepted := true
			for _, l4 := range conn.L4Plugins {
				decision := l4.OnConnect(ctx, addr, pc.LocalAddr())
				if decision == plugin.DecisionReject {
					accepted = false
					break
				}
			}
			if !accepted {
				mu.Unlock()
				continue
			}

			upstreamConn, err := conn.UpstreamPool.Get(ctx)
			if err != nil {
				mu.Unlock()
				log.Printf("[RawParser] UDP upstream dial error: %v", err)
				continue
			}

			sess = &udpSession{
				clientAddr:   addr,
				upstreamConn: upstreamConn,
				done:         make(chan struct{}),
			}
			sess.touch()
			sessions[key] = sess
			go udpUpstreamLoop(ctx, conn, sess, key, sessions, &mu)
		}
		sess.touch()
		mu.Unlock()

		data, ok := applyL4OnData(ctx, conn.L4Plugins, payload)
		if !ok {
			continue
		}

		msg := &plugin.Message{
			Protocol:  conn.Protocol,
			Direction: plugin.DirectionInbound,
			Payload:   data,
			Timestamp: time.Now(),
		}

		msg, err = applyHandlers(ctx, msg, conn.HandlerChain, plugin.DirectionInbound)
		if err != nil {
			log.Printf("[RawParser] UDP inbound handler error: %v", err)
			continue
		}
		if msg == nil {
			continue
		}

		if conn.WriteTimeout > 0 {
			_ = sess.upstreamConn.SetWriteDeadline(time.Now().Add(conn.WriteTimeout))
		}
		if _, err := sess.upstreamConn.Write(msg.Payload); err != nil {
			log.Printf("[RawParser] UDP write upstream error: %v", err)
			mu.Lock()
			closeSession(ctx, conn, key, sess, sessions)
			mu.Unlock()
			continue
		}
	}

	mu.Lock()
	for key, sess := range sessions {
		closeSession(ctx, conn, key, sess, sessions)
	}
	mu.Unlock()

	return ctx.Err()
}

type udpSession struct {
	clientAddr   net.Addr
	upstreamConn net.Conn
	lastSeen     atomic.Int64
	closeOnce    sync.Once
	done         chan struct{}
}

func (s *udpSession) touch() {
	s.lastSeen.Store(time.Now().UnixNano())
}

func (s *udpSession) idleFor() time.Duration {
	last := time.Unix(0, s.lastSeen.Load())
	return time.Since(last)
}

func udpUpstreamLoop(
	ctx context.Context,
	conn *plugin.Connection,
	sess *udpSession,
	key string,
	sessions map[string]*udpSession,
	mu *sync.Mutex,
) {
	bufferSize := defaultBufferSize(conn)

	for {
		if conn.ReadTimeout > 0 {
			_ = sess.upstreamConn.SetReadDeadline(time.Now().Add(conn.ReadTimeout))
		} else {
			_ = sess.upstreamConn.SetReadDeadline(time.Now().Add(time.Second))
		}

		buf := getBuffer(conn, bufferSize)
		n, err := sess.upstreamConn.Read(buf)
		if err != nil {
			putBuffer(conn, buf)
			if ne, ok := err.(net.Error); ok && ne.Timeout() {
				if ctx.Err() != nil || sess.idleFor() > defaultIdleTimeout(conn) {
					break
				}
				continue
			}
			break
		}

		payload := append([]byte(nil), buf[:n]...)
		putBuffer(conn, buf)

		sess.touch()

		msg := &plugin.Message{
			Protocol:  conn.Protocol,
			Direction: plugin.DirectionOutbound,
			Payload:   payload,
			Timestamp: time.Now(),
		}

		msg, err = applyHandlers(ctx, msg, conn.HandlerChain, plugin.DirectionOutbound)
		if err != nil {
			log.Printf("[RawParser] UDP outbound handler error: %v", err)
			continue
		}
		if msg == nil {
			continue
		}

		if conn.WriteTimeout > 0 {
			_ = conn.PacketConn.SetWriteDeadline(time.Now().Add(conn.WriteTimeout))
		}
		if _, err := conn.PacketConn.WriteTo(msg.Payload, sess.clientAddr); err != nil {
			break
		}
	}

	mu.Lock()
	closeSession(ctx, conn, key, sess, sessions)
	mu.Unlock()
}

func closeSession(
	ctx context.Context,
	conn *plugin.Connection,
	key string,
	sess *udpSession,
	sessions map[string]*udpSession,
) {
	sess.closeOnce.Do(func() {
		conn.UpstreamPool.Put(sess.upstreamConn)
		close(sess.done)
		callOnClose(ctx, conn.L4Plugins, sess.clientAddr)
	})
	delete(sessions, key)
}

func pipeTCP(
	ctx context.Context,
	conn *plugin.Connection,
	src net.Conn,
	dst net.Conn,
	direction plugin.Direction,
) error {
	bufferSize := defaultBufferSize(conn)
	buf := getBuffer(conn, bufferSize)
	defer putBuffer(conn, buf)

	for {
		if conn.ReadTimeout > 0 {
			_ = src.SetReadDeadline(time.Now().Add(conn.ReadTimeout))
		}
		n, err := src.Read(buf)
		if n > 0 {
			payload := append([]byte(nil), buf[:n]...)

			if direction == plugin.DirectionInbound {
				var ok bool
				payload, ok = applyL4OnData(ctx, conn.L4Plugins, payload)
				if !ok {
					goto readNext
				}
			}

			msg := &plugin.Message{
				Protocol:  conn.Protocol,
				Direction: direction,
				Payload:   payload,
				Timestamp: time.Now(),
			}

			msg, err = applyHandlers(ctx, msg, conn.HandlerChain, direction)
			if err != nil {
				return err
			}
			if msg == nil {
				goto readNext
			}

			if conn.WriteTimeout > 0 {
				_ = dst.SetWriteDeadline(time.Now().Add(conn.WriteTimeout))
			}
			if _, err := dst.Write(msg.Payload); err != nil {
				return err
			}
		}

		if err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			if ne, ok := err.(net.Error); ok && ne.Timeout() {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				goto readNext
			}
			return err
		}

		if ctx.Err() != nil {
			return ctx.Err()
		}

	readNext:
		if ctx.Err() != nil {
			return ctx.Err()
		}
	}
}

func applyL4OnData(ctx context.Context, plugins []plugin.L4Plugin, data []byte) ([]byte, bool) {
	buf := data
	for _, p := range plugins {
		var ok bool
		buf, ok = p.OnData(ctx, buf)
		if !ok {
			return nil, false
		}
	}
	return buf, true
}

func applyHandlers(
	ctx context.Context,
	msg *plugin.Message,
	chain *plugin.HandlerChain,
	direction plugin.Direction,
) (*plugin.Message, error) {
	if chain == nil {
		return msg, nil
	}

	var handlers []plugin.HandlerPlugin
	if direction == plugin.DirectionInbound {
		handlers = chain.Inbound
	} else {
		handlers = chain.Outbound
	}

	for _, h := range handlers {
		if msg == nil {
			return nil, nil
		}
		var err error
		if direction == plugin.DirectionInbound {
			msg, err = h.HandleInbound(ctx, msg)
		} else {
			msg, err = h.HandleOutbound(ctx, msg)
		}
		if err != nil {
			return nil, err
		}
	}
	return msg, nil
}

func callOnClose(ctx context.Context, plugins []plugin.L4Plugin, remoteAddr net.Addr) {
	for _, p := range plugins {
		p.OnClose(ctx, remoteAddr)
	}
}

func defaultBufferSize(conn *plugin.Connection) int {
	if conn != nil && conn.BufferSize > 0 {
		return conn.BufferSize
	}
	return 65536
}

func defaultIdleTimeout(conn *plugin.Connection) time.Duration {
	if conn != nil && conn.IdleTimeout > 0 {
		return conn.IdleTimeout
	}
	return 5 * time.Minute
}

func getBuffer(conn *plugin.Connection, size int) []byte {
	if conn != nil && conn.BufferPool != nil {
		buf := conn.BufferPool.Get()
		if cap(buf) < size {
			return make([]byte, size)
		}
		return buf[:size]
	}
	return make([]byte, size)
}

func putBuffer(conn *plugin.Connection, buf []byte) {
	if conn != nil && conn.BufferPool != nil {
		conn.BufferPool.Put(buf)
	}
}
