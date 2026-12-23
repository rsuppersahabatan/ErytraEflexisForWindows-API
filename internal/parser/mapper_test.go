package parser

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/rsuppersahabatan/ErytraEflexisForWindows-API/internal/astm"
)

func sampleMessage(t *testing.T) *astm.Message {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", "testdata", "OUT_sample.dat"))
	if err != nil {
		t.Fatalf("baca testdata: %v", err)
	}
	msg, err := astm.Parse(data)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	return msg
}

func testRegistry() *Registry {
	idx := 8
	return NewRegistry(map[string]Template{
		"ABO2D.pln": {
			Components:          []string{"A.GD", "B.GD", "AB.GD", "D.RH", "D'.RH", "CTL.HM", "A1.GI", "B.GI", "Dir Gr", "Rh", "Rev Gr"},
			InterpretationIndex: &idx,
		},
		"Erytra.pln": {Components: []string{}},
	}, "059-000-1027", time.UTC)
}

func TestMapProducesOneEnvelopePerResult(t *testing.T) {
	reg := testRegistry()
	envs := reg.Map(sampleMessage(t), "OUT_sample.dat", time.Now())
	if got, want := len(envs), 4; got != want {
		t.Fatalf("envelope = %d, want %d", got, want)
	}
}

func TestMapKeepsPatientPerResult(t *testing.T) {
	reg := testRegistry()
	envs := reg.Map(sampleMessage(t), "OUT_sample.dat", time.Now())

	want := []string{"MRN0001", "MRN0001", "MRN0002", "MRN0003"}
	for i, env := range envs {
		if got := env.Payload.PatientID; got != want[i] {
			t.Errorf("env[%d].PatientID = %q, want %q", i, got, want[i])
		}
	}
}

func TestTemplateGivesComponentNames(t *testing.T) {
	reg := testRegistry()
	envs := reg.Map(sampleMessage(t), "OUT_sample.dat", time.Now())

	// env[1] = DGW11E.gru dengan template ABO2D.pln (11 komponen).
	second := envs[1].Payload
	if got, want := second.Template, "ABO2D.pln"; got != want {
		t.Fatalf("Template = %q, want %q", got, want)
	}
	if got, want := second.Components["A.GD"], "4+"; got != want {
		t.Errorf("A.GD = %q, want %q", got, want)
	}
	if got, want := second.Components["Dir Gr"], "A"; got != want {
		t.Errorf("Dir Gr = %q, want %q", got, want)
	}
	if got, want := second.Interpretation, "A"; got != want {
		t.Errorf("Interpretation = %q, want %q", got, want)
	}
}

// Tanpa daftar komponen di template, nama dari berkas (field R-4) dipakai.
func TestFileComponentNamesUsedWhenTemplateHasNoComponents(t *testing.T) {
	reg := NewRegistry(nil, "M", time.UTC)
	envs := reg.Map(sampleMessage(t), "OUT_sample.dat", time.Now())

	first := envs[0].Payload
	if got, want := first.Components["Bloodgroup"], "B"; got != want {
		t.Errorf("Bloodgroup = %q, want %q (nama dari R-4)", got, want)
	}
	if _, ada := first.Components["c6"]; ada {
		t.Error("c6 masih ada; seharusnya memakai nama dari berkas")
	}
	if got, want := first.Interpretation, "B"; got != want {
		t.Errorf("Interpretation = %q, want %q (fallback komponen terakhir)", got, want)
	}
}

// Tanpa nama template dan tanpa nama komponen di berkas, baru jatuh ke c0..cN.
func TestFallbackToIndexedNamesWithoutAnyNames(t *testing.T) {
	msg := &astm.Message{
		PatientID: "P1",
		Orders: []astm.Order{{
			TestCode: "X.gru",
			Template: "TidakDikenal.pln",
			Results: []astm.Result{{
				Value:      "4+^-^B",
				Components: []string{"4+", "-", "B"},
			}},
		}},
	}
	reg := NewRegistry(nil, "M", time.UTC)
	envs := reg.Map(msg, "OUT.dat", time.Now())

	if got, want := envs[0].Payload.Components["c2"], "B"; got != want {
		t.Errorf("c2 = %q, want %q", got, want)
	}
}

