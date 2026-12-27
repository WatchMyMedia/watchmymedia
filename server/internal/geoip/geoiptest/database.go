// Package geoiptest makes small databases of where addresses are, in the
// format the real ones come in, and stands in for the two places they are
// fetched from. Every town and provider in it is made up, and every address
// is one kept for documentation.
package geoiptest

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"maps"
	"math"
	"net/netip"
	"slices"
	"time"
)

// Database is a database to write.
type Database struct {
	// Type is what it calls itself: "DBIP-City-Lite".
	Type  string
	Built time.Time
	// RecordSize is 24, 28 or 32; 0 means 28.
	RecordSize int
	// IPVersion is 4 or 6; 0 means 6, a tree that holds both.
	IPVersion int
	// Padding is how many bytes no record points to come before the
	// records, so that what points to them has to reach further.
	Padding int
	// Records is what each network has, by its prefix ("203.0.113.0/24").
	Records map[string]Record
}

// Record is a record's fields. A value is a string, bool, float64, float32,
// int32, uint16, uint32, uint64, []byte, []any or another Record.
type Record map[string]any

// City is a town's record as DB-IP writes one, coordinates and all.
func City(town, region, country, code string) Record {
	return Record{
		"city":         Record{"names": Record{"en": town}},
		"continent":    Record{"code": "EU", "geoname_id": uint32(1), "names": Record{"de": "Erdteil", "en": "Continent"}},
		"country":      Record{"geoname_id": uint32(2), "is_in_european_union": false, "iso_code": code, "names": Record{"de": "Land", "en": country, "fr": "Pays"}},
		"location":     Record{"latitude": Latitude, "longitude": Longitude},
		"subdivisions": []any{Record{"names": Record{"en": region}}},
	}
}

// What every town's record here has and nothing may ever say.
const (
	Latitude   = 12.345678
	Longitude  = -98.765432
	PostalCode = "ZZ9 9ZZ"
)

// GeoLiteCity is a town's record as MaxMind writes one: how far off it may be
// and its time zone too, with a postal code, and a second subdivision within
// the first.
func GeoLiteCity(town, region, country, code string, withinKm uint16, zone string) Record {
	r := City(town, region, country, code)
	r["location"] = Record{"accuracy_radius": withinKm, "latitude": Latitude, "longitude": Longitude, "time_zone": zone}
	r["postal"] = Record{"code": PostalCode}
	r["registered_country"] = Record{"iso_code": "XX", "names": Record{"en": "Elsewhere"}}
	r["subdivisions"] = []any{r["subdivisions"].([]any)[0], Record{"iso_code": "ZZ", "names": Record{"en": "A smaller part of it"}}}
	return r
}

// Provider is a network's record in a provider database.
func Provider(number uint32, name string) Record {
	return Record{"autonomous_system_number": number, "autonomous_system_organization": name}
}

// metadataMarker comes before what a file says of itself.
const metadataMarker = "\xab\xcd\xefMaxMind.com"

// Bytes is the database's file.
func (d Database) Bytes() []byte {
	if d.RecordSize == 0 {
		d.RecordSize = 28
	}
	if d.IPVersion == 0 {
		d.IPVersion = 6
	}
	data := &encoder{seen: map[string]int{}}
	data.put(make([]byte, d.Padding))
	// The tree: each node's two records, a node's number or -1 for nothing,
	// or below that a record's place in the data.
	nodes := [][2]int{{-1, -1}}
	for _, prefix := range slices.Sorted(maps.Keys(d.Records)) {
		p := netip.MustParsePrefix(prefix)
		bits, n := p.Addr().AsSlice(), p.Bits()
		if p.Addr().Is4() && d.IPVersion == 6 {
			bits, n = append(make([]byte, 12), bits...), n+96
		}
		at := data.Len()
		data.value(d.Records[prefix])
		node := 0
		for i := range n {
			bit := bits[i/8] >> (7 - i%8) & 1
			if i == n-1 {
				nodes[node][bit] = -2 - at
				break
			}
			if nodes[node][bit] < 0 {
				nodes = append(nodes, [2]int{-1, -1})
				nodes[node][bit] = len(nodes) - 1
			}
			node = nodes[node][bit]
		}
	}
	var out bytes.Buffer
	for _, n := range nodes {
		var r [2]uint32
		for i, v := range n {
			switch {
			case v == -1:
				v = len(nodes)
			case v < -1:
				v = len(nodes) + 16 + (-2 - v)
			}
			if v >= 1<<d.RecordSize {
				panic(fmt.Sprintf("a %d-bit record can't reach %d", d.RecordSize, v))
			}
			r[i] = uint32(v)
		}
		a, b := binary.BigEndian.AppendUint32(nil, r[0]), binary.BigEndian.AppendUint32(nil, r[1])
		switch d.RecordSize {
		case 24:
			out.Write(append(a[1:], b[1:]...))
		case 28:
			out.Write(append(append(a[1:], a[0]<<4|b[0]), b[1:]...))
		case 32:
			out.Write(append(a, b...))
		default:
			panic("a record is 24, 28 or 32 bits")
		}
	}
	out.Write(make([]byte, 16))
	out.Write(data.Bytes())
	out.WriteString(metadataMarker)
	about := &encoder{seen: map[string]int{}}
	about.value(Record{
		"binary_format_major_version": uint16(2),
		"binary_format_minor_version": uint16(0),
		"build_epoch":                 uint64(max(0, d.Built.Unix())), //nolint:gosec // G115: not negative
		"database_type":               d.Type,
		"description":                 Record{"en": "Made up, for tests"},
		"ip_version":                  uint16(d.IPVersion), //nolint:gosec // G115: 4 or 6
		"languages":                   []any{"en"},
		"node_count":                  uint32(len(nodes)),   //nolint:gosec // G115: a few
		"record_size":                 uint16(d.RecordSize), //nolint:gosec // G115: at most 32
	})
	out.Write(about.Bytes())
	return out.Bytes()
}

