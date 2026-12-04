package server

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"reflect"
	"slices"
	"time"

	"github.com/nornforge/norn/pkg/norn"
)

// maxPatchSize limits the body of a PATCH; tags are a few short strings.
const maxPatchSize = 64 << 10

// The fields of a channel a client may write, and the ones only the file
// can change.
var (
	writableFields = []string{"label", "device", "purpose", "console", "updated_by"}
	fileOnlyFields = []string{"supply", "protected", "updated_at"}
)

// etag identifies the tags of a channel, so a client can tell whether they
// changed since it read them. It does not cover the state of the channel.
func etag(tags ChannelTags) string {
	data, _ := json.Marshal(tags) // a struct of strings and a bool always marshals
	sum := sha256.Sum256(data)
	return `"` + hex.EncodeToString(sum[:8]) + `"`
}

// channelTags returns the tags of a channel; a channel without tags has
// empty ones.
func (serv *ServerConfig) channelTags(index uint) ChannelTags {
	if tags := serv.currentTags(); tags != nil {
		return tags.Channels[index]
	}
	return ChannelTags{}
}

// getChannel returns one channel with its tags and state. The ETag header
// identifies the tags, for a later PATCH.
func (serv *ServerConfig) getChannel(w http.ResponseWriter, r *http.Request) {
	index, err := serv.getRelayIndex(r.PathValue("index"))
	if err != nil {
		replyTextContent(w, r, http.StatusBadRequest, err.Error())
		return
	}
	if !serv.acquireDevice(w, r) {
		return
	}
	defer serv.releaseDevice()

	response, err := serv.execute(norn.Command{Type: norn.Get, Channel: uint(index)})
	if err != nil {
		message := fmt.Sprintf("reading channel %d: %s", index, err)
		replyTextContent(w, r, http.StatusBadGateway, message)
		fmt.Println(message)
		return
	}
	// Read after the device: a PATCH that finished in between is included
	tags := serv.channelTags(uint(index))
	w.Header().Set("ETag", etag(tags))
	replyJSON(w, newChannel(uint(index), response.Status, tags))
}

// patchChannel changes the tags of one channel and writes them to the
// configuration file. The body is a JSON merge patch (RFC 7396): a string
// sets a field, null removes it. If-Match must name the tags the client
// read, so it does not overwrite a change it has not seen.
func (serv *ServerConfig) patchChannel(w http.ResponseWriter, r *http.Request) {
	if !serv.AllowTagWrite {
		replyTextContent(w, r, http.StatusForbidden,
			"writing tags is disabled; start the server with --allow-tag-write")
		return
	}
	index, err := serv.getRelayIndex(r.PathValue("index"))
	if err != nil {
		replyTextContent(w, r, http.StatusBadRequest, err.Error())
		return
	}
	fields, err := readPatch(r)
	if err != nil {
		replyTextContent(w, r, http.StatusBadRequest, err.Error())
		return
	}
	ifMatch := r.Header.Get("If-Match")
	if ifMatch == "" {
		replyTextContent(w, r, http.StatusPreconditionRequired,
			"If-Match is required: send the ETag of GET /api/v2/channels/"+r.PathValue("index"))
		return
	}

	// One write at a time, and no reload in between
	serv.writeMutex.Lock()
	defer serv.writeMutex.Unlock()

	tags := serv.channelTags(uint(index))
	if tags.Protected {
		replyTextContent(w, r, http.StatusForbidden, fmt.Sprintf("channel %d is protected", index))
		return
	}
	if ifMatch != etag(tags) {
		replyTextContent(w, r, http.StatusPreconditionFailed,
			fmt.Sprintf("the tags of channel %d were changed since they were read", index))
		return
	}

	status, err := serv.writeTags(uint(index), tagPatch{
		Label:     fields["label"],
		Device:    fields["device"],
		Purpose:   fields["purpose"],
		Console:   fields["console"],
		UpdatedAt: serv.now().UTC().Format(time.RFC3339),
		UpdatedBy: valueOrEmpty(fields["updated_by"]),
	})
	if err != nil {
		replyTextContent(w, r, status, err.Error())
		fmt.Println(err.Error())
		return
	}
	w.Header().Set("ETag", etag(serv.channelTags(uint(index))))
	w.WriteHeader(http.StatusNoContent)
}

// writeTags applies the patch to the configuration file and uses the new
// tags. On an error it returns the HTTP status to reply with; the file and
// the tags in use stay as they were. The caller holds writeMutex.
func (serv *ServerConfig) writeTags(index uint, patch tagPatch) (int, error) {
	data, err := os.ReadFile(serv.ConfigPath)
	if err != nil {
		return http.StatusInternalServerError, err
	}
	// Changes made to the file by hand would otherwise be applied with the
	// patch, unseen and unchecked by the client.
	onDisk, err := parseTags(data)
	if err != nil || !reflect.DeepEqual(onDisk, serv.currentTags()) {
		return http.StatusConflict, fmt.Errorf(
			"%s was changed by hand since the server read it; reload the server (SIGHUP) first", serv.ConfigPath)
	}
	newData, err := patchTagFile(data, index, patch)
	if err != nil {
		return http.StatusInternalServerError, fmt.Errorf("%s: %w", serv.ConfigPath, err)
	}
	tags, err := parseTags(newData)
	if err == nil {
		err = tags.checkChannels(minChannel, serv.maxChannel)
	}
	if err != nil {
		return http.StatusUnprocessableEntity, err
	}
	if err := writeFileAtomically(serv.ConfigPath, newData); err != nil {
		return http.StatusInternalServerError, fmt.Errorf("writing %s: %w", serv.ConfigPath, err)
	}
	serv.setTags(tags)
	fmt.Printf("Wrote the tags of channel %d to %s\n", index, serv.ConfigPath)
	return http.StatusNoContent, nil
}

// readPatch reads a JSON merge patch of the writable fields. A field set to
// null or "" is returned as a pointer to "", which removes it.
func readPatch(r *http.Request) (map[string]*string, error) {
	body, err := io.ReadAll(io.LimitReader(r.Body, maxPatchSize+1))
	if err != nil {
		return nil, err
	}
	if len(body) > maxPatchSize {
		return nil, errors.New("the patch is too large")
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, fmt.Errorf("the patch must be a JSON object: %w", err)
	}
	fields := make(map[string]*string, len(raw))
	for key, value := range raw {
		if slices.Contains(fileOnlyFields, key) {
			return nil, fmt.Errorf("%s can only be changed in the configuration file", key)
		}
		if !slices.Contains(writableFields, key) {
			return nil, fmt.Errorf("unknown field %q", key)
		}
		var text *string
		if err := json.Unmarshal(value, &text); err != nil {
			return nil, fmt.Errorf("%s must be a string or null", key)
		}
		if text == nil {
			text = new(string)
		}
		fields[key] = text
	}
	if len(fields) == 0 || (len(fields) == 1 && fields["updated_by"] != nil) {
		return nil, errors.New("the patch changes no tags")
	}
	return fields, nil
}

func valueOrEmpty(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

// setTags replaces the tags in use.
func (serv *ServerConfig) setTags(tags *Tags) {
	serv.tagsMutex.Lock()
	defer serv.tagsMutex.Unlock()
	serv.Tags = tags
}

func (serv *ServerConfig) now() time.Time {
	if serv.Now != nil {
		return serv.Now()
	}
	return time.Now()
}
