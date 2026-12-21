package install

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"testing"
)

// bsdtar --format 7zip -cf sample.7z game/run.exe game/data
// Both entries are plain text. Exercise the built-in decoder without a
// dependency on a 7-Zip executable or a download during tests.
const tinySevenZip = "N3q8ryccAAOIHxCmpAAAAAAAAAAiAAAAAAAAAFFPRyIAMxpLeBPqtRbgpgxRVRjW2pBFDfsmiG3Wna2Y" +
	"O8Y7//mLqAAAAIEzB64P0Es5PJ8/R0Fc9mccFgU19bJ2rLsiOcXCqCkqPoh2FHvgkct2g0LlgVjdCcP+" +
	"lXbrxCeP7gPf+c4qL8skw35Z0jJJo44+SlZpTbxj5eeWeDqf2pQBPuvkyqAnfE9Y0Ci0P6abLVyNpQjU" +
	"DnJRDY9cJNcmQlT/9A+QABcGJAEJgIAABwsBAAEjAwEBBV0AAIAADICoCgGPbtqxAAA="

func TestExtractSevenZipArchive(t *testing.T) {
	data, err := base64.StdEncoding.DecodeString(tinySevenZip)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "sample.7z")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	if size, err := EstimateExtracted(path); err != nil || size != 26 {
		t.Fatalf("estimate = %d, %v", size, err)
	}
	dest := t.TempDir()
	var last Progress
	if err := ExtractArchive(t.Context(), path, dest, func(p Progress) { last = p }); err != nil {
		t.Fatal(err)
	}
	if last.BytesDone != 26 || last.BytesTotal != 26 {
		t.Fatalf("last progress = %+v", last)
	}
	for name, want := range map[string]string{"run.exe": "fixture program\n", "data": "game data\n"} {
		got, err := os.ReadFile(filepath.Join(dest, "game", name))
		if err != nil || string(got) != want {
			t.Fatalf("%s = %q, %v", name, got, err)
		}
	}
}
