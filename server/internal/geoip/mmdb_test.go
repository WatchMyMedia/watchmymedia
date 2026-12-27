package geoip

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/netip"
	"strings"
	"testing"
	"time"

	"watchmymedia/server/internal/geoip/geoiptest"
)

var built = time.Date(2026, 1, 1, 2, 42, 46, 0, time.UTC)

func open(t testing.TB, b []byte) *database {
	t.Helper()
	d, err := openDatabase(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func placeOf(t testing.TB, d *database, addr string) (Place, bool) {
	t.Helper()
	var p Place
	ok, err := d.place(netip.MustParseAddr(addr), &p)
	if err != nil {
		t.Fatalf("%s: %v", addr, err)
	}
	return p, ok
}

func TestReadsEveryRecordSizeAndBothKindsOfTree(t *testing.T) {
	t.Parallel()
	for _, size := range []int{24, 28, 32} {
		// Past 2,048 and 526,336 bytes a pointer is written in more
		// bytes, and past 1<<24 a 28-bit record needs its extra four bits.
		for _, padding := range []int{0, 3000, 600_000, 17 << 20} {
			if size == 24 && padding > 1<<24 {
				continue
			}
			t.Run(fmt.Sprintf("%d bits, %d before", size, padding), func(t *testing.T) {
				t.Parallel()
				town := geoiptest.DBIPTown(built)
				town.RecordSize, town.Padding = size, padding
				d := open(t, town.Bytes())
				if d.what != "DBIP-City-Lite" || !d.built.Equal(built) {
					t.Errorf("it says it is %q of %v", d.what, d.built)
				}
				for addr, want := range map[string]Place{
					geoiptest.InTown:              {Town: geoiptest.Town, Region: geoiptest.Region, Country: geoiptest.Country, CountryCode: geoiptest.CountryCode},
					"203.0.113.0":                 {Town: geoiptest.Town, Region: geoiptest.Region, Country: geoiptest.Country, CountryCode: geoiptest.CountryCode},
					"203.0.113.255":               {Town: geoiptest.Town, Region: geoiptest.Region, Country: geoiptest.Country, CountryCode: geoiptest.CountryCode},
					"::ffff:" + geoiptest.InTown:  {Town: geoiptest.Town, Region: geoiptest.Region, Country: geoiptest.Country, CountryCode: geoiptest.CountryCode},
					"::" + geoiptest.InTown:       {Town: geoiptest.Town, Region: geoiptest.Region, Country: geoiptest.Country, CountryCode: geoiptest.CountryCode},
					geoiptest.InRegion:            {Region: geoiptest.OtherRegion, Country: geoiptest.Country, CountryCode: geoiptest.CountryCode},
					geoiptest.InCountry:           {Country: geoiptest.Country, CountryCode: geoiptest.CountryCode},
					geoiptest.InTown6:             {Town: geoiptest.Town6, Region: geoiptest.OtherRegion, Country: geoiptest.Country, CountryCode: geoiptest.CountryCode},
					"2001:db8:ffff:ffff:ffff::ff": {Town: geoiptest.Town6, Region: geoiptest.OtherRegion, Country: geoiptest.Country, CountryCode: geoiptest.CountryCode},
				} {
					if p, ok := placeOf(t, d, addr); !ok || p != want {
						t.Errorf("%s: %+v, %v; want %+v", addr, p, ok, want)
					}
				}
				for _, addr := range []string{geoiptest.Unknown, "203.0.112.255", "203.0.114.0", "0.0.0.0", "255.255.255.255", "2001:db9::1", "::", "ffff::1"} {
					if p, ok := placeOf(t, d, addr); ok || p != (Place{}) {
						t.Errorf("%s: %+v, %v; want nothing", addr, p, ok)
					}
				}
			})
		}
	}

	t.Run("IPv4 only", func(t *testing.T) {
		t.Parallel()
		d := open(t, geoiptest.Database{Type: "Some-City", IPVersion: 4, Records: map[string]geoiptest.Record{
			"203.0.113.0/24": geoiptest.City(geoiptest.Town, geoiptest.Region, geoiptest.Country, geoiptest.CountryCode)}}.Bytes())
		if p, ok := placeOf(t, d, geoiptest.InTown); !ok || p.Town != geoiptest.Town {
			t.Errorf("%+v, %v", p, ok)
		}
		if p, ok := placeOf(t, d, geoiptest.InTown6); ok || p != (Place{}) {
			t.Errorf("an IPv6 address has %+v in a database of IPv4 ones", p)
		}
	})
}

func TestReadsBothProvidersFiles(t *testing.T) {
	t.Parallel()
	for name, b := range map[string][]byte{"DB-IP": geoiptest.DBIPProvider(built).Bytes(), "MaxMind": geoiptest.GeoLiteProvider(built).Bytes()} {
		if p, ok := placeOf(t, open(t, b), geoiptest.InTown); !ok || p != (Place{Provider: geoiptest.ProviderName}) {
			t.Errorf("%s: %+v, %v", name, p, ok)
		}
	}
	p, ok := placeOf(t, open(t, geoiptest.GeoLiteTown(built).Bytes()), geoiptest.InTown)
	want := Place{Town: geoiptest.Town, Region: geoiptest.Region, Country: geoiptest.Country, CountryCode: geoiptest.CountryCode,
		WithinKm: geoiptest.WithinKm, TimeZone: geoiptest.TimeZone}
	if !ok || p != want {
		t.Errorf("%+v, %v; want %+v", p, ok, want)
	}
}

// DB-IP names a part of the town after some towns, which a place leaves out.
func TestATownIsSaidWithoutItsDistrict(t *testing.T) {
	t.Parallel()
	for name, want := range map[string]string{
		"Fernhill (Old Quarter)":     "Fernhill",
		"Fernhill (Station Road)":    "Fernhill",
		"Fernhill":                   "Fernhill",
		"Fernhill (East) Junction":   "Fernhill (East) Junction",
		"(Old Quarter)":              "(Old Quarter)",
		"Fernhill (Old Quarter) (2)": "Fernhill",
	} {
		d := open(t, geoiptest.Database{Type: "DBIP-City-Lite", IPVersion: 4, Records: map[string]geoiptest.Record{
			"203.0.113.0/24": geoiptest.City(name, geoiptest.Region, geoiptest.Country, geoiptest.CountryCode)}}.Bytes())
		if p, ok := placeOf(t, d, geoiptest.InTown); !ok || p.Town != want {
			t.Errorf("%q is said as %q, want %q", name, p.Town, want)
		}
	}
}

// Coordinates are in every record, a postal code in some, and neither in any
// answer.
func TestNoCoordinatesOrPostalCodeAreRead(t *testing.T) {
	t.Parallel()
	b := geoiptest.GeoLiteTown(built).Bytes()
	var lat [8]byte
	if _, err := binary.Encode(lat[:], binary.BigEndian, geoiptest.Latitude); err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(b, []byte(geoiptest.PostalCode)) || !bytes.Contains(b, lat[:]) {
		t.Fatal("the sample has no coordinates or postal code to leave out")
	}
	p, _ := placeOf(t, open(t, b), geoiptest.InTown)
	said, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	var keys map[string]any
	if err := json.Unmarshal(said, &keys); err != nil {
		t.Fatal(err)
	}
	for k := range maps.Keys(keys) {
		switch k {
		case "town", "region", "country", "countryCode", "withinKm", "timeZone":
		default:
			t.Errorf("a place says its %s", k)
		}
	}
	if s := string(said); strings.Contains(s, "12.3") || strings.Contains(s, "98.7") || strings.Contains(s, geoiptest.PostalCode) {
		t.Errorf("a place says %s", s)
	}
}

// Every kind of value the format has, and every way of writing how long one
// is, is stepped over to the fields after it.
func TestStepsOverWhatItDoesNotRead(t *testing.T) {
	t.Parallel()
	r := geoiptest.City(geoiptest.Town, geoiptest.Region, geoiptest.Country, geoiptest.CountryCode)
	many := make([]any, 400)
	for i := range many {
		many[i] = uint32(i)
	}
	// Keys are written in order, so these come before "city".
	r["a"] = []any{true, false, 1.5, float32(2.5), int32(-3), uint16(4), uint32(5), uint64(1 << 60), []byte{1, 2, 3},
		geoiptest.Record{"nested": []any{geoiptest.Record{"deeper": []any{}}}}, "words"}
	r["b"] = bytes.Repeat([]byte{7}, 100)
	r["bb"] = bytes.Repeat([]byte{7}, 5000)
	r["bbb"] = bytes.Repeat([]byte{7}, 70_000)
	r["bbbb"] = many
	d := open(t, geoiptest.Database{Type: "Some-City", Records: map[string]geoiptest.Record{"203.0.113.0/24": r}}.Bytes())
	if p, ok := placeOf(t, d, geoiptest.InTown); !ok || p.Town != geoiptest.Town || p.Region != geoiptest.Region {
		t.Errorf("%+v, %v", p, ok)
	}
	// A pointer with four bytes of its own reaches further than any file
	// written here, so this one is by hand.
	c := cursor{window: &window{src: bytes.NewReader([]byte{0x42, 'o', 'k', 1<<5 | 3<<3 | 7, 0, 0, 0, 0})}, end: 8, left: 10}
	if s, err := c.text(3); err != nil || s != "ok" {
		t.Errorf("through a long pointer: %q, %v", s, err)
	}
}

// One address can't have the reader go through a record without end: past a
// number of values no real one comes near, it is an error.
func TestARecordOfTooManyValuesIsAnError(t *testing.T) {
	t.Parallel()
	for n, want := range map[int]error{valuesMost - 500: nil, valuesMost: errMalformed} {
		r := geoiptest.City(geoiptest.Town, geoiptest.Region, geoiptest.Country, geoiptest.CountryCode)
		many := make([]any, n)
		for i := range many {
			many[i] = true
		}
		r["a"] = many // before "city", as keys are written in order
		d := open(t, geoiptest.Database{Type: "Some-City", Records: map[string]geoiptest.Record{"203.0.113.0/24": r}}.Bytes())
		var p Place
		if _, err := d.place(netip.MustParseAddr(geoiptest.InTown), &p); !errors.Is(err, want) || want == nil && p.Town != geoiptest.Town {
			t.Errorf("a record of %d values and more: %+v, %v; want %v", n, p, err, want)
		}
	}
}

// damaged is a database with bytes replaced at an offset from the start of
// its records, where its one record begins.
func damaged(offset int, with ...byte) []byte {
	b := geoiptest.Database{Type: "Some-City", RecordSize: 24, Records: map[string]geoiptest.Record{
		"203.0.113.0/24": geoiptest.City(geoiptest.Town, geoiptest.Region, geoiptest.Country, geoiptest.CountryCode)}}.Bytes()
	copy(b[(96+24)*6+separator+offset:], with)
	return b
}

func TestADamagedDatabaseIsAnError(t *testing.T) {
	t.Parallel()
	whole := geoiptest.DBIPTown(built).Bytes()
	marker := bytes.LastIndex(whole, []byte(metadataMarker))
	// about is whole with a field of what it says of itself changed.
	about := func(field string, with ...byte) []byte {
		b := bytes.Clone(whole)
		at := marker + bytes.Index(b[marker:], []byte(field)) + len(field)
		copy(b[at:], with)
		return b
	}
	for name, b := range map[string][]byte{
		"nothing":                       {},
		"a web page":                    []byte("<!doctype html><title>Not found</title>"),
		"only the marker":               []byte(metadataMarker),
		"the marker cut":                whole[:marker+5],
		"what it says of itself cut":    whole[:len(whole)-30],
		"the end of it gone":            whole[:len(whole)/2],
		"another marker":                bytes.Replace(whole, []byte(metadataMarker), []byte("\xab\xcd\xefMaxMind.org"), 1),
		"a later format":                about("binary_format_major_version", 5<<5|1, 3),
		"no nodes":                      about("node_count", 6<<5),
		"records of 20 bits":            about("record_size", 5<<5|1, 20),
		"records of no size":            about("record_size", 5<<5),
		"addresses of version 5":        about("ip_version", 5<<5|1, 5),
		"a number that is a text":       about("node_count", 2<<5|1, 'x'),
		"a map of more than there is":   about("Made up, for tests", 7<<5|31, 0xff, 0xff, 0xff),
		"more nodes than it has":        bytes.Replace(damaged(0), []byte("node_count\xc1\x78"), []byte("node_count\xc1\xff"), 1),
		"itself described by a pointer": append(bytes.Clone(whole[:marker+len(metadataMarker)]), 1<<5, 0),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if _, err := openDatabase(bytes.NewReader(b), int64(len(b))); !errors.Is(err, errMalformed) {
				t.Errorf("opened with %v", err)
			}
		})
	}

	const pointer = 1 << 5
	for name, b := range map[string][]byte{
		"a pointer to itself":            damaged(0, pointer, 0),
		"a pointer past the end":         damaged(0, pointer|3<<3, 0xff, 0xff, 0xff, 0xff),
		"a pointer to a pointer":         damaged(0, pointer, 2, pointer, 4, 7<<5),
		"a text instead of a map":        damaged(0, 2<<5|2, 'h', 'i'),
		"a map of 16 million":            damaged(0, 7<<5|31, 0xff, 0xff, 0xff),
		"an array of 16 million":         damaged(0, 7<<5|1, 2<<5|1, 'x', 31, 4, 0xff, 0xff, 0xff),
		"a text longer than the file":    damaged(0, 7<<5|1, 2<<5|1, 'x', 2<<5|31, 0xff, 0xff, 0xff),
		"a key that is a number":         damaged(0, 7<<5|1, 5<<5|1, 1, 5<<5|1, 1),
		"a kind there isn't":             damaged(0, 7<<5|1, 2<<5|1, 'x', 0, 200),
		"a kind that is written shorter": damaged(0, 7<<5|1, 2<<5|1, 'x', 0, 0),
		"a map in itself without end":    damaged(0, 7<<5|2, pointer, 0),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var p Place
			if _, err := open(t, b).place(netip.MustParseAddr(geoiptest.InTown), &p); !errors.Is(err, errMalformed) {
				t.Errorf("read %+v with %v", p, err)
			}
		})
	}

	t.Run("a tree that leads nowhere", func(t *testing.T) {
		t.Parallel()
		b := damaged(0)
		d := open(t, b)
		// Every node points between the tree and the records, and then past
		// the end of the file.
		for _, to := range []int64{d.nodes + 1, d.nodes + separator - 1, 0xffffff} {
			for node := range d.nodes {
				copy(b[node*6:], []byte{byte(to >> 16), byte(to >> 8), byte(to), byte(to >> 16), byte(to >> 8), byte(to)})
			}
			var p Place
			if _, err := open(t, b).place(netip.MustParseAddr(geoiptest.InTown6), &p); !errors.Is(err, errMalformed) {
				t.Errorf("to %d: read %+v with %v", to, p, err)
			}
		}
	})

	t.Run("a disk that fails", func(t *testing.T) {
		t.Parallel()
		broken := errors.New("input/output error")
		d := open(t, whole)
		d.src = failing{broken}
		var p Place
		if _, err := d.place(netip.MustParseAddr(geoiptest.InTown), &p); !errors.Is(err, broken) {
			t.Errorf("read with %v", err)
		}
	})
}

