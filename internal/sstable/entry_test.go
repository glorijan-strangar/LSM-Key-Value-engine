package sstable

import (
	"bytes"
	"testing"
)

func TestEntry(t *testing.T) {
	first := entry{key: "k07", offset: 266}
	second := entry{key: "marko", offset: 12345678}

	// dva reda jedan za drugim, kao u Index fajlu
	data := append(first.serialize(), second.serialize()...)

	r := bytes.NewReader(data)
	for _, want := range []entry{first, second} {
		got, err := readEntry(r)
		if err != nil {
			t.Fatal(err)
		}
		if *got != want {
			t.Errorf("pročitano %v, a upisano %v", *got, want)
		}
	}

	// odsečeni podaci moraju da daju grešku
	if _, err := readEntry(bytes.NewReader(data[:10])); err == nil {
		t.Error("podaci su odsečeni, a greške nema")
	}
}
