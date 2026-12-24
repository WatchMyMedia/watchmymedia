package logline

import (
	"net/netip"
	"regexp"
	"strings"
)

// somebody reports whether v is an e-mail address, or an account's name at
// a computer.
func somebody(v string) bool {
	who, at, ok := cutLast(v, '@')
	if !ok || who == "" || at == "" || strings.Contains(who, "/") {
		return false
	}
	if i := strings.IndexAny(at, ":/"); i > 0 {
		at = at[:i]
	}
	if _, err := netip.ParseAddr(at); err == nil {
		return true
	}
	return isHostName(at) && isLetter(at[0]) && (len(at) < 2 || at[0] != 'v' || !isDigit(at[1])) // a module's version
}

func cutLast(s string, sep byte) (before, after string, ok bool) {
	if i := strings.LastIndexByte(s, sep); i >= 0 {
		return s[:i], s[i+1:], true
	}
	return s, "", false
}

// Address words an address as at home or away; ok is false for a word that
// isn't one. A name only a home network or a tailnet gives out is one too.
func Address(v string) (where string, ok bool) {
	if !strings.ContainsAny(v, ".:") {
		return "", false
	}
	if ap, err := netip.ParseAddrPort(v); err == nil {
		return whereIs(ap.Addr()), true
	}
	if a, err := netip.ParseAddr(unbracketed(v)); err == nil && plainWord(a.Zone()) { // a zone may be anything
		return whereIs(a), true
	}
	name, _ := cutPort(strings.ToLower(v))
	if strings.ContainsAny(name, `/\=@`) {
		return "", false
	}
	for _, end := range []string{".local", ".lan", ".home", ".internal", ".home.arpa"} {
		if strings.HasSuffix(name, end) {
			return "at home", true
		}
	}
	if strings.HasSuffix(name, ".ts.net") {
		return "away", true
	}
	return "", false
}

func unbracketed(v string) string {
	if strings.HasPrefix(v, "[") && strings.HasSuffix(v, "]") {
		return v[1 : len(v)-1]
	}
	return v
}

func whereIs(a netip.Addr) string {
	a = a.Unmap()
	if a.IsLoopback() || a.IsPrivate() || a.IsLinkLocalUnicast() || a.IsUnspecified() {
		return "at home"
	}
	return "away"
}

// cutPort is a name and its port, "" for none.
func cutPort(v string) (name, port string) {
	if name, port, ok := cutLast(v, ':'); ok && port != "" && strings.Trim(port, "0123456789") == "" {
		return name, port
	}
	return v, ""
}

// computer words the name of a computer, which its owner chose and which
// may be their own. One on the internet has dots and one at home has none.
// How little it takes to look like a name goes by what is said before it:
// "the.last.of.us" may well be a folder, and "Client.Timeout" is Go's.
func computer(v string, is saying) (where string, ok bool) {
	if is == aName {
		return "", false
	}
	name, port := cutPort(v)
	path := ""
	if port != "" || is == aPlace {
		name, path, _ = strings.Cut(name, "/")
	}
	if !isHostName(name) {
		return "", false
	}
	last := name[strings.LastIndexByte(name, '.')+1:]
	dotted := len(last) < len(name)
	ends := len(last) > 1 && strings.IndexFunc(last, func(r rune) bool { return r > 'z' || !isLetter(byte(r)) }) < 0 && !fileEnds[strings.ToLower(last)] //nolint:gosec // within a byte once compared
	switch {
	case is == aHost:
	case dotted && port == "" && codes(name, last):
		return "", false
	case dotted && ends && (port != "" || is == aPlace):
	case dotted && ends && name == strings.ToLower(name) && (len(last) == 2 || netEnds[last]):
	case !dotted && len(name) > 1 && isLetter(name[0]) && len(port) >= 3 && len(port) <= 5 && (is != inText || machines(name, port)):
	default:
		return "", false
	}
	if where = whereNamed(name); path != "" {
		where += "/" + base(path)
	}
	return where, true
}

// codes reports whether a dotted name is one of the code's, as Go's errors
// have them: a type or a field ("tls.Client", "Client.Timeout"), something of
// a package of Go's own ("os.open"), or a setting ("lists.enabled").
func codes(name, last string) bool {
	if strings.Contains(name, "-") || strings.Count(name, ".") > 2 {
		return false
	}
	end := strings.ToLower(last)
	if len(end) == 2 || netEnds[end] {
		return false
	}
	return last != end && last != strings.ToUpper(last) || beginCode[name[:strings.IndexByte(name, '.')]]
}

// machines reports whether name:port in a sentence is a computer's, and not
// a number of something: it is one if it is written as computers are called,
// or its port is one that servers use.
func machines(name, port string) bool {
	if servePorts[port] {
		return !ffmpegWords[strings.ToLower(name)]
	}
	if strings.Contains(name, "-") {
		return true
	}
	digits := len(name) - len(strings.TrimRight(name, "0123456789"))
	return digits > 0 && !episodeOrFormat.MatchString(name)
}

func isHostName(v string) bool {
	letters := false
	for i := range len(v) {
		c := v[i]
		letters = letters || isLetter(c)
		if !isLetter(c) && !isDigit(c) && c != '.' && c != '-' && c != '_' && c != '*' {
			return false
		}
	}
	return letters && v[0] != '.' && v[0] != '-'
}

func whereNamed(host string) string {
	if where, ok := Address(host); ok {
		return where
	}
	if name, _ := cutPort(host); strings.Contains(name, ".") {
		return "away"
	}
	return "at home"
}

