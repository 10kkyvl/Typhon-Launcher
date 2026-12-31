package storage

import (
	"bufio"
	"bytes"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
)

// LoadList streams the current version of a typed list with no migrations.
// Unusual envelopes (including duplicate keys) and invalid documents take
// Load's ordinary path on the same file, never a partially decoded prefix.
func LoadList[T any](path string, version int) (list []T, err error) {
	if path == "" {
		return nil, errors.New("storage path unavailable")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", filepath.Base(path), err)
	}
	defer func() {
		if closeErr := f.Close(); closeErr != nil {
			err = errors.Join(err, fmt.Errorf("close %s: %w", filepath.Base(path), closeErr))
		}
	}()
	if rows, ok := decodeList[T](f, version); ok {
		return rows, nil
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return nil, fmt.Errorf("rewind %s: %w", filepath.Base(path), err)
	}
	raw, err := io.ReadAll(f)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", filepath.Base(path), err)
	}
	if err := loadDocument(path, raw, version, nil, &list); err != nil {
		return nil, err
	}
	return list, nil
}

func decodeList[T any](r io.Reader, version int) ([]T, bool) {
	d := json.NewDecoder(bufio.NewReaderSize(r, 64<<10))
	token := func(want json.Token) bool {
		got, err := d.Token()
		return err == nil && got == want
	}
	if !token(json.Delim('{')) || !token("version") {
		return nil, false
	}
	var stored int
	if err := d.Decode(&stored); err != nil || stored == 0 || stored != version ||
		!token("data") || !token(json.Delim('[')) {
		return nil, false
	}
	list := []T{}
	for d.More() {
		var row T
		if err := d.Decode(&row); err != nil {
			return nil, false
		}
		list = append(list, row)
	}
	if !token(json.Delim(']')) || !token(json.Delim('}')) {
		return nil, false
	}
	_, err := d.Token()
	return list, errors.Is(err, io.EOF)
}

// SaveList produces the same bytes as Save, retaining only the largest
// encoded row and the write buffer instead of several document-sized copies.
func SaveList[T any](path string, version int, list []T) error {
	return saveList(path, version, list, "", nil)
}

// SaveListSnapshot atomically replaces a list with a new independent revision.
// The data payload and version remain readable by ordinary Load callers.
// Substitutions are streamed without mutating or duplicating the input.
func SaveListSnapshot[T any](path string, version int, list []T, changes map[int]T) (string, error) {
	for i := range changes {
		if i < 0 || i >= len(list) {
			return "", fmt.Errorf("invalid snapshot index %d", i)
		}
	}
	if len(list) == 0 || reflect.TypeFor[T]().Kind() == reflect.Uint8 {
		if len(changes) > 0 {
			return "", errors.New("cannot substitute rows in a byte slice")
		}
		return "", Save(path, version, list)
	}
	revision := rand.Text()
	if err := saveList(path, version, list, revision, changes); err != nil {
		return "", err
	}
	return revision, nil
}

func saveList[T any](path string, version int, list []T, revision string, changes map[int]T) error {
	// encoding/json represents byte slices as a single base64 string.
	if len(list) == 0 || path == "" || reflect.TypeFor[T]().Kind() == reflect.Uint8 {
		return Save(path, version, list)
	}
	return writeState(path, true, func(w io.Writer) error {
		buf := bufio.NewWriterSize(w, 64<<10)
		var extra string
		if revision != "" {
			extra = fmt.Sprintf("  \"revision\": %q,\n", revision)
		}
		if _, err := fmt.Fprintf(buf, "{\n  \"version\": %d,\n%s  \"data\": [", version, extra); err != nil {
			return err
		}
		var row bytes.Buffer
		enc := json.NewEncoder(&row)
		enc.SetIndent("    ", "  ")
		var replacement T
		for i := range list {
			row.Reset()
			item := &list[i]
			if len(changes) > 0 {
				if value, ok := changes[i]; ok {
					replacement = value
					item = &replacement
				}
			}
			if err := enc.Encode(item); err != nil {
				return fmt.Errorf("encode row %d: %w", i, err)
			}
			if i > 0 {
				if err := buf.WriteByte(','); err != nil {
					return err
				}
			}
			if _, err := buf.WriteString("\n    "); err != nil {
				return err
			}
			if _, err := buf.Write(bytes.TrimSuffix(row.Bytes(), []byte{'\n'})); err != nil {
				return err
			}
		}
		if _, err := buf.WriteString("\n  ]\n}"); err != nil {
			return err
		}
		return buf.Flush()
	})
}