// Aturan per kode tes: DGW09P hanya golongan darah, DGW11E hanya SAB.
func TestExtractionPerTestCode(t *testing.T) {
	data := "H|\\^&|||REPORT^0001456^ERY|||||||P|1|20261222203500\n" +
		"P|1|Q7596523|||^^^^|\n" +
		"O|1|Q7596523||^^^DGW09P.gru^Erytra.pln|R|20261222200846||||||||||||||||||REPORT^0001456^ERY|F|\n" +
		"R|1|^^^DGW09P.gru^Erytra.pln|-^4+^4+^^4+^4+^-^4+^-^B^B^Pos^B^^^^^|A.GD^B.GD^AB.GD^AB.gGD^D.RH^D'.RH^CTL.HM^A1.GI^B.GI^Dir Gr^Rev Gr^Rh^Bloodgroup^I.IAC^II.IAC^III.IAC^IA C^IA||N||F||sheza|20261222200846|20261222202302|REPORT^0001456^ERY|\n" +
		"P|2|Q7596650|||^^^^|\n" +
		"O|1|Q7596650||^^^DGW11E.gru^Erytra.pln|R|20261222200614||||||||||||||||||REPORT^0001456^ERY|F|\n" +
		"R|1|^^^DGW11E.gru^Erytra.pln|^^^^^^^^^^^^^-^-^-^Neg^|A.GD^B.GD^AB.GD^AB.gGD^D.RH^D'.RH^CTL.HM^A1.GI^B.GI^Dir Gr^Rev Gr^Rh^Bloodgroup^I.IAC^II.IAC^III.IAC^IA C^IA||N||F||sheza|20261222200614|20261222203322|REPORT^0001456^ERY|\n" +
		"L|1|N\n"

	msg, err := astm.Parse([]byte(data))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	reg := NewRegistry(map[string]Template{"Erytra.pln": {}}, "M", time.UTC).WithExtractions(map[string]Extraction{
		"DGW09P.gru": {
			Components: []string{"A.GD", "B.GD", "AB.GD", "D.RH", "D'.RH", "CTL.HM", "A1.GI", "B.GI",
				"Dir Gr", "Rev Gr", "Rh", "Bloodgroup"},
			Result: "Bloodgroup",
		},
		"DGW11E.gru": {
			Components: []string{"I.IAC", "II.IAC", "III.IAC", "IA C"},
			Result:     "IA C",
		},
	})
	envs := reg.Map(msg, "OUT.dat", time.Now())
	if len(envs) != 2 {
		t.Fatalf("envelope = %d, want 2", len(envs))
	}

	goldar := envs[0].Payload
	if got, want := len(goldar.Components), 12; got != want {
		t.Errorf("DGW09P komponen = %d, want %d: %v", got, want, goldar.Components)
	}
	if got, want := goldar.Components["Bloodgroup"], "B"; got != want {
		t.Errorf("DGW09P Bloodgroup = %q, want %q", got, want)
	}
	if got, want := goldar.Interpretation, "B"; got != want {
		t.Errorf("DGW09P Interpretation = %q, want %q", got, want)
	}
	if _, ada := goldar.Components["I.IAC"]; ada {
		t.Error("DGW09P masih membawa komponen SAB")
	}

	sab := envs[1].Payload
	if got, want := len(sab.Components), 4; got != want {
		t.Errorf("DGW11E komponen = %d, want %d: %v", got, want, sab.Components)
	}
	if got, want := sab.Components["I.IAC"], "-"; got != want {
		t.Errorf("DGW11E I.IAC = %q, want %q", got, want)
	}
	if got, want := sab.Components["IA C"], "Neg"; got != want {
		t.Errorf("DGW11E IA C = %q, want %q", got, want)
	}
	if got, want := sab.Interpretation, "Neg"; got != want {
		t.Errorf("DGW11E Interpretation = %q, want %q", got, want)
	}
	if _, ada := sab.Components["A.GD"]; ada {
		t.Error("DGW11E masih membawa komponen golongan darah")
	}
	// value_raw tetap utuh untuk audit.
	if got, want := sab.ValueRaw, "^^^^^^^^^^^^^-^-^-^Neg^"; got != want {
		t.Errorf("value_raw berubah: %q", got)
	}
}

// Nilai berawalan M (mis. M4+) berarti diubah manual oleh operator.
func TestModifiedFlag(t *testing.T) {
	reg := testRegistry()
	envs := reg.Map(sampleMessage(t), "OUT_sample.dat", time.Now())

	if envs[0].Payload.Modified {
		t.Error("env[0].Modified = true, want false")
	}
	if !envs[2].Payload.Modified {
		t.Error("env[2].Modified = false, want true (nilai M4+)")
	}
}

func TestDiscrepancyInterpretation(t *testing.T) {
	reg := testRegistry()
	envs := reg.Map(sampleMessage(t), "OUT_sample.dat", time.Now())

	if got, want := envs[3].Payload.Interpretation, "Dis"; got != want {
		t.Errorf("Interpretation = %q, want %q", got, want)
	}
}

// Mesin menandai hasil "Dis" sebagai abnormal_flag "N". Tanpa field sendiri,
// hasil yang tidak konsisten itu lolos ke hilir seolah normal.
func TestDiscrepancyIsFlaggedDespiteNormalFlag(t *testing.T) {
	reg := testRegistry()
	envs := reg.Map(sampleMessage(t), "OUT_sample.dat", time.Now())

	if !envs[3].Payload.Discrepancy {
		t.Error("env[3].Discrepancy = false, want true (nilai Dis)")
	}
	if got := envs[3].Payload.AbnormalFlag; got != "N" {
		t.Errorf("AbnormalFlag = %q, want N — mesin memang mengirim normal", got)
	}
	for i := 0; i < 3; i++ {
		if envs[i].Payload.Discrepancy {
			t.Errorf("env[%d].Discrepancy = true, want false", i)
		}
	}
}

// Kunci idempotency tidak boleh bergantung pada berkas sumber.
func TestIdemKeyStable(t *testing.T) {
	reg := testRegistry()
	a := reg.Map(sampleMessage(t), "OUT_1.dat", time.Now())
	b := reg.Map(sampleMessage(t), "OUT_2.dat", time.Now())

	for i := range a {
		if a[i].Result.IdemKey() != b[i].Result.IdemKey() {
			t.Errorf("idem key berbeda untuk hasil yang sama: %q vs %q",
				a[i].Result.IdemKey(), b[i].Result.IdemKey())
		}
	}
}
