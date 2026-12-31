//go:build darwin

package confirm

import "testing"

// Loads the framework and asks only whether it could ask: nothing here, and no
// test, raises the dialog.
func TestLocalAuthenticationLoads(t *testing.T) {
	t.Parallel()
	la, err := newContext()
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("a confirmation can be asked here: %v", available(la))
}
