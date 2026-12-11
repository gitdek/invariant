package verify

import (
	"os"
	"strings"
	"testing"

	"github.com/gitdek/invariant/internal/toolchain"
)

// Give the pinned Nagini the source directly, past the gate's refusal. A
// later tool must not silently start accepting the class-body alias (#1009).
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
	const assumed = `from nagini_contracts.contracts import *

class C:
    def step(self, x: int) -> int:
        Ensures(Result() == 1)
        Assume(x == 1)
        return x
`
	nested := strings.Replace(assumed, "class C:\n", "class C:\n    import nagini_contracts.contracts as c\n", 1)
	nested = strings.Replace(nested, "        Assume(x == 1)", "        self.c.Assume(x == 1)", 1)
	for _, tc := range []struct {
		name, src, want string
		passes          bool
	}{
		{"unqualified", assumed, "Verification successful", true},
		{"without assumption", strings.Replace(assumed, "        Assume(x == 1)\n", "", 1), "Postcondition of ", false},
		{"class alias", nested, "Type error: dead.code", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out, exit, err := naginiProve(ctx, image, "core.py", []byte(tc.src))
			if err != nil {
				t.Fatal(err)
			}
			t.Logf("Nagini: %s", strings.TrimSpace(out))
			if (exit == 0) != tc.passes || !strings.Contains(out, tc.want) {
				t.Fatalf("the pinned Nagini's nested-import regression changed: want passes=%v and %q, exit %d\n%s", tc.passes, tc.want, exit, out)
			}
		})
	}
}
