package cmd

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestChannelsAreListedWithTheirState(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/api/v2/channels", r.URL.Path)
		_, _ = w.Write([]byte(`[
			{"index": 1, "on": true, "label": "O3C-71", "device": "O3C .71", "purpose": "power",
			 "supply": "psu-a", "console": "ser2net:2000"},
			{"index": 2, "on": false}
		]`))
	}))
	t.Cleanup(server.Close)

	channels, err := NewRemote(server.URL, time.Second).Channels()
	require.NoError(t, err)
	require.Equal(t, []Channel{
		{Index: 1, On: true, Label: "O3C-71", Device: "O3C .71", Purpose: "power", Supply: "psu-a", Console: "ser2net:2000"},
		{Index: 2},
	}, channels)

	var out bytes.Buffer
	require.NoError(t, printChannels(&out, channels))
	require.Equal(t, ""+
		"CHANNEL  STATE  LABEL   DEVICE   PURPOSE  SUPPLY  CONSOLE\n"+
		"1        on     O3C-71  O3C .71  power    psu-a   ser2net:2000\n"+
		"2        off                                      \n", out.String())
}

func TestListReportsAnErrorOfTheServer(t *testing.T) {
	server := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(server.Close)

	_, err := NewRemote(server.URL, time.Second).Channels()
	require.ErrorContains(t, err, "404 page not found")
}
