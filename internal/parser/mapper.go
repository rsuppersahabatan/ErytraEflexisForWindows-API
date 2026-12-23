// Package parser mengubah pesan ASTM menjadi payload siap kirim.
//
// Bagian terpenting: arti tiap komponen hasil bergantung pada template .pln
// yang dipakai mesin (Configuration Guide hal. 115-118). Karena itu nama
// komponen diambil dari registry template, bukan dari indeks tetap.
package parser

import (
	"strconv"
	"strings"
	"time"

	"github.com/rsuppersahabatan/ErytraEflexisForWindows-API/internal/astm"
	"github.com/rsuppersahabatan/ErytraEflexisForWindows-API/internal/model"
)

// Template mendeskripsikan susunan komponen satu template .pln.
type Template struct {
	// Components adalah nama komponen sesuai urutan pada field hasil (R-4).
	Components []string `yaml:"components"`
	// InterpretationIndex menunjuk indeks komponen yang berisi interpretasi
	// (mis. golongan darah "B"). Bila nil, dipakai komponen tidak kosong terakhir.
	InterpretationIndex *int `yaml:"interpretation_index"`
}

// Registry menyimpan template yang dikenal beserta identitas mesin.
type Registry struct {
	templates   map[string]Template
	extractions map[string]Extraction
	machine     string
	loc         *time.Location
}

// Extraction menentukan komponen yang diambil untuk satu kode tes, mis.
// DGW09P.gru hanya golongan darah atau DGW11E.gru hanya screening antibodi.
// Namanya mengacu ke nama komponen hasil pemetaan (dari template atau R-4).
type Extraction struct {
	// Components adalah nama komponen yang dipertahankan di payload. Kosong
	// berarti semua komponen dikirim.
	Components []string `yaml:"components"`
	// Result menunjuk komponen yang menjadi hasil akhir (mis. Bloodgroup atau
	// "IA C"). Bila kosong, dipakai interpretasi bawaan (komponen tidak kosong
	// terakhir).
	Result string `yaml:"result"`
}

// NewRegistry membuat registry dari konfigurasi.
func NewRegistry(templates map[string]Template, machine string, loc *time.Location) *Registry {
	if loc == nil {
		loc = time.Local
	}
	normalized := make(map[string]Template, len(templates))
	for k, v := range templates {
		normalized[normalizeName(k)] = v
	}
	return &Registry{templates: normalized, machine: machine, loc: loc}
}

// WithExtractions memasang aturan ambil data per kode tes. Kunci dinormalkan
// seperti nama template (trim + lowercase).
func (r *Registry) WithExtractions(rules map[string]Extraction) *Registry {
	if len(rules) == 0 {
		return r
	}
	normalized := make(map[string]Extraction, len(rules))
	for k, v := range rules {
		normalized[normalizeName(k)] = v
	}
	r.extractions = normalized
	return r
}

func normalizeName(s string) string {
	return strings.ToLower(strings.TrimSpace(s))
}

// Map mengubah seluruh hasil dalam satu pesan menjadi envelope siap kirim.
func (r *Registry) Map(msg *astm.Message, sourceFile string, receivedAt time.Time) []model.Envelope {
	var out []model.Envelope

	patientID := strings.TrimSpace(msg.PatientID)
	instrument := strings.TrimSpace(msg.Sender)
	if instrument == "" {
		instrument = msg.Serial
	}

	for _, order := range msg.Orders {
		if len(order.Results) == 0 {
			continue
		}
		// Pasien melekat pada order, bukan pada pesan: satu berkas bisa memuat
		// puluhan pasien berbeda.
		pid := strings.TrimSpace(order.PatientID)
		if pid == "" {
			pid = patientID
		}
		if pid == "" {
			pid = order.SampleID
		}
		requestedAt := order.RequestedAt
		if requestedAt.IsZero() {
			requestedAt = receivedAt
		}

		for _, res := range order.Results {
			code := res.TestCode
			if code == "" {
				code = order.TestCode
			}
			tplName := res.Template
			if tplName == "" {
				tplName = order.Template
			}

			tpl, known := r.lookup(tplName)
			rule, hasRule := r.extractionFor(code)
			interp := interpretation(res.Components, tpl, known)
			if hasRule && strings.TrimSpace(rule.Result) != "" {
				// Hasil akhir diambil dari komponen yang ditunjuk aturan, bukan
				// komponen tidak kosong terakhir: pada kartu gabungan Erytra
				// urutan komponen sama untuk semua tes, jadi "terakhir" tidak
				// selalu berarti hasil.
				if v := strings.TrimSpace(componentMap(res.Components, res.ComponentNames, tpl, known)[rule.Result]); v != "" {
					interp = v
				}
			}
			result := model.Result{
				Machine:        r.machine,
				PatientID:      pid,
				TestCode:       code,
				Template:       tplName,
				RequestedAt:    requestedAt.In(r.loc),
				CompletedAt:    localize(res.CompletedAt, r.loc),
				ValueRaw:       res.Value,
				Components:     res.Components,
				ComponentNames: res.ComponentNames,
				Interpretation: interp,
				Modified:       isModified(res.Components),
				Discrepancy:    isDiscrepancy(res.Components),
				AbnormalFlag:   res.AbnormalFlag,
				ResultStatus:   res.Status,
				OrderStatus:    order.Status,
				Operator:       res.Operator,
				Instrument:     instrument,
			}

			out = append(out, model.Envelope{
				Result:  result,
				Payload: BuildPayload(result, tpl, known, rule, hasRule, sourceFile, receivedAt, r.loc),
			})
		}
	}
	return out
}

