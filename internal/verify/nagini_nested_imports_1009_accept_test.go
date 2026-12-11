package verify

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// Exercise the gate's real syntax reader and Code result with an acquisition
// callback that cannot launch Docker. The source must never be executed.
func nested1009Code(t *testing.T, src string) *Code {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "core.py"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	acquired := 0
	code, err := runNagini(t.Context(), func(context.Context) (string, error) {
		acquired++
		return "", errors.New("unexpected Nagini acquisition")
	}, dir, []string{"core.py"}, nil)
	if acquired != 0 {
		t.Fatalf("a nested contracts import reached Nagini acquisition %d time(s)", acquired)
	}
	if err != nil || code == nil {
		t.Fatalf("want a Code refusal, got code=%+v, err=%v", code, err)
	}
	if code.Passed || code.Verifier != "Nagini" || len(code.Functions) != 0 || len(code.Contracts) != 0 {
		t.Fatalf("a refused file retained proof evidence: %+v", code)
	}
	return code
}

func nested1009ImportDiagnostic(message, file string, line int) bool {
	return strings.HasPrefix(message, fmt.Sprintf("%s:%d: refused before Nagini runs:", file, line)) &&
		strings.Contains(message, "contracts must be imported at module level")
}

func Test1009NaginiNestedContractsImportsFailBeforeAcquisition(t *testing.T) {
	const head = "# +nagini\nraise RuntimeError('the syntax reader must not execute this file')\n"
	for _, tc := range []struct {
		name, body, function string
		line                 int // Within body; head contributes two lines.
	}{
		{"self Assume", "class C:\n    import nagini_contracts.contracts as c\n    def step(self) -> None:\n        self.c.Assume(False)\n", "C.step", 2},
		{"self Inhale", "class C:\n    import nagini_contracts.contracts as c\n    def step(self) -> None:\n        self.c.Inhale(False)\n", "C.step", 2},
		{"self Exhale", "class C:\n    import nagini_contracts.contracts as c\n    def step(self) -> None:\n        self.c.Exhale(False)\n", "C.step", 2},
		{"cls alias", "class C:\n    from nagini_contracts import contracts as c\n    @classmethod\n    def step(cls) -> None:\n        cls.c.Assume(False)\n", "C.step", 2},
		{"class name", "class C:\n    import nagini_contracts.contracts as c\ndef step() -> None:\n    C.c.Assume(False)\n", "step", 2},
		{"function alias", "def step() -> None:\n    from nagini_contracts.contracts import Assume as fact\n    fact(False)\n", "step", 2},
		{"unused function import", "def step() -> None:\n    import nagini_contracts\n", "step", 2},
		{"unused async import", "async def step() -> None:\n    from nagini_contracts import contracts as c\n", "", 2},
		{"unused class package alias", "class C:\n    import nagini_contracts as n\n", "", 2},
		{"unaliased dotted import", "class C:\n    import nagini_contracts.contracts\n", "", 2},
		{"other contracts submodule", "class C:\n    from nagini_contracts.io_contracts import IOExists1 as exists\n", "", 2},
		{"comma separated imports", "def step() -> None:\n    import json, nagini_contracts.obligations as ob\n", "step", 2},
		{"wildcard in unreachable suite", "if False:\n    from nagini_contracts.contracts import *\n", "", 2},
		{"module conditional", "if False:\n    import nagini_contracts.contracts as c\n", "", 2},
		{"module else", "if True:\n    pass\nelse:\n    import nagini_contracts\n", "", 4},
		{"module loop", "for item in []:\n    import nagini_contracts\n", "", 2},
		{"module while", "while False:\n    from nagini_contracts import contracts\n", "", 2},
		{"module try", "try:\n    import nagini_contracts\nexcept ImportError:\n    pass\n", "", 2},
		{"module handler", "try:\n    pass\nexcept ImportError:\n    from nagini_contracts import contracts\n", "", 4},
		{"module finally", "try:\n    pass\nfinally:\n    import nagini_contracts\n", "", 4},
		{"module with", "with object():\n    import nagini_contracts\n", "", 2},
		{"unreachable function import", "def step() -> None:\n    return\n    import nagini_contracts\n", "step", 3},
		{"nested class", "class C:\n    class D:\n        from nagini_contracts.contracts import Requires\n", "", 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			code := nested1009Code(t, head+tc.body)
			if !slices.ContainsFunc(code.Errors, func(message string) bool {
				return nested1009ImportDiagnostic(message, "core.py", tc.line+2)
			}) {
				t.Errorf("missing contracts import refusal on line %d: %q", tc.line+2, code.Errors)
			}
			if tc.function != "" && !slices.Contains(code.Unverified, tc.function) {
				t.Errorf("refused function %s is not unverified: %+v", tc.function, code)
			}
		})
	}
}

