package listener

import "sync"

type fixedBufferPool struct {
	size int
	pool sync.Pool
}

func newFixedBufferPool(size int) *fixedBufferPool {
	if size <= 0 {
		size = 65536
	}

	bp := &fixedBufferPool{size: size}
	bp.pool.New = func() any {
		return make([]byte, size)
	}
	return bp
}

func (p *fixedBufferPool) Get() []byte {
	buf := p.pool.Get().([]byte)
	if cap(buf) < p.size {
		return make([]byte, p.size)
	}
	return buf[:p.size]
}

func (p *fixedBufferPool) Put(buf []byte) {
	if buf == nil {
		return
	}
	if cap(buf) < p.size {
		return
	}
	p.pool.Put(buf[:p.size])
}
