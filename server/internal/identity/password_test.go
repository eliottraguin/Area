package identity

import (
	"context"
	"errors"
	"testing"
)

func TestPasswordCapacity(t *testing.T) {
	for range cap(passwordSlots) {
		passwordSlots <- struct{}{}
	}
	defer func() {
		for range cap(passwordSlots) {
			<-passwordSlots
		}
	}()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := hashPassword(ctx, "test password"); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled derivation: %v", err)
	}
	if _, err := hashPassword(t.Context(), "test password"); !errors.Is(err, ErrPasswordCapacity) {
		t.Fatalf("saturated derivation: %v", err)
	}
	<-passwordSlots
	_, err := hashPassword(t.Context(), "test password")
	passwordSlots <- struct{}{}
	if err != nil {
		t.Fatalf("derivation after releasing a slot: %v", err)
	}
}
