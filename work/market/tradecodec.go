package market

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"slices"
)

// A trade-store file is a header, then blocks of up to 64Ki trades. A block
// holds four columns, each a varint stream: id deltas, time deltas, price
// deltas in ticks, and quantity units with the taker side in the low bit.
// Prices and quantities are decimals, so each block picks the fewest
// decimals that round-trip every float64 exactly, or stores raw bits if
// none do. The header's checksum covers the rest of the file.

const (
	blockTrades  = 1 << 16
	rawScale     = 255
	maxScale     = 12
	storeVersion = 1
)

var storeMagic = [4]byte{'F', 'L', 'T', 'S'}

type header struct {
	venue, symbol      string
	day, count         int64
	first, last        int64
	complete           bool
	payloadLen         int64
	sum                [sha256.Size]byte
	prefixLen, hdrSize int
}

// verifyDay checks a file's header against the day asked for, and its
// payload against the checksum.
func verifyDay(blob []byte, venue, symbol string, day int64) (header, []byte, error) {
	h, payload, err := parseHeader(blob)
	if err != nil {
		return h, nil, err
	}
	if h.venue != venue || h.symbol != symbol || h.day != day {
		return h, nil, errors.New("trade store: file is for another day")
	}
	if int64(len(payload)) != h.payloadLen {
		return h, nil, errors.New("trade store: truncated")
	}
	sum := sha256.New()
	sum.Write(blob[:h.prefixLen])
	sum.Write(payload)
	if !bytes.Equal(sum.Sum(nil), h.sum[:]) {
		return h, nil, errors.New("trade store: checksum mismatch")
	}
	return h, payload, nil
}

// parseHeader reads a header without checking the checksum.
func parseHeader(b []byte) (h header, payload []byte, err error) {
	bad := errors.New("trade store: bad header")
	if len(b) < 7 || [4]byte(b[:4]) != storeMagic || b[4] != storeVersion {
		return h, nil, bad
	}
	h.complete = b[5]&1 != 0
	p := 6
	str := func() string {
		if p >= len(b) || p+1+int(b[p]) > len(b) {
			err = bad
			return ""
		}
		s := string(b[p+1 : p+1+int(b[p])])
		p += 1 + int(b[p])
		return s
	}
	h.venue = str()
	h.symbol = str()
	if err != nil || p+40 > len(b) {
		return h, nil, bad
	}
	for i, v := range []*int64{&h.day, &h.count, &h.first, &h.last, &h.payloadLen} {
		*v = int64(binary.LittleEndian.Uint64(b[p+8*i:]))
	}
	p += 40
	h.prefixLen = p
	if p+sha256.Size > len(b) {
		return h, nil, bad
	}
	copy(h.sum[:], b[p:])
	h.hdrSize = p + sha256.Size
	return h, b[h.hdrSize:], nil
}

// dayEncoder gathers a day's trades into encoded blocks as they arrive, so
// only one block of raw trades is ever in memory.
type dayEncoder struct {
	out            bytes.Buffer
	ids, ts        []int64
	px, qty        []float64
	buy            []bool
	prevID, prevT  int64
	n, first, last int64
	holes          bool
	err            error
}

func (e *dayEncoder) add(t Trade) {
	if e.err != nil {
		return
	}
	if math.IsNaN(t.Price) || math.IsInf(t.Price, 0) || math.IsNaN(t.Qty) || math.IsInf(t.Qty, 0) || t.Qty < 0 {
		e.err = fmt.Errorf("trade store: trade %d has price %v, qty %v", t.ID, t.Price, t.Qty)
		return
	}
	if e.n == 0 {
		e.first = t.ID
	} else if t.ID != e.last+1 {
		e.holes = true
	}
	e.last = t.ID
	e.n++
	e.ids, e.ts = append(e.ids, t.ID), append(e.ts, t.T)
	e.px, e.qty, e.buy = append(e.px, t.Price), append(e.qty, t.Qty), append(e.buy, t.Buy)
	if len(e.ids) == blockTrades {
		e.flush()
	}
}

var pow10 = [...]float64{1, 1e1, 1e2, 1e3, 1e4, 1e5, 1e6, 1e7, 1e8, 1e9, 1e10, 1e11, 1e12}

// scaleOf is the fewest decimals at which every value is an integer count
// of 10^-d that divides back to the same float64, or rawScale.
func scaleOf(vs []float64) uint8 {
	d := 0
	for _, v := range vs {
		for ; d <= maxScale; d++ {
			if r := math.Round(v * pow10[d]); math.Abs(r) < 1<<52 && r/pow10[d] == v {
				break
			}
		}
		if d > maxScale {
			return rawScale
		}
	}
	return uint8(d)
}

