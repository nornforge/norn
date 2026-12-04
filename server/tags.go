package server

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"
)

// Tags describe the device and what is attached to its channels. They are
// kept on the host, in the configuration file of the server, and are not
// sent to the device.
type Tags struct {
	// Location tells where the device is, e.g. "Lab 2, rack 3"
	Location string `yaml:"location"`
	// Description says what the device as a whole is used for
	Description string `yaml:"description"`
	// Channels holds the tags per channel index
	Channels map[uint]ChannelTags `yaml:"channels"`
}

// ChannelTags describe what is attached to a channel and what it is used for.
type ChannelTags struct {
	// Label is a short name of the channel, e.g. "O3C-71"; unique across
	// all channels
	Label string `yaml:"label"`
	// Device is what is attached to the channel, e.g. "O3C .71"
	Device string `yaml:"device"`
	// Purpose is what the channel does for the device, one of Purposes
	Purpose string `yaml:"purpose"`
	// Supply names the power supply the channel is on. Channels with the
	// same supply affect each other: a short on one can pull down the others.
	Supply string `yaml:"supply"`
	// Console tells where the serial console of the device is, e.g.
	// "ser2net:2000"
	Console string `yaml:"console"`
	// Protected channels can be neither switched nor tagged over the API,
	// e.g. the supply of the host itself. Only the file can change it.
	Protected bool `yaml:"protected"`
	// UpdatedAt is when the tags were last written over the API, in RFC 3339
	UpdatedAt string `yaml:"updated_at"`
	// UpdatedBy is who wrote the tags last, as the client claims it
	UpdatedBy string `yaml:"updated_by"`
}

// Purposes are the values a channel's purpose can have. A purpose decides
// what a client may do with the channel, e.g. a short pulse for reset, so a
// misspelt one must not be taken for no purpose.
//
//   - power switches the supply of the device
//   - reset drives its reset line
//   - boot-mode drives a pin that selects how the device boots, e.g. BOOT0.
//     Not "boot": norn boot puts the Norn device itself into its bootloader.
var Purposes = []string{"power", "reset", "boot-mode"}

// LoadTags reads the tags from the YAML file at path.
func LoadTags(path string) (*Tags, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	tags, err := parseTags(data)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return tags, nil
}

// parseTags decodes tags from YAML. Unknown fields are an error, so a
// misspelt key does not silently drop a tag.
func parseTags(data []byte) (*Tags, error) {
	tags := &Tags{}
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	decoder.KnownFields(true)
	// An empty file is no error: it holds no tags
	if err := decoder.Decode(tags); err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
	if err := tags.checkLabels(); err != nil {
		return nil, err
	}
	if err := tags.checkPurposes(); err != nil {
		return nil, err
	}
	return tags, nil
}

// checkLabels checks that no two channels have the same label, and that no
// label is a number: where a channel can be given by index or by label, as
// in sequences, "2" must not mean two channels.
func (t *Tags) checkLabels() error {
	owner := make(map[string]uint)
	for _, index := range t.channelIndices() {
		label := t.Channels[index].Label
		if label == "" {
			continue
		}
		if isNumber(label) {
			return fmt.Errorf("channel %d has the label %q, which looks like a channel index", index, label)
		}
		if other, ok := owner[label]; ok {
			return fmt.Errorf("channels %d and %d have the same label %q", other, index, label)
		}
		owner[label] = index
	}
	return nil
}

// isNumber tells whether text consists of digits only.
func isNumber(text string) bool {
	for _, r := range text {
		if r < '0' || r > '9' {
			return false
		}
	}
	return text != ""
}

// checkPurposes checks that every purpose is one of Purposes.
func (t *Tags) checkPurposes() error {
	for _, index := range t.channelIndices() {
		purpose := t.Channels[index].Purpose
		if purpose != "" && !slices.Contains(Purposes, purpose) {
			return fmt.Errorf("channel %d has the purpose %q, expected one of %s",
				index, purpose, strings.Join(Purposes, ", "))
		}
	}
	return nil
}

// checkChannels checks that all tagged channels exist on the device.
func (t *Tags) checkChannels(minChannel, maxChannel int) error {
	for _, index := range t.channelIndices() {
		if int(index) < minChannel || int(index) > maxChannel {
			return fmt.Errorf("tags for channel %d, but the device has the channels [%d,%d]",
				index, minChannel, maxChannel)
		}
	}
	return nil
}

// channelIndices returns the indices of the tagged channels in ascending
// order, so errors do not depend on the order of the map.
func (t *Tags) channelIndices() []uint {
	indices := make([]uint, 0, len(t.Channels))
	for index := range t.Channels {
		indices = append(indices, index)
	}
	slices.Sort(indices)
	return indices
}
