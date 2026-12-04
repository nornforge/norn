package server

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

const writableTags = `# yaml-language-server: $schema=https://example.com/schema.json
location: Lab 2.14, desk A
channels:
  # the camera on the soak bench
  2: { label: O3C-71, device: "O3C .71", purpose: power, supply: psu-a } # bench 1
  4:
    label: host
    protected: true
`

var testNow = time.Date(2026, 12, 4, 16, 30, 0, 0, time.UTC)

// startWritableServer starts a server whose tags come from a file it may
// write. It returns the server and the path of the file.
func startWritableServer(t *testing.T, device *fakeDevice, data string) (*httptest.Server, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "norn.yaml")
	require.NoError(t, os.WriteFile(path, []byte(data), 0o640))
	tags, err := LoadTags(path)
	require.NoError(t, err)
	config := &ServerConfig{
		SerialDevice: device, Timeout: testTimeout, Tags: tags, ConfigPath: path,
		AllowTagWrite: true, Now: func() time.Time { return testNow },
	}
	require.NoError(t, config.getMaxChannels())
	require.NoError(t, tags.checkChannels(minChannel, config.maxChannel))
	server := httptest.NewServer(newMux(config))
	t.Cleanup(server.Close)
	return server, path
}

// send sends a request with the given headers and returns the response with
// its body.
func send(t *testing.T, method, url, body string, header map[string]string) (*http.Response, string) {
	t.Helper()
	req, err := http.NewRequest(method, url, strings.NewReader(body))
	require.NoError(t, err)
	for key, value := range header {
		req.Header.Set(key, value)
	}
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	content, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	return resp, string(content)
}

func channelURL(server *httptest.Server, index string) string {
	return server.URL + "/api/v2/channels/" + index
}

// currentETag reads the ETag of a channel.
func currentETag(t *testing.T, server *httptest.Server, index string) string {
	t.Helper()
	resp, _ := send(t, http.MethodGet, channelURL(server, index), "", nil)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	tag := resp.Header.Get("ETag")
	require.NotEmpty(t, tag)
	return tag
}

func patch(t *testing.T, server *httptest.Server, index, ifMatch, body string) (*http.Response, string) {
	t.Helper()
	header := map[string]string{"Content-Type": "application/merge-patch+json"}
	if ifMatch != "" {
		header["If-Match"] = ifMatch
	}
	return send(t, http.MethodPatch, channelURL(server, index), body, header)
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	return string(data)
}

func TestGetChannelReturnsTagsStateAndETag(t *testing.T) {
	device := newFakeDevice(4, "v1.2.3")
	server, _ := startWritableServer(t, device, writableTags)
	status, _ := request(t, http.MethodPut, relayURL(server, "2"), "1")
	require.Equal(t, http.StatusOK, status)

	resp, body := send(t, http.MethodGet, channelURL(server, "2"), "", nil)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	require.JSONEq(t, `{"index": 2, "on": true, "label": "O3C-71", "device": "O3C .71",
		"purpose": "power", "supply": "psu-a"}`, body)
	require.Regexp(t, `^"[0-9a-f]{16}"$`, resp.Header.Get("ETag"))

	resp, _ = send(t, http.MethodGet, channelURL(server, "5"), "", nil)
	require.Equal(t, http.StatusBadRequest, resp.StatusCode)
}

func TestPatchWritesTheTagsAndKeepsTheFile(t *testing.T) {
	server, path := startWritableServer(t, newFakeDevice(4, "v1.2.3"), writableTags)
	before := currentETag(t, server, "2")

	resp, body := patch(t, server, "2", before,
		`{"device": "O3C .72 # spare", "console": "ser2net:2000", "purpose": null, "updated_by": "ch@lab"}`)
	require.Equal(t, http.StatusNoContent, resp.StatusCode, body)
	after := resp.Header.Get("ETag")
	require.NotEqual(t, before, after)
	require.Equal(t, after, currentETag(t, server, "2"))

	require.Equal(t, `# yaml-language-server: $schema=https://example.com/schema.json
location: Lab 2.14, desk A
channels:
  # the camera on the soak bench
  2: {label: O3C-71, device: 'O3C .72 # spare', supply: psu-a, console: 'ser2net:2000', updated_at: "2026-12-04T16:30:00Z", updated_by: ch@lab} # bench 1
  4:
    label: host
    protected: true
`, readFile(t, path))
	info, err := os.Stat(path)
	require.NoError(t, err)
	require.Equal(t, os.FileMode(0o640), info.Mode().Perm())

	_, body = send(t, http.MethodGet, channelURL(server, "2"), "", nil)
	require.JSONEq(t, `{"index": 2, "on": false, "label": "O3C-71", "device": "O3C .72 # spare",
		"supply": "psu-a", "console": "ser2net:2000",
		"updated_at": "2026-12-04T16:30:00Z", "updated_by": "ch@lab"}`, body)
}

