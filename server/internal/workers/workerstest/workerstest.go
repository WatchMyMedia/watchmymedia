// Package workerstest is a machine asking a server to join as a worker,
// for tests outside package workers (the API's): it makes a key pair,
// says hello with it and asks, signed over the hello, as the worker
// program does. It is written apart from the worker program, as
// passkeytest is apart from a browser, so the worker program stays the
// one way a machine asks, and nothing the server ships signs an ask for
// anyone.
package workerstest

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"watchmymedia/server/internal/workers"
)

// Asked is a request a machine made: its ID, the code it shows, and the
// secret it holds the answer and withdraws with.
type Asked struct{ ID, Code, Secret string }

// Ask has a Linux machine called name, on version, ask the server whose
// worker routes are at base to join, with a key pair made for it.
func Ask(t testing.TB, base, name, version string) Asked {
	t.Helper()
	made, _ := ask(t, base, name, version)
	return made
}

// ask is Ask, which also gives the ask it sent.
func ask(t testing.TB, base, name, version string) (Asked, map[string]any) {
	t.Helper()
	public, private, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	key := encode(public)
	nonceW := make([]byte, 32)
	_, _ = rand.Read(nonceW)
	status, b := post(t, base+workers.Prefix+"/hello", map[string]string{"nonce": encode(nonceW), "publicKey": key})
	var unknown struct{ Error, Nonce string }
	if err := json.Unmarshal(b, &unknown); status != http.StatusNotFound || err != nil || unknown.Error != "unknown" {
		t.Fatalf("hello: %d %s", status, b)
	}
	nonceS, err := base64.RawURLEncoding.DecodeString(unknown.Nonce)
	if err != nil {
		t.Fatalf("hello's nonce: %v", err)
	}
	ask := map[string]any{"machineId": hex.EncodeToString(public[:16]), "publicKey": key, "name": name, "version": version, "install": "deb",
		"system": map[string]string{"os": "linux", "arch": "amd64"}, "hello": unknown.Nonce}
	said := []string{key, ask["machineId"].(string), name, version, "deb", "linux", "amd64", "", ""} //nolint:forcetypeassert // set above
	ask["proof"] = encode(ed25519.Sign(private, transcript("ask", nonceW, nonceS, said...)))
	status, b = post(t, base+workers.Prefix+"/ask", ask)
	var made Asked
	if err := json.Unmarshal(b, &made); status != http.StatusOK || err != nil || made.ID == "" {
		t.Fatalf("ask: %d %s", status, b)
	}
	return made, ask
}

// transcript is what a machine signs, as package workers lays it out: a
// label, its side, the two nonces and two keys (none here) each after
// its length in a byte, and what it says, each after its length in two.
func transcript(side string, nonceW, nonceS []byte, said ...string) []byte {
	var b bytes.Buffer
	b.WriteString("watchmymedia worker join 1\x00")
	b.WriteString(side)
	for _, part := range [][]byte{nonceW, nonceS, nil, nil} {
		b.WriteByte(byte(len(part)))
		b.Write(part)
	}
	for _, s := range said {
		b.Write(binary.BigEndian.AppendUint16(nil, uint16(len(s)))) //nolint:gosec // G115: a test's few characters
		b.WriteString(s)
	}
	return b.Bytes()
}

func encode(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

// post sends v as JSON to url, and returns the reply's status and body.
func post(t testing.TB, url string, v any) (int, []byte) {
	t.Helper()
	body, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, b
}
