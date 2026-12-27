package geoip

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"math"
	"net/netip"
	"strings"
	"time"
)

// A reader of the MaxMind DB format 2.0 (https://maxmind.github.io/MaxMind-DB/),
// which DB-IP and MaxMind both publish in.
//
// A file is a binary tree over an address's bits, then the records its
// leaves point to, then a description of itself. The town database is over
// 100 MB, so it is read where it lies, a few pages for an address, and
// neither held in memory nor mapped into it: what a small server has free
// is the system's to keep the pages in, and to take back.
//
// The file came from the internet. Every offset in it is checked against the
// part of the file it should be in, and how much one address may make the
// reader do is limited, so a damaged file is an error and never a panic or a
// loop.

// errMalformed is a file that isn't what the format says.
var errMalformed = errors.New("the database is damaged")

const (
	// metadataMarker comes before the file's description of itself, which
	// is in its last metadataMost bytes.
	metadataMarker = "\xab\xcd\xefMaxMind.com"
	metadataMost   = 128 << 10
	// separator is the zero bytes between the tree and the records.
	separator = 16
	// valuesMost is how many values one address's record may hold, names in
	// ten languages included, and textMost how long a name in it may be.
	// The largest real records have a few hundred values.
	valuesMost = 10_000
	textMost   = 1 << 10
)

// database is one file, open.
type database struct {
	src io.ReaderAt
	// what is the file's own name for what it holds: "GeoLite2-City".
	what  string
	built time.Time
	// nodes is how many nodes the tree has, and bits the size of each of a
	// node's two records.
	nodes int64
	bits  int64
	// six is a tree of IPv6 addresses, which holds the IPv4 ones too, from
	// the node four on.
	six  bool
	four int64
	// records is where the records begin in the file, and end where they
	// end.
	records, end int64
}

