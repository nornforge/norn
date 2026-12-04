package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

const exampleTags = `
location: Lab 2.14, desk A
description: O3C/O3R soak setup
channels:
  1: { label: O3C-71, device: "O3C .71", purpose: power, supply: psu-a, console: "ser2net:2000" }
  3:
    label: O3C-71-reset
    device: O3C .71
    purpose: reset
`

func TestTagsAreLoadedFromAFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "norn.yaml")
	require.NoError(t, os.WriteFile(path, []byte(exampleTags), 0o600))

	tags, err := LoadTags(path)
	require.NoError(t, err)
	require.Equal(t, &Tags{
		Location:    "Lab 2.14, desk A",
		Description: "O3C/O3R soak setup",
		Channels: map[uint]ChannelTags{
			1: {Label: "O3C-71", Device: "O3C .71", Purpose: "power", Supply: "psu-a", Console: "ser2net:2000"},
			3: {Label: "O3C-71-reset", Device: "O3C .71", Purpose: "reset"},
		},
	}, tags)
}

func TestAMissingTagsFileIsAnError(t *testing.T) {
	_, err := LoadTags(filepath.Join(t.TempDir(), "missing.yaml"))
	require.ErrorIs(t, err, os.ErrNotExist)
}

func TestAnEmptyTagsFileHoldsNoTags(t *testing.T) {
	tags, err := parseTags([]byte(""))
	require.NoError(t, err)
	require.Equal(t, &Tags{}, tags)
}

func TestAnUnknownKeyInTheTagsIsAnError(t *testing.T) {
	_, err := parseTags([]byte("channels:\n  1:\n    lable: dut\n"))
	require.ErrorContains(t, err, "lable")
}

func TestAChannelIndexMustBeANumber(t *testing.T) {
	_, err := parseTags([]byte("channels:\n  power:\n    label: dut-power\n"))
	require.Error(t, err)
}

func TestTwoChannelsMustNotHaveTheSameLabel(t *testing.T) {
	_, err := parseTags([]byte("channels:\n  2:\n    label: dut\n  5:\n    label: dut\n"))
	require.EqualError(t, err, `channels 2 and 5 have the same label "dut"`)
}

func TestALabelMustNotBeANumber(t *testing.T) {
	for _, label := range []string{`"2"`, `"007"`, "2"} {
		_, err := parseTags([]byte("channels:\n  3:\n    label: " + label + "\n"))
		require.ErrorContains(t, err, "which looks like a channel index", label)
	}
	for _, label := range []string{"2a", "O3C-71", "-1", "1.5"} {
		_, err := parseTags([]byte("channels:\n  3:\n    label: \"" + label + "\"\n"))
		require.NoError(t, err, label)
	}
}

func TestTwoChannelsMayShareASupply(t *testing.T) {
	_, err := parseTags([]byte("channels:\n  2:\n    supply: psu-a\n  5:\n    supply: psu-a\n"))
	require.NoError(t, err)
}

func TestAnUnknownPurposeIsAnError(t *testing.T) {
	_, err := parseTags([]byte("channels:\n  2:\n    purpose: rest\n"))
	require.EqualError(t, err, `channel 2 has the purpose "rest", expected one of power, reset, boot-mode`)
}

func TestTagsForAChannelTheDeviceDoesNotHaveAreAnError(t *testing.T) {
	for _, index := range []uint{0, 5} {
		tags := &Tags{Channels: map[uint]ChannelTags{index: {Label: "x"}}}
		require.Error(t, tags.checkChannels(minChannel, 4), "channel %d", index)
	}
	tags := &Tags{Channels: map[uint]ChannelTags{1: {}, 4: {}}}
	require.NoError(t, tags.checkChannels(minChannel, 4))
}

func TestInfoShowsTheLocationAndDescription(t *testing.T) {
	tags, err := parseTags([]byte(exampleTags))
	require.NoError(t, err)
	server := startServerWithTags(t, newFakeDevice(4, "v1.2.3"), tags)

	status, body := request(t, http.MethodGet, server.URL+"/api/v2/info", "")
	require.Equal(t, http.StatusOK, status)
	var got info
	require.NoError(t, json.Unmarshal([]byte(body), &got))
	require.Equal(t, "Lab 2.14, desk A", got.Device.Location)
	require.Equal(t, "O3C/O3R soak setup", got.Device.Description)
}

func TestInfoWithoutTagsLeavesOutLocationAndDescription(t *testing.T) {
	server := startServer(t, newFakeDevice(4, "v1.2.3"))

	_, body := request(t, http.MethodGet, server.URL+"/api/v2/info", "")
	require.NotContains(t, body, "location")
	require.NotContains(t, body, "description")
}

