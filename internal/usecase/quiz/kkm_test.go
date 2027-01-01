package quiz

import "testing"

func TestMeetsKKM(t *testing.T) {
	kkm := 75.0
	cases := []struct {
		name  string
		score float64
		kkm   *float64
		want  bool
	}{
		{name: "above threshold", score: 80, kkm: &kkm, want: true},
		{name: "equal threshold", score: 75, kkm: &kkm, want: true},
		{name: "below threshold", score: 74, kkm: &kkm, want: false},
		{name: "unset threshold", score: 100, want: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := meetsKKM(tc.score, tc.kkm); got != tc.want {
				t.Fatalf("meetsKKM(%v, %v) = %v, want %v", tc.score, tc.kkm, got, tc.want)
			}
		})
	}
}

func TestValidKKM(t *testing.T) {
	valid := 100.0
	invalid := 100.1
	if !validKKM(nil) || !validKKM(&valid) || validKKM(&invalid) {
		t.Fatal("validKKM returned unexpected result")
	}
}
