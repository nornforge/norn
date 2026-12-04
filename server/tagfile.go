package server

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"

	"go.yaml.in/yaml/v3"
)

// tagPatch changes the tags of one channel. A field that is nil stays as it
// is, a field that points to "" is removed from the file.
type tagPatch struct {
	Label   *string
	Device  *string
	Purpose *string
	Console *string
	// UpdatedAt and UpdatedBy are always written
	UpdatedAt string
	UpdatedBy string
}

// patchTagFile applies the patch to the tags of the channel in the YAML
// document data and returns the new document. It edits the node tree of the
// document instead of encoding the tags again, so comments, the order of the
// keys and the flow style of a channel are kept.
func patchTagFile(data []byte, index uint, patch tagPatch) ([]byte, error) {
	var document yaml.Node
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	if err := decoder.Decode(&document); err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
	// Only the first document would be written back; the others would be lost
	var next yaml.Node
	if err := decoder.Decode(&next); !errors.Is(err, io.EOF) {
		return nil, errors.New("expected a single YAML document")
	}
	// An empty file has no document node
	if document.Kind == 0 {
		document = yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{newMapping()}}
	}
	if document.Kind != yaml.DocumentNode || len(document.Content) != 1 {
		return nil, errors.New("expected a single YAML document")
	}
	root := document.Content[0]
	if isNull(root) {
		root = newMapping()
		document.Content[0] = root
	}
	if root.Kind != yaml.MappingNode {
		return nil, errors.New("expected a mapping at the top level")
	}

	channels := mappingValue(root, "channels")
	if channels == nil {
		channels = newMapping()
		setMappingValue(root, "channels", channels)
	}
	if channels.Kind != yaml.MappingNode {
		return nil, errors.New("expected a mapping under channels")
	}

	entry, err := channelEntry(channels, index)
	if err != nil {
		return nil, err
	}
	for _, field := range []struct {
		key   string
		value *string
	}{
		{"label", patch.Label},
		{"device", patch.Device},
		{"purpose", patch.Purpose},
		{"console", patch.Console},
		{"updated_at", &patch.UpdatedAt},
		{"updated_by", &patch.UpdatedBy},
	} {
		switch {
		case field.value == nil:
		case *field.value == "":
			deleteMappingValue(entry, field.key)
		default:
			setMappingValue(entry, field.key, newString(*field.value))
		}
	}

	var out bytes.Buffer
	encoder := yaml.NewEncoder(&out)
	encoder.SetIndent(2)
	if err := encoder.Encode(&document); err != nil {
		return nil, err
	}
	if err := encoder.Close(); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// channelEntry returns the mapping of the channel, adding it in the order of
// the indices if it is missing.
func channelEntry(channels *yaml.Node, index uint) (*yaml.Node, error) {
	insertAt := len(channels.Content)
	for i := 0; i+1 < len(channels.Content); i += 2 {
		other, err := strconv.ParseUint(channels.Content[i].Value, 10, 0)
		if err != nil {
			return nil, fmt.Errorf("channel index %q is no number", channels.Content[i].Value)
		}
		if uint(other) == index {
			value := channels.Content[i+1]
			// "2:" without tags
			if isNull(value) {
				value = newMapping()
				channels.Content[i+1] = value
			}
			if value.Kind != yaml.MappingNode {
				return nil, fmt.Errorf("expected a mapping for channel %d", index)
			}
			return value, nil
		}
		if uint(other) > index && insertAt == len(channels.Content) {
			insertAt = i
		}
	}
	key := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!int", Value: strconv.FormatUint(uint64(index), 10)}
	value := newMapping()
	channels.Content = append(channels.Content[:insertAt],
		append([]*yaml.Node{key, value}, channels.Content[insertAt:]...)...)
	return value, nil
}

func newMapping() *yaml.Node {
	return &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
}

// newString returns a string scalar. The encoder quotes it where needed, e.g.
// for "O3C .71 # bench" or a timestamp.
func newString(value string) *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: value}
}

func isNull(node *yaml.Node) bool {
	return node.Kind == yaml.ScalarNode && node.Tag == "!!null"
}

func mappingValue(mapping *yaml.Node, key string) *yaml.Node {
	for i := 0; i+1 < len(mapping.Content); i += 2 {
		if mapping.Content[i].Value == key {
			return mapping.Content[i+1]
		}
	}
	return nil
}

// setMappingValue replaces the value of key, or appends key and value. A
// replaced value keeps the comment at the end of its line.
func setMappingValue(mapping *yaml.Node, key string, value *yaml.Node) {
	for i := 0; i+1 < len(mapping.Content); i += 2 {
		if mapping.Content[i].Value == key {
			value.LineComment = mapping.Content[i+1].LineComment
			mapping.Content[i+1] = value
			return
		}
	}
	mapping.Content = append(mapping.Content, newString(key), value)
}

func deleteMappingValue(mapping *yaml.Node, key string) {
	for i := 0; i+1 < len(mapping.Content); i += 2 {
		if mapping.Content[i].Value == key {
			mapping.Content = append(mapping.Content[:i], mapping.Content[i+2:]...)
			return
		}
	}
}

// writeFileAtomically replaces the file at path with data. Readers see
// either the old or the new file, never a partly written one. The new file
// keeps the permissions of the old one.
func writeFileAtomically(path string, data []byte) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	temp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*")
	if err != nil {
		return err
	}
	// Removing fails once the file was renamed, which is fine
	defer func() { _ = os.Remove(temp.Name()) }()
	if _, err := temp.Write(data); err != nil {
		_ = temp.Close()
		return err
	}
	if err := temp.Chmod(info.Mode().Perm()); err != nil {
		_ = temp.Close()
		return err
	}
	if err := temp.Sync(); err != nil {
		_ = temp.Close()
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	return os.Rename(temp.Name(), path)
}