// encoder writes values as the format does: a text it has written before as a
// pointer to where it did.
type encoder struct {
	bytes.Buffer
	seen map[string]int
}

func (e *encoder) put(b []byte) { _, _ = e.Write(b) }

func (e *encoder) value(v any) {
	switch v := v.(type) {
	case Record:
		e.head(7, len(v))
		for _, k := range slices.Sorted(maps.Keys(v)) {
			e.value(k)
			e.value(v[k])
		}
	case []any:
		e.head(11, len(v))
		for _, x := range v {
			e.value(x)
		}
	case string:
		if at, ok := e.seen[v]; ok {
			e.pointer(at)
			return
		}
		e.seen[v] = e.Len()
		e.head(2, len(v))
		e.put([]byte(v))
	case []byte:
		e.head(4, len(v))
		e.put(v)
	case float64:
		e.head(3, 8)
		e.put(binary.BigEndian.AppendUint64(nil, math.Float64bits(v)))
	case float32:
		e.head(15, 4)
		e.put(binary.BigEndian.AppendUint32(nil, math.Float32bits(v)))
	case uint16:
		e.whole(5, uint64(v))
	case uint32:
		e.whole(6, uint64(v))
	case int32:
		e.whole(8, uint64(uint32(v))) //nolint:gosec // G115: its bits
	case uint64:
		e.whole(9, v)
	case bool:
		n := 0
		if v {
			n = 1
		}
		e.head(14, n)
	default:
		panic(fmt.Sprintf("no such value in a database: %T", v))
	}
}

// head writes a value's kind and size.
func (e *encoder) head(kind, size int) {
	var first byte
	var more []byte
	switch {
	case size < 29:
		first = byte(size)
	case size < 285:
		first, more = 29, []byte{byte(size - 29)}
	case size < 65821:
		first, more = 30, binary.BigEndian.AppendUint16(nil, uint16(size-285)) //nolint:gosec // G115: checked
	default:
		first, more = 31, binary.BigEndian.AppendUint32(nil, uint32(size-65821))[1:] //nolint:gosec // G115: a test's
	}
	if kind > 7 {
		e.put(append([]byte{first, byte(kind - 7)}, more...))
		return
	}
	e.put(append([]byte{byte(kind)<<5 | first}, more...))
}

// whole writes a whole number without the zeros before it.
func (e *encoder) whole(kind int, v uint64) {
	b := bytes.TrimLeft(binary.BigEndian.AppendUint64(nil, v), "\x00")
	e.head(kind, len(b))
	e.put(b)
}

func (e *encoder) pointer(at int) {
	b := binary.BigEndian.AppendUint32(nil, uint32(at)) //nolint:gosec // G115: a test's
	switch {
	case at < 2048:
		e.put([]byte{1<<5 | b[2], b[3]})
	case at < 2048+1<<19:
		b = binary.BigEndian.AppendUint32(nil, uint32(at-2048)) //nolint:gosec // G115: checked
		e.put([]byte{1<<5 | 1<<3 | b[1], b[2], b[3]})
	case at < 526336+1<<27:
		b = binary.BigEndian.AppendUint32(nil, uint32(at-526336)) //nolint:gosec // G115: checked
		e.put([]byte{1<<5 | 2<<3 | b[0], b[1], b[2], b[3]})
	default:
		e.put(append([]byte{1<<5 | 3<<3}, b...))
	}
}
