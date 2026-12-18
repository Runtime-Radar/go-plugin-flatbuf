package wire

import (
	"encoding/binary"
	"unicode/utf8"
)

// A schema function permits recursive message types without initialization cycles.
type Schema func() []Field
type Field struct {
	Kind   Kind
	Vector bool
	Table  Schema
	Oneof  int // zero for ordinary fields
}

type Kind int

const (
	Bool       Kind = 1
	Word       Kind = 4
	DoubleWord Kind = 8
	Text       Kind = 9
	Blob       Kind = 10
	Object     Kind = 11
)

func (k Kind) width() int64 {
	if k >= Text {
		return 4
	}
	return int64(k)
}

// Verify checks all reachable fields before decoding or allocating vectors.
// Arithmetic stays in int64 even on wasm32. Limit repeated references to shared
// objects so a small DAG cannot expand exponentially when copied to Go.
func Verify(data []byte, schema Schema) error {
	n := int64(len(data))
	v := verifier{data: data, budget: 16*n + 1024}
	if n < 8 || n > 0x7fffffff || !v.table(v.target(0), schema, 0) {
		return ErrInvalid
	}
	return nil
}

type verifier struct {
	data   []byte
	budget int64
}

func (v *verifier) u16(p int64) int64 { return int64(binary.LittleEndian.Uint16(v.data[p:])) }
func (v *verifier) u32(p int64) int64 { return int64(binary.LittleEndian.Uint32(v.data[p:])) }
func (v *verifier) target(p int64) int64 {
	d := v.u32(p)
	if d < 4 || (p+d)%4 != 0 || p+d+4 > int64(len(v.data)) {
		return -1
	}
	return p + d
}

func (v *verifier) table(p int64, schema Schema, depth int) bool {
	if p < 4 || depth >= 64 {
		return false
	}
	vt := p - int64(int32(v.u32(p)))
	n := int64(len(v.data))
	if vt < 4 || vt%2 != 0 || vt+4 > n {
		return false
	}
	size, obj := v.u16(vt), v.u16(vt+2)
	if size < 4 || size%2 != 0 || vt+size > n || obj < 4 || p+obj > n {
		return false
	}
	v.budget -= obj
	if v.budget < 0 {
		return false
	}
	var seen map[int]bool
	for i, f := range schema() {
		slot := int64(4 + 2*i)
		if slot >= size {
			break
		}
		o := v.u16(vt + slot)
		if o == 0 {
			continue
		}
		if f.Oneof != 0 {
			if seen[f.Oneof] {
				return false
			}
			if seen == nil {
				seen = make(map[int]bool)
			}
			seen[f.Oneof] = true
		}
		width := f.Kind.width()
		if f.Vector {
			width = 4
		}
		// The Go builder deduplicates vtables by field offsets alone. A
		// uint64 table can reuse the vtable of a uint32 table with the
		// same slot. Check the start against the object and the complete
		// typed value against the buffer, including the final wide field.
		if o < 4 || o >= obj || p+o+width > n || (p+o)%width != 0 {
			return false
		}
		if !v.field(p+o, f, depth) {
			return false
		}
	}
	return true
}

func (v *verifier) field(p int64, f Field, depth int) bool {
	width := f.Kind.width()
	count := int64(1)
	if f.Vector {
		vec := v.target(p)
		if vec < 0 {
			return false
		}
		p, count = vec+4, v.u32(vec)
		v.budget -= count * width
		if p%width != 0 || p+count*width > int64(len(v.data)) || v.budget < 0 {
			return false
		}
	}
	if f.Kind == Word || f.Kind == DoubleWord {
		return true
	}
	for ; count > 0; count, p = count-1, p+width {
		if f.Kind == Bool {
			if v.data[p] > 1 {
				return false
			}
			continue
		}
		q := v.target(p)
		if q < 0 {
			return false
		}
		if f.Kind == Object {
			if !v.table(q, f.Table, depth+1) {
				return false
			}
			continue
		}
		length := v.u32(q)
		end := q + 4 + length
		v.budget -= length
		if end > int64(len(v.data)) || v.budget < 0 {
			return false
		}
		if f.Kind == Text && (end == int64(len(v.data)) || v.data[end] != 0 || !utf8.Valid(v.data[q+4:end])) {
			return false
		}
	}
	return true
}