func TestPatchTagsAChannelWithoutTags(t *testing.T) {
	server, path := startWritableServer(t, newFakeDevice(4, "v1.2.3"), writableTags)

	resp, body := patch(t, server, "3", currentETag(t, server, "3"), `{"label": "O3R"}`)
	require.Equal(t, http.StatusNoContent, resp.StatusCode, body)
	// Without updated_by the author is unknown
	require.Contains(t, readFile(t, path), `
  3:
    label: O3R
    updated_at: "2026-12-04T16:30:00Z"
  4:
`)
}

func TestPatchWorksOnAnEmptyFile(t *testing.T) {
	server, path := startWritableServer(t, newFakeDevice(4, "v1.2.3"), "")

	resp, body := patch(t, server, "1", currentETag(t, server, "1"), `{"label": "dut"}`)
	require.Equal(t, http.StatusNoContent, resp.StatusCode, body)
	tags, err := LoadTags(path)
	require.NoError(t, err)
	require.Equal(t, "dut", tags.Channels[1].Label)
}

func TestPatchNeedsTheCurrentETag(t *testing.T) {
	server, path := startWritableServer(t, newFakeDevice(4, "v1.2.3"), writableTags)
	etag := currentETag(t, server, "2")

	resp, _ := patch(t, server, "2", "", `{"label": "a"}`)
	require.Equal(t, http.StatusPreconditionRequired, resp.StatusCode)
	resp, _ = patch(t, server, "2", `"0000000000000000"`, `{"label": "a"}`)
	require.Equal(t, http.StatusPreconditionFailed, resp.StatusCode)

	resp, _ = patch(t, server, "2", etag, `{"label": "a"}`)
	require.Equal(t, http.StatusNoContent, resp.StatusCode)
	// A second client that read the same version loses
	resp, body := patch(t, server, "2", etag, `{"label": "b"}`)
	require.Equal(t, http.StatusPreconditionFailed, resp.StatusCode)
	require.Contains(t, body, "changed since they were read")
	require.Contains(t, readFile(t, path), "label: a,")
}

func TestOnlyOneOfConcurrentPatchesWins(t *testing.T) {
	server, _ := startWritableServer(t, newFakeDevice(4, "v1.2.3"), writableTags)
	etag := currentETag(t, server, "2")

	const clients = 8
	statuses := make(chan int, clients)
	var wg sync.WaitGroup
	for i := range clients {
		wg.Add(1)
		go func() {
			defer wg.Done()
			resp, _ := patch(t, server, "2", etag, `{"device": "client `+string(rune('a'+i))+`"}`)
			statuses <- resp.StatusCode
		}()
	}
	wg.Wait()
	close(statuses)
	won := 0
	for status := range statuses {
		if status == http.StatusNoContent {
			won++
		} else {
			require.Equal(t, http.StatusPreconditionFailed, status)
		}
	}
	require.Equal(t, 1, won)
}

