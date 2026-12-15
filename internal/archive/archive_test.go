package archive

import (
	"bytes"
	"testing"
)

func TestCompressRoundTrip(t *testing.T) {
	body := bytes.Repeat([]byte(`{"departures":[{"journeyId":"20261215-144e9401"}]}`), 200)
	c := Compress(body)
	if len(c) >= len(body) {
		t.Errorf("compressed %d bytes to %d", len(body), len(c))
	}
	got, err := Decompress(c)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, body) {
		t.Error("round trip changed the body")
	}
}

func TestHashIsContentAddress(t *testing.T) {
	a, b := Hash([]byte("x")), Hash([]byte("x"))
	if !bytes.Equal(a, b) || len(a) != 32 {
		t.Errorf("hash not stable or wrong length: %x %x", a, b)
	}
	if bytes.Equal(a, Hash([]byte("y"))) {
		t.Error("different bodies share a hash")
	}
}
