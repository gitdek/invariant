package verify

// #961: a model value named OutOfMemoryError is a value, not memory. TLC
// prints a model value on a line of its own, where PrintT prints it and
// where TLC's own message names the value it was given, so one size larger
// a check that finds a problem fails, as #928's and #881's do, and never
// claims nothing as memory exhaustion would.
import (
	"strings"
	"testing"
)

// largerFault961 prints the value on a line of its own in the larger run's
// step check. For an operator, its frames, words and status are the pinned
// TLC's for <= given a model value named OutOfMemoryError, recorded from it
// in internal/tlc/testdata/model-value-operator.txt and standing in here for
// the counter's. For a step the model prints the value with PrintT, as the
// issue's model does, and the check goes on to find what the run recorded.
const largerFault961 = `    fault=os.environ.get('PA961_FAULT','')
    if limit==3 and module=='Invariant_Conformance' and fault=='operator':
        msg(2266,'The first argument of <= should be an integer, but instead it is:\nOutOfMemoryError')
        msg(2121,'The behavior up to this point is:')
        msg(2217,'1: <Initial predicate>\n/\\ count = 2\n/\\ invariant_source = 3\n/\\ invariant_target = 4')
        msg(2103,'The error occurred when TLC was evaluating the nested\nexpressions at the following positions:\n0. Line 5, column 11 to line 5, column 50 in Counter\n1. Line 5, column 11 to line 5, column 28 in Counter')
        sys.exit(255)
    if limit==3 and module=='Invariant_Conformance' and fault=='printed':
        print('OutOfMemoryError')
`

func TestPythonApplicationLargerModelValueNamedOutOfMemoryErrorFails961(t *testing.T) {
	t.Run("an operator given the value", func(t *testing.T) {
		const reason = "The first argument of <= should be an integer, but instead it is: OutOfMemoryError"
		tc, _ := largerRegressionFake881(t, largerFault961)
		t.Setenv("PA961_FAULT", "operator")
		r := pa342Unchanged(t, pa342New(t, true, false), tc)
		l, invocation := largerRecord881Review(t, r)
		if r.Passed || !l.Result.Required || l.Result.Passed || !r.Larger.Required || r.Larger.Passed {
			t.Fatalf("a model value named OutOfMemoryError claimed nothing instead of failing: passed=%v %+v", r.Passed, l.Result)
		}
		if l.Conformance.OperationalError || l.Conformance.passed() {
			t.Fatalf("evidence TLC can't read is recorded as operational or passing: %+v", l.Conformance.Result)
		}
		for _, message := range []string{l.Result.Message, r.Larger.Message} {
			if !strings.HasPrefix(message, invocation+"conformance one size larger: TLC can't check what the run recorded: "+reason) || strings.ContainsAny(message, "\r\n") || strings.Contains(message, "memory") {
				t.Fatalf("want the invocation and TLC's reason on one line, got %q", message)
			}
		}
	})
	t.Run("a step the model doesn't take, after the model printed the value", func(t *testing.T) {
		tc, _ := largerRegressionFake881(t, largerFault961)
		t.Setenv("PA961_FAULT", "printed")
		r := pa342Unchanged(t, largerFixture881(t, "wrong step", true), tc)
		l := largerRecord881(t, r)
		if r.Passed || !l.Result.Required || l.Result.Passed || !r.Larger.Required || r.Larger.Passed {
			t.Fatalf("a model value named OutOfMemoryError claimed nothing instead of failing: passed=%v %+v", r.Passed, l.Result)
		}
		c := largerConformance881(t, l)
		if c.OperationalError || c.Result.Passed || c.Result.BadStep == nil || !strings.Contains(c.Result.BadStep.From, "2") || !strings.Contains(c.Result.BadStep.To, "4") {
			t.Fatalf("the larger check lost the step the model doesn't take: %+v", c.Result)
		}
		if strings.Contains(l.Result.Message, "memory") || strings.Contains(r.Larger.Message, "memory") {
			t.Fatalf("the model's value was read as memory: %q", l.Result.Message)
		}
	})
}
