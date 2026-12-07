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
		name, src, form string
		line            int
	}{
		{"qualified", "import nagini_contracts.contracts\nnagini_contracts.contracts.Assume(True)", "Assume", 2},
		{"module alias", "import nagini_contracts.contracts as c\nc.Inhale(True)", "Inhale", 2},
		{"package alias", "import nagini_contracts as n\nn.contracts.Exhale(True)", "Exhale", 2},
		{"from package", "from nagini_contracts import contracts as c\nc.Assume(True)", "Assume", 2},
		{"from module", "from nagini_contracts.contracts import Exhale as release\nrelease(True)", "Exhale", 2},
		{"local alias", "def f():\n    from nagini_contracts.contracts import Inhale as take\n    take(True)", "Inhale", 3},
		{"conditional import", "if False:\n    from nagini_contracts.contracts import Assume as fact\ndef f():\n    fact(True)", "Assume", 4},
		{"qualified decorator", "from nagini_contracts import contracts as c\n@c.ContractOnly\ndef f():\n    pass", "ContractOnly", 2},
		{"decorator call", "@ContractOnly()\ndef f():\n    pass", "ContractOnly", 1},
		{"abc alias", "import abc as a\nclass C:\n    @a.abstractmethod\n    def f(self):\n        pass", "abstractmethod", 3},
		{"abstract alias", "from abc import abstractmethod as abstract\n@abstract\ndef f():\n    pass", "abstractmethod", 2},
		{"Pure alias", "from nagini_contracts.contracts import Pure as pure\n@pure\ndef f():\n    return 1", "Pure", 2},
		{"conditional measure", "@Pure\ndef f(n: int):\n    Decreases(n, n > 0)\n    return 1", "Pure", 1},
		{"keyword condition", "@Pure\ndef f():\n    Decreases(0, condition=False)\n    return 1", "Pure", 1},
		{"None", "@Pure\ndef f():\n    Decreases(None)\n    return 1", "Pure", 1},
		{"nested", "@Pure\ndef f():\n    def g():\n        Decreases(0)\n    return 1", "Pure", 1},
		{"after return", "@Pure\ndef f():\n    return 1\n    Decreases(0)", "Pure", 1},
		{"branch", "@Pure\ndef f():\n    if True:\n        Decreases(0)\n    return 1", "Pure", 1},
		{"shadowed measure", "def Decreases(n):\n    pass\n@Pure\ndef f():\n    Decreases(0)\n    return 1", "Pure", 3},
		{"parameter measure", "@Pure\ndef f(Decreases):\n    Decreases(0)\n    return 1", "Pure", 1},
		{"direct", "@Pure\ndef f():\n    Decreases(0)\n    return 1", "", 0},
		{"explicit unconditional", "@Pure\ndef f():\n    Decreases(0, True)\n    return 1", "", 0},
		{"keywords", "@Pure\ndef f():\n    Decreases(measure=0, condition=True)\n    return 1", "", 0},
		{"aliased measure", "from nagini_contracts.contracts import Decreases as down\n@Pure\ndef f(n: int):\n    down(n)\n    return n", "", 0},
		{"qualified measure", "import nagini_contracts.contracts as c\n@c.Pure\ndef f():\n    c.Decreases(0)\n    return 1", "", 0},
		{"shadowed module", "import nagini_contracts.contracts as c\n@Pure\ndef f(c):\n    c.Decreases(0)\n    return 1", "Pure", 2},
		{"ordinary text", "# Assume(True)\nTEXT = 'Inhale(True)'\ndef AssumeMore():\n    pass\nAssumeMore()", "", 0},
		{"sibling scope", "def f():\n    from nagini_contracts.contracts import Assume as fact\ndef g():\n    fact(True)", "", 0},
		{"class alias", "class C:\n    from nagini_contracts.contracts import Assume as fact\ndef probe():\n    C.fact(True)", "Assume", 4},
		{"class module alias", "class C:\n    import nagini_contracts.contracts as c\nC.c.Inhale(True)", "Inhale", 3},
		{"class package alias", "class C:\n    from nagini_contracts import contracts as c\nC.c.Exhale(True)", "Exhale", 3},
		{"class decorator alias", "class C:\n    from nagini_contracts.contracts import ContractOnly as opaque\n@C.opaque\ndef probe():\n    pass", "ContractOnly", 3},
		{"class decorator call", "class C:\n    from nagini_contracts.contracts import ContractOnly as opaque\n@C.opaque()\ndef probe():\n    pass", "ContractOnly", 3},
		{"class abstract alias", "class C:\n    from abc import abstractmethod as abstract\nclass D:\n    @C.abstract\n    def probe(self):\n        pass", "abstractmethod", 4},
		{"class Pure alias", "class C:\n    from nagini_contracts.contracts import Pure as pure\n@C.pure\ndef probe():\n    return 1", "Pure", 3},
		{"class measured Pure", "class C:\n    from nagini_contracts.contracts import Pure as pure, Decreases as down\n@C.pure\ndef probe():\n    C.down(0)\n    return 1", "", 0},
		{"class shadowed measure", "class C:\n    from nagini_contracts.contracts import Pure as pure, Decreases as down\n    def down(n):\n        pass\n@C.pure\ndef probe():\n    C.down(0)\n    return 1", "Pure", 5},
		{"nested class alias", "class C:\n    class D:\n        from nagini_contracts.contracts import Assume as fact\nC.D.fact(True)", "Assume", 4},
		{"local class alias", "def probe():\n    class C:\n        from nagini_contracts.contracts import Assume as fact\n    C.fact(True)", "Assume", 4},
		{"conditional class import", "class C:\n    if False:\n        from nagini_contracts.contracts import Assume as fact\nC.fact(True)", "Assume", 4},
		{"rebound class", "class C:\n    from nagini_contracts.contracts import Assume as fact\nclass C:\n    pass\nC.fact(True)", "Assume", 5},
		{"module import is not class attribute", "from nagini_contracts.contracts import Assume as fact\nclass C:\n    pass\nC.fact(True)", "", 0},
		{"class import stays local", "class C:\n    from nagini_contracts.contracts import Assume as fact\nfact(True)", "", 0},
		{"unrelated class", "class C:\n    from nagini_contracts.contracts import Assume as fact\nclass D:\n    def fact(value):\n        pass\nD.fact(True)", "", 0},
		{"class method scope", "class C:\n    def method(self):\n        from nagini_contracts.contracts import Assume as fact\nC.fact(True)", "", 0},
		{"transitive inheritance", "class Base:\n    from nagini_contracts.contracts import Assume as fact\nclass Middle(Base):\n    pass\nclass Child(Middle):\n    pass\nChild.fact(True)", "Assume", 7},
		{"second base", "class Empty:\n    pass\nclass Base:\n    from nagini_contracts.contracts import Assume as fact\nclass Child(Empty, Base):\n    pass\nChild.fact(True)", "Assume", 7},
		{"diamond inheritance", "class Base:\n    from nagini_contracts.contracts import Assume as fact\nclass Left(Base):\n    pass\nclass Right(Base):\n    pass\nclass Child(Left, Right):\n    pass\nChild.fact(True)", "Assume", 9},
		{"qualified base", "class Box:\n    class Base:\n        from nagini_contracts.contracts import Assume as fact\nclass Child(Box.Base):\n    pass\nChild.fact(True)", "Assume", 6},
		{"nested subclass", "class Base:\n    from nagini_contracts.contracts import Assume as fact\nclass Box:\n    class Child(Base):\n        pass\nBox.Child.fact(True)", "Assume", 6},
		{"local subclass", "def probe():\n    class Base:\n        from nagini_contracts.contracts import Assume as fact\n    class Child(Base):\n        pass\n    Child.fact(True)", "Assume", 6},
		{"base definition scope", "class Base:\n    from nagini_contracts.contracts import Assume as fact\nclass Child(Base):\n    pass\ndef probe():\n    class Base:\n        pass\n    Child.fact(True)", "Assume", 8},
		{"rebound base", "class Base:\n    from nagini_contracts.contracts import Assume as fact\nclass Base(Base):\n    pass\nclass Child(Base):\n    pass\nChild.fact(True)", "Assume", 7},
		{"inherited measured Pure", "class Base:\n    from nagini_contracts.contracts import Pure as pure, Decreases as down\nclass Child(Base):\n    pass\n@Child.pure\ndef probe():\n    Child.down(0)\n    return 1", "", 0},
		{"inherited shadowed measure", "class Base:\n    from nagini_contracts.contracts import Pure as pure, Decreases as down\nclass Child(Base):\n    def down(n):\n        pass\n@Child.pure\ndef probe():\n    Child.down(0)\n    return 1", "Pure", 6},
		{"inherited attributes exclude enclosing imports", "from nagini_contracts.contracts import Assume as fact\nclass Base:\n    pass\nclass Child(Base):\n    pass\nChild.fact(True)", "", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := naginiRefusals("core.py", []byte(tc.src))
			if err != nil {
				t.Fatal(err)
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
	}{{9, "Assume"}, {9, "Inhale"}, {10, "Exhale"}, {11, "ContractOnly"}, {14, "Pure"}, {18, "abstractmethod"}}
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
			if len(code.Errors) != 1 || !strings.HasPrefix(code.Errors[0], fmt.Sprintf("core.py:%d: refused before Nagini runs:", line)) || !strings.Contains(code.Errors[0], tc.form) {
				t.Fatalf("want %s on line %d, got %q", tc.form, line, code.Errors)
			}
		})
	}
}
