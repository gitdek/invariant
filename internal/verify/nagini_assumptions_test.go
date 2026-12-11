package verify

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestNaginiAssumptionAliasesAndMeasures(t *testing.T) {
	for _, tc := range []struct {
		name, src, form  string
		line, importLine int
	}{
		{"qualified", "import nagini_contracts.contracts\nnagini_contracts.contracts.Assume(True)", "Assume", 2, 0},
		{"module alias", "import nagini_contracts.contracts as c\nc.Inhale(True)", "Inhale", 2, 0},
		{"package alias", "import nagini_contracts as n\nn.contracts.Exhale(True)", "Exhale", 2, 0},
		{"from package", "from nagini_contracts import contracts as c\nc.Assume(True)", "Assume", 2, 0},
		{"from module", "from nagini_contracts.contracts import Exhale as release\nrelease(True)", "Exhale", 2, 0},
		{"local alias", "def f():\n    from nagini_contracts.contracts import Inhale as take\n    take(True)", "Inhale", 3, 2},
		{"conditional import", "if False:\n    from nagini_contracts.contracts import Assume as fact\ndef f():\n    fact(True)", "Assume", 4, 2},
		{"qualified decorator", "from nagini_contracts import contracts as c\n@c.ContractOnly\ndef f():\n    pass", "ContractOnly", 2, 0},
		{"decorator call", "@ContractOnly()\ndef f():\n    pass", "ContractOnly", 1, 0},
		{"abc alias", "import abc as a\nclass C:\n    @a.abstractmethod\n    def f(self):\n        pass", "abstractmethod", 3, 0},
		{"abstract alias", "from abc import abstractmethod as abstract\n@abstract\ndef f():\n    pass", "abstractmethod", 2, 0},
		{"Pure alias", "from nagini_contracts.contracts import Pure as pure\n@pure\ndef f():\n    return 1", "Pure", 2, 0},
		{"conditional measure", "@Pure\ndef f(n: int):\n    Decreases(n, n > 0)\n    return 1", "Pure", 1, 0},
		{"keyword condition", "@Pure\ndef f():\n    Decreases(0, condition=False)\n    return 1", "Pure", 1, 0},
		{"None", "@Pure\ndef f():\n    Decreases(None)\n    return 1", "Pure", 1, 0},
		{"nested", "@Pure\ndef f():\n    def g():\n        Decreases(0)\n    return 1", "Pure", 1, 0},
		{"after return", "@Pure\ndef f():\n    return 1\n    Decreases(0)", "Pure", 1, 0},
		{"branch", "@Pure\ndef f():\n    if True:\n        Decreases(0)\n    return 1", "Pure", 1, 0},
		{"shadowed measure", "def Decreases(n):\n    pass\n@Pure\ndef f():\n    Decreases(0)\n    return 1", "Pure", 3, 0},
		{"parameter measure", "@Pure\ndef f(Decreases):\n    Decreases(0)\n    return 1", "Pure", 1, 0},
		{"direct", "@Pure\ndef f():\n    Decreases(0)\n    return 1", "", 0, 0},
		{"explicit unconditional", "@Pure\ndef f():\n    Decreases(0, True)\n    return 1", "", 0, 0},
		{"keywords", "@Pure\ndef f():\n    Decreases(measure=0, condition=True)\n    return 1", "", 0, 0},
		{"aliased measure", "from nagini_contracts.contracts import Decreases as down\n@Pure\ndef f(n: int):\n    down(n)\n    return n", "", 0, 0},
		{"qualified measure", "import nagini_contracts.contracts as c\n@c.Pure\ndef f():\n    c.Decreases(0)\n    return 1", "", 0, 0},
		{"shadowed module", "import nagini_contracts.contracts as c\n@Pure\ndef f(c):\n    c.Decreases(0)\n    return 1", "Pure", 2, 0},
		{"ordinary text", "# Assume(True)\nTEXT = 'Inhale(True)'\ndef AssumeMore():\n    pass\nAssumeMore()", "", 0, 0},
		{"sibling scope", "def f():\n    from nagini_contracts.contracts import Assume as fact\ndef g():\n    fact(True)", "", 0, 2},
		{"class alias", "class C:\n    from nagini_contracts.contracts import Assume as fact\ndef probe():\n    C.fact(True)", "Assume", 4, 2},
		{"class module alias", "class C:\n    import nagini_contracts.contracts as c\nC.c.Inhale(True)", "Inhale", 3, 2},
		{"class package alias", "class C:\n    from nagini_contracts import contracts as c\nC.c.Exhale(True)", "Exhale", 3, 2},
		{"class decorator alias", "class C:\n    from nagini_contracts.contracts import ContractOnly as opaque\n@C.opaque\ndef probe():\n    pass", "ContractOnly", 3, 2},
		{"class decorator call", "class C:\n    from nagini_contracts.contracts import ContractOnly as opaque\n@C.opaque()\ndef probe():\n    pass", "ContractOnly", 3, 2},
		{"class abstract alias", "class C:\n    from abc import abstractmethod as abstract\nclass D:\n    @C.abstract\n    def probe(self):\n        pass", "abstractmethod", 4, 0},
		{"class Pure alias", "class C:\n    from nagini_contracts.contracts import Pure as pure\n@C.pure\ndef probe():\n    return 1", "Pure", 3, 2},
		{"class measured Pure", "class C:\n    from nagini_contracts.contracts import Pure as pure, Decreases as down\n@C.pure\ndef probe():\n    C.down(0)\n    return 1", "", 0, 2},
		{"class shadowed measure", "class C:\n    from nagini_contracts.contracts import Pure as pure, Decreases as down\n    def down(n):\n        pass\n@C.pure\ndef probe():\n    C.down(0)\n    return 1", "Pure", 5, 2},
		{"nested class alias", "class C:\n    class D:\n        from nagini_contracts.contracts import Assume as fact\nC.D.fact(True)", "Assume", 4, 3},
		{"local class alias", "def probe():\n    class C:\n        from nagini_contracts.contracts import Assume as fact\n    C.fact(True)", "Assume", 4, 3},
		{"conditional class import", "class C:\n    if False:\n        from nagini_contracts.contracts import Assume as fact\nC.fact(True)", "Assume", 4, 3},
		{"rebound class", "class C:\n    from nagini_contracts.contracts import Assume as fact\nclass C:\n    pass\nC.fact(True)", "Assume", 5, 2},
		{"module import is not class attribute", "from nagini_contracts.contracts import Assume as fact\nclass C:\n    pass\nC.fact(True)", "", 0, 0},
		{"class import stays local", "class C:\n    from nagini_contracts.contracts import Assume as fact\nfact(True)", "", 0, 2},
		{"unrelated class", "class C:\n    from nagini_contracts.contracts import Assume as fact\nclass D:\n    def fact(value):\n        pass\nD.fact(True)", "", 0, 2},
		{"class method scope", "class C:\n    def method(self):\n        from nagini_contracts.contracts import Assume as fact\nC.fact(True)", "", 0, 3},
		{"transitive inheritance", "class Base:\n    from nagini_contracts.contracts import Assume as fact\nclass Middle(Base):\n    pass\nclass Child(Middle):\n    pass\nChild.fact(True)", "Assume", 7, 2},
		{"second base", "class Empty:\n    pass\nclass Base:\n    from nagini_contracts.contracts import Assume as fact\nclass Child(Empty, Base):\n    pass\nChild.fact(True)", "Assume", 7, 4},
		{"diamond inheritance", "class Base:\n    from nagini_contracts.contracts import Assume as fact\nclass Left(Base):\n    pass\nclass Right(Base):\n    pass\nclass Child(Left, Right):\n    pass\nChild.fact(True)", "Assume", 9, 2},
		{"qualified base", "class Box:\n    class Base:\n        from nagini_contracts.contracts import Assume as fact\nclass Child(Box.Base):\n    pass\nChild.fact(True)", "Assume", 6, 3},
		{"nested subclass", "class Base:\n    from nagini_contracts.contracts import Assume as fact\nclass Box:\n    class Child(Base):\n        pass\nBox.Child.fact(True)", "Assume", 6, 2},
		{"local subclass", "def probe():\n    class Base:\n        from nagini_contracts.contracts import Assume as fact\n    class Child(Base):\n        pass\n    Child.fact(True)", "Assume", 6, 3},
		{"base definition scope", "class Base:\n    from nagini_contracts.contracts import Assume as fact\nclass Child(Base):\n    pass\ndef probe():\n    class Base:\n        pass\n    Child.fact(True)", "Assume", 8, 2},
		{"rebound base", "class Base:\n    from nagini_contracts.contracts import Assume as fact\nclass Base(Base):\n    pass\nclass Child(Base):\n    pass\nChild.fact(True)", "Assume", 7, 2},
		{"inherited measured Pure", "class Base:\n    from nagini_contracts.contracts import Pure as pure, Decreases as down\nclass Child(Base):\n    pass\n@Child.pure\ndef probe():\n    Child.down(0)\n    return 1", "", 0, 2},
		{"inherited shadowed measure", "class Base:\n    from nagini_contracts.contracts import Pure as pure, Decreases as down\nclass Child(Base):\n    def down(n):\n        pass\n@Child.pure\ndef probe():\n    Child.down(0)\n    return 1", "Pure", 6, 2},
		{"inherited attributes exclude enclosing imports", "from nagini_contracts.contracts import Assume as fact\nclass Base:\n    pass\nclass Child(Base):\n    pass\nChild.fact(True)", "", 0, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := naginiRefusals("core.py", []byte(tc.src))
			if err != nil {
				t.Fatal(err)
			}
			if tc.importLine != 0 {
				if len(got) == 0 || !strings.HasPrefix(got[0], fmt.Sprintf("core.py:%d: refused before Nagini runs:", tc.importLine)) || !strings.Contains(got[0], "contracts must be imported at module level") {
					t.Fatalf("got %q, want a contracts import refusal on line %d", got, tc.importLine)
				}
				got = got[1:]
			}
			if tc.form == "" {
				if len(got) != 0 {
					t.Fatalf("clean syntax refused: %q", got)
				}
			} else if len(got) != 1 || !strings.HasPrefix(got[0], fmt.Sprintf("core.py:%d: refused before Nagini runs:", tc.line)) || !strings.Contains(got[0], tc.form) {
				t.Fatalf("got %q, want %s on line %d", got, tc.form, tc.line)
			}
		})
	}
}