type failing struct{ err error }

func (f failing) ReadAt([]byte, int64) (int, error) { return 0, f.err }

// strict fails the test for a read outside the file, which no database can
// ask for, and for more reads than one address has any use for.
type strict struct {
	t     testing.TB
	b     []byte
	reads int
}

func (s *strict) ReadAt(b []byte, off int64) (int, error) {
	if s.reads++; s.reads > 4*valuesMost {
		s.t.Fatal("it goes on reading")
	}
	if off < 0 || off >= int64(len(s.b)) && len(s.b) > 0 {
		s.t.Fatalf("read at %d of %d bytes", off, len(s.b))
	}
	n := copy(b, s.b[off:])
	if n < len(b) {
		return n, io.EOF
	}
	return n, nil
}

// Whatever a file holds, reading it ends with an answer or an error.
func FuzzDatabase(f *testing.F) {
	for _, d := range []geoiptest.Database{geoiptest.DBIPTown(built), geoiptest.DBIPProvider(built), geoiptest.GeoLiteTown(built)} {
		f.Add(d.Bytes())
	}
	f.Add(damaged(0, 1<<5, 0))
	f.Add(damaged(0, 7<<5|31, 0xff, 0xff, 0xff))
	f.Add([]byte(metadataMarker))
	f.Fuzz(func(t *testing.T, b []byte) {
		src := &strict{t: t, b: b}
		d, err := openDatabase(src, int64(len(b)))
		if err != nil {
			return
		}
		for _, addr := range []string{geoiptest.InTown, geoiptest.InRegion, geoiptest.InTown6, "::", "255.255.255.255"} {
			src.reads = 0
			var p Place
			_, _ = d.place(netip.MustParseAddr(addr), &p)
			if len(p.Town) > textMost {
				t.Errorf("a town of %d letters", len(p.Town))
			}
		}
	})
}
