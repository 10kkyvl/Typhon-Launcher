package storage

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestListMatchesSaveByteForByte(t *testing.T) {
	for _, list := range [][]*itemV3{
		nil, {}, {nil}, {{ID: "1", Title: "A & B <Игры>", Tags: []string{"one", "two"}}, nil, {ID: "2", Tags: []string{}}},
		{{ID: "large", Title: strings.Repeat("д", 100000)}, {ID: "last"}},
	} {
		dir := t.TempDir()
		normal, stream := filepath.Join(dir, "original"), filepath.Join(dir, "sub", "stream")
		if err := Save(normal, 13, list); err != nil {
			t.Fatal(err)
		}
		if err := SaveList(stream, 13, list); err != nil {
			t.Fatal(err)
		}
		want, err := os.ReadFile(normal)
		if err != nil {
			t.Fatal(err)
		}
		got, err := os.ReadFile(stream)
		if err != nil || !bytes.Equal(want, got) {
			t.Fatalf("list of %d: saved %d bytes, expected %d: %v", len(list), len(got), len(want), err)
		}
		rows, err := LoadList[*itemV3](stream, 13)
		if err != nil || !reflect.DeepEqual(list, rows) {
			t.Fatalf("roundtrip of %d rows: got %d: %v", len(list), len(rows), err)
		}
	}
}

func TestLoadListPreservesEnvelopeAndErrorRules(t *testing.T) {
	path := filepath.Join(t.TempDir(), "items")
	if _, err := LoadList[item](path, 1); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("missing: %v", err)
	}
	for _, raw := range []string{
		`{"version":1,"data":[{"id":"a"}]}`,
		`{"data":[{"id":"b"}],"version":1}`,
		`{"version":1,"data":[{"id":"a"}],"data":[{"id":"b"}]}`,
		`{"version":1,"data":[],"version":2}`,
		`{"version":1,"data":[{"id":"a"}]} {}`,
		`{"version":1,"data":[{"id":"a"},]}`,
		`{"version":1,"data":[{"id":"a"}]`,
		`{"version":1,"data":[{},1]}`,
		`{"version":1,"data":null}`, `[]`, "",
	} {
		if err := os.WriteFile(path, []byte(raw), 0o600); err != nil {
			t.Fatal(err)
		}
		var want []item
		expected := Load(path, 1, nil, &want)
		got, err := LoadList[item](path, 1)
		if (err == nil) != (expected == nil) || err != nil && (err.Error() != expected.Error() || got != nil) ||
			err == nil && !reflect.DeepEqual(want, got) {
			t.Errorf("%q: got %+v (%v), expected %+v (%v)", raw, got, err, want, expected)
		}
	}
}

func TestListPreservesByteSlicesAndUntypedNumbers(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data")
	if err := SaveList(path, 1, []byte("text")); err != nil {
		t.Fatal(err)
	}
	var text string
	if err := Load(path, 1, nil, &text); err != nil || text != "dGV4dA==" {
		t.Fatalf("byte slice %q, %v", text, err)
	}
	if err := SaveList(path, 1, []any{9}); err != nil {
		t.Fatal(err)
	}
	if got, err := LoadList[any](path, 1); err != nil || len(got) != 1 || got[0] != float64(9) {
		t.Fatalf("number %+v, %v", got, err)
	}
}

func TestSaveListKeepsPreviousFileOnLateEncodingFailure(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "items")
	if err := SaveList(path, 1, []float64{7}); err != nil {
		t.Fatal(err)
	}
	rows := make([]float64, 20000)
	rows[len(rows)-1] = math.NaN()
	err := SaveList(path, 1, rows)
	var unsupported *json.UnsupportedValueError
	if !errors.As(err, &unsupported) {
		t.Fatalf("lost error cause: %v", err)
	}
	got, err := LoadList[float64](path, 1)
	if err != nil || len(got) != 1 || got[0] != 7 || len(dirNames(t, dir)) != 1 {
		t.Fatalf("failed save left %+v (%v), files %v", got, err, dirNames(t, dir))
	}
}