func TestNaginiNestedContractsImportSites(t *testing.T) {
	for _, tc := range []struct {
		name, src string
		lines     []int
	}{
		{"unused package", "def f():\n    import nagini_contracts\n", []int{2}},
		{"unused alias", "class C:\n    import nagini_contracts as n\n", []int{2}},
		{"unused submodule", "class C:\n    import nagini_contracts.io_contracts as io\n", []int{2}},
		{"unused member", "def f():\n    from nagini_contracts.obligations import MustTerminate as terminate\n", []int{2}},
		{"after return", "def f():\n    return\n    import nagini_contracts\n", []int{3}},
		{"inline suite", "if False: from nagini_contracts.contracts import *\n", []int{1}},
		{"match suite", "match 0:\n    case 1:\n        import nagini_contracts\n", []int{3}},
		{"async suites", "async def f():\n    async for item in items:\n        from nagini_contracts import contracts\n    async with manager():\n        import nagini_contracts.contracts as c\n", []int{3, 5}},
		{"exception group", "try:\n    pass\nexcept* Exception:\n    import nagini_contracts\n", []int{4}},
		{"several aliases in one statement", "class C:\n    import json, nagini_contracts, nagini_contracts.contracts as c\n", []int{2}},
		{"repeated sites and CRLF", "class C:\r\n    import nagini_contracts; import nagini_contracts\r\n    from nagini_contracts.contracts import (\r\n        Requires,\r\n        Ensures,\r\n    )\r\ndef f():\r\n    import nagini_contracts\r\n", []int{2, 2, 3, 8}},
		{"module statements", "import nagini_contracts; import nagini_contracts.contracts as c\nfrom nagini_contracts.contracts import (\n    Requires,\n    Ensures,\n)\n", nil},
		{"unrelated imports", "def f():\n    import json, nagini_contracts_extra\n    from unrelated import nagini_contracts\n    from nagini_contracts_extra.contracts import Requires\n", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := naginiRefusals("core.py", []byte(tc.src))
			if err != nil {
				t.Fatal(err)
			}
			if len(got) != len(tc.lines) {
				t.Fatalf("got %q, want import refusals on lines %v", got, tc.lines)
			}
			for i, line := range tc.lines {
				if !strings.HasPrefix(got[i], fmt.Sprintf("core.py:%d: refused before Nagini runs:", line)) || !strings.Contains(got[i], "contracts must be imported at module level") {
					t.Errorf("want a contracts import refusal on line %d, got %s", line, got[i])
				}
			}
		})
	}
}

