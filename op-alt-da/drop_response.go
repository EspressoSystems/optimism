package altda

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
)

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
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxDropResponseSize+1))
	if err != nil {
		return fmt.Errorf("reading DA rejection: %w", err)
	}
	if len(body) > maxDropResponseSize {
		return fmt.Errorf("DA rejection exceeds %d bytes", maxDropResponseSize)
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
