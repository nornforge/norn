package cmd

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// defaultTimeout is how long the client waits for the server by default. The
// server itself waits at most a few seconds for the device.
const defaultTimeout = 10 * time.Second

// Remote represents a remote client for controlling a relay.
type Remote struct {
	url    string
	client *http.Client
}

// NewRemote creates a new Remote client for the server at the given URL. A
// request that takes longer than the timeout fails.
func NewRemote(url string, timeout time.Duration) *Remote {
	return &Remote{
		// "http://host:8080/" would lead to "//api/...", which the server
		// answers with a redirect
		url: strings.TrimRight(url, "/"),
		client: &http.Client{
			Timeout: timeout,
			// Go follows a redirect of a PUT with a GET without body. The GET
			// succeeds, so the relay would silently stay as it is.
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}
}

// newRemoteFromFlags creates a Remote from the --url and --timeout flags.
func newRemoteFromFlags() (*Remote, error) {
	remoteURL, err := rootCmd.PersistentFlags().GetString("url")
	if err != nil {
		return nil, err
	}
	timeout, err := rootCmd.PersistentFlags().GetDuration("timeout")
	if err != nil {
		return nil, err
	}
	return NewRemote(remoteURL, timeout), nil
}

// SendRequest sends a PUT request to the remote server with the specified payload.
// Returns an error if there was a problem sending the request or reading the response.
func (r *Remote) SendRequest(channel uint, payload []byte) error {
	url := fmt.Sprintf("%s/api/v1/relay/%d/value", r.url, channel)
	req, err := http.NewRequest(http.MethodPut, url, bytes.NewBuffer(payload))
	if err != nil {
		return fmt.Errorf("error creating request: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := r.client.Do(req)
	if err != nil {
		return fmt.Errorf("error sending request: %w", err)
	}
	defer resp.Body.Close()
	result, err := io.ReadAll(resp.Body)
	if err != nil {
		return fmt.Errorf("error reading response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		message := strings.TrimSpace(string(result))
		if message == "" {
			message = resp.Status
		}
		return fmt.Errorf("%s", message)
	}
	return nil
}

// On turns on the relay channel specified by the given channel number.
// It sends a PUT request to the remote server to update the relay value.
// Returns an error if there was a problem sending the request or reading the response.
func (r *Remote) On(channel uint) error {
	payload := []byte("1")
	return r.SendRequest(channel, payload)
}

// Off turns off the relay channel specified by the given channel number.
// It sends a PUT request to the remote server to update the relay value.
// Returns an error if there was a problem sending the request or reading the response.
func (r *Remote) Off(channel uint) error {
	payload := []byte("0")
	return r.SendRequest(channel, payload)
}

// Channel describes an output channel of the device with its tags and state.
type Channel struct {
	Index     uint   `json:"index"`
	On        bool   `json:"on"`
	Label     string `json:"label"`
	Device    string `json:"device"`
	Purpose   string `json:"purpose"`
	Supply    string `json:"supply"`
	Console   string `json:"console"`
	Protected bool   `json:"protected"`
	UpdatedAt string `json:"updated_at"`
	UpdatedBy string `json:"updated_by"`
}

// Channels lists the output channels of the device with their tags and
// whether they are on.
func (r *Remote) Channels() ([]Channel, error) {
	var channels []Channel
	if _, err := r.getJSON("/api/v2/channels", &channels); err != nil {
		return nil, err
	}
	return channels, nil
}

// Channel returns one channel with its tags and state, and the ETag that
// identifies its tags.
func (r *Remote) Channel(index uint) (Channel, string, error) {
	var channel Channel
	header, err := r.getJSON(fmt.Sprintf("/api/v2/channels/%d", index), &channel)
	if err != nil {
		return channel, "", err
	}
	return channel, header.Get("ETag"), nil
}

// ErrChangedMeanwhile is returned by Tag when the tags were changed after
// they were read.
var ErrChangedMeanwhile = errors.New("the tags were changed by someone else meanwhile; run the command again")

// Tag changes the tags of a channel. A field that is nil stays as it is, one
// that points to "" is removed. etag is the ETag the tags were read with.
func (r *Remote) Tag(index uint, etag string, fields map[string]*string) error {
	body, err := json.Marshal(fields)
	if err != nil {
		return err
	}
	url := fmt.Sprintf("%s/api/v2/channels/%d", r.url, index)
	req, err := http.NewRequest(http.MethodPatch, url, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("error creating request: %w", err)
	}
	req.Header.Set("Content-Type", "application/merge-patch+json")
	req.Header.Set("If-Match", etag)
	resp, err := r.client.Do(req)
	if err != nil {
		return fmt.Errorf("error sending request: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	result, err := io.ReadAll(resp.Body)
	if err != nil {
		return fmt.Errorf("error reading response: %w", err)
	}
	switch resp.StatusCode {
	case http.StatusNoContent, http.StatusOK:
		return nil
	case http.StatusPreconditionFailed:
		return ErrChangedMeanwhile
	default:
		return errorFromResponse(resp, result)
	}
}

// getJSON reads the JSON at path into value and returns the headers.
func (r *Remote) getJSON(path string, value any) (http.Header, error) {
	resp, err := r.client.Get(r.url + path)
	if err != nil {
		return nil, fmt.Errorf("error sending request: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	result, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("error reading response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, errorFromResponse(resp, result)
	}
	if err := json.Unmarshal(result, value); err != nil {
		return nil, fmt.Errorf("error parsing response: %w", err)
	}
	return resp.Header, nil
}

// errorFromResponse turns a failed response into an error with the message
// of the server, or the status if there is none.
func errorFromResponse(resp *http.Response, body []byte) error {
	message := strings.TrimSpace(string(body))
	if message == "" {
		message = resp.Status
	}
	return errors.New(message)
}