// netEnds are what names on the internet end in, besides every two letters
// (a country's), and fileEnds what files and settings do.
var (
	netEnds = setOf(`com net org edu gov int info biz pro xyz app dev cloud online site web link live media stream video tv
		home house family zone network digital systems tech space world life email host direct plus club design studio
		arpa example test invalid localhost`)
	fileEnds = setOf(`go js mjs ts tsx jsx css html htm json xml yaml yml toml ini conf cfg log txt md srt vtt ass ssa sub idx sup
		mkv avi mov webm mpg mpeg vob iso wmv flv mka aac flac wav opus ogg jpg jpeg png webp gif bmp svg ico nfo db wal shm sqlite
		zip gz tar tgz xz rar exe dll so dylib dmg pkg msi sh bat ps py rb rs pl cc cpp hh java kt swift plist part tmp bak
		pem crt cer pid sock lock id ms`)
	// beginCode are what the names of code begin with: packages of Go's and
	// parts of the server's settings.
	beginCode = setOf(`bufio bytes context crypto errors exec fs hpack http http2 httptrace io json main net netip os runtime sql
		sqlite strconv strings sync syscall time tls url user utf8 x509 xml
		auth cast discovery ffmpeg libraries lists live_tv log network scan tmdb transcode updates workers`)
	servePorts = setOf(`443 445 554 2049 5000 5001 5055 7878 8000 8008 8009 8080 8081 8096 8181 8200 8443 8787 8888 8920 8989 9000
		9091 9117 9696 27587 32400 32469`)
	// ffmpegWords are what it writes a number after with no space.
	ffmpegWords     = setOf("size bitrate bits rate srate frame frames width height time pos start end fps tbr tbn tbc line status code")
	episodeOrFormat = regexp.MustCompile(`(?i)^(s\d+e\d+|e\d+|[xh]26[1-5]|av1|vp\d+|e?ac-?3|ac4|mp[1-4]|mpeg\d+|aac\d*|pcm\w*|[su]\d+[bl]e|yuv\w*|p0?10\w*|nv\d+|bt\d+|utf\d+|ipv[46]|tcp[46]|udp[46]|http2|sha\d+)$`)
)

// withoutAddresses words each IP address in v, wherever in it one is and
// whatever is around it: its port or prefix goes with it. A network card's
// address, which tells a device from every other, is left out.
func withoutAddresses(v string) string {
	if !strings.ContainsAny(v, ".:-") {
		return v
	}
	var b strings.Builder
	from := 0
	for i := 0; i < len(v); {
		n, where := addressAt(v, i)
		if m := cardAt(v, i); m > 0 {
			n, where = m, leftOut
		}
		if n == 0 {
			i++
			continue
		}
		b.WriteString(v[from:i])
		b.WriteString(where)
		i += n
		from = i
	}
	if from == 0 {
		return v
	}
	b.WriteString(v[from:])
	return b.String()
}

// cardAt is how long the network card's address that begins at i in v is, as
// aa:bb:cc:dd:ee:ff, with dashes, or as aabb.ccdd.eeff; 0 for none.
func cardAt(v string, i int) int {
	if i > 0 && (isLetter(v[i-1]) || isDigit(v[i-1]) || strings.IndexByte(".:-", v[i-1]) >= 0) {
		return 0
	}
	n, each := 17, 2
	if i+4 < len(v) && v[i+4] == '.' {
		n, each = 14, 4
	}
	if i+n > len(v) {
		return 0
	}
	sep := v[i+each]
	if each == 2 && sep != ':' && sep != '-' {
		return 0
	}
	for j, c := range []byte(v[i : i+n]) {
		if at := j%(each+1) == each; at && c != sep || !at && !isDigit(c) && (c|0x20 < 'a' || c|0x20 > 'f') {
			return 0
		}
	}
	if i+n < len(v) && (isLetter(v[i+n]) || isDigit(v[i+n]) || v[i+n] == sep) {
		return 0
	}
	return n
}

// addressAt is how long the address that begins at i in v is, with its port
// or prefix, and where it is; 0 for none.
func addressAt(v string, i int) (n int, where string) {
	if i > 0 && (isLetter(v[i-1]) || isDigit(v[i-1]) || v[i-1] == '.' || v[i-1] == ':') {
		return 0, ""
	}
	bracket := v[i] == '['
	start := i
	if bracket {
		start++
	}
	end, colons, dots := start, 0, 0
	for ; end < len(v); end++ {
		switch c := v[end]; {
		case c == ':':
			colons++
		case c == '.':
			dots++
		case isDigit(c), c >= 'a' && c <= 'f', c >= 'A' && c <= 'F':
		default:
			goto ran
		}
	}
ran:
	if colons < 2 && dots < 3 {
		return 0, ""
	}
	text := strings.TrimRight(v[start:end], ".")
	if colons < 2 { // four numbers, and a port perhaps
		text, _, _ = strings.Cut(text, ":")
	}
	a, err := netip.ParseAddr(text)
	if err != nil {
		// The colon of a sentence, as in "[2001:db8::7]: refused".
		text = strings.TrimSuffix(text, ":")
		if a, err = netip.ParseAddr(text); err != nil {
			return 0, ""
		}
	}
	end = start + len(text)
	if end < len(v) && v[end] == '%' { // the network it is on
		for end++; end < len(v) && (isLetter(v[end]) || isDigit(v[end])); end++ {
		}
	}
	if bracket {
		if end >= len(v) || v[end] != ']' {
			return 0, ""
		}
		end++
	}
	if end < len(v) && isLetter(v[end]) {
		return 0, ""
	}
	if end < len(v) && (v[end] == ':' || v[end] == '/') {
		tail := end + 1
		for tail < len(v) && isDigit(v[tail]) {
			tail++
		}
		if tail > end+1 && (tail == len(v) || !isLetter(v[tail])) {
			end = tail
		}
	}
	return end - i, whereIs(a)
}