func Test1009NaginiReportsEveryNestedContractsImport(t *testing.T) {
	const src = `# +nagini
raise RuntimeError('the syntax reader must not execute this file')
class C:
    import nagini_contracts; from nagini_contracts import contracts as c
    from nagini_contracts.contracts import (
        Requires,
        Ensures,
    )
def step() -> None:
    if False:
        import nagini_contracts.io_contracts as io
    from nagini_contracts.contracts import Assume as fact
    fact(False)
`
	bytesAsWritten := strings.ReplaceAll(src, "\n", "\r\n")
	code := nested1009Code(t, bytesAsWritten)
	wantLines := []int{4, 4, 5, 11, 12}
	var gotLines []int
	for _, message := range code.Errors {
		if !strings.Contains(message, "contracts must be imported at module level") {
			continue
		}
		var line int
		if _, err := fmt.Sscanf(message, "core.py:%d:", &line); err != nil || !nested1009ImportDiagnostic(message, "core.py", line) {
			t.Fatalf("import refusal lost its original location: %q", message)
		}
		gotLines = append(gotLines, line)
	}
	if !reflect.DeepEqual(gotLines, wantLines) {
		t.Errorf("import refusal lines = %v, want %v (one per import statement): %q", gotLines, wantLines, code.Errors)
	}
	if !slices.ContainsFunc(code.Errors, func(message string) bool {
		return strings.HasPrefix(message, "core.py:13: refused before Nagini runs:") && strings.Contains(message, "Assume")
	}) {
		t.Errorf("the new import refusal lost an existing assumption diagnostic: %q", code.Errors)
	}
	again := nested1009Code(t, bytesAsWritten)
	if !reflect.DeepEqual(again, code) {
		t.Errorf("repeated syntax reading changed the Code result: first=%+v, again=%+v", code, again)
	}
}

func Test1009NaginiImportRefusalKeepsIndependentProofs(t *testing.T) {
	// Existing fake logs every file Nagini receives and validates the isolated
	// per-file work directory; the syntax reader is still the real reader.
	log := naginiFakeDocker(t)
	const good = `# +nagini
import nagini_contracts
import nagini_contracts as n
import nagini_contracts.contracts
import nagini_contracts.contracts as c
from nagini_contracts import contracts
from nagini_contracts.contracts import *
from nagini_contracts.contracts import Requires as pre
import nagini_contracts.io_contracts
def good(n: int) -> int:
    import json
    import nagini_contracts_extra
    from unrelated import nagini_contracts
    # import nagini_contracts.contracts as nested
    text = 'from nagini_contracts.contracts import Assume'
    Ensures(Result() == n)
    return n
`
	code := naginiPackageOf(t, map[string]string{
		"bad.py":          "# +nagini\nclass C:\n    import nagini_contracts.contracts as c\n    def step(self) -> None:\n        self.c.Assume(False)\n",
		"good.py":         good,
		"plain.py":        "def environment():\n    import nagini_contracts\n",
		"test_ignored.py": "# +nagini\ndef ignored():\n    import nagini_contracts\n",
	}, naginiFakeImage)
	if code.Passed || !slices.ContainsFunc(code.Errors, func(message string) bool {
		return nested1009ImportDiagnostic(message, "bad.py", 3)
	}) {
		t.Errorf("want the nested import to fail Code at bad.py:3: %+v", code)
	}
	if !reflect.DeepEqual(code.Functions, []string{"good"}) || !reflect.DeepEqual(code.Contracts, []string{"good"}) ||
		!reflect.DeepEqual(code.Unverified, []string{"C.step", "environment"}) {
		t.Errorf("refusal lost or invented independent evidence: %+v", code)
	}
	if runs := naginiRuns(t, log); !reflect.DeepEqual(runs, []string{"good.py: good.py"}) {
		t.Errorf("prover inputs = %q; want only the independent clean file", runs)
	}
	for _, message := range code.Errors {
		if !strings.HasPrefix(message, "bad.py:") {
			t.Errorf("the import rule refused a clean or unselected file: %q", message)
		}
	}
	// Module-level aliases keep the existing call-site assumption refusal.
	for _, src := range []string{
		"import nagini_contracts.contracts as c\nc.Assume(False)\n",
		"from nagini_contracts.contracts import Inhale as take\ntake(False)\n",
		"from nagini_contracts import contracts as c\nc.Exhale(False)\n",
	} {
		refused, err := naginiRefusals("alias.py", []byte(src))
		if err != nil || len(refused) != 1 || !strings.HasPrefix(refused[0], "alias.py:2: refused before Nagini runs:") ||
			strings.Contains(refused[0], "contracts must be imported at module level") {
			t.Errorf("module-level alias behavior changed: refused=%q, err=%v", refused, err)
		}
	}
}
