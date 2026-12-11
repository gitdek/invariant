package verify

import (
	"os"
	"strings"
	"testing"

	"github.com/gitdek/invariant/internal/toolchain"
)

// Run past the gate's reader to keep the pinned tool's translation failure
// visible. The controls show the postcondition needs the assumption.
func TestPythonApplicationProofRealNestedContractsImport1009(t *testing.T) {
	if os.Getenv("INVARIANT_PYTHON_APPLICATION_PROOF_REAL") != "1" {
		t.Skip("set INVARIANT_PYTHON_APPLICATION_PROOF_REAL=1 to run the pinned Nagini")
	}
	t.Parallel()
	ctx := t.Context()
	image, err := toolchain.NaginiImage(ctx)
	if err != nil {
		t.Fatal(err)
	}
	const head = "from nagini_contracts.contracts import *\n\n"
	for _, tc := range []struct {
		name, src, diagnostic string
		passed                bool
	}{
		{"class alias", head + `class C:
    import nagini_contracts.contracts as c

    def step(self, x: int) -> int:
        Ensures(Result() == 1)
        self.c.Assume(x == 1)
        return x
`, "Type error: dead.code", false},
		{"unqualified assumption", head + `def step(x: int) -> int:
    Ensures(Result() == 1)
    Assume(x == 1)
    return x
`, "Verification successful", true},
		{"without assumption", head + `def step(x: int) -> int:
    Ensures(Result() == 1)
    return x
`, "Postcondition of step might not hold", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out, exit, err := naginiProve(ctx, image, "core.py", []byte(tc.src))
			if err != nil {
				t.Fatal(err)
			}
			t.Logf("Nagini: %s", strings.TrimSpace(out))
			if (exit == 0) != tc.passed || !strings.Contains(out, tc.diagnostic) || (!tc.passed && strings.Contains(out, "Verification successful")) {
				t.Fatalf("want passed=%v and %q from the pinned Nagini, got exit %d\n%s", tc.passed, tc.diagnostic, exit, out)
			}
		})
	}
}