func TestChannelsListsAllChannelsWithTheirTagsAndState(t *testing.T) {
	tags, err := parseTags([]byte(exampleTags))
	require.NoError(t, err)
	device := newFakeDevice(4, "v1.2.3")
	server := startServerWithTags(t, device, tags)
	status, _ := request(t, http.MethodPut, relayURL(server, "1"), "1")
	require.Equal(t, http.StatusOK, status)

	status, body := request(t, http.MethodGet, server.URL+"/api/v2/channels", "")
	require.Equal(t, http.StatusOK, status)
	require.JSONEq(t, `[
		{"index": 1, "on": true, "label": "O3C-71", "device": "O3C .71", "purpose": "power",
		 "supply": "psu-a", "console": "ser2net:2000"},
		{"index": 2, "on": false},
		{"index": 3, "on": false, "label": "O3C-71-reset", "device": "O3C .71", "purpose": "reset"},
		{"index": 4, "on": false}
	]`, body)
}

func TestChannelsWithoutTags(t *testing.T) {
	server := startServer(t, newFakeDevice(2, "v1.2.3"))

	status, body := request(t, http.MethodGet, server.URL+"/api/v2/channels", "")
	require.Equal(t, http.StatusOK, status)
	require.JSONEq(t, `[{"index": 1, "on": false}, {"index": 2, "on": false}]`, body)
}

func TestChannelsReportsADeviceThatFails(t *testing.T) {
	device := newFakeDevice(2, "v1.2.3")
	server := startServer(t, device)
	device.mutex.Lock()
	device.failNext = "broken relay"
	device.mutex.Unlock()

	status, body := request(t, http.MethodGet, server.URL+"/api/v2/channels", "")
	require.Equal(t, http.StatusBadGateway, status)
	require.Contains(t, body, "reading channel 1")
	require.Contains(t, body, "broken relay")
}

// writeTags writes a configuration file and returns its path.
func writeTags(t *testing.T, path, data string) {
	t.Helper()
	require.NoError(t, os.WriteFile(path, []byte(data), 0o600))
}

func TestReloadTagsReplacesTheTags(t *testing.T) {
	path := filepath.Join(t.TempDir(), "norn.yaml")
	writeTags(t, path, "location: Lab 1\n")
	config := &ServerConfig{SerialDevice: newFakeDevice(4, "v1.2.3"), Timeout: testTimeout, ConfigPath: path}
	require.NoError(t, config.getMaxChannels())
	require.NoError(t, config.ReloadTags())
	require.Equal(t, "Lab 1", config.currentTags().Location)

	writeTags(t, path, "location: Lab 2\nchannels:\n  4: { label: dut }\n")
	require.NoError(t, config.ReloadTags())
	require.Equal(t, &Tags{Location: "Lab 2", Channels: map[uint]ChannelTags{4: {Label: "dut"}}}, config.currentTags())
}

func TestReloadTagsKeepsTheTagsInUseOnAnError(t *testing.T) {
	path := filepath.Join(t.TempDir(), "norn.yaml")
	writeTags(t, path, "location: Lab 1\n")
	config := &ServerConfig{SerialDevice: newFakeDevice(4, "v1.2.3"), Timeout: testTimeout, ConfigPath: path}
	require.NoError(t, config.getMaxChannels())
	require.NoError(t, config.ReloadTags())
	before := config.currentTags()

	for name, data := range map[string]string{
		"unknown key":         "locaton: Lab 2\n",
		"channel not on dev.": "channels:\n  5: { label: dut }\n",
		"unknown purpose":     "channels:\n  1: { purpose: rest }\n",
	} {
		writeTags(t, path, data)
		require.Error(t, config.ReloadTags(), name)
		require.Same(t, before, config.currentTags(), name)
	}
	require.NoError(t, os.Remove(path))
	require.ErrorIs(t, config.ReloadTags(), os.ErrNotExist)
	require.Same(t, before, config.currentTags())
}

func TestReloadedTagsAreServed(t *testing.T) {
	path := filepath.Join(t.TempDir(), "norn.yaml")
	writeTags(t, path, "location: Lab 1\n")
	tags, err := LoadTags(path)
	require.NoError(t, err)
	device := newFakeDevice(2, "v1.2.3")
	config := &ServerConfig{SerialDevice: device, Timeout: testTimeout, Tags: tags, ConfigPath: path}
	require.NoError(t, config.getMaxChannels())
	server := httptest.NewServer(newMux(config))
	t.Cleanup(server.Close)

	writeTags(t, path, "location: Lab 2\nchannels:\n  2: { label: dut }\n")
	require.NoError(t, config.ReloadTags())

	_, body := request(t, http.MethodGet, server.URL+"/api/v2/info", "")
	require.Contains(t, body, `"location":"Lab 2"`)
	_, body = request(t, http.MethodGet, server.URL+"/api/v2/channels", "")
	require.JSONEq(t, `[{"index": 1, "on": false}, {"index": 2, "on": false, "label": "dut"}]`, body)
}
