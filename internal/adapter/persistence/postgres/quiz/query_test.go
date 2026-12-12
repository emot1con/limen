package quiz

import "testing"

func TestDecodeOptions(t *testing.T) {
	tests := []struct {
		name string
		raw  []byte
		want []struct {
			id    string
			label string
		}
	}{
		{
			name: "wrapped choices",
			raw:  []byte(`{"choices":[{"id":1,"label":"6 N"},{"id":2,"label":"8 N"}]}`),
			want: []struct {
				id    string
				label string
			}{{id: "1", label: "6 N"}, {id: "2", label: "8 N"}},
		},
		{
			name: "direct choice array",
			raw:  []byte(`[{"id":"1","label":"6 N"},{"id":"2","label":"8 N"}]`),
			want: []struct {
				id    string
				label string
			}{{id: "1", label: "6 N"}, {id: "2", label: "8 N"}},
		},
		{
			name: "direct letter identifier array",
			raw:  []byte(`[{"id":"A","label":"6 N"},{"id":"B","label":"8 N"},{"id":"C","label":"12 N"},{"id":"D","label":"20 N"}]`),
			want: []struct {
				id    string
				label string
			}{{id: "A", label: "6 N"}, {id: "B", label: "8 N"}, {id: "C", label: "12 N"}, {id: "D", label: "20 N"}},
		},
		{
			name: "direct label array",
			raw:  []byte(`["6 N","8 N"]`),
			want: []struct {
				id    string
				label string
			}{{id: "A", label: "6 N"}, {id: "B", label: "8 N"}},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := decodeOptions(tt.raw)
			if len(got) != len(tt.want) {
				t.Fatalf("expected %d options, got %d", len(tt.want), len(got))
			}
			for i, want := range tt.want {
				if got[i].ID != want.id || got[i].Label != want.label {
					t.Fatalf("option %d: expected id=%s label=%q, got id=%s label=%q", i, want.id, want.label, got[i].ID, got[i].Label)
				}
			}
		})
	}
}
