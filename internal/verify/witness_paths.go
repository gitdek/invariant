package verify

import (
	"bytes"
	"encoding/json"

	"github.com/gitdek/invariant/internal/tlc"
)

func retainWitnessTrace(w *Witness, res tlc.Result, module string) {
	// Use the same lossless TLA fallback as a known-bug counterexample.
	b := Bug{Label: w.Name}
	retainBugTrace(&b, res, module)
	if b.Counterexample != nil {
		b.Counterexample.Check = "witness " + w.Name
		w.Trace = b.Counterexample
	}
}

func (w *Witness) UnmarshalJSON(data []byte) error {
	type witness Witness
	var out witness
	d := json.NewDecoder(bytes.NewReader(data))
	d.UseNumber()
	if err := d.Decode(&out); err != nil {
		return err
	}
	*w = Witness(out)
	return nil
}