func (e *dayEncoder) flush() {
	if len(e.ids) == 0 {
		return
	}
	pd, qd := scaleOf(e.px), scaleOf(e.qty)
	var cols [4][]byte
	var prevPx int64
	var prevBits uint64
	for i := range e.ids {
		cols[0] = binary.AppendVarint(cols[0], e.ids[i]-e.prevID)
		cols[1] = binary.AppendVarint(cols[1], e.ts[i]-e.prevT)
		e.prevID, e.prevT = e.ids[i], e.ts[i]
		if pd == rawScale {
			bits := math.Float64bits(e.px[i])
			cols[2] = binary.AppendUvarint(cols[2], bits^prevBits)
			prevBits = bits
		} else {
			v := int64(math.Round(e.px[i] * pow10[pd]))
			cols[2] = binary.AppendVarint(cols[2], v-prevPx)
			prevPx = v
		}
		var q uint64
		if qd == rawScale {
			q = math.Float64bits(e.qty[i])<<1 | uint64(b2i(e.buy[i]))
		} else {
			q = uint64(math.Round(e.qty[i]*pow10[qd]))<<1 | uint64(b2i(e.buy[i]))
		}
		cols[3] = binary.AppendUvarint(cols[3], q)
	}
	e.out.Write(binary.AppendUvarint(nil, uint64(len(e.ids))))
	e.out.WriteByte(pd)
	e.out.WriteByte(qd)
	for _, c := range cols {
		e.out.Write(binary.AppendUvarint(nil, uint64(len(c))))
	}
	for _, c := range cols {
		e.out.Write(c)
	}
	e.ids, e.ts, e.px, e.qty, e.buy = e.ids[:0], e.ts[:0], e.px[:0], e.qty[:0], e.buy[:0]
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

// finish is the file: header, checksum, blocks.
func (e *dayEncoder) finish(venue, symbol string, day int64) []byte {
	e.flush()
	hdr := append([]byte{}, storeMagic[:]...)
	flags := byte(0)
	if !e.holes && e.n > 0 {
		flags = 1
	}
	hdr = append(hdr, storeVersion, flags, byte(len(venue)))
	hdr = append(hdr, venue...)
	hdr = append(hdr, byte(len(symbol)))
	hdr = append(hdr, symbol...)
	for _, v := range []int64{day, e.n, e.first, e.last, int64(e.out.Len())} {
		hdr = binary.LittleEndian.AppendUint64(hdr, uint64(v))
	}
	sum := sha256.New()
	sum.Write(hdr)
	sum.Write(e.out.Bytes())
	return slices.Concat(hdr, sum.Sum(nil), e.out.Bytes())
}

// reader is a stream of varints; bad is set by the first one it cannot read.
type reader struct {
	b   []byte
	bad bool
}

func (r *reader) u() uint64 {
	x, k := binary.Uvarint(r.b)
	r.bad = r.bad || k <= 0
	r.b = r.b[max(k, 0):]
	return x
}

func (r *reader) v() int64 {
	x, k := binary.Varint(r.b)
	r.bad = r.bad || k <= 0
	r.b = r.b[max(k, 0):]
	return x
}

func (r *reader) take(n uint64) []byte {
	if n > uint64(len(r.b)) {
		r.bad = true
		return nil
	}
	out := r.b[:n]
	r.b = r.b[n:]
	return out
}

// decodeDay replays a file's trades, which verifyDay has checked, and returns
// how many.
func decodeDay(blob []byte, fn func(Trade)) (int64, error) {
	h, payload, err := parseHeader(blob)
	if err != nil {
		return 0, err
	}
	var n, id, at int64
	r := &reader{b: payload}
	for len(r.b) > 0 && !r.bad {
		cnt := r.u()
		scales := r.take(2)
		var lens [4]uint64
		for i := range lens {
			lens[i] = r.u()
		}
		if r.bad {
			break
		}
		var c [4]*reader
		for i := range c {
			c[i] = &reader{b: r.take(lens[i])}
		}
		pd, qd := scales[0], scales[1]
		var px int64
		var bits uint64
		for range cnt {
			id += c[0].v()
			at += c[1].v()
			t := Trade{ID: id, T: at}
			if pd == rawScale {
				bits ^= c[2].u()
				t.Price = math.Float64frombits(bits)
			} else {
				px += c[2].v()
				t.Price = float64(px) / pow10[pd]
			}
			q := c[3].u()
			t.Buy = q&1 == 1
			if qd == rawScale {
				t.Qty = math.Float64frombits(q >> 1)
			} else {
				t.Qty = float64(q>>1) / pow10[qd]
			}
			if r.bad || c[0].bad || c[1].bad || c[2].bad || c[3].bad {
				return n, errBlock
			}
			fn(t)
			n++
		}
	}
	if r.bad || n != h.count {
		return n, errBlock
	}
	return n, nil
}

var errBlock = errors.New("trade store: corrupt block")
