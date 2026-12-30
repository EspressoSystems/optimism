package altda

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestParseDropResponse(t *testing.T) {
	const valid = `{"StatusCode":1,"Msg":"invalid"}`
	atLimit := valid + strings.Repeat(" ", maxDropResponseSize-len(valid))
	for _, tc := range []struct {
		name string
		body string
		want int
	}{
		{"malformed commitment", valid, 1},
		{"invalid reference", `{"StatusCode":2}`, 2},
		{"height too far ahead", `{"StatusCode":3}`, 3},
		{"invalid index", `{"StatusCode":4}`, 4},
		{"missing code", `{"Msg":"invalid"}`, 0},
		{"zero code", `{"StatusCode":0}`, 0},
		{"negative code", `{"StatusCode":-1}`, 0},
		{"unknown code", `{"StatusCode":5}`, 0},
		{"wrong type", `{"StatusCode":"1"}`, 0},
		{"malformed JSON", `{"StatusCode":1`, 0},
		{"trailing data", valid + "!", 0},
		{"at limit", atLimit, 1},
		{"one byte over limit", atLimit + " ", 0},
		{"oversized", atLimit + "  ", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reader := strings.NewReader(tc.body)
			err := parseDropResponse(&http.Response{Body: io.NopCloser(reader), ContentLength: reader.Size()})
			require.Error(t, err)
			require.LessOrEqual(t, len(tc.body)-reader.Len(), maxDropResponseSize+1)
			var drop *DropCommitmentError
			if tc.want == 0 {
				require.NotErrorAs(t, err, &drop)
				return
			}
			require.ErrorAs(t, err, &drop)
			require.Equal(t, tc.want, drop.StatusCode)
		})
	}
	t.Run("unknown length at limit", func(t *testing.T) {
		body := io.NopCloser(strings.NewReader(atLimit))
		err := parseDropResponse(&http.Response{Body: body, ContentLength: -1})
		var drop *DropCommitmentError
		require.ErrorAs(t, err, &drop)
		require.Equal(t, 1, drop.StatusCode)
	})
}

func TestKeccakCommitmentCannotBeDroppedByServer(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.RawQuery != "" {
			t.Errorf("unexpected query for Keccak commitment: %s", r.URL.RawQuery)
		}
		http.Error(w, `{"StatusCode":1}`, http.StatusTeapot)
	}))
	defer server.Close()

	client := NewDAClient(server.URL, true, true)
	_, err := client.GetInput(t.Context(), NewKeccak256Commitment([]byte("frame")), 42)
	require.Error(t, err)
	var drop *DropCommitmentError
	require.NotErrorAs(t, err, &drop)
}