func (r *Registry) lookup(name string) (Template, bool) {
	if name == "" {
		return Template{}, false
	}
	tpl, ok := r.templates[normalizeName(name)]
	return tpl, ok
}

func (r *Registry) extractionFor(testCode string) (Extraction, bool) {
	if testCode == "" || len(r.extractions) == 0 {
		return Extraction{}, false
	}
	rule, ok := r.extractions[normalizeName(testCode)]
	return rule, ok
}

// componentMap memberi nama tiap komponen hasil. Urutan sumber nama:
// template di config (bila diisi), lalu nama komponen dari berkas (R-4),
// terakhir c0..cN supaya payload tidak pernah kehilangan data.
func componentMap(values, names []string, tpl Template, known bool) map[string]string {
	components := make(map[string]string, len(values))
	for i, v := range values {
		name := "c" + strconv.Itoa(i)
		switch {
		case known && i < len(tpl.Components) && strings.TrimSpace(tpl.Components[i]) != "":
			name = tpl.Components[i]
		case i < len(names) && strings.TrimSpace(names[i]) != "":
			name = names[i]
		}
		components[name] = v
	}
	return components
}

// filterComponents mempertahankan hanya komponen yang disebut aturan.
func filterComponents(all map[string]string, keep []string) map[string]string {
	out := make(map[string]string, len(keep))
	for _, name := range keep {
		if v, ok := all[name]; ok {
			out[name] = v
		}
	}
	return out
}

func localize(t *time.Time, loc *time.Location) *time.Time {
	if t == nil {
		return nil
	}
	v := t.In(loc)
	return &v
}

// interpretation mengambil nilai interpretasi: indeks yang dikonfigurasi bila
// ada dan terisi, kalau tidak komponen tidak kosong terakhir.
func interpretation(components []string, tpl Template, known bool) string {
	if known && tpl.InterpretationIndex != nil {
		i := *tpl.InterpretationIndex
		if i >= 0 && i < len(components) {
			if v := strings.TrimSpace(components[i]); v != "" {
				return v
			}
		}
	}
	for i := len(components) - 1; i >= 0; i-- {
		if v := strings.TrimSpace(components[i]); v != "" {
			return v
		}
	}
	return ""
}

// isModified mendeteksi nilai yang diubah manual oleh operator, mis. "M4+"
// (Configuration Guide hal. 127).
func isModified(components []string) bool {
	for _, c := range components {
		c = strings.TrimSpace(c)
		if len(c) < 2 || c[0] != 'M' {
			continue
		}
		if c[1] == '+' || c[1] == '-' || (c[1] >= '0' && c[1] <= '9') {
			return true
		}
	}
	return false
}

// isDiscrepancy mendeteksi hasil yang tidak konsisten, ditandai "Dis" pada
// salah satu komponen (lihat file contoh: `-^4+^Dis`).
//
// Deteksi ini harus ada di sini karena mesin tidak menandainya: abnormal flag
// untuk hasil seperti itu tetap "N", jadi tanpa pemeriksaan sendiri hasil
// meragukan akan lolos ke hilir seolah normal.
func isDiscrepancy(components []string) bool {
	for _, c := range components {
		if strings.EqualFold(strings.TrimSpace(c), "dis") {
			return true
		}
	}
	return false
}

// BuildPayload menyusun JSON yang dikirim ke Prima.
func BuildPayload(res model.Result, tpl Template, known bool, rule Extraction, hasRule bool, sourceFile string, receivedAt time.Time, loc *time.Location) model.Payload {
	components := componentMap(res.Components, res.ComponentNames, tpl, known)
	if hasRule && len(rule.Components) > 0 {
		components = filterComponents(components, rule.Components)
	}

	p := model.Payload{
		Machine:        res.Machine,
		PatientID:      res.PatientID,
		TestCode:       res.TestCode,
		Template:       res.Template,
		RequestedAt:    res.RequestedAt.UTC().Format(time.RFC3339),
		ValueRaw:       res.ValueRaw,
		Components:     components,
		Interpretation: res.Interpretation,
		Modified:       res.Modified,
		Discrepancy:    res.Discrepancy,
		AbnormalFlag:   res.AbnormalFlag,
		ResultStatus:   res.ResultStatus,
		OrderStatus:    res.OrderStatus,
		Operator:       res.Operator,
		Instrument:     res.Instrument,
		SourceFile:     sourceFile,
		ReceivedAt:     receivedAt.In(loc).UTC().Format(time.RFC3339),
	}
	if res.CompletedAt != nil {
		p.CompletedAt = res.CompletedAt.UTC().Format(time.RFC3339)
	}
	return p
}