func TestNaginiClassAliasesRefusedBeforeAcquiringProver(t *testing.T) {
	t.Parallel()
	const src = `# +nagini
raise RuntimeError("the reader must not execute the file")
class C:
    from nagini_contracts.contracts import Assume as fact
    import nagini_contracts.contracts as contracts
    from nagini_contracts.contracts import ContractOnly as opaque, Pure as pure
    from abc import abstractmethod as abstract
def probe():
    C.fact(True); C.contracts.Inhale(True)
    C.contracts.Exhale(True)
@C.opaque
def opaque():
    pass
@C.pure
def pure():
    return 1
class Bodyless:
    @C.abstract
    def step(self):
        pass
`
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "core.py"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	acquire := func(context.Context) (string, error) {
		t.Fatal("a class-qualified assumption reached prover acquisition")
		return "", nil
	}
	code, err := runNagini(t.Context(), acquire, dir, []string{"core.py"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if code.Passed || len(code.Functions) != 0 || len(code.Contracts) != 0 ||
		!reflect.DeepEqual(code.Unverified, []string{"probe", "opaque", "pure", "Bodyless.step"}) {
		t.Fatalf("refused file retained proof evidence: %+v", code)
	}
	sites := []struct {
		line int
		form string
	}{{4, "contracts must be imported at module level"}, {5, "contracts must be imported at module level"}, {6, "contracts must be imported at module level"},
		{9, "Assume"}, {9, "Inhale"}, {10, "Exhale"}, {11, "ContractOnly"}, {14, "Pure"}, {18, "abstractmethod"}}
	if len(code.Errors) != len(sites) {
		t.Fatalf("want every occurrence and no others: %q", code.Errors)
	}
	for i, site := range sites {
		if !strings.HasPrefix(code.Errors[i], fmt.Sprintf("core.py:%d: refused before Nagini runs:", site.line)) || !strings.Contains(code.Errors[i], site.form) {
			t.Errorf("want %s on line %d, got %s", site.form, site.line, code.Errors[i])
		}
	}
}

func TestNaginiInheritedAliasesRefusedBeforeAcquiringProver(t *testing.T) {
	for _, tc := range []struct{ name, body, form string }{
		{"Assume", "def probe():\n    Child.fact(False)\n", "Assume"},
		{"Inhale", "def probe():\n    Child.contracts.Inhale(False)\n", "Inhale"},
		{"Exhale", "def probe():\n    Child.contracts.Exhale(False)\n", "Exhale"},
		{"ContractOnly call", "@Child.opaque()\ndef probe():\n    pass\n", "ContractOnly"},
		{"ContractOnly", "@Child.opaque\ndef probe():\n    pass\n", "ContractOnly"},
		{"abstractmethod", "@Child.abstract\ndef probe():\n    pass\n", "abstractmethod"},
		{"Pure", "@Child.pure\ndef probe():\n    return 1\n", "Pure"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			src := `# +nagini
raise RuntimeError("the reader must not execute the file")
class Base:
    from nagini_contracts.contracts import Assume as fact
    import nagini_contracts.contracts as contracts
    from nagini_contracts.contracts import ContractOnly as opaque, Pure as pure
    from abc import abstractmethod as abstract
class Child(Base):
    pass
` + tc.body
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, "core.py"), []byte(src), 0o644); err != nil {
				t.Fatal(err)
			}
			acquire := func(context.Context) (string, error) {
				t.Fatal("an inherited alias reached prover acquisition")
				return "", nil
			}
			code, err := runNagini(t.Context(), acquire, dir, []string{"core.py"}, nil)
			if err != nil {
				t.Fatal(err)
			}
			if code.Passed || len(code.Functions) != 0 || len(code.Contracts) != 0 ||
				!reflect.DeepEqual(code.Unverified, []string{"probe"}) {
				t.Fatalf("refused file retained proof evidence: %+v", code)
			}
			line := 1 + strings.Count(src[:strings.LastIndex(src, "Child.")], "\n")
			if len(code.Errors) != 4 {
				t.Fatalf("want three import refusals and one assumption refusal, got %q", code.Errors)
			}
			for i, importLine := range []int{4, 5, 6} {
				if !strings.HasPrefix(code.Errors[i], fmt.Sprintf("core.py:%d: refused before Nagini runs:", importLine)) || !strings.Contains(code.Errors[i], "contracts must be imported at module level") {
					t.Errorf("want a contracts import refusal on line %d, got %s", importLine, code.Errors[i])
				}
			}
			if !strings.HasPrefix(code.Errors[3], fmt.Sprintf("core.py:%d: refused before Nagini runs:", line)) || !strings.Contains(code.Errors[3], tc.form) {
				t.Fatalf("want %s on line %d, got %q", tc.form, line, code.Errors)
			}
		})
	}
}
