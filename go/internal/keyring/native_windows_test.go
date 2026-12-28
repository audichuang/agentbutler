package keyring_test

import (
	"reflect"
	"testing"

	"github.com/audichuang/agentbutler/go/internal/keyring"
)

func disallowPrompts(*testing.T) {}

// sameLayout compares the raw item the oracle wrote with the one Go wrote for
// the same secret: blob bytes, user name, alias and comment.
func sameLayout(t *testing.T, rustID, goID string) {
	t.Helper()
	rust, err := keyring.RawItem(service, account(rustID))
	if err != nil {
		t.Fatal(err)
	}
	ours, err := keyring.RawItem(service, account(goID))
	if err != nil {
		t.Fatal(err)
	}
	// The user name carries the provider id, which differs.
	rust[1], ours[1] = rust[1].(string) == account(rustID), ours[1].(string) == account(goID)
	if !reflect.DeepEqual(rust, ours) {
		t.Fatalf("layout differs: oracle %v, Go %v", rust, ours)
	}
}
