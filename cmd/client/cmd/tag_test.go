package cmd

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/require"
)

// tagServer answers GET and PATCH of /api/v2/channels/2 and records the
// PATCH.
type tagServer struct {
	patchStatus int
	patchBody   string
	ifMatch     string
	patch       map[string]any
}

func (s *tagServer) start(t *testing.T) *Remote {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v2/channels/2" {
			http.NotFound(w, r)
			return
		}
		switch r.Method {
		case http.MethodGet:
			w.Header().Set("ETag", `"abc"`)
			_, _ = w.Write([]byte(`{"index": 2, "on": true, "label": "old"}`))
		case http.MethodPatch:
			s.ifMatch = r.Header.Get("If-Match")
			body, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(body, &s.patch)
			w.WriteHeader(s.patchStatus)
			_, _ = w.Write([]byte(s.patchBody))
		}
	}))
	t.Cleanup(server.Close)
	return NewRemote(server.URL, time.Second)
}

func TestTagSendsTheChangesWithTheETag(t *testing.T) {
	server := &tagServer{patchStatus: http.StatusNoContent}
	remote := server.start(t)

	err := tag(remote, 2, map[string]*string{"label": ptr("O3C-71"), "console": ptr(""), "device": nil})
	require.NoError(t, err)
	require.Equal(t, `"abc"`, server.ifMatch)
	require.Equal(t, "O3C-71", server.patch["label"])
	require.Equal(t, "", server.patch["console"])
	require.Contains(t, server.patch, "device")
	require.Nil(t, server.patch["device"])
	require.Equal(t, author(), server.patch["updated_by"])
}

func TestTagReportsAChangeMeanwhile(t *testing.T) {
	remote := (&tagServer{patchStatus: http.StatusPreconditionFailed}).start(t)
	err := tag(remote, 2, map[string]*string{"label": ptr("x")})
	require.ErrorIs(t, err, ErrChangedMeanwhile)
}

func TestTagReportsTheMessageOfTheServer(t *testing.T) {
	remote := (&tagServer{patchStatus: http.StatusForbidden, patchBody: "channel 2 is protected"}).start(t)
	err := tag(remote, 2, map[string]*string{"label": ptr("x")})
	require.EqualError(t, err, "channel 2 is protected")

	err = tag(remote, 3, map[string]*string{"label": ptr("x")})
	require.EqualError(t, err, "404 page not found")
}

func ptr(value string) *string { return &value }

// parseTagFlags parses the flags of norn-client tag on a fresh command.
func parseTagFlags(t *testing.T, args ...string) (map[string]*string, error) {
	t.Helper()
	cmd := &cobra.Command{}
	addTagFlags(cmd)
	require.NoError(t, cmd.Flags().Parse(args))
	return tagFieldsFromFlags(cmd)
}

func TestTagFlags(t *testing.T) {
	fields, err := parseTagFlags(t, "--label", "O3C-71", "--console", "")
	require.NoError(t, err)
	require.Equal(t, map[string]*string{"label": ptr("O3C-71"), "console": ptr("")}, fields)

	fields, err = parseTagFlags(t, "--clear")
	require.NoError(t, err)
	require.Equal(t, map[string]*string{"label": nil, "device": nil, "purpose": nil, "console": nil}, fields)

	_, err = parseTagFlags(t, "--clear", "--label", "x")
	require.ErrorContains(t, err, "cannot be combined with --label")

	_, err = parseTagFlags(t)
	require.ErrorContains(t, err, "nothing to change")
}
