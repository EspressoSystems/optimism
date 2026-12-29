package altda

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// ErrNotFound is returned when the server could not find the input.
var ErrNotFound = errors.New("not found")

// ErrInvalidInput is returned when the input is not valid for posting to the DA storage.
var ErrInvalidInput = errors.New("invalid input")

// DropCommitmentError signals a permanent rejection of a generic commitment.
type DropCommitmentError struct {
	StatusCode int
	Msg        string
}

func (e *DropCommitmentError) Error() string {
	return fmt.Sprintf("invalid DA commitment (code %d): %s", e.StatusCode, e.Msg)
}

// Validate checks whether the server supplied a recognized rejection code.
func (e *DropCommitmentError) Validate() error {
	if e.StatusCode < 1 || e.StatusCode > 4 {
		return fmt.Errorf("unknown DA rejection code: %d", e.StatusCode)
	}
	return nil
}

const maxDropResponseSize = 5000

func parseDropResponse(resp *http.Response) error {
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxDropResponseSize))
	if err != nil {
		return fmt.Errorf("reading DA rejection: %w", err)
	}
	// At the limit, only a matching Content-Length rules out a truncated response.
	if len(body) == maxDropResponseSize && resp.ContentLength != maxDropResponseSize {
		return fmt.Errorf("DA rejection exceeds %d bytes or is incomplete", maxDropResponseSize)
	}
	var rejection DropCommitmentError
	if err := json.Unmarshal(body, &rejection); err != nil {
		return fmt.Errorf("decoding DA rejection: %w", err)
	}
	if err := rejection.Validate(); err != nil {
		return err
	}
	return &rejection
}

// DAClient is an HTTP client to communicate with a DA storage service.
// It creates commitments and retrieves input data + verifies if needed.
type DAClient struct {
	url string
	// verify sets the client to verify a Keccak256 commitment on read.
	verify bool
	// whether commitment is precomputable (only applicable to keccak256)
	precompute bool
	getTimeout time.Duration
	putTimeout time.Duration
}

func NewDAClient(url string, verify bool, pc bool) *DAClient {
	return &DAClient{
		url:        url,
		verify:     verify,
		precompute: pc,
	}
}

// GetInput fetches the input at the L1 block containing the batcher transaction.
func (c *DAClient) GetInput(ctx context.Context, comm CommitmentData, l1InclusionBlockNumber uint64) ([]byte, error) {
	generic := comm.CommitmentType() == GenericCommitmentType
	endpoint := fmt.Sprintf("%s/get/0x%x", strings.TrimRight(c.url, "/"), comm.Encode())
	if generic {
		endpoint += fmt.Sprintf("?l1_inclusion_block_number=%d", l1InclusionBlockNumber)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to create HTTP request: %w", err)
	}
	client := &http.Client{Timeout: c.getTimeout}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	// Only Keccak commitments can resolve missing data through an L1 challenge.
	if resp.StatusCode == http.StatusNotFound && !generic {
		return nil, ErrNotFound
	}
	if resp.StatusCode == http.StatusTeapot && generic {
		return nil, parseDropResponse(resp)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("failed to get preimage: %v", resp.StatusCode)
	}
	input, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	if c.verify {
		if err := comm.Verify(input); err != nil {
			return nil, err
		}

	}
	return input, nil
}

// SetInput sets the input data and returns the respective commitment.
func (c *DAClient) SetInput(ctx context.Context, img []byte) (CommitmentData, error) {
	if len(img) == 0 {
		return nil, ErrInvalidInput
	}

	if c.precompute { // precompute commitment (only applicable to keccak256)
		comm := NewKeccak256Commitment(img)
		if err := c.setInputWithCommit(ctx, comm, img); err != nil {
			return nil, err
		}

		return comm, nil
	}

	// let DA server generate commitment
	return c.setInput(ctx, img)

}

// setInputWithCommit sets a precomputed commitment for some pre-image data.
func (c *DAClient) setInputWithCommit(ctx context.Context, comm CommitmentData, img []byte) error {
	// encode with commitment type prefix
	key := comm.Encode()
	body := bytes.NewReader(img)
	url := fmt.Sprintf("%s/put/0x%x", c.url, key)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, body)
	if err != nil {
		return fmt.Errorf("failed to create HTTP request: %w", err)
	}
	req.Header.Set("Content-Type", "application/octet-stream")
	client := &http.Client{Timeout: c.putTimeout}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("failed to store preimage: %v", resp.StatusCode)
	}

	return nil
}

// setInput sets the input data and reads the respective DA generated commitment.
func (c *DAClient) setInput(ctx context.Context, img []byte) (CommitmentData, error) {
	if len(img) == 0 {
		return nil, ErrInvalidInput
	}

	body := bytes.NewReader(img)
	url := fmt.Sprintf("%s/put", c.url)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, body)
	if err != nil {
		return nil, fmt.Errorf("failed to create HTTP request: %w", err)
	}
	req.Header.Set("Content-Type", "application/octet-stream")
	client := &http.Client{Timeout: c.putTimeout}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("failed to store data: %v", resp.StatusCode)
	}

	b, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	comm, err := DecodeCommitmentData(b)
	if err != nil {
		return nil, err
	}

	return comm, nil
}
