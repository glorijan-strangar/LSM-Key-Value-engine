package bloom

import (
	"errors"
	"fmt"
	"testing"
)

func newFilledFilter(t *testing.T) *Filter {
	t.Helper()
	f, err := New(1000, 0.01)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 1000; i++ {
		f.Add(fmt.Sprintf("k%d", i))
	}
	return f
}

func TestAddedKeysAreFound(t *testing.T) {
	f := newFilledFilter(t)
	for i := 0; i < 1000; i++ {
		if key := fmt.Sprintf("k%d", i); !f.MayContain(key) {
			t.Fatalf("%s je dodat, a filter kaže da ga nema", key)
		}
	}
}

func TestFalsePositiveRate(t *testing.T) {
	f := newFilledFilter(t)
	wrong := 0
	for i := 0; i < 10000; i++ {
		if f.MayContain(fmt.Sprintf("nema%d", i)) {
			wrong++
		}
	}
	t.Logf("lažno pozitivnih: %d od 10000", wrong)
	if wrong > 200 {
		t.Errorf("lažno pozitivnih %d od 10000, očekuje se oko 100", wrong)
	}
}

func TestSerialize(t *testing.T) {
	f := newFilledFilter(t)

	data := f.Serialize()
	data = append(data, make([]byte, 100)...) // block manager dopunjava blok nulama

	loaded, err := Deserialize(data)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 5000; i++ {
		key := fmt.Sprintf("k%d", i)
		if f.MayContain(key) != loaded.MayContain(key) {
			t.Fatalf("%s: učitan filter daje drugačiji odgovor", key)
		}
	}
}

func TestInvalidInput(t *testing.T) {
	if _, err := New(0, 0.01); !errors.Is(err, ErrInvalidParams) {
		t.Errorf("New(0, 0.01): dobio %v", err)
	}
	if _, err := New(1000, 1); !errors.Is(err, ErrInvalidParams) {
		t.Errorf("New(1000, 1): dobio %v", err)
	}

	data := newFilledFilter(t).Serialize()
	if _, err := Deserialize(data[:5]); !errors.Is(err, ErrInvalidData) {
		t.Errorf("odsečeno zaglavlje: dobio %v", err)
	}
	if _, err := Deserialize(data[:len(data)-1]); !errors.Is(err, ErrInvalidData) {
		t.Errorf("odsečeni bitovi: dobio %v", err)
	}
}