// openDatabase reads what a file of that size says of itself.
func openDatabase(src io.ReaderAt, size int64) (*database, error) {
	tail := make([]byte, min(size, metadataMost))
	if n, err := src.ReadAt(tail, size-int64(len(tail))); n < len(tail) {
		return nil, fmt.Errorf("read the database: %w", err)
	}
	marker := bytes.LastIndex(tail, []byte(metadataMarker))
	if marker < 0 {
		return nil, errMalformed
	}
	d := &database{src: src, end: size - int64(len(tail)-marker)}
	var version, addresses int64
	c := cursor{window: &window{src: src}, start: d.end + int64(len(metadataMarker)), end: size, left: valuesMost}
	err := c.fields(0, func(key string, at int64) (err error) {
		switch key {
		case "binary_format_major_version":
			version, err = c.number(at, math.MaxUint16)
		case "database_type":
			d.what, err = c.text(at)
		case "build_epoch":
			// In seconds, and no later than the year 9999: a date past it
			// can't be written as one.
			var built int64
			built, err = c.number(at, 253402300799)
			d.built = time.Unix(built, 0).UTC()
		case "ip_version":
			addresses, err = c.number(at, math.MaxUint16)
		case "record_size":
			d.bits, err = c.number(at, math.MaxUint16)
		case "node_count":
			d.nodes, err = c.number(at, math.MaxUint32)
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	if version != 2 || addresses != 4 && addresses != 6 || d.nodes == 0 || d.bits != 24 && d.bits != 28 && d.bits != 32 {
		return nil, errMalformed
	}
	d.six = addresses == 6
	d.records = d.nodes*d.bits/4 + separator
	if d.records > d.end {
		return nil, errMalformed
	}
	if d.six {
		// The IPv4 addresses are the ones whose first 96 bits are zero.
		w := &window{src: src}
		for i := 0; i < 96 && d.four < d.nodes; i++ {
			if d.four, err = d.child(w, d.four, 0); err != nil {
				return nil, err
			}
		}
	}
	return d, nil
}

// child is what follows a node for the next bit of an address: another node,
// or past the last of them what the address has.
func (d *database) child(w *window, node int64, bit byte) (int64, error) {
	size := d.bits / 4
	b, err := w.read(node*size, size)
	if err != nil {
		return 0, err
	}
	switch d.bits {
	case 24:
		return bigEndian(0, b[3*bit:][:3]), nil
	case 28:
		// The middle byte has the top four bits of each.
		if bit == 0 {
			return bigEndian(int64(b[3]>>4), b[:3]), nil
		}
		return bigEndian(int64(b[3]&0xf), b[4:7]), nil
	}
	return bigEndian(0, b[4*bit:][:4]), nil
}

// find is where a's record is among the records; ok is false when there is
// none.
func (d *database) find(w *window, a netip.Addr) (at int64, ok bool, err error) {
	a = a.Unmap()
	node, bits := int64(0), a.AsSlice()
	switch {
	case !a.IsValid(), a.Is6() && !d.six:
		return 0, false, nil
	case a.Is4() && d.six:
		node = d.four
	}
	for i := 0; i < 8*len(bits) && node < d.nodes; i++ {
		if node, err = d.child(w, node, bits[i/8]>>(7-i%8)&1); err != nil {
			return 0, false, err
		}
	}
	switch at = node - d.nodes - separator; {
	case node == d.nodes:
		return 0, false, nil
	case at < 0: // still in the tree, or pointing between it and the records
		return 0, false, errMalformed
	}
	return at, true, nil
}

// place reads what the file has of where a is into p, and says whether it
// has a. A town database fills in the town and what it is in, a provider
// database the provider. What else a record holds, the coordinates and the
// postal code among it, is stepped over without being read.
func (d *database) place(a netip.Addr, p *Place) (bool, error) {
	w := &window{src: d.src}
	at, ok, err := d.find(w, a)
	if !ok || err != nil {
		return false, err
	}
	c := cursor{window: w, start: d.records, end: d.end, left: valuesMost}
	return true, c.fields(at, func(key string, at int64) (err error) {
		switch key {
		case "city":
			p.Town, err = c.name(at)
			p.Town = townOnly(p.Town)
		case "subdivisions":
			if at, err = c.first(at); err == nil && at >= 0 {
				p.Region, err = c.name(at)
			}
		case "country":
			if p.Country, err = c.name(at); err != nil {
				return err
			}
			err = c.fields(at, func(key string, at int64) (err error) {
				if key == "iso_code" {
					p.CountryCode, err = c.text(at)
				}
				return err
			})
		case "location":
			err = c.fields(at, func(key string, at int64) (err error) {
				switch key {
				case "accuracy_radius":
					var km int64
					km, err = c.number(at, math.MaxUint16)
					p.WithinKm = int(km)
				case "time_zone":
					p.TimeZone, err = c.text(at)
				}
				return err
			})
		case "autonomous_system_organization":
			p.Provider, err = c.text(at)
		}
		return err
	})
}

// townOnly is a town's name without the part of the town DB-IP adds to one
// name in five: "Stuttgart (Untertürkheim)", "Seoul (Toegye-ro)". That part
// is a district, a neighborhood or a road. Some large cities' parts come
// with no brackets, as a town's own name ("Mong Kok"): nothing tells those
// from a town, so they are said.
func townOnly(name string) string {
	if i := strings.Index(name, " ("); i > 0 && strings.HasSuffix(name, ")") {
		return name[:i]
	}
	return name
}

// The kinds of value in a record that are read or stepped over. A kind above
// 7 is written as 0 and a second byte.
const (
	kindPointer = 1
	kindText    = 2
	kindDouble  = 3
	kindBytes   = 4
	kindUint16  = 5
	kindUint32  = 6
	kindMap     = 7
	kindInt32   = 8
	kindUint64  = 9
	kindUint128 = 10
	kindArray   = 11
	kindBool    = 14
	kindFloat   = 15
)

// cursor reads values in one part of a file, by their offsets from its
// start. It never leaves the part, and reads at most left values.
type cursor struct {
	*window
	start, end int64
	left       int
}

// value is a value's kind, its size (a map's and an array's in entries, for a
// pointer where it points) and where its content begins.
type value struct {
	kind       byte
	size, from int64
}

// at is n bytes at an offset, good until the next read.
func (c *cursor) at(off, n int64) ([]byte, error) {
	if off < 0 || off > c.end-c.start-n {
		return nil, errMalformed
	}
	return c.read(c.start+off, n)
}

// head reads the value at off as far as its content.
func (c *cursor) head(off int64) (value, error) {
	if c.left--; c.left < 0 {
		return value{}, errMalformed
	}
	b, err := c.at(off, 1)
	if err != nil {
		return value{}, err
	}
	first := b[0]
	v := value{kind: first >> 5, size: int64(first & 31), from: off + 1}
	if v.kind == kindPointer {
		// Two bits say how many bytes follow, and three more are the
		// pointer's highest unless four do.
		n := int64(first>>3&3) + 1
		high := int64(first & 7)
		if n == 4 {
			high = 0
		}
		if b, err = c.at(v.from, n); err != nil {
			return value{}, err
		}
		v.size, v.from = bigEndian(high, b)+[]int64{0, 2048, 526336, 0}[n-1], v.from+n
		return v, nil
	}
	if v.kind == 0 {
		if b, err = c.at(v.from, 1); err != nil {
			return value{}, err
		}
		if v.kind = b[0] + 7; b[0] == 0 || b[0] > kindFloat-7 {
			return value{}, errMalformed
		}
		v.from++
	}
	if v.size > 28 {
		n := v.size - 28
		if b, err = c.at(v.from, n); err != nil {
			return value{}, err
		}
		v.size, v.from = bigEndian(0, b)+[]int64{29, 285, 65821}[n-1], v.from+n
	}
	return v, nil
}

// bigEndian is b's bytes as a number, after the bits already read of it.
func bigEndian(high int64, b []byte) int64 {
	for _, x := range b {
		high = high<<8 | int64(x)
	}
	return high
}

// follow is head for the value itself where off holds a pointer to it, which
// the format doesn't let point to another.
func (c *cursor) follow(off int64, kinds ...byte) (value, error) {
	v, err := c.head(off)
	if err == nil && v.kind == kindPointer {
		v, err = c.head(v.size)
	}
	if err == nil && !bytes.Contains(kinds, []byte{v.kind}) {
		err = errMalformed
	}
	return v, err
}

// skip is where the value after the one at off begins. A pointer is stepped
// over, not followed, so this only ever moves on.
func (c *cursor) skip(off int64) (int64, error) {
	for left := int64(1); left > 0; left-- {
		v, err := c.head(off)
		if err != nil {
			return 0, err
		}
		off = v.from
		switch v.kind {
		case kindPointer, kindBool: // all of it is in its head
		case kindMap:
			left += 2 * v.size
		case kindArray:
			left += v.size
		case kindText, kindDouble, kindBytes, kindUint16, kindUint32, kindInt32, kindUint64, kindUint128, kindFloat:
			if off += v.size; off > c.end-c.start {
				return 0, errMalformed
			}
		default:
			return 0, errMalformed
		}
	}
	return off, nil
}

// fields calls see with each key of the map at off and where its value is.
func (c *cursor) fields(off int64, see func(key string, at int64) error) error {
	m, err := c.follow(off, kindMap)
	if err != nil {
		return err
	}
	at := m.from
	for range m.size {
		key, err := c.text(at)
		if err != nil {
			return err
		}
		if at, err = c.skip(at); err != nil {
			return err
		}
		if err := see(key, at); err != nil {
			return err
		}
		if at, err = c.skip(at); err != nil {
			return err
		}
	}
	return nil
}

// first is where the first value of the array at off is, or -1 when it is
// empty.
func (c *cursor) first(off int64) (int64, error) {
	a, err := c.follow(off, kindArray)
	if err != nil || a.size == 0 {
		return -1, err
	}
	return a.from, nil
}

// name is the English name of the place whose map is at off, or "" when it
// has none.
func (c *cursor) name(off int64) (name string, err error) {
	err = c.fields(off, func(key string, at int64) error {
		if key != "names" {
			return nil
		}
		return c.fields(at, func(key string, at int64) (err error) {
			if key == "en" {
				name, err = c.text(at)
			}
			return err
		})
	})
	return name, err
}

func (c *cursor) text(off int64) (string, error) {
	v, err := c.follow(off, kindText)
	if err != nil {
		return "", err
	}
	if v.size > textMost {
		return "", errMalformed
	}
	b, err := c.at(v.from, v.size)
	return string(b), err
}

// number is the number at off, which is to be no more than most.
func (c *cursor) number(off, most int64) (int64, error) {
	v, err := c.follow(off, kindUint16, kindUint32, kindUint64)
	if err != nil {
		return 0, err
	}
	if v.size > 8 {
		return 0, errMalformed
	}
	b, err := c.at(v.from, v.size)
	if err != nil {
		return 0, err
	}
	n := bigEndian(0, b)
	if n < 0 || n > most {
		return 0, errMalformed
	}
	return n, nil
}

// window reads a file a page at a time and keeps the last one, since what an
// address needs lies close together.
type window struct {
	src  io.ReaderAt
	page [4096]byte
	from int64 // where in the file the page is from
	n    int64 // and how much of it there is
}

// read is n bytes of the file at off, good until the next read. n is at most
// textMost.
func (w *window) read(off, n int64) ([]byte, error) {
	if off < w.from || off+n > w.from+w.n {
		w.from = off - off%int64(len(w.page))
		if off+n > w.from+int64(len(w.page)) {
			w.from = off
		}
		got, err := w.src.ReadAt(w.page[:], w.from)
		if w.n = int64(got); off+n > w.from+w.n {
			if err == nil || errors.Is(err, io.EOF) {
				err = errMalformed // the file ends too soon
			}
			return nil, err
		}
	}
	return w.page[off-w.from:][:n], nil
}
