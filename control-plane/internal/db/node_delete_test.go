package db

import (
	"errors"
	"fmt"
	"testing"
)

func TestErrNodeHasActiveWorkloadsWrap(t *testing.T) {
	err := fmt.Errorf("%w (%d assignment(s))", ErrNodeHasActiveWorkloads, 2)
	if !errors.Is(err, ErrNodeHasActiveWorkloads) {
		t.Fatalf("errors.Is = false, want true for wrapped ErrNodeHasActiveWorkloads")
	}
	if !errors.Is(ErrCannotDeleteLocalNode, ErrCannotDeleteLocalNode) {
		t.Fatal("sentinel identity broken")
	}
}
