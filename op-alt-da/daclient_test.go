package altda

import (
	"context"
	"io"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/ethereum-optimism/optimism/op-service/log"
	"github.com/ethereum-optimism/optimism/op-service/testlog"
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
		{"oversized", atLimit + "!", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reader := strings.NewReader(tc.body)
			err := parseDropResponse(&http.Response{Body: io.NopCloser(reader), ContentLength: reader.Size()})
			require.Error(t, err)
			require.LessOrEqual(t, len(tc.body)-reader.Len(), maxDropResponseSize)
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
		require.Error(t, err)
		var drop *DropCommitmentError
		require.NotErrorAs(t, err, &drop)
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

func TestDAClientPrecomputed(t *testing.T) {
	store := NewMemStore()
	logger := testlog.Logger(t, log.LevelDebug)

	ctx := context.Background()

	server := NewDAServer("127.0.0.1", 0, store, logger, false)

	require.NoError(t, server.Start())

	cfg := CLIConfig{
		Enabled:      true,
		DAServerURL:  server.HttpEndpoint(),
		VerifyOnRead: true,
	}
	require.NoError(t, cfg.Check())

	client := cfg.NewDAClient()

	rng := rand.New(rand.NewSource(1234))

	input := RandomData(rng, 2000)

	comm, err := client.SetInput(ctx, input)
	require.NoError(t, err)

	require.Equal(t, comm, NewKeccak256Commitment(input))

	stored, err := client.GetInput(ctx, comm, 0)
	require.NoError(t, err)

	require.Equal(t, input, stored)

	// set a bad commitment in the store
	require.NoError(t, store.Put(ctx, comm.Encode(), []byte("bad data")))

	_, err = client.GetInput(ctx, comm, 0)
	require.ErrorIs(t, err, ErrCommitmentMismatch)

	// test not found error
	comm = NewKeccak256Commitment(RandomData(rng, 32))
	_, err = client.GetInput(ctx, comm, 0)
	require.ErrorIs(t, err, ErrNotFound)

	// test storing bad data
	_, err = client.SetInput(ctx, []byte{})
	require.ErrorIs(t, err, ErrInvalidInput)

	// server not responsive
	require.NoError(t, server.Stop())
	_, err = client.SetInput(ctx, input)
	require.Error(t, err)

	_, err = client.GetInput(ctx, NewKeccak256Commitment(input), 0)
	require.Error(t, err)
}

func TestDAClientService(t *testing.T) {
	store := NewMemStore()
	logger := testlog.Logger(t, log.LevelDebug)

	ctx := context.Background()

	server := NewDAServer("127.0.0.1", 0, store, logger, false)

	require.NoError(t, server.Start())

	cfg := CLIConfig{
		Enabled:      true,
		DAServerURL:  server.HttpEndpoint(),
		VerifyOnRead: false,
		GenericDA:    false,
	}
	require.NoError(t, cfg.Check())

	client := cfg.NewDAClient()

	rng := rand.New(rand.NewSource(1234))

	input := RandomData(rng, 2000)

	comm, err := client.SetInput(ctx, input)
	require.NoError(t, err)

	require.Equal(t, comm.String(), NewKeccak256Commitment(input).String())

	stored, err := client.GetInput(ctx, comm, 0)
	require.NoError(t, err)

	require.Equal(t, input, stored)

	// set a bad commitment in the store
	require.NoError(t, store.Put(ctx, comm.Encode(), []byte("bad data")))

	// assert no error as generic commitments cannot be verified client side
	_, err = client.GetInput(ctx, comm, 0)
	require.NoError(t, err)

	// test not found error
	comm = NewKeccak256Commitment(RandomData(rng, 32))
	_, err = client.GetInput(ctx, comm, 0)
	require.ErrorIs(t, err, ErrNotFound)

	// test storing bad data
	_, err = client.SetInput(ctx, []byte{})
	require.ErrorIs(t, err, ErrInvalidInput)

	// server not responsive
	require.NoError(t, server.Stop())
	_, err = client.SetInput(ctx, input)
	require.Error(t, err)

	_, err = client.GetInput(ctx, NewKeccak256Commitment(input), 0)
	require.Error(t, err)
}