func TestProtectedChannelsCanBeNeitherSwitchedNorTagged(t *testing.T) {
	device := newFakeDevice(4, "v1.2.3")
	server, path := startWritableServer(t, device, writableTags)

	resp, body := patch(t, server, "4", currentETag(t, server, "4"), `{"label": "x"}`)
	require.Equal(t, http.StatusForbidden, resp.StatusCode)
	require.Equal(t, "channel 4 is protected", body)
	require.Equal(t, writableTags, readFile(t, path))

	status, body := request(t, http.MethodPut, relayURL(server, "4"), "1")
	require.Equal(t, http.StatusForbidden, status)
	require.Equal(t, "channel 4 is protected", body)
	require.False(t, device.channel(4))

	// Reading is fine
	status, body = request(t, http.MethodGet, relayURL(server, "4"), "")
	require.Equal(t, http.StatusOK, status)
	require.Equal(t, "0", body)
	_, body = send(t, http.MethodGet, channelURL(server, "4"), "", nil)
	require.JSONEq(t, `{"index": 4, "on": false, "label": "host", "protected": true}`, body)
}

func TestPatchRejectsBadBodies(t *testing.T) {
	server, path := startWritableServer(t, newFakeDevice(4, "v1.2.3"), writableTags)
	etag := currentETag(t, server, "2")

	for body, message := range map[string]string{
		`{"supply": "psu-b"}`:          "supply can only be changed in the configuration file",
		`{"protected": false}`:         "protected can only be changed in the configuration file",
		`{"updated_at": "2020-01-01"}`: "updated_at can only be changed in the configuration file",
		`{"lable": "x"}`:               `unknown field "lable"`,
		`{"label": 3}`:                 "label must be a string or null",
		`{}`:                           "the patch changes no tags",
		`{"updated_by": "me"}`:         "the patch changes no tags",
		`[1]`:                          "the patch must be a JSON object",
		`{"label": "x"`:                "the patch must be a JSON object",
	} {
		resp, got := patch(t, server, "2", etag, body)
		require.Equal(t, http.StatusBadRequest, resp.StatusCode, body)
		require.Contains(t, got, message, body)
	}
	resp, _ := patch(t, server, "9", etag, `{"label": "x"}`)
	require.Equal(t, http.StatusBadRequest, resp.StatusCode)
	require.Equal(t, writableTags, readFile(t, path))
}

func TestPatchRejectsTagsTheServerWouldRefuse(t *testing.T) {
	server, path := startWritableServer(t, newFakeDevice(4, "v1.2.3"), writableTags)
	etag := currentETag(t, server, "2")

	resp, body := patch(t, server, "2", etag, `{"label": "host"}`)
	require.Equal(t, http.StatusUnprocessableEntity, resp.StatusCode)
	require.Equal(t, `channels 2 and 4 have the same label "host"`, body)

	resp, body = patch(t, server, "2", etag, `{"label": "7"}`)
	require.Equal(t, http.StatusUnprocessableEntity, resp.StatusCode)
	require.Contains(t, body, "looks like a channel index")

	resp, body = patch(t, server, "2", etag, `{"purpose": "rest"}`)
	require.Equal(t, http.StatusUnprocessableEntity, resp.StatusCode)
	require.Contains(t, body, `purpose "rest"`)

	require.Equal(t, writableTags, readFile(t, path))
	require.Equal(t, etag, currentETag(t, server, "2"))
}

func TestPatchRefusesAFileChangedByHand(t *testing.T) {
	server, path := startWritableServer(t, newFakeDevice(4, "v1.2.3"), writableTags)
	etag := currentETag(t, server, "2")
	edited := strings.Replace(writableTags, "Lab 2.14", "Lab 3", 1)
	require.NoError(t, os.WriteFile(path, []byte(edited), 0o640))

	resp, body := patch(t, server, "2", etag, `{"label": "x"}`)
	require.Equal(t, http.StatusConflict, resp.StatusCode)
	require.Contains(t, body, "reload the server")
	require.Equal(t, edited, readFile(t, path))
}

func TestPatchIsDisabledByDefault(t *testing.T) {
	tags, err := parseTags([]byte(writableTags))
	require.NoError(t, err)
	server := startServerWithTags(t, newFakeDevice(4, "v1.2.3"), tags)

	status, body := request(t, http.MethodPatch, channelURL(server, "2"), `{"label": "x"}`)
	require.Equal(t, http.StatusForbidden, status)
	require.Contains(t, body, "--allow-tag-write")
}

func TestServeNeedsAFileToWriteTheTagsTo(t *testing.T) {
	err := Serve(&ServerConfig{AllowTagWrite: true})
	require.ErrorContains(t, err, "--config")
}
