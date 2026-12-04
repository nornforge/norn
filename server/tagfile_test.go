package server

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func ptr(value string) *string { return &value }

func TestPatchTagFile(t *testing.T) {
	stamp := tagPatch{UpdatedAt: "2026-12-04T16:30:00Z", UpdatedBy: "me"}
	withLabel := stamp
	withLabel.Label = ptr("new")
	tests := []struct {
		name  string
		in    string
		index uint
		patch tagPatch
		out   string
	}{
		{"keeps comments and adds fields at the end", `# top
channels:
  # two
  2:
    label: old # the old one
    device: cam
`, 2, withLabel, `# top
channels:
  # two
  2:
    label: new # the old one
    device: cam
    updated_at: "2026-12-04T16:30:00Z"
    updated_by: me
`},
		{"inserts a channel in order", "channels:\n  1: {label: a}\n  5: {label: b}\n", 3, withLabel,
			"channels:\n  1: {label: a}\n  3:\n    label: new\n    updated_at: \"2026-12-04T16:30:00Z\"\n    updated_by: me\n  5: {label: b}\n"},
		{"fills a channel without tags", "channels:\n  2:\n", 2, withLabel,
			"channels:\n  2:\n    label: new\n    updated_at: \"2026-12-04T16:30:00Z\"\n    updated_by: me\n"},
		{"adds channels to a file without", "location: Lab\n", 1, withLabel,
			"location: Lab\nchannels:\n  1:\n    label: new\n    updated_at: \"2026-12-04T16:30:00Z\"\n    updated_by: me\n"},
		{"removes a field and an unknown author", "channels:\n  1: {label: a, device: d, updated_by: old}\n", 1,
			tagPatch{Device: ptr(""), UpdatedAt: "2026-12-04T16:30:00Z"},
			"channels:\n  1: {label: a, updated_at: \"2026-12-04T16:30:00Z\"}\n"},
		{"quotes what would not stay a string", "channels:\n  1: {}\n", 1,
			tagPatch{Label: ptr("true"), Device: ptr("a: b # c"), Console: ptr("2000"), UpdatedAt: "x"},
			"channels:\n  1: {label: \"true\", device: 'a: b # c', console: \"2000\", updated_at: x}\n"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			out, err := patchTagFile([]byte(test.in), test.index, test.patch)
			require.NoError(t, err)
			require.Equal(t, test.out, string(out))
			_, err = parseTags(out)
			require.NoError(t, err)
		})
	}
}

func TestPatchTagFileRejectsUnexpectedStructure(t *testing.T) {
	for _, in := range []string{"- a\n", "channels: [1, 2]\n", "channels:\n  1: dut\n", "a: 1\n---\nb: 2\n"} {
		_, err := patchTagFile([]byte(in), 1, tagPatch{Label: ptr("x")})
		require.Error(t, err, in)
	}
}

func TestWriteFileAtomicallyLeavesNoTemporaryFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "norn.yaml")
	require.NoError(t, os.WriteFile(path, []byte("old"), 0o604))

	require.NoError(t, writeFileAtomically(path, []byte("new")))
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, "new", string(data))
	info, err := os.Stat(path)
	require.NoError(t, err)
	require.Equal(t, os.FileMode(0o604), info.Mode().Perm())
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	require.Len(t, entries, 1)
}
